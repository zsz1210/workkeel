//go:build unix

package native

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// commitProject commits everything in dir as the baseline.
func commitProject(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "baseline"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
}

func instructionsFingerprint(t *testing.T, dir string) string {
	t.Helper()
	preview, err := (&session{}).previewInstructions(dir)
	if err != nil {
		t.Fatal(err)
	}
	return preview.Get("fingerprint").(string)
}

// instructions apply writes both bridge files under the project lock and
// counts both as project writes.
func TestInstructionsApplyWritesUnderTheLock(t *testing.T) {
	dir := runProject(t)
	commitProject(t, dir)
	lockPath, err := projectMutationLockPath(dir)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := instructionsFingerprint(t, dir)
	traceOps(t)
	var published []string
	ops.beforePublish = func(_, target string) error {
		if _, err := os.Stat(lockPath); err != nil {
			t.Errorf("%s published without the project lock: %v", target, err)
		}
		published = append(published, filepath.Base(target))
		return nil
	}
	before := projectWrites.Load()
	code, out, errOut := runNative(t, "instructions", "apply", dir, "--fingerprint", fingerprint)
	if code != 0 || errOut != "" || !strings.Contains(out, `"mutation_status": "applied"`) {
		t.Fatalf("code %d stdout %q stderr %q", code, out, errOut)
	}
	if got := strings.Join(published, " "); got != "AGENTS.md CLAUDE.md" {
		t.Fatalf("published %q", got)
	}
	if n := projectWrites.Load() - before; n != 2 {
		t.Fatalf("project writes %d, want 2", n)
	}
	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Fatalf("lock not released: %v", err)
	}
}

// A stop after AGENTS.md was written fails the command as an ordinary error;
// before any write it is the command's error and nothing is written.
func TestInstructionsApplyStopAfterAWriteFails(t *testing.T) {
	dir := runProject(t)
	commitProject(t, dir)
	fingerprint := instructionsFingerprint(t, dir)
	traceOps(t)
	inject := "CLAUDE.md"
	ops.beforePublish = func(_, target string) error {
		if filepath.Base(target) == inject {
			return stopInput("injected before %s", inject)
		}
		return nil
	}
	code, _, errOut := runNative(t, "instructions", "apply", dir, "--fingerprint", fingerprint)
	if code != 1 || envelopeMessage(t, errOut) != "injected before CLAUDE.md" {
		t.Fatalf("code %d stderr %q", code, errOut)
	}
	if !strings.Contains(readText(t, filepath.Join(dir, "AGENTS.md")), bridges[0].block) {
		t.Fatalf("AGENTS.md not written")
	}
	if _, err := os.Lstat(filepath.Join(dir, "CLAUDE.md")); !os.IsNotExist(err) {
		t.Fatalf("CLAUDE.md written: %v", err)
	}

	// A fresh preview resumes with CLAUDE.md; a stop before that first
	// write is the command's error, and CLAUDE.md is still not written.
	inject = "CLAUDE.md"
	fingerprint = instructionsFingerprint(t, dir)
	code, out, errOut := runNative(t, "instructions", "apply", dir, "--fingerprint", fingerprint)
	if code != 1 || out != "" || envelopeMessage(t, errOut) != "injected before CLAUDE.md" {
		t.Fatalf("before any write: code %d stdout %q stderr %q", code, out, errOut)
	}
	if _, err := os.Lstat(filepath.Join(dir, "CLAUDE.md")); !os.IsNotExist(err) {
		t.Fatalf("CLAUDE.md written: %v", err)
	}
}

// A crash-like failure while publishing CLAUDE.md keeps the completed
// AGENTS.md, leaves no temporary file and no partial CLAUDE.md, and the next
// preview and apply finish the remainder.
func TestInstructionsApplyResumesAfterAFailure(t *testing.T) {
	dir := runProject(t)
	commitProject(t, dir)
	fingerprint := instructionsFingerprint(t, dir)
	tr := traceOps(t)
	tr.fail = func(op, path string) error {
		if op == "link" && filepath.Base(path) == "CLAUDE.md" {
			return &os.PathError{Op: "link", Path: path, Err: syscall.ENOSPC}
		}
		return nil
	}
	code, _, errOut := runNative(t, "instructions", "apply", dir, "--fingerprint", fingerprint)
	message := envelopeMessage(t, errOut)
	if code != 1 || !strings.HasPrefix(message, "ENOSPC: no space left on device, link '") ||
		!strings.HasSuffix(message, filepath.Join(dir, "CLAUDE.md")+"'") {
		t.Fatalf("code %d stderr %q", code, errOut)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".workkeel-") || e.Name() == "CLAUDE.md" {
			t.Fatalf("left %s", e.Name())
		}
	}
	tr.fail = nil
	preview, err := (&session{}).previewInstructions(dir)
	if err != nil {
		t.Fatal(err)
	}
	files, _ := jsv.Arr(preview.Get("files"))
	if len(files) != 1 || jsv.Get(files[0], "path") != "CLAUDE.md" {
		t.Fatalf("resume preview %s", jsv.Compact(preview))
	}
	code, out, errOut := runNative(t, "instructions", "apply", dir, "--fingerprint", preview.Get("fingerprint").(string))
	if code != 0 || !strings.Contains(out, `"CLAUDE.md"`) {
		t.Fatalf("resume: code %d stdout %q stderr %q", code, out, errOut)
	}
}

// A held lock stops apply before it reads the preview: no file changes.
func TestInstructionsApplyWaitsForTheLock(t *testing.T) {
	dir := runProject(t)
	commitProject(t, dir)
	lockPath, _ := projectMutationLockPath(dir)
	if err := os.WriteFile(lockPath, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sleep := lockSleep
	lockSleep = func(time.Duration) {}
	defer func() { lockSleep = sleep }()
	code, _, errOut := runNative(t, "instructions", "apply", dir, "--fingerprint", instructionsFingerprint(t, dir))
	if code != 1 || envelopeMessage(t, errOut) != "Another Workkeel mutation is still active: "+lockPath {
		t.Fatalf("code %d stderr %q", code, errOut)
	}
	if _, err := os.Lstat(filepath.Join(dir, "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatalf("AGENTS.md written: %v", err)
	}
	if err := os.Remove(lockPath); err != nil {
		t.Fatalf("the holder's lock was removed: %v", err)
	}
}

// materialContract returns the contract of a task created by task new.
func materialContract(t *testing.T, dir string) *jsv.Object {
	t.Helper()
	commitProject(t, dir)
	if code, out, errOut := runNative(t, "task", "new", dir, "--goal", "g", "--acceptance", "a", "--write", "docs", "--id", "t1", "--actor", "builder"); code != 0 {
		t.Fatalf("task new: %s %s", out, errOut)
	}
	item, err := readNativeTask(dir, "t1")
	if err != nil {
		t.Fatal(err)
	}
	return jsv.Obj(item.Get("contract")).Clone()
}

// The contract branches the CLI cannot reach: a pinned candidate that
// differs from the request, and an incomplete contract.
func TestPrepareTaskMaterialContractChecks(t *testing.T) {
	dir := runProject(t)
	contract := materialContract(t, dir)
	head, err := sourceRevision(dir)
	if err != nil {
		t.Fatal(err)
	}
	verification := jsv.Obj(contract.Get("verification")).Clone()
	verification.Set("candidate_revision", strings.Repeat("a", 40))
	pinned := contract.Clone()
	pinned.Set("verification", verification)
	review := func(candidate string) jsv.Value {
		v, err := jsv.Parse(`{"kind":"review","instruction":"x","write_paths":[],"materials":[],"candidate_revision":"` + candidate + `"}`)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if _, err := prepareTaskMaterial(dir, pinned, review(head)); err == nil || err.Error() != "Review candidate differs from contract" {
		t.Fatalf("pinned candidate: %v", err)
	}
	// The pinned candidate itself passes that check and meets the HEAD check.
	if _, err := prepareTaskMaterial(dir, pinned, review(strings.Repeat("a", 40))); err == nil || err.Error() != "Review candidate differs from current HEAD" {
		t.Fatalf("pinned candidate equal: %v", err)
	}
	incomplete := contract.Clone()
	actor := jsv.Obj(contract.Get("actor")).Clone()
	actor.Set("principal_id", nil)
	incomplete.Set("actor", actor)
	initial, _ := jsv.Parse(`{"kind":"initial","instruction":"x","write_paths":[],"materials":[]}`)
	if _, err := prepareTaskMaterial(dir, incomplete, initial); err == nil || err.Error() != "Material requires a complete current contract" {
		t.Fatalf("incomplete contract: %v", err)
	}
	// The request shape is checked before the contract.
	bad, _ := jsv.Parse(`{"kind":"initial"}`)
	if _, err := prepareTaskMaterial(dir, incomplete, bad); err == nil || err.Error() != "Missing or unknown execution fields" {
		t.Fatalf("request first: %v", err)
	}
}

// An unreadable directory on the instruction lookup path fails with Node's
// lstat error instead of being skipped like ENOENT and ENOTDIR.
func TestPrepareTaskMaterialInstructionLookupError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads any directory")
	}
	dir := runProject(t)
	contract := materialContract(t, dir)
	locked := filepath.Join(dir, "docs", "locked")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	request, _ := jsv.Parse(`{"kind":"initial","instruction":"x","write_paths":[],"materials":[{"path":"docs/locked/x.md","use":"reference","purpose":"x"}]}`)
	_, err := prepareTaskMaterial(dir, contract, request)
	want := "EACCES: permission denied, lstat '" + filepath.Join(locked, "AGENTS.md") + "'"
	if err == nil || err.Error() != want {
		t.Fatalf("error %v, want %q", err, want)
	}
}

func TestMaterialHelpers(t *testing.T) {
	for _, c := range []struct {
		in   string
		want string
	}{{"a", "."}, {"a/b", "a"}, {"a/b/c.md", "a/b"}, {".", "."}} {
		if got := posixDirname(c.in); got != c.want {
			t.Errorf("posixDirname(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	for v, want := range map[string]bool{"docs/a.md": true, "a": true, "a-b_c.d/e": true, "/a": false, "a//b": false,
		"a/./b": false, "../a": false, "a/..": false, "a b": false, "a:b": false, "": false, "é": false} {
		if got := safeMaterialRef(v); got != want {
			t.Errorf("safeMaterialRef(%q) = %v, want %v", v, got, want)
		}
	}
	// text() counts UTF-8 bytes, so 2700 three-byte characters (2700 UTF-16
	// units) are too long, and a lone surrogate counts as three bytes.
	for _, c := range []struct {
		v    jsv.Value
		want bool
	}{{strings.Repeat("a", 8000), true}, {strings.Repeat("a", 8001), false}, {strings.Repeat("日", 2666), true},
		{strings.Repeat("日", 2667), false}, {" \t\n", false}, {"\uFEFF", false}, {7.0, false}, {nil, false}} {
		if got := materialText(c.v); got != c.want {
			t.Errorf("materialText(%.20q...) = %v, want %v", jsv.Compact(c.v), got, c.want)
		}
	}
	surrogates, err := jsv.Parse(`"` + strings.Repeat(`\ud800`, 2667) + `"`)
	if err != nil {
		t.Fatal(err)
	}
	if materialText(surrogates) {
		t.Errorf("2667 lone surrogates (8001 bytes) passed")
	}
}

// jsToString throws where String() meets an object with its own toString
// key, directly or inside an array; other values convert as jsString does.
func TestJSToString(t *testing.T) {
	for _, c := range []struct {
		json, want string
		fails      bool
	}{{`"a"`, "a", false}, {`12.5`, "12.5", false}, {`["a",["b"],null]`, "a,b,", false},
		{`{"valueOf":1}`, "[object Object]", false}, {`{"toString":null}`, "", true},
		{`[1,{"toString":"x"}]`, "", true}, {`[[{"toString":1}]]`, "", true}} {
		v, err := jsv.Parse(c.json)
		if err != nil {
			t.Fatal(err)
		}
		got, err := jsToString(v)
		switch {
		case c.fails && (err == nil || err.Error() != "Cannot convert object to primitive value"):
			t.Errorf("jsToString(%s) = %q, %v; want the TypeError", c.json, got, err)
		case !c.fails && (err != nil || got != c.want):
			t.Errorf("jsToString(%s) = %q, %v; want %q", c.json, got, err, c.want)
		}
	}
}

// utf16Contains matches String.prototype.includes, also for a lone
// surrogate that is half of a pair in the text.
func TestUTF16Contains(t *testing.T) {
	high, _ := jsv.Parse(`"\ud83d"`)
	low, _ := jsv.Parse(`"\ude00 b"`)
	for _, c := range []struct {
		text, quote string
		want        bool
	}{{"a 😀 b", high.(string), true}, {"a 😀 b", low.(string), true}, {"a b", high.(string), false},
		{"a 😀 b", "😀", true}, {"a 😀 b", "c", false}, {"guide", "guide", true}} {
		if got := utf16Contains(c.text, c.quote); got != c.want {
			t.Errorf("utf16Contains(%q, %q) = %v, want %v", c.text, c.quote, got, c.want)
		}
	}
}
