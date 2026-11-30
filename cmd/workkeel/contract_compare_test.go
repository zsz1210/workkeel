package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const (
	storedTime  = "2026-01-01T00:00:00.000Z"
	nodeTime    = "2026-11-29T07:42:12.507Z"
	goTime      = "2026-11-29T07:42:15.001Z"
	storedClaim = "claim-8ed7d83a-910e-4c39-88b1-706aca25e613"
	nodeClaim   = "claim-11111111-2222-4333-8444-555555555555"
	goClaim     = "claim-66666666-7777-4888-9999-aaaaaaaaaaaa"
)

func hex(c string) string { return strings.Repeat(c, 64) }

// historyEntry renders a work-item history entry the way the Node CLI does.
func historyEntry(at, previous, record, hash string) string {
	prev := "null"
	if previous != "" {
		prev = `"` + previous + `"`
	}
	return `{"at": "` + at + `", "previous_hash": ` + prev + `, "record_sha256": "` + record + `", "summary": "Done \"now\"", "hash": "` + hash + `"}`
}

func run(stdout string, files map[string]string) capturedRun {
	r := capturedRun{stdout: []byte(stdout), files: map[string]contractFile{}}
	for p, data := range files {
		r.files[p] = contractFile{mode: 0o644, data: []byte(data)}
	}
	return r
}

func snapshotOf(files map[string]string) map[string]contractFile { return run("", files).files }

func mustAgree(t *testing.T, name string, before map[string]contractFile, n, g capturedRun) {
	t.Helper()
	if problems := comparePair(before, n, g); problems != nil {
		t.Errorf("%s: reported a difference:\n%s", name, strings.Join(problems, "\n"))
	}
}

func mustDiffer(t *testing.T, name string, before map[string]contractFile, n, g capturedRun) {
	t.Helper()
	if comparePair(before, n, g) == nil {
		t.Errorf("%s: difference was hidden", name)
	}
}

// A mutation appends a history entry with a new time, claim id and hashes.
// Those generated values may differ; the stored entry may not.
func TestComparePairGeneratedValues(t *testing.T) {
	stored := historyEntry(storedTime, "", hex("1"), hex("2"))
	before := snapshotOf(map[string]string{"item.json": `{"claim": null, "history": [` + stored + `]}`})
	write := func(at, claim, record, hash string) capturedRun {
		item := `{"claim": {"id": "` + claim + `", "at": "` + at + `"}, "updated_at": "` + at + `", "history": [` +
			stored + `, ` + historyEntry(at, hex("2"), record, hash) + `]}`
		return run(`{"claim": {"id": "`+claim+`"}, "updated_at": "`+at+`"}`, map[string]string{"item.json": item})
	}
	n := write(nodeTime, nodeClaim, hex("a"), hex("b"))
	mustAgree(t, "generated values", before, n, write(goTime, goClaim, hex("c"), hex("d")))

	// The stored entry is not generated: changing it is a difference.
	g := write(goTime, goClaim, hex("c"), hex("d"))
	g.files["item.json"] = contractFile{mode: 0o644, data: []byte(strings.Replace(string(g.files["item.json"].data), storedTime, "2026-01-01T00:00:01.000Z", 1))}
	mustDiffer(t, "stored timestamp", before, n, g)

	// A generated claim id must be used in the same places: here Go's stdout
	// names a claim id that is not the one it recorded.
	g = write(goTime, goClaim, hex("c"), hex("d"))
	g.stdout = []byte(strings.Replace(string(g.stdout), goClaim, storedClaim, 1))
	mustDiffer(t, "claim id differs from the recorded one", before, n, g)

	// Generated timestamps are not compared with each other: Node may record
	// two clock readings of one command as equal or as 1 ms apart.
	g = write(goTime, goClaim, hex("c"), hex("d"))
	g.files["item.json"] = contractFile{mode: 0o644, data: []byte(strings.Replace(string(g.files["item.json"].data), `"updated_at": "`+goTime, `"updated_at": "2026-11-29T07:42:15.002Z`, 1))}
	mustAgree(t, "generated times one millisecond apart", before, n, g)

	// A generated history hash must chain: the next entry's previous_hash.
	g = write(goTime, goClaim, hex("c"), hex("d"))
	g.stdout = []byte(`{"previous_hash": "` + hex("e") + `"}`)
	n2 := n
	n2.stdout = []byte(`{"previous_hash": "` + hex("b") + `"}`)
	mustDiffer(t, "previous_hash not the generated hash", before, n2, g)
}

// Reads of a stored task must reproduce its stored values exactly.
func TestComparePairStoredValuesExact(t *testing.T) {
	before := snapshotOf(map[string]string{"item.json": `{"claim": {"id": "` + storedClaim + `", "at": "` + storedTime + `"}, "history": [` +
		historyEntry(storedTime, "", hex("1"), hex("2")) + `]}`})
	show := func(at, claim, hash string) capturedRun {
		return run(`{"at": "`+at+`", "claim": {"id": "`+claim+`"}, "hash": "`+hash+`", "read_at": "`+nodeTime+`"}`, nil)
	}
	n := show(storedTime, storedClaim, hex("2"))
	mustAgree(t, "same stored values", before, n, show(storedTime, storedClaim, hex("2")))
	mustDiffer(t, "stored timestamp misreported", before, n, show("2026-01-01T00:00:00.001Z", storedClaim, hex("2")))
	mustDiffer(t, "stored claim misreported", before, n, show(storedTime, goClaim, hex("2")))
	mustDiffer(t, "stored hash misreported", before, n, show(storedTime, storedClaim, hex("9")))

	// A hash field outside a history entry is not normalized even when new.
	mustDiffer(t, "new hash outside history", before,
		run(`{"hash": "`+hex("a")+`"}`, nil), run(`{"hash": "`+hex("b")+`"}`, nil))
	mustDiffer(t, "request hash", before,
		run(`{"request_sha256": "`+hex("a")+`"}`, nil), run(`{"request_sha256": "`+hex("b")+`"}`, nil))
	// A claim-shaped value under another key is not normalized.
	mustDiffer(t, "claim-shaped value under another key", before,
		run(`{"ref": "`+nodeClaim+`"}`, nil), run(`{"ref": "`+goClaim+`"}`, nil))
	// Only the named time fields are normalized.
	mustDiffer(t, "time under another key", before,
		run(`{"expires_at": "`+nodeTime+`"}`, nil), run(`{"expires_at": "`+goTime+`"}`, nil))
}

// summaryDoc renders the parts of a task summary the lifecycle rule reads,
// in the layout src/workkeel-task-summary.mjs uses.
func summaryDoc(state string, reworks int, asOf string, ongoing bool, elapsed, phases string) string {
	return fmt.Sprintf(`{"task_state": "%s", "lifecycle": {"coverage": "complete-history", "as_of": "%s", "ongoing": %t, "elapsed_ms": %s, "phases": {%s}}, "quality": {"rework_count": %d}}`,
		state, asOf, ongoing, elapsed, phases, reworks)
}

func TestComparePairLifecycleDurations(t *testing.T) {
	before := snapshotOf(nil)
	const (
		asOf0 = "2026-11-29T07:42:12.000Z"
		asOf1 = "2026-11-29T07:42:13.500Z" // Go reads 1500 ms later
	)
	doc := func(state string, reworks int, asOf string, ongoing bool, elapsed, phases string) capturedRun {
		return run(summaryDoc(state, reworks, asOf, ongoing, elapsed, phases), nil)
	}
	const base = `"waiting": 300, "implementation": 500, "review": 100, "rework": 0, "acceptance": 0`

	// A closed task: durations come from stored history and must match exactly.
	closed := doc("done", 0, asOf0, false, "900", base)
	mustAgree(t, "closed, same", before, closed, doc("done", 0, asOf1, false, "900", base))
	mustDiffer(t, "closed, waiting and implementation swapped", before, closed,
		doc("done", 0, asOf1, false, "900", `"waiting": 500, "implementation": 300, "review": 100, "rework": 0, "acceptance": 0`))
	mustDiffer(t, "closed, elapsed changed", before, closed,
		doc("done", 0, asOf1, false, "901", `"waiting": 300, "implementation": 501, "review": 100, "rework": 0, "acceptance": 0`))

	// An ongoing task in build: implementation and elapsed_ms grow by exactly
	// the as_of difference (1500 ms); nothing else may change.
	node := doc("build", 0, asOf0, true, "900", base)
	grown := `"waiting": 300, "implementation": 2000, "review": 100, "rework": 0, "acceptance": 0`
	mustAgree(t, "ongoing, current phase grew by the read-time difference", before, node, doc("build", 0, asOf1, true, "2400", grown))
	mustAgree(t, "ongoing, same read time", before, node, doc("build", 0, asOf0, true, "900", base))
	mustDiffer(t, "ongoing, fixed extra offset", before, node,
		doc("build", 0, asOf1, true, "3400", `"waiting": 300, "implementation": 3000, "review": 100, "rework": 0, "acceptance": 0`))
	mustDiffer(t, "ongoing, growth with unchanged as_of", before, node, doc("build", 0, asOf0, true, "2400", grown))
	mustDiffer(t, "ongoing, growth in a completed phase", before, node,
		doc("build", 0, asOf1, true, "2400", `"waiting": 1800, "implementation": 500, "review": 100, "rework": 0, "acceptance": 0`))
	mustDiffer(t, "ongoing, completed phases swapped", before, node,
		doc("build", 0, asOf0, true, "900", `"waiting": 500, "implementation": 300, "review": 100, "rework": 0, "acceptance": 0`))
	mustDiffer(t, "ongoing, swapped while growing", before, node,
		doc("build", 0, asOf1, true, "2400", `"waiting": 500, "implementation": 1800, "review": 100, "rework": 0, "acceptance": 0`))
	mustDiffer(t, "ongoing, growth split over two phases", before, node,
		doc("build", 0, asOf1, true, "2400", `"waiting": 1050, "implementation": 1250, "review": 100, "rework": 0, "acceptance": 0`))
	mustDiffer(t, "ongoing, phase off by one", before, node,
		doc("build", 0, asOf1, true, "2400", `"waiting": 300, "implementation": 1999, "review": 100, "rework": 0, "acceptance": 0`))
	mustDiffer(t, "ongoing, Go read earlier", before, doc("build", 0, asOf1, true, "2400", grown), node)
	mustDiffer(t, "ongoing, phase renamed", before, node,
		doc("build", 0, asOf0, true, "900", `"waiting": 300, "build": 500, "review": 100, "rework": 0, "acceptance": 0`))

	// After a rejected attempt, build time counts as rework.
	reworkNode := doc("build", 1, asOf0, true, "900", base)
	mustAgree(t, "rework, rework grew", before, reworkNode,
		doc("build", 1, asOf1, true, "2400", `"waiting": 300, "implementation": 500, "review": 100, "rework": 1500, "acceptance": 0`))
	mustDiffer(t, "rework, implementation grew instead", before, reworkNode,
		doc("build", 1, asOf1, true, "2400", grown))
	for state, phase := range map[string]string{"intake": "waiting", "test": "review", "release_gate": "acceptance"} {
		n := doc(state, 0, asOf0, true, "900", base)
		g := phaseGrown(summaryDoc(state, 0, asOf1, true, "2400", base), phase, 1500)
		mustAgree(t, state+", "+phase+" grew", before, n, run(g, nil))
	}

	// Layout inside the block is compared byte for byte.
	goGrown := summaryDoc("build", 0, asOf1, true, "2400", grown)
	for name, changed := range map[string]string{
		"compact ongoing":     strings.Replace(goGrown, `"ongoing": true, "elapsed_ms"`, `"ongoing":true,"elapsed_ms"`, 1),
		"phase colon spacing": strings.Replace(goGrown, `"review": 100`, `"review":100`, 1),
		"phases spacing":      strings.Replace(goGrown, `"phases": {`, `"phases":{`, 1),
		"phase key order":     strings.Replace(goGrown, `"review": 100, "rework": 0`, `"rework": 0, "review": 100`, 1),
	} {
		mustDiffer(t, "layout, "+name, before, node, run(changed, nil))
	}
	sameTime := summaryDoc("build", 0, asOf0, true, "900", base)
	mustDiffer(t, "layout without growth", before, node,
		run(strings.Replace(sameTime, `"elapsed_ms": 900`, `"elapsed_ms":900`, 1), nil))

	// Stale durations with a later read time: as_of normalization must not
	// hide that elapsed_ms and the current phase did not grow.
	mustDiffer(t, "later as_of, unchanged durations", before, node, doc("build", 0, asOf1, true, "900", base))
	if problems := comparePair(before, node, doc("build", 0, asOf1, true, "900", base)); len(problems) != 1 ||
		!strings.HasPrefix(problems[0], "stdout: ongoing lifecycle timing 1: ") {
		t.Errorf("stale durations: want one timing problem, got %q", problems)
	}
	// as_of must differ by whole milliseconds.
	mustDiffer(t, "fractional millisecond as_of", before, node,
		doc("build", 0, "2026-11-29T07:42:13.5004Z", true, "2400", grown))

	// Several lifecycles in one document: each is checked and aligned.
	two := func(asOf, e1, p1, e2, p2 string) capturedRun {
		return run(fmt.Sprintf(`{"task_state": "build", "a": {"as_of": "%s", "ongoing": true, "elapsed_ms": %s, "phases": {%s}}, `+
			`"b": {"as_of": "%s", "ongoing": true, "elapsed_ms": %s, "phases": {%s}}, "quality": {"rework_count": 0}}`, asOf, e1, p1, asOf, e2, p2), nil)
	}
	const small = `"waiting": 5, "implementation": 4`
	nodeTwo := two(asOf0, "900", base, "9", small)
	mustAgree(t, "two blocks, both grew (digit counts change)", before, nodeTwo,
		two(asOf1, "2400", grown, "1509", `"waiting": 5, "implementation": 1504`))
	mustDiffer(t, "two blocks, second stale", before, nodeTwo, two(asOf1, "2400", grown, "9", small))
	mustDiffer(t, "two blocks, first stale", before, nodeTwo, two(asOf1, "900", base, "1509", `"waiting": 5, "implementation": 1504`))
	mustDiffer(t, "block count differs", before, nodeTwo, doc("build", 0, asOf1, true, "2400", grown))

	// Without exactly one task state the phase is unknown: no alignment, and
	// a changed block is a problem even when its numbers are unchanged.
	unknownNode := strings.Replace(summaryDoc("build", 0, asOf0, true, "900", base), `"task_state": "build", `, ``, 1)
	mustAgree(t, "unknown phase, identical block", before, run(unknownNode, nil), run(unknownNode, nil))
	mustDiffer(t, "unknown phase, changed as_of only", before, run(unknownNode, nil),
		run(strings.Replace(summaryDoc("build", 0, asOf1, true, "900", base), `"task_state": "build", `, ``, 1), nil))
	mustDiffer(t, "task state differs", before, node, doc("test", 0, asOf1, true, "2400", grown))
	noState := run(strings.Replace(summaryDoc("build", 0, asOf0, true, "900", base), `"task_state": "build", `, ``, 1), nil)
	mustDiffer(t, "no task state", before, noState,
		run(strings.Replace(goGrown, `"task_state": "build", `, ``, 1), nil))
}

// phaseGrown adds ms to one phase and leaves the rest of doc unchanged.
func phaseGrown(doc, phase string, ms int) string {
	key := `"` + phase + `": `
	i := strings.Index(doc, key) + len(key)
	j := i
	for j < len(doc) && doc[j] >= '0' && doc[j] <= '9' {
		j++
	}
	n, err := strconv.Atoi(doc[i:j])
	if err != nil {
		panic(fmt.Sprintf("phaseGrown: no %s value in %s", phase, doc))
	}
	return doc[:i] + strconv.Itoa(n+ms) + doc[j:]
}

func TestComparePairFormatting(t *testing.T) {
	before := snapshotOf(nil)
	n := run(`{"read_at": "`+nodeTime+`", "version": 1, "id": "x"}`, nil)
	mustAgree(t, "same", before, n, run(`{"read_at": "`+goTime+`", "version": 1, "id": "x"}`, nil))
	mustDiffer(t, "key order", before, n, run(`{"read_at": "`+goTime+`", "id": "x", "version": 1}`, nil))
	mustDiffer(t, "whitespace", before, n, run(`{"read_at": "`+goTime+`","version": 1, "id": "x"}`, nil))
	mustDiffer(t, "version", before, n, run(`{"read_at": "`+goTime+`", "version": 2, "id": "x"}`, nil))
	mustDiffer(t, "time format", before, n, run(`{"read_at": "2026-11-29", "version": 1, "id": "x"}`, nil))
	g := run(`{"read_at": "`+goTime+`", "version": 1, "id": "x"}`, nil)
	g.code = 1
	mustDiffer(t, "exit code", before, n, g)
	g = run(`{"read_at": "`+goTime+`", "version": 1, "id": "x"}`, nil)
	g.stderr = []byte("warning\n")
	mustDiffer(t, "stderr", before, n, g)
}

func TestCompareTreesReportsDifferences(t *testing.T) {
	base := map[string]contractFile{
		"workkeel.lock":     {mode: 0o644, data: []byte("{}\n")},
		"workkeelw.mjs":     {mode: 0o755, data: []byte("run\n")},
		".git/workkeel/req": {mode: 0o644, data: []byte(`{"op": 1}`)},
	}
	clone := func() map[string]contractFile {
		c := map[string]contractFile{}
		for k, v := range base {
			c[k] = v
		}
		return c
	}
	if problems := compareTrees(base, clone()); problems != nil {
		t.Fatalf("equal trees reported: %v", problems)
	}
	cases := map[string]func(map[string]contractFile){
		"extra file":   func(m map[string]contractFile) { m[".ai-org/work-items/x.json"] = contractFile{mode: 0o644} },
		"missing file": func(m map[string]contractFile) { delete(m, "workkeel.lock") },
		"mode":         func(m map[string]contractFile) { m["workkeelw.mjs"] = contractFile{mode: 0o644, data: []byte("run\n")} },
		"content":      func(m map[string]contractFile) { m["workkeel.lock"] = contractFile{mode: 0o644, data: []byte("{ }\n")} },
	}
	for name, change := range cases {
		changed := clone()
		change(changed)
		if compareTrees(base, changed) == nil {
			t.Errorf("%s: not reported", name)
		}
	}
}

// The snapshot restore keeps exact permission bits, read-only directories
// included, and can be removed again.
func TestCopyTreeKeepsModes(t *testing.T) {
	src := filepath.Join(t.TempDir(), "src")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(src, "ro", "inner"), 0o755))
	must(os.WriteFile(filepath.Join(src, "ro", "inner", "f"), []byte("x"), 0o640))
	must(os.WriteFile(filepath.Join(src, "run.mjs"), []byte("y"), 0o755))
	must(os.Chmod(filepath.Join(src, "ro", "inner"), 0o500))
	must(os.Chmod(filepath.Join(src, "ro"), 0o555))
	dst := filepath.Join(t.TempDir(), "dst")
	must(copyTree(src, dst))
	for rel, want := range map[string]os.FileMode{"ro": 0o555, "ro/inner": 0o500, "ro/inner/f": 0o640, "run.mjs": 0o755} {
		info, err := os.Stat(filepath.Join(dst, rel))
		must(err)
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s: mode %v, want %v", rel, got, want)
		}
	}
	must(removeTree(dst))
	must(removeTree(src))
}

// A symbolic link is a tree entry compared by its target: a retargeted link,
// or a link where the other run left a file, is a difference.
func TestReadContractTreeSymlinks(t *testing.T) {
	read := func(setup func(dir string)) map[string]contractFile {
		dir := t.TempDir()
		setup(dir)
		files, err := readContractTree(dir)
		if err != nil {
			t.Fatal(err)
		}
		return files
	}
	link := func(target string) func(string) {
		return func(dir string) {
			if err := os.Symlink(target, filepath.Join(dir, "run.json")); err != nil {
				t.Fatal(err)
			}
		}
	}
	a, b := read(link("../README.md")), read(link("missing.json"))
	if got := string(a["run.json"].data); got != "symlink to ../README.md" {
		t.Fatalf("entry %q", got)
	}
	if compareTrees(a, read(link("../README.md"))) != nil {
		t.Error("same link reported as a difference")
	}
	if compareTrees(a, b) == nil {
		t.Error("retargeted link was hidden")
	}
	file := read(func(dir string) {
		if err := os.WriteFile(filepath.Join(dir, "run.json"), []byte("symlink to ../README.md"), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	if compareTrees(a, file) == nil {
		t.Error("a file in place of a link was hidden")
	}
}
