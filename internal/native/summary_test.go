package native

import (
	"encoding/json"
	"math/rand"
	"strconv"
	"testing"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// TestSummarizeIterationsMatchesNode compares summarizeIterations with the
// exported Node function over random newest-first histories: iterations
// and delivery progress in several groups and sample kinds, unknown
// metrics, pins for some evidence paths, and each delivered candidate case.
func TestSummarizeIterationsMatchesNode(t *testing.T) {
	r := rand.New(rand.NewSource(49))
	pick := func(values ...string) string { return values[r.Intn(len(values))] }
	type input struct {
		Records   []json.RawMessage `json:"records"`
		Pins      []json.RawMessage `json:"pins"`
		Status    string            `json:"status"`
		Candidate json.RawMessage   `json:"candidate"`
	}
	var inputs []input
	for n := 0; n < 600; n++ {
		var in input
		in.Status = pick("unbound", "stale", "candidate-matched", "unavailable", "unobserved")
		in.Candidate = json.RawMessage(pick(`null`, `"c1"`, `"c2"`))
		for i := r.Intn(7); i > 0; i-- {
			rec := jsv.O("schema_version", "workkeel.task-observation/v1", "candidate_revision", pick("c1", "c2"),
				"observed_at", "2026-01-0"+strconv.Itoa(1+r.Intn(9))+"T00:00:00.000Z", "actor", jsv.O("agent_id", "a", "principal_id", "p"),
				"sample_kind", pick("real-task", "fixture", "paired-experiment"), "comparison_group", []any{nil, "g1", "g2"}[r.Intn(3)])
			if r.Intn(3) == 0 {
				stage := func() *jsv.Object {
					if r.Intn(3) == 0 {
						return jsv.O("count", nil, "evidence_ref", nil)
					}
					return jsv.O("evidence_ref", pick("e1.md", "e2.md", "123"), "count", r.Intn(5))
				}
				rec.Set("delivery_progress", jsv.O("total", 10, "produced", stage(), "functionally_verified", stage(),
					"quality_accepted", stage(), "quality_authority", []any{nil, "Owner"}[r.Intn(2)]))
			}
			if r.Intn(2) == 0 {
				metric := func() any {
					if r.Intn(3) == 0 {
						return nil
					}
					return r.Intn(100)
				}
				rec.Set("iteration", jsv.O("id", "it-"+strconv.Itoa(i), "issue_id", "b", "hypothesis", "h", "change", "c",
					"conditions_sha256", "s", "baseline_ref", "e1.md", "result_ref", "e2.md", "resolution", "improved",
					"failure_kind", pick("product", "environment", "none"), "metrics", jsv.O("ai_active_ms", metric(),
						"input_tokens", metric(), "output_tokens", metric(), "generated_bytes", metric(), "retained_bytes", metric())))
			}
			in.Records = append(in.Records, json.RawMessage(jsv.Compact(rec)))
		}
		for _, path := range []string{"e1.md", "123", "e2.md"} {
			if r.Intn(2) == 0 {
				in.Pins = append(in.Pins, json.RawMessage(jsv.Compact(jsv.O("path", path, "sha256", "d-"+path))))
			}
		}
		inputs = append(inputs, in)
	}
	out := node(t, `const { summarizeIterations } = await import(src + "/workkeel-iteration.mjs");
process.stdout.write(JSON.stringify(input.map(c => JSON.stringify(summarizeIterations(
  { status: c.status, records: c.records ?? [], pins: c.pins ?? undefined }, c.candidate), null, 2))));`, inputs)
	var want []string
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	for i, in := range inputs {
		observed := taskObservation{status: in.Status}
		for _, raw := range in.Records {
			v, _ := jsv.Parse(string(raw))
			observed.records = append(observed.records, v.(*jsv.Object))
		}
		for _, raw := range in.Pins {
			v, _ := jsv.Parse(string(raw))
			observed.pins = append(observed.pins, v)
		}
		candidate, _ := jsv.Parse(string(in.Candidate))
		if got := jsv.Stringify(summarizeIterations(observed, candidate)); got != want[i] {
			t.Fatalf("case %d differs:\nGo   %s\nNode %s", i, got, want[i])
		}
	}
}
