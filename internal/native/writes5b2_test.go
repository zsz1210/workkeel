//go:build unix

package native

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Unit tests for the batch 5b-2 writes: task observe, the request-file form,
// task release and the intake apply expectations. The contract scripts
// compare whole commands with Node; these cover the write rules the CLI
// cannot reach: the lock, the write count, the no-hand-over-after-write rule
// and crash-like failures.

// observeProject is a committed project with task t-obs and an observation
// request obs.json for its current version.
func observeProject(t *testing.T) string {
	t.Helper()
	dir := runProject(t)
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("/obs.json\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	commitProject(t, dir)
	if code, _, errOut, handled := runNative(t, "task", "new", dir, "--goal", "G", "--acceptance", "A", "--write", "docs", "--id", "t-obs", "--actor", "builder"); !handled || code != 0 {
		t.Fatalf("task new: %v %d %s", handled, code, errOut)
	}
	writeObservation(t, dir, "Observed.")
	return dir
}

func writeObservation(t *testing.T, dir, note string) {
	t.Helper()
	value := jsv.O("schema_version", "workkeel.task-observation/v1", "task_id", "t-obs", "task_version", 1,
		"actor", jsv.O("agent_id", "builder", "principal_id", "owner"), "candidate_revision", nil,
		"observed_at", "2026-01-01T00:00:00.000Z", "source", "unit", "sample_kind", "fixture", "comparison_group", nil,
		"checks", []jsv.Value{}, "links", jsv.O("conversation", nil, "pull_request", nil), "note", note)
	if err := os.WriteFile(filepath.Join(dir, "obs.json"), []byte(jsv.Compact(value)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func observationFiles(t *testing.T, dir string) []string {
	t.Helper()
	names, err := os.ReadDir(filepath.Join(dir, ".ai-org", "observations", "t-obs"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	var out []string
	for _, n := range names {
		out = append(out, n.Name())
	}
	return out
}

// task observe takes the project lock, publishes the ignore file and the
// record, counts both as project writes and leaves no lock behind.
func TestObserveWritesUnderTheLock(t *testing.T) {
	dir := observeProject(t)
	lockPath, err := projectMutationLockPath(dir)
	if err != nil {
		t.Fatal(err)
	}
	before := projectWrites.Load()
	code, out, errOut, handled := runNative(t, "task", "observe", dir, "--id", "t-obs", "--request", "obs.json")
	if !handled || code != 0 || !strings.Contains(out, `"replayed": false`) {
		t.Fatalf("observe: %v %d %s %s", handled, code, out, errOut)
	}
	if got := projectWrites.Load() - before; got != 2 {
		t.Fatalf("project writes: %d, want 2 (ignore file and record)", got)
	}
	if _, err := os.Lstat(lockPath); !os.IsNotExist(err) {
		t.Fatalf("lock left behind: %v", err)
	}
	if got := readText(t, filepath.Join(dir, ".ai-org", "observations", ".gitignore")); got != "*\n" {
		t.Fatalf("ignore file %q", got)
	}
	// A replay writes nothing.
	before = projectWrites.Load()
	code, out, _, handled = runNative(t, "task", "observe", dir, "--id", "t-obs", "--request", "obs.json")
	if !handled || code != 0 || !strings.Contains(out, `"replayed": true`) || projectWrites.Load() != before {
		t.Fatalf("replay: %v %d %s, writes %d", handled, code, out, projectWrites.Load()-before)
	}
	// A held lock makes the write fail with Node's message, leaving the holder's lock.
	if err := os.WriteFile(lockPath, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Remove(lockPath) }()
	sleep := lockSleep
	lockSleep = func(time.Duration) {}
	defer func() { lockSleep = sleep }()
	writeObservation(t, dir, "Second.")
	code, _, errOut, handled = runNative(t, "task", "observe", dir, "--id", "t-obs", "--request", "obs.json")
	if !handled || code != 1 || !strings.HasPrefix(envelopeMessage(t, errOut), "Another Workkeel mutation is still active: ") {
		t.Fatalf("held lock: %v %d %s", handled, code, errOut)
	}
}

// After the ignore file is published, a request for Node is an ordinary
// failure, never a hand-over; before any write it is handed over.
func TestObserveNeverHandsOverAfterAWrite(t *testing.T) {
	dir := observeProject(t)
	traceOps(t)
	ops.beforePublish = func(_, target string) error {
		if strings.HasSuffix(target, ".json") {
			return needNode("injected before the record")
		}
		return nil
	}
	code, _, errOut, handled := runNative(t, "task", "observe", dir, "--id", "t-obs", "--request", "obs.json")
	if !handled || code != 1 || envelopeMessage(t, errOut) != "injected before the record" {
		t.Fatalf("after the ignore file: handled %v code %d stderr %q", handled, code, errOut)
	}
	if len(observationFiles(t, dir)) != 0 {
		t.Fatalf("record written: %v", observationFiles(t, dir))
	}
	// The ignore file exists now, so the next run writes nothing before the record.
	if _, _, _, handled := runNative(t, "task", "observe", dir, "--id", "t-obs", "--request", "obs.json"); handled {
		t.Fatalf("a request for Node before any write was not handed over")
	}
}

// A crash-like failure while writing the record leaves no partial record and
// no temporary file; the next run records it.
func TestObserveFailedWriteLeavesNoPartialRecord(t *testing.T) {
	dir := observeProject(t)
	tr := traceOps(t)
	tr.fail = func(op, path string) error {
		if op == "write" && strings.Contains(path, filepath.Join("observations", "t-obs")) {
			return errors.New("injected write failure")
		}
		return nil
	}
	if code, _, _, handled := runNative(t, "task", "observe", dir, "--id", "t-obs", "--request", "obs.json"); !handled || code != 1 {
		t.Fatalf("failed write: handled %v code %d", handled, code)
	}
	if files := observationFiles(t, dir); len(files) != 0 {
		t.Fatalf("leftovers after the failed write: %v", files)
	}
	tr.fail = nil
	code, out, errOut, handled := runNative(t, "task", "observe", dir, "--id", "t-obs", "--request", "obs.json")
	if !handled || code != 0 || !strings.Contains(out, `"replayed": false`) {
		t.Fatalf("retry: %v %d %s %s", handled, code, out, errOut)
	}
}

// The request-file form of release runs natively and counts one write.
func TestReleaseRequestFormWritesOnce(t *testing.T) {
	dir := observeProject(t)
	if code, _, errOut, handled := runNative(t, "task", "claim", dir, "--id", "t-obs", "--actor", "builder"); !handled || code != 0 {
		t.Fatalf("claim: %v %d %s", handled, code, errOut)
	}
	item, err := readNativeTask(dir, "t-obs")
	if err != nil {
		t.Fatal(err)
	}
	request := jsv.O("operation_id", "release-1", "expected_version", item.Get("version"),
		"actor", jsv.O("agent_id", "builder", "principal_id", "owner"), "claim_id", jsv.Get(item.Get("claim"), "id"), "summary", "Stop")
	if err := os.WriteFile(filepath.Join(dir, "obs.json"), []byte(jsv.Compact(request)), 0o644); err != nil {
		t.Fatal(err)
	}
	before := projectWrites.Load()
	code, out, errOut, handled := runNative(t, "task", "release", dir, "--id", "t-obs", "--request", "obs.json")
	if !handled || code != 0 || !strings.Contains(out, `"state": "intake"`) || projectWrites.Load()-before != 1 {
		t.Fatalf("release: %v %d %s %s writes %d", handled, code, out, errOut, projectWrites.Load()-before)
	}
	item, err = readNativeTask(dir, "t-obs")
	if err != nil {
		t.Fatal(err)
	}
	attempts, _ := jsv.Arr(item.Get("attempts"))
	if len(attempts) != 1 || jsv.Get(attempts[0], "kind") != "released" || jsv.Get(attempts[0], "summary") != "Stop" {
		t.Fatalf("attempts %s", jsv.Compact(attempts))
	}
}

// The intake expectations that the fingerprint already covers, so the CLI
// cannot reach them: a policy or authority pins different from the preview
// stop before anything is written.
func TestCreateNativeTaskIntakeExpectations(t *testing.T) {
	dir := observeProject(t)
	if err := os.WriteFile(filepath.Join(dir, "approval.md"), []byte("Approved.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	contract := func(id string) jsv.Value {
		v, err := jsv.Parse(`{"id":"` + id + `","goal":"G","scope":{"include":["G"]},"acceptance":{"criteria":["A"]},"environment":{"write_paths":["` + id + `"]},` +
			`"authorization":{"approved_by":"owner","approval_ref":"approval.md","operations":["read","write"],"expires_at":null}}`)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	request := func(op string) jsv.Value {
		return jsv.O("operation_id", op, "expected_version", 0, "actor", jsv.O("agent_id", "builder", "principal_id", "owner"))
	}
	s := &session{}
	if _, err := s.createNativeTask(dir, contract("t-x"), request("op-x"), &intakeExpectations{policyDigest: "0", authorityPins: []jsv.Value{}}); err == nil ||
		err.Error() != "Intake policy changed; inspect a fresh preview" {
		t.Fatalf("policy: %v", err)
	}
	project, err := s.readTaskProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	before := projectWrites.Load()
	if _, err := s.createNativeTask(dir, contract("t-x"), request("op-x"), &intakeExpectations{policyDigest: digest(project.policy), authorityPins: []jsv.Value{}}); err == nil ||
		err.Error() != "Intake authority changed; inspect a fresh preview" {
		t.Fatalf("pins: %v", err)
	}
	if projectWrites.Load() != before {
		t.Fatalf("a refused create wrote")
	}
	if _, err := os.Lstat(filepath.Join(dir, ".ai-org", "work-items", "t-x.json")); !os.IsNotExist(err) {
		t.Fatalf("record written: %v", err)
	}
}
