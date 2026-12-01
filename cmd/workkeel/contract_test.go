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
	"time"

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
//   - the project mutation locks: a run must not leave a workkeel-mutation-*.lock
//     file in $TMPDIR that was not there before it, and both runs must leave
//     the same lock files (a stale lock one run removes, the other must too).
//
// Before the Node run it copies the current directory aside. After the Node run
// it records the result, restores that copy (contents and permission bits) and
// the lock files Node created or removed in $TMPDIR (contents and times), and
// runs the Go entry. The Go run's files, stdout and stderr stay in place,
// so later script lines (stdout, cmp, the next contract step) see the Go result.
//
// WORKKEEL_CONTRACT_MODE decides whether the Node run is live or a recorded
// golden (testdata/contract/NAME.json); see contract_golden_test.go. In the
// default replay mode only the Go entry runs.
//
// Usage: [!] contract [-native] [-verdict] [-nopath|-emptypath] [-unquote] [-exit N] args...
//
// -verdict compares only the verdict of a schema-invalid task contract or
// intake brief (WOR-12 9a-4, user decision D5 = B): Go words the schema
// problems itself, so the text after "Incomplete task contract: " or
// "Incomplete brief: " (up to the end of its JSON string) is replaced by
// <schema errors> in both runs' stdout and stderr before the comparison.
// Everything else (exit code, the rest of stdout and stderr, files, locks)
// must still agree, and the Node run must contain such a message. A later
// "cmp stderr" against a golden file pins Go's exact wording.
//
// -nopath runs both entries with PATH unset, -emptypath with PATH set to the
// empty string, through /usr/bin/env and the absolute paths of node and the
// Go entry found on the script's PATH; the Go entry gets WORKKEEL_NODE (unless
// -native), since it cannot look node up either. -exit N also requires that both runs exit with N. Without it, the runs only
// have to agree with each other. -native points WORKKEEL_NODE_ENTRY and
// WORKKEEL_NODE at nothing for the Go run, so a command the Go entry answers
// itself is proven not to fall back to Node. With "!", the step passes only if the runs
// differ, and writes the problems to $WORK/contract-diff.txt; negative scripts
// use it to show that the harness catches a difference.
//
// After each step, $WORK/contract-node.stdout holds the Node run's stdout and
// $WORK/contract-go.stdout the Go run's, both in golden form (see
// contract_golden_test.go); a Go line that matches its golden line is
// written as the golden line, so the two files differ only where the runs do.
//
// The current directory must be a project directory below $WORK, not $WORK
// itself, so the snapshot cannot contain itself. $TMPDIR (set by testscript
// inside $WORK) must not be inside it either.
func contractCmd(ts *testscript.TestScript, neg bool, args []string) {
	st := goldenStateOf(ts)
	command := strings.Join(append([]string{"contract"}, args...), " ")
	native := false
	if len(args) >= 1 && args[0] == "-native" {
		native, args = true, args[1:]
	}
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
	// -unquote turns \xHH escapes in the arguments into raw bytes, so both
	// runs get arguments that are not UTF-8.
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
		ts.Fatalf("usage: [!] contract [-native] [-verdict] [-nopath|-emptypath] [-unquote] [-exit N] args...")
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
	// Replay mode does not run Node, so it needs no snapshot to restore.
	snapshot := filepath.Join(work, ".contract-snapshot")
	if st.mode != modeReplay {
		ts.Check(removeTree(snapshot))
		ts.Check(copyTree(dir, snapshot))
	}
	before, err := readContractTree(dir)
	ts.Check(err)
	locksBefore := mutationLocks(ts, tmp)
	sr := goldenStepRun{before: before, locksBefore: locksBefore, dir: dir, zone: timezoneArg(args)}
	l := st.layerFor(sr)
	command = string(l.apply([]byte(command)))
	st.steps++
	var golden goldenStep
	if st.mode == modeReplay || st.mode == modeCheck {
		golden = st.nextStep(ts, command)
	}

	nodeProgram, nodeArgs := "node", append([]string{ts.Getenv("NODE_ENTRY")}, args...)
	goProgram, goArgs := "workkeel", args
	if pathEnv != nil {
		entry := scriptExecutable(ts, "workkeel")
		goEnv := slices.Clone(pathEnv)
		// Replay runs no Node, and a -native Go run needs none.
		if st.mode != modeReplay || !native {
			node := scriptExecutable(ts, "node")
			nodeProgram, nodeArgs = "/usr/bin/env", append(append(slices.Clone(pathEnv), node), nodeArgs...)
			if !native {
				goEnv = append(goEnv, "WORKKEEL_NODE="+node)
			}
		}
		goProgram, goArgs = "/usr/bin/env", append(append(goEnv, entry), args...)
	}
	var nodeRun capturedRun
	var nodeLocks []string
	if st.mode != modeReplay {
		savedLocks := saveLocks(ts, tmp, locksBefore)
		nodeRun = runCaptured(ts, nodeProgram, nodeArgs)
		nodeRun.files, err = readContractTree(dir)
		ts.Check(err)
		nodeLocks = mutationLocks(ts, tmp)

		// Restore the starting state for the Go run: project files and locks.
		ts.Check(clearDir(dir))
		ts.Check(copyTree(snapshot, dir))
		ts.Check(removeTree(snapshot))
		for _, lock := range nodeLocks {
			if !slices.Contains(locksBefore, lock) {
				ts.Check(os.Remove(filepath.Join(tmp, lock)))
			}
		}
		restoreLocks(ts, tmp, savedLocks)
	}

	if native {
		entry, node := ts.Getenv("WORKKEEL_NODE_ENTRY"), ts.Getenv("WORKKEEL_NODE")
		ts.Setenv("WORKKEEL_NODE_ENTRY", filepath.Join(work, "no-node-entry.mjs"))
		ts.Setenv("WORKKEEL_NODE", filepath.Join(work, "no-node"))
		defer func() {
			ts.Setenv("WORKKEEL_NODE_ENTRY", entry)
			ts.Setenv("WORKKEEL_NODE", node)
		}()
	}
	goRun := runCaptured(ts, goProgram, goArgs)
	goRun.files, err = readContractTree(dir)
	ts.Check(err)
	goLocks := mutationLocks(ts, tmp)

	var problems []string
	if verdict {
		goRun, _ = maskSchemaErrors(goRun)
	}
	if st.mode != modeReplay {
		// The live comparison of the Node run with the Go run.
		if want >= 0 && nodeRun.code != want {
			problems = append(problems, fmt.Sprintf("exit code: node %d, want %d", nodeRun.code, want))
		}
		found := false
		if verdict {
			nodeRun, found = maskSchemaErrors(nodeRun)
			if !found {
				problems = append(problems, "-verdict: the Node run printed no schema error message")
			}
		}
		problems = append(problems, comparePair(before, nodeRun, goRun)...)
		problems = append(problems, compareLocks("node", locksBefore, nodeLocks)...)
		problems = append(problems, compareLocks("go", locksBefore, goLocks)...)
		if !slices.Equal(nodeLocks, goLocks) {
			problems = append(problems, fmt.Sprintf("mutation locks after the run: node %v, go %v", nodeLocks, goLocks))
		}
		switch st.mode {
		case modeRecord:
			st.records = append(st.records, st.recordStep(l.withBind(), sr, command, verdict, found, nodeRun, nodeLocks))
		case modeCheck:
			recorded := st.recordStep(l, sr, command, verdict, found, nodeRun, nodeLocks)
			// A golden that no longer matches live Node fails the step
			// whether or not a difference was expected.
			if drift := driftProblems(l, st.rel(), golden, recorded); drift != nil {
				ts.Fatalf("contract %s: %s", "workkeel "+strings.Join(args, " "), strings.Join(drift, "\n"))
			}
		}
	}
	// The Go run against the golden Node run. In check mode both comparisons
	// must reach the same verdict; contract-diff.txt keeps the live problems.
	var replayed []string
	if st.mode == modeReplay || st.mode == modeCheck {
		replayed = replayProblems(l, sr, golden, want, verdict, goRun, goLocks)
	}
	if st.mode == modeReplay {
		problems = replayed
	}
	// Scripts that inspect both answers read them in golden form.
	nodeText := golden.Stdout
	if st.mode == modeRecord || st.mode == modeLive {
		nodeText = goldenForm(l, before, nodeRun).stdout
	}
	ts.Check(os.WriteFile(filepath.Join(work, "contract-node.stdout"), nodeText, 0o644))
	ts.Check(os.WriteFile(filepath.Join(work, "contract-go.stdout"), templateView(nodeText, goldenForm(l, before, goRun).stdout, l.slots()), 0o644))

	label := "workkeel " + strings.Join(args, " ")
	switch {
	case neg && len(problems) == 0:
		ts.Fatalf("contract %s: Node and Go agree, but a difference was expected", label)
	case neg && st.mode == modeCheck && len(replayed) == 0:
		ts.Fatalf("contract %s: Go agrees with the golden, but a difference was expected", label)
	case neg:
		// Negative scripts grep this file for the expected problem.
		ts.Check(os.WriteFile(filepath.Join(work, "contract-diff.txt"), []byte(strings.Join(problems, "\n")+"\n"), 0o644))
		ts.Logf("contract %s: difference detected as expected:\n%s", label, strings.Join(problems, "\n"))
	case len(problems) > 0:
		ts.Fatalf("contract %s: Node and Go differ:\n%s", label, strings.Join(problems, "\n"))
	case len(replayed) > 0:
		ts.Fatalf("contract %s: Go and the golden (%s) differ:\n%s", label, st.rel(), strings.Join(replayed, "\n"))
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

type savedLock struct {
	name  string
	data  []byte
	mtime time.Time
}

// saveLocks records the lock files present before the Node run.
func saveLocks(ts *testscript.TestScript, dir string, names []string) []savedLock {
	var out []savedLock
	for _, name := range names {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		ts.Check(err)
		info, err := os.Stat(path)
		ts.Check(err)
		out = append(out, savedLock{name, data, info.ModTime()})
	}
	return out
}

// restoreLocks puts back the starting lock files, with their modification
// times, so the Go run sees a stale lock exactly as the Node run did.
func restoreLocks(ts *testscript.TestScript, dir string, locks []savedLock) {
	for _, l := range locks {
		path := filepath.Join(dir, l.name)
		ts.Check(os.WriteFile(path, l.data, 0o644))
		ts.Check(os.Chtimes(path, l.mtime, l.mtime))
	}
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
//  2. An ongoing lifecycle (as_of, "ongoing": true, elapsed_ms, a flat phases
//     object) is measured up to the read time as_of. The Go run reads later by
//     d = Go as_of - Node as_of. Go's elapsed_ms and its current phase (from
//     task_state, see currentPhase) must be exactly Node's plus d, and every
//     other phase must be equal. Then only those digits are taken from Node;
//     the rest of the block, layout included, is compared byte for byte. A
//     pair that is not byte-identical and fails this check is a problem, even
//     if normalizing as_of would make the texts equal. Every number of a
//     finished lifecycle must match exactly.
func comparePair(before map[string]contractFile, nodeRun, goRun capturedRun) []string {
	var problems []string
	if nodeRun.code != goRun.code {
		problems = append(problems, fmt.Sprintf("exit code: node %d, go %d", nodeRun.code, goRun.code))
	}
	goRun, timing := alignOngoing(nodeRun, goRun)
	problems = append(problems, timing...)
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
	// The timing fields of an ongoing lifecycle as src/workkeel-task-timing.mjs
	// writes them: as_of, ongoing, elapsed_ms, then a flat phases object.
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

// alignOngoing applies rule 2 of comparePair to every text the two runs share
// and returns the aligned Go run with the timing problems found.
func alignOngoing(nodeRun, goRun capturedRun) (capturedRun, []string) {
	var problems []string
	align := func(name string, nodeText, goText []byte) []byte {
		out, err := alignText(nodeText, goText)
		if err != "" {
			problems = append(problems, name+": "+err)
		}
		return out
	}
	out := capturedRun{code: goRun.code, stdout: align("stdout", nodeRun.stdout, goRun.stdout), stderr: align("stderr", nodeRun.stderr, goRun.stderr), files: map[string]contractFile{}}
	for _, path := range sortedPaths(goRun.files) {
		f := goRun.files[path]
		if n, ok := nodeRun.files[path]; ok {
			f = contractFile{mode: f.mode, data: align("file "+path, n.data, f.data)}
		}
		out.files[path] = f
	}
	return out, problems
}

// alignText copies Node's duration digits over Go's, for each ongoing
// lifecycle whose Go durations are exactly Node's plus the read-time
// difference in the current phase. Only the digit spans change; every other
// byte of the block is left for the byte-for-byte comparison. A pair of
// blocks that differ in any other way is reported, so as_of normalization
// cannot hide it: for example a later as_of with durations that did not grow.
func alignText(nodeText, goText []byte) ([]byte, string) {
	nodeMatches := ongoingLifecycle.FindAllSubmatchIndex(nodeText, -1)
	goMatches := ongoingLifecycle.FindAllSubmatchIndex(goText, -1)
	if len(nodeMatches) == 0 && len(goMatches) == 0 {
		return goText, ""
	}
	if len(nodeMatches) != len(goMatches) {
		return goText, fmt.Sprintf("ongoing lifecycle timing: node has %d blocks, go %d", len(nodeMatches), len(goMatches))
	}
	phase := currentPhase(nodeText)
	if currentPhase(goText) != phase {
		phase = ""
	}
	out := bytes.Clone(goText)
	var bad []string
	// Digit counts may differ, so replace from the end of the text backwards.
	for i := len(goMatches) - 1; i >= 0; i-- {
		nm, gm := nodeMatches[i], goMatches[i]
		if bytes.Equal(nodeText[nm[0]:nm[1]], goText[gm[0]:gm[1]]) {
			continue
		}
		spans, ok := []digitSpan(nil), false
		if phase != "" {
			spans, ok = grownSpans(nodeText, nm, goText, gm, phase)
		}
		if !ok {
			bad = append([]string{fmt.Sprintf("ongoing lifecycle timing %d: go is not node plus the as_of difference in phase %q:\n  node: %s\n  go:   %s",
				i+1, phase, nodeText[nm[0]:nm[1]], goText[gm[0]:gm[1]])}, bad...)
			continue
		}
		for k := len(spans) - 1; k >= 0; k-- {
			sp := spans[k]
			out = append(out[:sp.start:sp.start], append([]byte(sp.digits), out[sp.end:]...)...)
		}
	}
	return out, strings.Join(bad, "\n")
}

type digitSpan struct {
	start, end int
	digits     string
}

// grownSpans checks one ongoing lifecycle pair. Let d be the Go as_of minus
// the Node as_of in milliseconds (d >= 0). It requires Go elapsed_ms = Node
// elapsed_ms + d, Go phase = Node phase + d, and every other phase equal, with
// the same phase keys in the same order. Node takes both elapsed_ms and as_of
// from one clock reading, so no tolerance is needed. On success it returns
// the Go digit spans (elapsed_ms, then each phase) with Node's digits.
func grownSpans(nodeText []byte, nm []int, goText []byte, gm []int, phase string) ([]digitSpan, bool) {
	nodeAsOf, err1 := time.Parse(time.RFC3339Nano, string(nodeText[nm[2]:nm[3]]))
	goAsOf, err2 := time.Parse(time.RFC3339Nano, string(goText[gm[2]:gm[3]]))
	nodeElapsed, err3 := strconv.ParseInt(string(nodeText[nm[4]:nm[5]]), 10, 64)
	goElapsed, err4 := strconv.ParseInt(string(goText[gm[4]:gm[5]]), 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		return nil, false
	}
	d := goAsOf.Sub(nodeAsOf).Milliseconds()
	if d < 0 || goAsOf.Sub(nodeAsOf)%time.Millisecond != 0 || goElapsed != nodeElapsed+d {
		return nil, false
	}
	nodePhases := phaseEntry.FindAllSubmatchIndex(nodeText[nm[6]:nm[7]], -1)
	goPhases := phaseEntry.FindAllSubmatchIndex(goText[gm[6]:gm[7]], -1)
	if len(nodePhases) != len(goPhases) {
		return nil, false
	}
	spans := []digitSpan{{gm[4], gm[5], string(nodeText[nm[4]:nm[5]])}}
	sawPhase := false
	for k := range nodePhases {
		np, gp := nodePhases[k], goPhases[k]
		nodeKey := string(nodeText[nm[6]+np[2] : nm[6]+np[3]])
		goKey := string(goText[gm[6]+gp[2] : gm[6]+gp[3]])
		nodeDigits := string(nodeText[nm[6]+np[4] : nm[6]+np[5]])
		n, errN := strconv.ParseInt(nodeDigits, 10, 64)
		g, errG := strconv.ParseInt(string(goText[gm[6]+gp[4]:gm[6]+gp[5]]), 10, 64)
		if errN != nil || errG != nil || nodeKey != goKey {
			return nil, false
		}
		want := n
		if nodeKey == phase {
			want, sawPhase = n+d, true
		}
		if g != want {
			return nil, false
		}
		spans = append(spans, digitSpan{gm[6] + gp[4], gm[6] + gp[5], nodeDigits})
	}
	return spans, sawPhase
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
