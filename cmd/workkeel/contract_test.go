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

// The contract command runs one workkeel command and compares its result with
// the golden step for it (testdata/contract/NAME.json for
// testdata/script/NAME.txtar; see contract_golden_test.go). It fails unless
// the run agrees with the golden on:
//
//   - the exit code,
//   - stdout and stderr, byte for byte after the run-generated values are
//     normalized (see goldenForm),
//   - the files the command leaves in the current directory: every file outside
//     .git plus everything under .git/workkeel (saved CLI requests), compared by
//     path, permission bits and normalized content,
//   - the project mutation locks: a run must not leave a workkeel-mutation-*.lock
//     file in $TMPDIR that was not there before it, and it must leave the same
//     lock files as the golden.
//
// The goldens were recorded from the Workkeel 2.x Node CLI and are frozen;
// steps whose golden is Go's own answer are marked "answer": "go" (see
// testdata/contract/README.md).
//
// Usage: [!] contract [-verdict] [-nopath|-emptypath] [-unquote] [-exit N] args...
//
// -verdict compares only the verdict of a schema-invalid task contract or
// intake brief (WOR-12 9a-4, user decision D5 = B): Go words the schema
// problems itself, so the text after "Incomplete task contract: " or
// "Incomplete brief: " (up to the end of its JSON string) is replaced by
// <schema errors> in both stdout and stderr before the comparison.
// Everything else (exit code, the rest of stdout and stderr, files, locks)
// must still agree, and the golden must contain such a message. A later
// "cmp stderr" against a golden file pins Go's exact wording.
//
// -nopath runs the command with PATH unset, -emptypath with PATH set to the
// empty string, through /usr/bin/env and the absolute path of the workkeel
// command found on the script's PATH. -exit N also requires that the golden
// and the run exit with N. With "!", the step passes only if the run differs
// from the golden, and writes the problems to $WORK/contract-diff.txt;
// scripts use it to show that Go differs from Workkeel 2.x on purpose, or
// that the comparison catches a difference.
//
// After each step, $WORK/contract-golden.stdout holds the golden's stdout and
// $WORK/contract-go.stdout the run's, both in golden form; a Go line that
// matches its golden line is written as the golden line, so the two files
// differ only where the run and the golden do.
//
// The current directory must be a project directory below $WORK, not $WORK
// itself. $TMPDIR (set by testscript inside $WORK) must not be inside it.
func contractCmd(ts *testscript.TestScript, neg bool, args []string) {
	st := goldenStateOf(ts)
	command := strings.Join(append([]string{"contract"}, args...), " ")
	verdict := false
	if len(args) >= 1 && args[0] == "-verdict" {
		verdict, args = true, args[1:]
	}
	var pathEnv []string // /usr/bin/env arguments that change PATH
	if len(args) >= 1 && (args[0] == "-nopath" || args[0] == "-emptypath") {
		pathEnv = []string{"-u", "PATH"}
		if args[0] == "-emptypath" {
			pathEnv = []string{"PATH="}
		}
		args = args[1:]
	}
	// -unquote turns \xHH escapes in the arguments into raw bytes, so the
	// run gets arguments that are not UTF-8.
	if len(args) >= 1 && args[0] == "-unquote" {
		args = args[1:]
		for i, a := range args {
			args[i] = unquoteBytes(ts, a)
		}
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
		ts.Fatalf("usage: [!] contract [-verdict] [-nopath|-emptypath] [-unquote] [-exit N] args...")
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
	before, err := readContractTree(dir)
	ts.Check(err)
	locksBefore := mutationLocks(ts, tmp)
	sr := goldenStepRun{before: before, locksBefore: locksBefore, dir: dir, zone: timezoneArg(args)}
	l := st.layerFor(sr)
	command = string(l.apply([]byte(command)))
	st.steps++
	golden := st.nextStep(ts, command)

	goProgram, goArgs := "workkeel", args
	if pathEnv != nil {
		entry := scriptExecutable(ts, "workkeel")
		goProgram, goArgs = "/usr/bin/env", append(append(slices.Clone(pathEnv), entry), args...)
	}
	goRun := runCaptured(ts, goProgram, goArgs)
	goRun.files, err = readContractTree(dir)
	ts.Check(err)
	goLocks := mutationLocks(ts, tmp)
	if verdict {
		goRun, _ = maskSchemaErrors(goRun)
	}
	problems := replayProblems(l, sr, golden, want, verdict, goRun, goLocks)

	// Scripts that inspect both answers read them in golden form.
	ts.Check(os.WriteFile(filepath.Join(work, "contract-golden.stdout"), golden.Stdout, 0o644))
	ts.Check(os.WriteFile(filepath.Join(work, "contract-go.stdout"), templateView(golden.Stdout, goldenForm(l, before, goRun).stdout, l.slots()), 0o644))

	label := "workkeel " + strings.Join(args, " ")
	switch {
	case neg && len(problems) == 0:
		ts.Fatalf("contract %s: Go agrees with the golden (%s), but a difference was expected", label, st.rel())
	case neg:
		// Scripts grep this file for the expected problem.
		ts.Check(os.WriteFile(filepath.Join(work, "contract-diff.txt"), []byte(strings.Join(problems, "\n")+"\n"), 0o644))
		ts.Logf("contract %s: difference detected as expected:\n%s", label, strings.Join(problems, "\n"))
	case len(problems) > 0:
		ts.Fatalf("contract %s: Go and the golden (%s) differ:\n%s", label, st.rel(), strings.Join(problems, "\n"))
	default:
		ts.Logf("contract %s: exit %d, %d files agree", label, goRun.code, len(goRun.files))
	}
}

// schemaErrorText is the list of schema problems in a JSON string: the
// text after an "Incomplete task contract: " or "Incomplete brief: " prefix
// up to the closing quote.
var schemaErrorText = regexp.MustCompile(`(Incomplete (?:task contract|brief): )(?:[^"\\\n]|\\.)*`)

// maskSchemaErrors replaces the schema problems in stdout and stderr by
// <schema errors> and reports whether there were any. Only the output is
// copied; the files stay as they are.
func maskSchemaErrors(run capturedRun) (capturedRun, bool) {
	found := schemaErrorText.Match(run.stdout) || schemaErrorText.Match(run.stderr)
	run.stdout = schemaErrorText.ReplaceAll(run.stdout, []byte("${1}<schema errors>"))
	run.stderr = schemaErrorText.ReplaceAll(run.stderr, []byte("${1}<schema errors>"))
	return run, found
}

// unquoteBytes replaces each \xHH in s with the byte HH.
// scriptExecutable is the absolute path of name on the script's PATH.
func scriptExecutable(ts *testscript.TestScript, name string) string {
	for _, dir := range filepath.SplitList(ts.Getenv("PATH")) {
		p := filepath.Join(dir, name)
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
			abs, err := filepath.Abs(p)
			ts.Check(err)
			return abs
		}
	}
	ts.Fatalf("contract: %s is not on the script's PATH", name)
	return ""
}

func unquoteBytes(ts *testscript.TestScript, s string) string {
	var b []byte
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && s[i+1] == 'x' {
			n, err := strconv.ParseUint(s[i+2:i+4], 16, 8)
			ts.Check(err)
			b = append(b, byte(n))
			i += 3
			continue
		}
		b = append(b, s[i])
	}
	return string(b)
}

// strictlyInside reports whether path is below root (not root itself).
func strictlyInside(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// mutationLocks lists the project mutation lock files in dir. Workkeel keeps
// one per project at $TMPDIR/workkeel-mutation-<hash>.lock while a mutation
// runs and removes it afterwards.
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
	// The timing fields of an ongoing lifecycle as the Workkeel 2.x module
	// workkeel-task-timing writes them: as_of, ongoing, elapsed_ms, then a flat
	// phases object.
	ongoingLifecycle = regexp.MustCompile(`"as_of":\s*"([^"]+)",\s*"ongoing":\s*true,\s*"elapsed_ms":\s*(\d+),\s*"phases":\s*\{([^{}]*)\}`)
	phaseEntry       = regexp.MustCompile(`"([a-z_]+)":\s*(\d+)`)
	taskStateField   = regexp.MustCompile(`"task_state":\s*"([a-z_]+)"`)
	reworkCountField = regexp.MustCompile(`"rework_count":\s*(\d+)`)
)

// currentPhase is the lifecycle phase that grows with the read time, from the
// summary's task_state, as projectTaskTiming assigns it: build counts as
// rework after a rejected attempt (quality.rework_count > 0). It is "" unless
// the text names exactly one task state (and, for build, one rework count).
func currentPhase(text []byte) string {
	states := taskStateField.FindAllSubmatch(text, -1)
	if len(states) != 1 {
		return ""
	}
	switch string(states[0][1]) {
	case "intake":
		return "waiting"
	case "test":
		return "review"
	case "release_gate":
		return "acceptance"
	case "build":
		counts := reworkCountField.FindAllSubmatch(text, -1)
		if len(counts) != 1 {
			return ""
		}
		if string(counts[0][1]) == "0" {
			return "implementation"
		}
		return "rework"
	}
	return ""
}

func compareText(name string, golden, goOut []byte) []string {
	if bytes.Equal(golden, goOut) {
		return nil
	}
	return []string{fmt.Sprintf("%s (normalized):\n%s", name, diff.Diff("golden", golden, "go", goOut))}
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
// outside .git, plus .git/workkeel. Symbolic links count as entries.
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
		// A symbolic link is compared by its target, which is never followed.
		if info.Mode()&fs.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			files[rel] = contractFile{mode: fs.ModeSymlink, data: []byte("symlink to " + link)}
			return nil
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

// timezoneArg is the value of the last --timezone argument in args, or "".
func timezoneArg(args []string) string {
	zone := ""
	for i, a := range args {
		switch {
		case a == "--timezone" && i+1 < len(args):
			zone = args[i+1]
		case strings.HasPrefix(a, "--timezone="):
			zone = strings.TrimPrefix(a, "--timezone=")
		}
	}
	return zone
}
