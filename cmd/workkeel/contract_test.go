package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/rogpeppe/go-internal/diff"
	"github.com/rogpeppe/go-internal/testscript"
)

// The contract command runs one workkeel command twice from the same starting
// state, first as "node $NODE_ENTRY args..." and then as the Go entry
// "workkeel args...", and fails unless both runs agree on:
//
//   - the exit code,
//   - stdout and stderr, byte for byte after the run-generated values are
//     normalized (see comparePair),
//   - the files the command leaves in the current directory: every file outside
//     .git plus everything under .git/workkeel (saved CLI requests), compared by
//     path, permission bits and normalized content,
//   - the project mutation lock: a run must not leave a workkeel-mutation-*.lock
//     file in $TMPDIR that was not there before it.
//
// Before the Node run it copies the current directory aside. After the Node run
// it records the result, restores that copy (contents and permission bits),
// and runs the Go entry. The Go run's files, stdout and stderr stay in place,
// so later script lines (stdout, cmp, the next contract step) see the Go result.
//
// Usage: [!] contract [-exit N] args...
//
// -exit N also requires that both runs exit with N. Without it, the runs only
// have to agree with each other. With "!", the step passes only if the runs
// differ, and writes the problems to $WORK/contract-diff.txt; negative scripts
// use it to show that the harness catches a difference.
//
// The current directory must be a project directory below $WORK, not $WORK
// itself, so the snapshot cannot contain itself. $TMPDIR (set by testscript
// inside $WORK) must not be inside it either.
func contractCmd(ts *testscript.TestScript, neg bool, args []string) {
	want := -1
	if len(args) >= 2 && args[0] == "-exit" {
		n, err := strconv.Atoi(args[1])
		if err != nil {
			ts.Fatalf("contract: -exit: %v", err)
		}
		want, args = n, args[2:]
	}
	if len(args) == 0 {
		ts.Fatalf("usage: [!] contract [-exit N] args...")
	}

	work := ts.Getenv("WORK")
	dir := ts.MkAbs(".")
	if !strictlyInside(work, dir) {
		ts.Fatalf("contract: cd into a project directory below $WORK first (now in %s)", dir)
	}
	tmp := ts.Getenv("TMPDIR")
	if tmp == "" || !strictlyInside(work, tmp) || strictlyInside(dir, tmp) || tmp == dir {
		ts.Fatalf("contract: TMPDIR must be a directory in $WORK outside the project (now %q)", tmp)
	}
	snapshot := filepath.Join(work, ".contract-snapshot")
	ts.Check(removeTree(snapshot))
	ts.Check(copyTree(dir, snapshot))
	before, err := readContractTree(dir)
	ts.Check(err)
	locksBefore := mutationLocks(ts, tmp)

	nodeRun := runCaptured(ts, "node", append([]string{ts.Getenv("NODE_ENTRY")}, args...))
	nodeRun.files, err = readContractTree(dir)
	ts.Check(err)
	nodeLocks := mutationLocks(ts, tmp)

	// Restore the starting state for the Go run: project files and locks.
	ts.Check(clearDir(dir))
	ts.Check(copyTree(snapshot, dir))
	ts.Check(removeTree(snapshot))
	for _, lock := range nodeLocks {
		if !slices.Contains(locksBefore, lock) {
			ts.Check(os.Remove(filepath.Join(tmp, lock)))
		}
	}

	goRun := runCaptured(ts, "workkeel", args)
	goRun.files, err = readContractTree(dir)
	ts.Check(err)
	goLocks := mutationLocks(ts, tmp)

	var problems []string
	if want >= 0 && nodeRun.code != want {
		problems = append(problems, fmt.Sprintf("exit code: node %d, want %d", nodeRun.code, want))
	}
	problems = append(problems, comparePair(before, nodeRun, goRun)...)
	problems = append(problems, compareLocks("node", locksBefore, nodeLocks)...)
	problems = append(problems, compareLocks("go", locksBefore, goLocks)...)

	label := "workkeel " + strings.Join(args, " ")
	switch {
	case neg && len(problems) == 0:
		ts.Fatalf("contract %s: Node and Go agree, but a difference was expected", label)
	case neg:
		// Negative scripts grep this file for the expected problem.
		ts.Check(os.WriteFile(filepath.Join(work, "contract-diff.txt"), []byte(strings.Join(problems, "\n")+"\n"), 0o644))
		ts.Logf("contract %s: difference detected as expected:\n%s", label, strings.Join(problems, "\n"))
	case len(problems) > 0:
		ts.Fatalf("contract %s: Node and Go differ:\n%s", label, strings.Join(problems, "\n"))
	default:
		ts.Logf("contract %s: exit %d, %d files agree", label, goRun.code, len(goRun.files))
	}
}

// strictlyInside reports whether path is below root (not root itself).
func strictlyInside(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// mutationLocks lists the project mutation lock files in dir. The Node CLI
// keeps one per project at os.tmpdir()/workkeel-mutation-<hash>.lock while a
// mutation runs (src/workkeel-lock.mjs) and removes it afterwards.
func mutationLocks(ts *testscript.TestScript, dir string) []string {
	matches, err := filepath.Glob(filepath.Join(dir, "workkeel-mutation-*.lock"))
	ts.Check(err)
	names := make([]string, 0, len(matches))
	for _, m := range matches {
		names = append(names, filepath.Base(m))
	}
	sort.Strings(names)
	return names
}

func compareLocks(who string, before, after []string) []string {
	var problems []string
	for _, lock := range after {
		if !slices.Contains(before, lock) {
			problems = append(problems, fmt.Sprintf("mutation lock left behind by %s: $TMPDIR/%s", who, lock))
		}
	}
	return problems
}

type capturedRun struct {
	code           int
	stdout, stderr []byte
	files          map[string]contractFile
}

// runCaptured runs a program through the script's exec machinery, so the
// script's environment and directory apply, and returns its exit code and output.
func runCaptured(ts *testscript.TestScript, program string, args []string) capturedRun {
	code := 0
	if err := ts.Exec(program, args...); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			ts.Fatalf("contract: %s: %v", program, err)
		}
		code = exitErr.ExitCode()
	}
	return capturedRun{code: code, stdout: []byte(ts.ReadFile("stdout")), stderr: []byte(ts.ReadFile("stderr"))}
}

// comparePair compares a Node run and a Go run that started from the files in
// before. They must agree byte for byte, except for values the command
// generated during the run itself from the wall clock or randomness:
//
//  1. Generated tokens. A token is a value of one of the fields below that does
//     not occur anywhere in the starting files. Every occurrence of such a value
//     in that run's output and files, under any key, becomes a placeholder.
//     Stored values therefore stay exact. Claim ids and history hashes get
//     numbered placeholders (<claim-id-1>, <history-hash-2>, ...) in order of
//     first appearance, so a generated id or hash must be used in the same
//     places in both runs. Generated timestamps all become <timestamp>: Node
//     reads the clock several times in one command (claim.at and history at),
//     and whether two readings fall in the same millisecond varies by run.
//     - timestamp: an ISO-8601 UTC value of at, as_of, created_at, updated_at or
//     read_at;
//     - claim-id: an "id" value "claim-<uuid>" (crypto.randomUUID per claim);
//     - history-hash: the record_sha256 and hash of a history entry, matched
//     only as the keys previous_hash, record_sha256, [scalar fields], hash that
//     end each work-item history entry. Both cover the entry's time and
//     claim id. Other hashes (request_sha256, contract_sha256, policy_sha256,
//     dependency record_sha256) stay exact.
//  2. An ongoing lifecycle ("ongoing": true, then elapsed_ms and a flat phases
//     object) is measured up to the read time. The Go run reads later, so it may
//     differ from the Node run in at most one phase, by exactly the same
//     non-negative amount as elapsed_ms. Then the Go numbers are taken as equal.
//     Any other difference, and every number of a finished lifecycle, must
//     match exactly.
func comparePair(before map[string]contractFile, nodeRun, goRun capturedRun) []string {
	var problems []string
	if nodeRun.code != goRun.code {
		problems = append(problems, fmt.Sprintf("exit code: node %d, go %d", nodeRun.code, goRun.code))
	}
	goRun = alignOngoing(nodeRun, goRun)
	known := knownText(before)
	n, g := normalizeRun(nodeRun, known), normalizeRun(goRun, known)
	problems = append(problems, compareText("stdout", n.stdout, g.stdout)...)
	problems = append(problems, compareText("stderr", n.stderr, g.stderr)...)
	problems = append(problems, compareTrees(n.files, g.files)...)
	return problems
}

var (
	timestampToken = regexp.MustCompile(`"(?:at|as_of|created_at|updated_at|read_at)":\s*"(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?Z)"`)
	claimIDToken   = regexp.MustCompile(`"id":\s*"(claim-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})"`)
	// previous_hash, record_sha256, then optional scalar fields such as
	// summary or judgment, then hash: the tail of a work-item history entry.
	historyHashes = regexp.MustCompile(`"previous_hash":\s*(?:null|"[0-9a-f]{64}"),\s*"record_sha256":\s*"([0-9a-f]{64})",` +
		`(?:\s*"[a-z_]+":\s*(?:"(?:[^"\\]|\\.)*"|null|true|false|-?\d+),)*\s*"hash":\s*"([0-9a-f]{64})"`)

	tokenKinds = []struct {
		name     string
		pattern  *regexp.Regexp
		numbered bool
	}{
		{"timestamp", timestampToken, false},
		{"claim-id", claimIDToken, true},
		{"history-hash", historyHashes, true},
	}
)

// knownText joins the starting files, to decide which values existed before.
func knownText(files map[string]contractFile) []byte {
	var all []byte
	for _, path := range sortedPaths(files) {
		all = append(all, files[path].data...)
		all = append(all, 0)
	}
	return all
}

// orderedTexts lists a run's texts in a fixed order: stdout, stderr, then the
// files by path. Placeholders are numbered in this order.
func orderedTexts(run capturedRun) [][]byte {
	texts := [][]byte{run.stdout, run.stderr}
	for _, path := range sortedPaths(run.files) {
		texts = append(texts, run.files[path].data)
	}
	return texts
}

// normalizeRun replaces the generated tokens of one run with placeholders.
func normalizeRun(run capturedRun, known []byte) capturedRun {
	placeholders := map[string]string{}
	var order []string
	counts := map[string]int{}
	for _, text := range orderedTexts(run) {
		for _, kind := range tokenKinds {
			for _, m := range kind.pattern.FindAllSubmatch(text, -1) {
				for _, value := range m[1:] {
					v := string(value)
					if _, seen := placeholders[v]; seen || bytes.Contains(known, value) {
						continue
					}
					if kind.numbered {
						counts[kind.name]++
						placeholders[v] = fmt.Sprintf("<%s-%d>", kind.name, counts[kind.name])
					} else {
						placeholders[v] = "<" + kind.name + ">"
					}
					order = append(order, v)
				}
			}
		}
	}
	// Longer values first, so no value is replaced inside another.
	sort.SliceStable(order, func(i, j int) bool { return len(order[i]) > len(order[j]) })
	pairs := make([]string, 0, 2*len(order))
	for _, v := range order {
		pairs = append(pairs, v, placeholders[v])
	}
	replacer := strings.NewReplacer(pairs...)
	apply := func(b []byte) []byte { return []byte(replacer.Replace(string(b))) }
	out := capturedRun{code: run.code, stdout: apply(run.stdout), stderr: apply(run.stderr), files: map[string]contractFile{}}
	for path, f := range run.files {
		out.files[path] = contractFile{mode: f.mode, data: apply(f.data)}
	}
	return out
}

var (
	ongoingLifecycle = regexp.MustCompile(`"ongoing":\s*true,\s*"elapsed_ms":\s*(\d+),\s*"phases":\s*\{([^{}]*)\}`)
	phaseEntry       = regexp.MustCompile(`"([a-z_]+)":\s*(\d+)`)
)

// alignOngoing applies rule 2 of comparePair to every text the two runs share.
func alignOngoing(nodeRun, goRun capturedRun) capturedRun {
	out := capturedRun{code: goRun.code, stdout: alignText(nodeRun.stdout, goRun.stdout), stderr: alignText(nodeRun.stderr, goRun.stderr), files: map[string]contractFile{}}
	for path, f := range goRun.files {
		if n, ok := nodeRun.files[path]; ok {
			f = contractFile{mode: f.mode, data: alignText(n.data, f.data)}
		}
		out.files[path] = f
	}
	return out
}

func alignText(nodeText, goText []byte) []byte {
	nodeMatches := ongoingLifecycle.FindAllSubmatchIndex(nodeText, -1)
	goMatches := ongoingLifecycle.FindAllSubmatchIndex(goText, -1)
	if len(nodeMatches) == 0 || len(nodeMatches) != len(goMatches) {
		return goText
	}
	var out []byte
	last := 0
	for i, gm := range goMatches {
		nm := nodeMatches[i]
		nodeBlock, goBlock := nodeText[nm[0]:nm[1]], goText[gm[0]:gm[1]]
		if ongoingGrowthOnly(nodeText, nm, goText, gm) {
			goBlock = nodeBlock
		}
		out = append(out, goText[last:gm[0]]...)
		out = append(out, goBlock...)
		last = gm[1]
	}
	return append(out, goText[last:]...)
}

// ongoingGrowthOnly reports whether the Go lifecycle equals the Node one except
// that one phase and elapsed_ms grew by the same non-negative amount.
func ongoingGrowthOnly(nodeText []byte, nm []int, goText []byte, gm []int) bool {
	nodeElapsed, err1 := strconv.Atoi(string(nodeText[nm[2]:nm[3]]))
	goElapsed, err2 := strconv.Atoi(string(goText[gm[2]:gm[3]]))
	if err1 != nil || err2 != nil || goElapsed < nodeElapsed {
		return false
	}
	nodePhases := phaseEntry.FindAllSubmatch(nodeText[nm[4]:nm[5]], -1)
	goPhases := phaseEntry.FindAllSubmatch(goText[gm[4]:gm[5]], -1)
	// The whole object must be "key": number pairs, in the same layout.
	if len(nodePhases) != len(goPhases) ||
		!bytes.Equal(phaseEntry.ReplaceAll(nodeText[nm[4]:nm[5]], []byte(`"$1": 0`)), phaseEntry.ReplaceAll(goText[gm[4]:gm[5]], []byte(`"$1": 0`))) {
		return false
	}
	grown := 0
	for i := range nodePhases {
		n, _ := strconv.Atoi(string(nodePhases[i][2]))
		g, _ := strconv.Atoi(string(goPhases[i][2]))
		if n == g {
			continue
		}
		grown++
		if grown > 1 || g-n != goElapsed-nodeElapsed {
			return false
		}
	}
	return grown == 1 || goElapsed == nodeElapsed
}

func compareText(name string, node, goOut []byte) []string {
	if bytes.Equal(node, goOut) {
		return nil
	}
	return []string{fmt.Sprintf("%s (normalized):\n%s", name, diff.Diff("node", node, "go", goOut))}
}

type contractFile struct {
	mode fs.FileMode
	data []byte
}

func sortedPaths(files map[string]contractFile) []string {
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths
}

// readContractTree reads the files a command may write in dir: everything
// outside .git, plus .git/workkeel.
func readContractTree(dir string) (map[string]contractFile, error) {
	files := map[string]contractFile{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if strings.HasPrefix(rel, ".git/") && !isUnder(rel, ".git/workkeel") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(rel, ".git/") && !isUnder(rel, ".git/workkeel") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("contract: %s is not a regular file", rel)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files[rel] = contractFile{mode: info.Mode().Perm(), data: data}
		return nil
	})
	return files, err
}

// isUnder reports whether slash path p is root or inside it.
func isUnder(p, root string) bool { return p == root || strings.HasPrefix(p, root+"/") }

func compareTrees(node, goFiles map[string]contractFile) []string {
	all := map[string]contractFile{}
	for p, f := range node {
		all[p] = f
	}
	for p, f := range goFiles {
		all[p] = f
	}
	var problems []string
	for _, p := range sortedPaths(all) {
		n, inNode := node[p]
		g, inGo := goFiles[p]
		switch {
		case !inGo:
			problems = append(problems, "file only written by node: "+p)
		case !inNode:
			problems = append(problems, "file only written by go: "+p)
		default:
			if n.mode != g.mode {
				problems = append(problems, fmt.Sprintf("file mode %s: node %v, go %v", p, n.mode, g.mode))
			}
			problems = append(problems, compareText("file "+p, n.data, g.data)...)
		}
	}
	return problems
}

// copyTree copies the regular files, directories and symbolic links under src
// to dst with their exact permission bits. Directories are created writable
// for the copy and get their own bits back afterwards, deepest first.
func copyTree(src, dst string) error {
	type dirMode struct {
		path string
		mode fs.FileMode
	}
	var dirs []dirMode
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			dirs = append(dirs, dirMode{target, info.Mode().Perm()})
			if err := os.MkdirAll(target, 0o700); err != nil {
				return err
			}
			return os.Chmod(target, 0o700)
		case info.Mode()&fs.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		case info.Mode().IsRegular():
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if err := os.WriteFile(target, data, 0o600); err != nil {
				return err
			}
			// WriteFile applies the umask; set the recorded bits exactly.
			return os.Chmod(target, info.Mode().Perm())
		default:
			return fmt.Errorf("contract: cannot copy %s: %v", rel, info.Mode().Type())
		}
	})
	if err != nil {
		return err
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := os.Chmod(dirs[i].path, dirs[i].mode); err != nil {
			return err
		}
	}
	return nil
}

// clearDir removes everything inside dir but keeps dir itself, the working
// directory of the script. Every directory, dir included, is made writable
// first, so read-only ones can be emptied; copyTree sets dir's bits again.
func clearDir(dir string) error {
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.Chmod(path, 0o700)
		}
		return nil
	})
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// removeTree removes path and everything below it, read-only directories
// included. A missing path is not an error.
func removeTree(path string) error {
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err := clearDir(path); err != nil {
		return err
	}
	return os.Remove(path)
}
