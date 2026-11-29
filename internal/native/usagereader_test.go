package native

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// hostBindingFixture is a Workkeel 2.1.0 host-report binding as the usage
// command wrote it.
func hostBindingFixture(t *testing.T) *jsv.Object {
	t.Helper()
	v, err := jsv.Parse(`{"schema_version":"workkeel.host-usage/v1","binding_id":"binding","task_id":"WK-host",
	"contract_sha256":"` + hex64("a") + `","actor":{"agent_id":"builder","principal_id":"owner"},"claim_id":"claim-1",
	"claim_at":"2026-11-29T21:44:12.483Z","task_version":2,"task_hash":"` + hex64("b") + `","created_at":"2026-11-29T21:44:12.620Z",
	"source":{"kind":"host-report","thread_id":"local-verification","turn_id":"run"},"capture_turn_from_start":false,
	"sample_kind":"fixture","status":"active","usage":{"input_tokens":7,"cached_input_tokens":null,"cache_write_input_tokens":null,
	"output_tokens":3,"reasoning_output_tokens":null,"total_tokens":null},"assigned_responses":1,"unassigned_responses":0,
	"responses":[],"reports":[{"id":"report-1","digest":"` + hex64("c") + `"}],"last_cumulative":null,"last_ordinal":null,
	"checkpoint":null,"tool":"node","provider":"local","model":"m1","reasoning":"high","observed_at":"2026-11-29T21:44:12.493Z",
	"collected_at":"2026-11-29T21:44:12.676Z","turn_started_at":null,"turn_ended_at":null,"turn_terminal":null,
	"turn_duration_ms":null,"execution_duration_ms":5,"execution_intervals":[{"started_at":"2026-11-29T21:44:12.484Z",
	"completed_at":"2026-11-29T21:44:12.489Z"}],"error_code":null,"model_mixed":false,"reasoning_mixed":false,
	"collection_closed":false,"activity_reports":[],"activity_kind":null,"source_status":"reporter-observed"}`)
	if err != nil {
		t.Fatal(err)
	}
	return v.(*jsv.Object)
}

func hex64(c string) string {
	s := ""
	for i := 0; i < 64; i++ {
		s += c
	}
	return s
}

func TestAssertHostBindingDecisions(t *testing.T) {
	cases := []struct {
		name   string
		change func(b *jsv.Object)
		want   string // "ok", "fail" or "node"
	}{
		{"valid", func(b *jsv.Object) {}, "ok"},
		{"numeric task id passes the regular expression", func(b *jsv.Object) { b.Set("task_id", 5) }, "ok"},
		{"object task id goes to Node", func(b *jsv.Object) { b.Set("task_id", jsv.NewObject()) }, "node"},
		{"missing task id", func(b *jsv.Object) { b.Delete("task_id") }, "fail"},
		{"unknown status", func(b *jsv.Object) { b.Set("status", "bogus") }, "fail"},
		{"missing turn duration", func(b *jsv.Object) { b.Delete("turn_duration_ms") }, "fail"},
		{"missing turn terminal", func(b *jsv.Object) { b.Delete("turn_terminal") }, "fail"},
		{"null source status", func(b *jsv.Object) { b.Set("source_status", nil) }, "fail"},
		{"absent source status", func(b *jsv.Object) { b.Delete("source_status") }, "ok"},
		{"loose date goes to Node", func(b *jsv.Object) { b.Set("observed_at", "Nov 29 2026") }, "node"},
		{"date over 40 characters", func(b *jsv.Object) { b.Set("observed_at", "2026-11-29T21:44:12.493Z                 ") }, "fail"},
		{"interval sum differs", func(b *jsv.Object) { b.Set("execution_duration_ms", 4) }, "fail"},
		{"intervals without duration", func(b *jsv.Object) { b.Set("execution_duration_ms", nil) }, "fail"},
		{"usage with cost", func(b *jsv.Object) { jsv.Obj(b.Get("usage")).Set("cost_usd", 1) }, "fail"},
		{"usage fraction", func(b *jsv.Object) { jsv.Obj(b.Get("usage")).Set("input_tokens", 1.5) }, "fail"},
		{"report count differs", func(b *jsv.Object) { b.Set("assigned_responses", 2) }, "fail"},
		{"label with a control character", func(b *jsv.Object) { b.Set("model", "m\x01") }, "fail"},
		{"blank label", func(b *jsv.Object) { b.Set("tool", " ") }, "fail"},
		{"numeric checkpoint identity", func(b *jsv.Object) {
			b.Set("checkpoint", jsv.O("ino", 12, "dev", "3", "offset", 0, "anchor", hex64("d")))
		}, "ok"},
		{"array checkpoint identity goes to Node", func(b *jsv.Object) {
			b.Set("checkpoint", jsv.O("ino", jsv.A(12), "dev", "3", "offset", 0, "anchor", hex64("d")))
		}, "node"},
		{"error code", func(b *jsv.Object) { b.Set("error_code", "host-source-symlink") }, "ok"},
		{"malformed error code", func(b *jsv.Object) { b.Set("error_code", "Bad") }, "fail"},
		{"host report with a path", func(b *jsv.Object) { jsv.Obj(b.Get("source")).Set("path", "/x") }, "fail"},
	}
	for _, c := range cases {
		b := hostBindingFixture(t)
		c.change(b)
		err := assertHostBinding(b, "binding")
		got := "ok"
		if isNeedNode(err) {
			got = "node"
		} else if err != nil {
			got = "fail"
		}
		if got != c.want {
			t.Errorf("%s: got %s (%v), want %s", c.name, got, err, c.want)
		}
	}
}

func TestHostUsageScopeMatchesNode(t *testing.T) {
	var bindings []jsv.Value
	for _, change := range []func(b *jsv.Object){
		func(b *jsv.Object) {},
		func(b *jsv.Object) {
			b.Set("source", jsv.O("kind", "codex-rollout", "path", "/x", "thread_id", "t", "turn_id", "u"))
			b.Set("source_status", "observed")
			b.Set("turn_started_at", "2026-11-29T21:44:12.500Z")
			b.Set("last_cumulative", jsv.O("input_tokens", 30, "cached_input_tokens", 40, "output_tokens", 5, "reasoning_output_tokens", 2))
			b.Set("turn_terminal", "completed")
		},
		func(b *jsv.Object) {
			b.Set("source", jsv.O("kind", "codex-rollout", "path", "/x", "thread_id", "t", "turn_id", "u"))
			b.Set("source_status", "observed")
			b.Set("turn_started_at", "2026-11-29T21:44:12.500Z")
			b.Set("last_cumulative", jsv.O("input_tokens", 1, "output_tokens", 1))
			b.Set("capture_turn_from_start", true)
			b.Set("collection_closed", true)
		},
		func(b *jsv.Object) {
			b.Set("source", jsv.O("kind", "codex-rollout", "path", "/x", "thread_id", "t", "turn_id", "u"))
			b.Set("source_status", "partial-source")
		},
		func(b *jsv.Object) { b.Set("usage", jsv.O("output_tokens", 3)) },
	} {
		b := hostBindingFixture(t)
		change(b)
		bindings = append(bindings, b)
	}
	out := node(t, `const {nativeUsageScope} = await import(src + '/workkeel-usage-reader.mjs');
process.stdout.write(JSON.stringify(input.map(nativeUsageScope), null, 2));`, json.RawMessage(jsv.Compact(bindings)))
	want := string(out)
	got := make([]jsv.Value, len(bindings))
	for i, b := range bindings {
		got[i] = hostUsageScope(b.(*jsv.Object))
	}
	if g := jsv.Stringify(got); g != want {
		t.Errorf("hostUsageScope differs from Node:\n%s\nNode:\n%s", g, want)
	}
}

func TestHostMeasurementCountsAbsentUsageKeys(t *testing.T) {
	b := hostBindingFixture(t)
	b.Set("usage", jsv.O("output_tokens", 3))
	usage := jsv.Obj(hostMeasurement(b).Get("usage"))
	// Node counts op.usage[k] !== null: an absent key is counted, with a null subtotal.
	if got := jsv.Compact(usage.Get("input_tokens")); got != `{"total":null,"known_subtotal":null,"observed_operations":1,"complete_operations":0,"total_operations":1,"complete":false}` {
		t.Errorf("input_tokens = %s", got)
	}
	if got := jsv.Compact(usage.Get("cost_usd")); got != `{"total":null,"known_subtotal":null,"observed_operations":0,"complete_operations":0,"total_operations":1,"complete":false}` {
		t.Errorf("cost_usd = %s", got)
	}
}

func TestSummarizeHostMeasurementsSums(t *testing.T) {
	run := func(input, duration float64) jsv.Value {
		return jsv.O("operations", jsv.A(jsv.O("usage", jsv.O("input_tokens", input, "output_tokens", nil, "cost_usd", nil),
			"result_recorded", true, "adapter_elapsed_ms", duration)))
	}
	usage, timing := summarizeHostMeasurements([]jsv.Value{run(9007199254740990, 5), run(2, 6)})
	if got := jsv.Compact(usage.Get("input_tokens")); got != `{"total":null,"known_subtotal":null,"observed_operations":2,"complete_operations":2,"total_operations":2,"complete":false}` {
		t.Errorf("an unsafe token sum must be unknown: %s", got)
	}
	if got := jsv.Compact(usage.Get("output_tokens")); got != `{"total":null,"known_subtotal":null,"observed_operations":0,"complete_operations":0,"total_operations":2,"complete":false}` {
		t.Errorf("output_tokens = %s", got)
	}
	if timing.Get("known_adapter_work_ms") != 11.0 || timing.Get("adapter_work_ms") != nil {
		t.Errorf("timing = %s", jsv.Compact(timing))
	}
	usage, timing = summarizeHostMeasurements(nil)
	if jsv.Get(usage.Get("input_tokens"), "known_subtotal") != nil || timing.Get("known_adapter_work_ms") != nil {
		t.Errorf("no runs: %s %s", jsv.Compact(usage), jsv.Compact(timing))
	}
}

func TestAssertNoRecoveryChain(t *testing.T) {
	root := t.TempDir()
	item := jsv.O("id", "WK-task", "delivery", jsv.O("claim_id", "claim-1"))
	chain := filepath.Join(root, ".ai-org/review-recovery/WK-task/claim-1")
	check := func(name string, want string) {
		t.Helper()
		err := assertNoRecoveryChain(root, item)
		got := "none"
		if err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
	check("no store", "none")
	if err := assertNoRecoveryChain(root, jsv.O("id", "WK-task", "delivery", nil)); err != nil {
		t.Errorf("no delivery: %v", err)
	}
	if err := os.MkdirAll(chain, 0o755); err != nil {
		t.Fatal(err)
	}
	check("empty chain directory", "none")
	if err := os.WriteFile(filepath.Join(chain, ".workkeel-durable-abc123"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	check("only a durable temporary file", "none")
	if err := os.WriteFile(filepath.Join(chain, "attempt-001.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	check("an attempt", reviewRecoveryStop)
	if err := os.RemoveAll(chain); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(chain, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	check("a file where the chain directory belongs", "Project directories must not contain symlinks or non-directories")
}

func TestHostInventoryBound(t *testing.T) {
	root := t.TempDir()
	store := filepath.Join(root, hostUsageRoot)
	if err := os.MkdirAll(filepath.Join(store, ".locks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store, ".gitignore"), []byte("*\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < hostBindingLimit; i++ {
		if err := os.Mkdir(filepath.Join(store, "b"+strconv.Itoa(i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	names, err := hostInventory(root)
	if err != nil || len(names) != hostBindingLimit || names[0] != "b0" || names[1] != "b1" || names[2] != "b10" {
		t.Fatalf("1,024 bindings: %d names, %v", len(names), err)
	}
	if err := os.Mkdir(filepath.Join(store, "extra"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := hostInventory(root); err != errHostInvalid {
		t.Errorf("1,025 bindings: %v, want the inventory bound", err)
	}
}
