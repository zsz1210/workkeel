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
//   - stdout and stderr, byte for byte after normalize,
//   - the files the command leaves in the current directory: every file outside
//     .git plus everything under .git/workkeel (saved CLI requests), compared by
//     path, permission bits and content after normalize.
//
// Before the Node run it copies the current directory aside. After the Node run
// it records the result, restores that copy, and runs the Go entry. The Go
// run's files, stdout and stderr stay in place, so later script lines (stdout,
// cmp, the next contract step) see the Go result.
//
// Usage: contract [-exit N] args...
//
// -exit N also requires that both runs exit with N. Without it, the runs only
// have to agree with each other.
//
// The current directory must be a project directory below $WORK, not $WORK
// itself, so the snapshot cannot contain itself.
func contractCmd(ts *testscript.TestScript, neg bool, args []string) {
	if neg {
		ts.Fatalf("unsupported: ! contract")
	}
	want := -1
	if len(args) >= 2 && args[0] == "-exit" {
		n, err := strconv.Atoi(args[1])
		if err != nil {
			ts.Fatalf("contract: -exit: %v", err)
		}
		want, args = n, args[2:]
	}
	if len(args) == 0 {
		ts.Fatalf("usage: contract [-exit N] args...")
	}

	work := ts.Getenv("WORK")
	dir := ts.MkAbs(".")
	if rel, err := filepath.Rel(work, dir); err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		ts.Fatalf("contract: cd into a project directory below $WORK first (now in %s)", dir)
	}
	snapshot := filepath.Join(work, ".contract-snapshot")
	ts.Check(os.RemoveAll(snapshot))
	ts.Check(copyTree(dir, snapshot))

	node := runCaptured(ts, "node", append([]string{ts.Getenv("NODE_ENTRY")}, args...))
	nodeFiles, err := readContractTree(dir)
	ts.Check(err)

	ts.Check(clearDir(dir))
	ts.Check(copyTree(snapshot, dir))
	ts.Check(os.RemoveAll(snapshot))

	goRun := runCaptured(ts, "workkeel", args)
	goFiles, err := readContractTree(dir)
	ts.Check(err)

	label := "workkeel " + strings.Join(args, " ")
	var problems []string
	if node.code != goRun.code {
		problems = append(problems, fmt.Sprintf("exit code: node %d, go %d", node.code, goRun.code))
	}
	if want >= 0 && node.code != want {
		problems = append(problems, fmt.Sprintf("exit code: node %d, want %d", node.code, want))
	}
	problems = append(problems, compareText("stdout", node.stdout, goRun.stdout)...)
	problems = append(problems, compareText("stderr", node.stderr, goRun.stderr)...)
	problems = append(problems, compareTrees(nodeFiles, goFiles)...)
	if len(problems) > 0 {
		ts.Fatalf("contract %s: Node and Go differ:\n%s", label, strings.Join(problems, "\n"))
	}
	ts.Logf("contract %s: exit %d, %d files agree", label, goRun.code, len(goFiles))
}

type capturedRun struct {
	code           int
	stdout, stderr []byte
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

// normalizeRules are the only differences allowed between a Node run and a Go
// run. Both runs read the wall clock, so recorded times and the values derived
// from them differ by the seconds between the runs. Each rule matches one JSON
// field (pretty or compact form) and replaces only its value. Everything else,
// including key order and whitespace, must match exactly.
var normalizeRules = []struct {
	name    string
	pattern *regexp.Regexp
	repl    string
}{
	{
		// Wall-clock instants written by the CLI: history "at", record
		// created_at/updated_at, read time of summaries and metrics.
		name:    "timestamp",
		pattern: regexp.MustCompile(`("(?:at|as_of|created_at|updated_at|read_at)":\s*)"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?Z"`),
		repl:    `${1}"<timestamp>"`,
	},
	{
		// Claim ids are random UUIDs ("claim-" + crypto.randomUUID()).
		name:    "claim-id",
		pattern: regexp.MustCompile(`"claim-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}"`),
		repl:    `"claim-<uuid>"`,
	},
	{
		// History hash chain. An entry's record_sha256 covers the record,
		// including claim ids, and its hash also covers "at"; previous_hash
		// repeats the prior hash. request_sha256, contract_sha256 and
		// policy_sha256 do not depend on time or randomness and stay exact.
		name:    "history-hash",
		pattern: regexp.MustCompile(`("(?:hash|previous_hash|record_sha256)":\s*)"[0-9a-f]{64}"`),
		repl:    `${1}"<hash>"`,
	},
	{
		// Lifecycle elapsed time, measured up to the read time.
		name:    "elapsed-ms",
		pattern: regexp.MustCompile(`("elapsed_ms":\s*)\d+`),
		repl:    `${1}<ms>`,
	},
}

// phasesObject matches a flat "phases" object: the per-phase milliseconds of
// a lifecycle, which change with the read time like elapsed_ms. Only its
// integer values are replaced; its keys must still match.
var (
	phasesObject = regexp.MustCompile(`"phases":\s*\{[^{}]*\}`)
	phaseValue   = regexp.MustCompile(`(":\s*)\d+`)
)

func normalize(data []byte) []byte {
	for _, rule := range normalizeRules {
		data = rule.pattern.ReplaceAll(data, []byte(rule.repl))
	}
	return phasesObject.ReplaceAllFunc(data, func(m []byte) []byte {
		return phaseValue.ReplaceAll(m, []byte(`${1}<ms>`))
	})
}

func compareText(name string, node, goOut []byte) []string {
	n, g := normalize(node), normalize(goOut)
	if bytes.Equal(n, g) {
		return nil
	}
	return []string{fmt.Sprintf("%s (normalized):\n%s", name, diff.Diff("node", n, "go", g))}
}

type contractFile struct {
	mode fs.FileMode
	data []byte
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
	paths := map[string]bool{}
	for p := range node {
		paths[p] = true
	}
	for p := range goFiles {
		paths[p] = true
	}
	sorted := make([]string, 0, len(paths))
	for p := range paths {
		sorted = append(sorted, p)
	}
	sort.Strings(sorted)
	var problems []string
	for _, p := range sorted {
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

// copyTree copies the regular files and directories under src to dst,
// keeping permission bits. Symbolic links are copied as links.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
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
			return os.MkdirAll(target, info.Mode().Perm()|0o700)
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
			if err := os.WriteFile(target, data, info.Mode().Perm()); err != nil {
				return err
			}
			// WriteFile applies the umask; set the recorded bits exactly.
			return os.Chmod(target, info.Mode().Perm())
		default:
			return fmt.Errorf("contract: cannot copy %s: %v", rel, info.Mode().Type())
		}
	})
}

// clearDir removes everything inside dir but keeps dir itself, the working
// directory of the script.
func clearDir(dir string) error {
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
