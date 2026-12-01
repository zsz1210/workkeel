//go:build unix

package native

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Unit tests for the phase 5c guards in the shared code: the JSON nesting
// limit, lone surrogates at the file system boundary, a missing PATH and the
// writer record shape of every record a lifecycle write reads. The contract
// script contract-parity-5c.txtar compares the commands with the Workkeel 2.x
// goldens.

func TestParseJSONHandsOffDeepNesting(t *testing.T) {
	deep := strings.Repeat("[", jsv.MaxDepth+1) + strings.Repeat("]", jsv.MaxDepth+1)
	if _, err := parseJSON(deep); !isStop(err) {
		t.Fatalf("deep text: want a hand-off, got %v", err)
	}
	if _, err := parseJSON("[x"); err != jsv.ErrSyntax {
		t.Fatalf("invalid text: got %v", err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "deep.json"), []byte(`{"a":`+deep+`}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readTaskContractInput(dir, "deep.json"); !isStop(err) {
		t.Fatalf("readTaskContractInput: want a hand-off, got %v", err)
	}
}

// TestNoDirectJSONParse keeps every JSON read of this package on parseJSON,
// the one that applies the nesting limit.
func TestNoDirectJSONParse(t *testing.T) {
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if name == "files.go" {
			text = strings.Replace(text, "v, err := jsv.Parse(text)", "", 1)
		}
		for _, call := range []string{"jsv.Parse(", "json.Unmarshal(", "json.NewDecoder("} {
			if strings.Contains(text, call) {
				t.Errorf("%s calls %s; use parseJSON", name, call)
			}
		}
	}
}

func TestReadTaskFileLoneSurrogate(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	lone := "\xed\xa0\x80" // U+D800 as WTF-8, as jsv decodes "\ud800"
	_, err = readTaskFile(dir, lone+".md", false)
	if want := "ENOENT: no such file or directory, lstat '" + filepath.Join(dir, "�.md") + "'"; err == nil || err.Error() != want {
		t.Fatalf("missing file: got %v, want %s", err, want)
	}
	if exists, err := existsEntry(dir, lone+".md"); err != nil || exists {
		t.Fatalf("existsEntry before: %v %v", exists, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "�.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if exists, err := existsEntry(dir, lone+".md"); err != nil || !exists {
		t.Fatalf("existsEntry after: %v %v", exists, err)
	}
	if _, err := readTaskFile(dir, lone+".md", false); err == nil || err.Error() != "Contract input changed while reading" {
		t.Fatalf("existing file: got %v", err)
	}
	if _, err := lstat(filepath.Join(dir, lone+".md")); err != nil {
		t.Fatalf("lstat: %v", err)
	}
	if got, err := realpath(filepath.Join(dir, lone+".md")); err != nil || got != filepath.Join(dir, "�.md") {
		t.Fatalf("realpath: %q %v", got, err)
	}
	// A well-formed name reads as before.
	if f, err := readTaskFile(dir, "�.md", false); err != nil || f.content != "x" {
		t.Fatalf("U+FFFD name: %v %v", f, err)
	}
}

func TestMissingPathHandsOff(t *testing.T) {
	dir := runProject(t)
	commitProject(t, dir)
	for _, unset := range []bool{false, true} {
		t.Setenv("PATH", "")
		if unset {
			if err := os.Unsetenv("PATH"); err != nil {
				t.Fatal(err)
			}
		}
		if !pathMissing() {
			t.Fatalf("unset %v: PATH not reported missing", unset)
		}
		if _, err := gitCommand(t.Context(), []string{"--version"}); !isStop(err) {
			t.Fatalf("unset %v: gitCommand: want a stop, got %v", unset, err)
		}
		code, out, errOut := runNative(t, "status", dir)
		if code != 1 || out != "" || envelopeMessage(t, errOut) != "PATH is unset or empty, so git cannot be found; set PATH" {
			t.Fatalf("unset %v: status: code %d stdout %q stderr %q", unset, code, out, errOut)
		}
	}
}

// rehashRecord stores item as task id's record with its last event's record
// digest and hash recomputed, as a hand-edited but hash-consistent record.
func rehashRecord(t *testing.T, dir, id string, item *jsv.Object) {
	t.Helper()
	history := mustArr(item.Get("history"))
	last := jsv.Obj(history[len(history)-1])
	last.Delete("hash")
	last.Set("record_sha256", bodyHash(item))
	last.Set("hash", digest(last))
	if err := os.WriteFile(filepath.Join(dir, ".ai-org", "work-items", id+".json"), []byte(jsv.FormatJSON(item)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPreflightRecords(t *testing.T) {
	dir := runProject(t)
	commitProject(t, dir)
	for _, id := range []string{"t-a", "t-b"} {
		if code, _, errOut := runNative(t, "task", "new", dir, "--goal", "G "+id, "--acceptance", "A", "--write", id, "--id", id, "--actor", "builder"); code != 0 {
			t.Fatalf("task new %s: %d %s", id, code, errOut)
		}
	}
	if err := preflightRecords(dir, []jsv.Value{"t-a", "missing", 7.0}, true); err != nil {
		t.Fatalf("well-formed store: %v", err)
	}
	original, err := os.ReadFile(filepath.Join(dir, ".ai-org", "work-items", "t-b.json"))
	if err != nil {
		t.Fatal(err)
	}
	other, err := readNativeTask(dir, "t-b")
	if err != nil {
		t.Fatal(err)
	}
	other.Set("attempts", jsv.NewObject())
	rehashRecord(t, dir, "t-b", other)
	if _, err := readNativeTask(dir, "t-b"); err != nil {
		t.Fatalf("the edited record must stay canonical: %v", err)
	}
	if err := preflightRecords(dir, []jsv.Value{"t-a"}, false); err != nil {
		t.Fatalf("without the scan: %v", err)
	}
	if err := preflightRecords(dir, []jsv.Value{"t-a"}, true); !isStop(err) {
		t.Fatalf("the scan: want a stop, got %v", err)
	}
	if err := preflightRecords(dir, []jsv.Value{"t-b"}, false); !isStop(err) {
		t.Fatalf("the target: want a stop, got %v", err)
	}
	before, err := os.ReadFile(filepath.Join(dir, ".ai-org", "work-items", "t-a.json"))
	if err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runNative(t, "task", "claim", dir, "--id", "t-a", "--actor", "builder")
	if code != 1 || out != "" || !strings.HasPrefix(envelopeMessage(t, errOut), "Unsupported task record: ") {
		t.Fatalf("claim: code %d stdout %q stderr %q", code, out, errOut)
	}
	if after, _ := os.ReadFile(filepath.Join(dir, ".ai-org", "work-items", "t-a.json")); string(after) != string(before) {
		t.Fatal("claim wrote before it stopped")
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "workkeel", "cli-operations", "t-a")); !os.IsNotExist(err) {
		t.Fatalf("claim saved a CLI request before it stopped: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".ai-org", "work-items", "t-b.json"), original, 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runNative(t, "task", "claim", dir, "--id", "t-a", "--actor", "builder"); code != 0 {
		t.Fatalf("claim after restoring: %d %s", code, errOut)
	}

	// A dependency is read the same way: t-c depends on t-a, and t-a in state
	// test with its claim and no delivery stops (stopError) before it is used.
	item, err := readNativeTask(dir, "t-a")
	if err != nil {
		t.Fatal(err)
	}
	item.Set("state", "test")
	rehashRecord(t, dir, "t-a", item)
	if err := preflightRecords(dir, []jsv.Value{"t-a"}, false); !isStop(err) {
		t.Fatalf("test state without a delivery: want a hand-off, got %v", err)
	}
	if _, err := dependencies(dir, jsv.O("id", "t-c", "contract", jsv.O("dependencies", jsv.A("t-a"))), nil); !isStop(err) {
		t.Fatalf("dependencies: want a hand-off, got %v", err)
	}
}

func TestStateShaped(t *testing.T) {
	delivery := func() *jsv.Object { return jsv.O("revision", "abc") }
	claim := func() *jsv.Object { return jsv.O("id", "claim-1") }
	review := func(judgment string) *jsv.Object { return jsv.O("judgment", judgment) }
	record := func(pairs ...any) *jsv.Object {
		o := jsv.O("claim", nil, "base_revision", nil, "dependency_pins", nil, "delivery", nil, "review", nil, "closeout", nil)
		for i := 0; i+1 < len(pairs); i += 2 {
			o.Set(pairs[i].(string), pairs[i+1])
		}
		return o
	}
	for name, c := range map[string]struct {
		item *jsv.Object
		want bool
	}{
		"intake, new":              {record("state", "intake"), true},
		"intake after release":     {record("state", "intake", "base_revision", "abc"), true},
		"intake with a claim":      {record("state", "intake", "claim", claim()), false},
		"intake with a delivery":   {record("state", "intake", "delivery", delivery()), false},
		"intake with pins":         {record("state", "intake", "dependency_pins", []jsv.Value{}), false},
		"intake with a pre-claim":  {record("state", "intake", "pre_claim", jsv.NewObject()), false},
		"build":                    {record("state", "build", "claim", claim(), "base_revision", "abc", "dependency_pins", []jsv.Value{}), true},
		"build without a claim":    {record("state", "build", "base_revision", "abc", "dependency_pins", []jsv.Value{}), false},
		"build without a base":     {record("state", "build", "claim", claim(), "dependency_pins", []jsv.Value{}), false},
		"build without pins":       {record("state", "build", "claim", claim(), "base_revision", "abc"), false},
		"build with a delivery":    {record("state", "build", "claim", claim(), "base_revision", "abc", "dependency_pins", []jsv.Value{}, "delivery", delivery()), false},
		"test":                     {record("state", "test", "delivery", delivery()), true},
		"test after a failure":     {record("state", "test", "delivery", delivery(), "review", review("fail")), true},
		"test without a delivery":  {record("state", "test"), false},
		"test with a pass":         {record("state", "test", "delivery", delivery(), "review", review("pass")), false},
		"test with a claim":        {record("state", "test", "delivery", delivery(), "claim", claim()), false},
		"release_gate":             {record("state", "release_gate", "delivery", delivery(), "review", review("pass")), true},
		"release_gate unreviewed":  {record("state", "release_gate", "delivery", delivery()), false},
		"release_gate with closed": {record("state", "release_gate", "delivery", delivery(), "review", review("pass"), "closeout", jsv.O("revision", "abc")), false},
		"done":                     {record("state", "done", "delivery", delivery(), "review", review("pass"), "closeout", jsv.O("revision", "abc")), true},
		"done without a closeout":  {record("state", "done", "delivery", delivery(), "review", review("pass")), false},
		"done closed by cancel":    {record("state", "done", "delivery", delivery(), "review", review("pass"), "closeout", jsv.O("summary", "s")), false},
		"cancelled":                {record("state", "cancelled", "closeout", jsv.O("summary", "s")), true},
		"cancelled after delivery": {record("state", "cancelled", "delivery", delivery(), "review", review("fail"), "closeout", jsv.O("summary", "s")), true},
		"cancelled, no closeout":   {record("state", "cancelled"), false},
		"cancelled with a claim":   {record("state", "cancelled", "claim", claim(), "closeout", jsv.O("summary", "s")), false},
		"unknown state":            {record("state", "blocked"), false},
	} {
		if got := stateShaped(c.item); got != c.want {
			t.Errorf("%s: got %v, want %v", name, got, c.want)
		}
	}
}

func TestGitArgumentsWellFormed(t *testing.T) {
	cmd, err := gitCommand(t.Context(), []string{"ls-tree", "HEAD", "--", ":(literal)docs/\xed\xa0\x80.md"})
	if err != nil {
		t.Fatal(err)
	}
	if got := cmd.Args[len(cmd.Args)-1]; got != ":(literal)docs/�.md" {
		t.Fatalf("Git argument %q, want U+FFFD for the lone surrogate", got)
	}
}
