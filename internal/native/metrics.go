package native

import (
	"math"
	"regexp"

	"github.com/zsz1210/workkeel/internal/jsv"
)

var executionID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

func validExecutionID(id string) bool {
	return executionID.MatchString(id) && id != "constructor" && id != "prototype"
}

// readTaskMeasurements is readTaskMeasurements in the Workkeel 2.x module
// workkeel-measurements, except that 2.0 workflow execution journals
// (.ai-org/execution/<run-id>) are not read (user decision D7 R3 = A:
// removed-subsystem data is ignored, never deleted or rewritten). Node's check
// of the entry names stays. Native host usage records are read here (the
// Workkeel 2.x module workkeel-usage-reader).
func (s *session) readTaskMeasurements(target string, id jsv.Value) (*jsv.Object, error) {
	task, err := readNativeTask(target, id)
	if err != nil {
		return nil, err
	}
	exists, err := existsEntry(target, ".ai-org/execution")
	if err != nil {
		return nil, err
	}
	if exists {
		dir, err := safeDirectory(target, ".ai-org/execution")
		if err != nil {
			return nil, err
		}
		names, err := readdirSorted(dir)
		if err != nil {
			return nil, err
		}
		for _, entry := range names {
			if entry == ".gitignore" || entry == "claims" {
				continue
			}
			if !validExecutionID(entry) {
				return nil, plain("Unexpected execution entry; task measurements are incomplete")
			}
			// A 2.0 workflow execution journal: ignored (D7 R3).
		}
	}
	runs, err := s.hostTaskMeasurements(target, id.(string))
	if err != nil {
		return nil, err
	}
	usage, timing := summarizeHostMeasurements(runs)
	coverage := "unobserved"
	if len(runs) > 0 {
		coverage = "bound-host-operations-only"
	}
	if runs == nil {
		runs = []jsv.Value{}
	}
	return jsv.O("schema_version", "workkeel.task-measurements/v1", "authority", "observation-only", "mutation_status", "no-write",
		"task_id", id, "task_state", task.Get("state"), "read_at", isoTime(nowMillis()),
		"coverage", coverage, "usage", usage, "timing", timing, "runs", runs,
		"limitations", jsv.A("Native host reports cover only explicitly bound operations; unbound sessions and agents are excluded.",
			"Unknown is null, never an inferred zero. Live snapshots are point-in-time observations, not transactional across runs.",
			"Partial snapshots are not final totals. No token-to-subscription-quota or dollar conversion.",
			"Measurements do not accept tasks or establish model quality.")), nil
}

// finiteNumber is finite() in the Workkeel 2.x module workkeel-measurements.
func finiteNumber(v jsv.Value) (float64, bool) {
	n, ok := v.(float64)
	return n, ok && !math.IsInf(n, 0) && n == n && n >= 0
}

// measurementSum is sum() in the Workkeel 2.x module workkeel-measurements.
func measurementSum(values []float64, token bool) jsv.Value {
	total := 0.0
	for _, v := range values {
		total += v
	}
	if _, ok := finiteNumber(total); ok && (!token || isSafeIntegerFloat(total)) {
		return total
	}
	return nil
}

// summarizeHostMeasurements is summarizeMeasurements in the Workkeel 2.x module
// workkeel-measurements for host runs only, with observed set by
// hasObservedRun: a host operation never has complete coverage.
func summarizeHostMeasurements(runs []jsv.Value) (*jsv.Object, *jsv.Object) {
	var operations []jsv.Value
	for _, run := range runs {
		ops, _ := jsv.Arr(jsv.Get(run, "operations"))
		operations = append(operations, ops...)
	}
	observed := len(operations) > 0
	usage := jsv.NewObject()
	for _, key := range []string{"input_tokens", "output_tokens", "cost_usd"} {
		var seen []float64
		complete := 0
		for _, op := range operations {
			if n, ok := finiteNumber(jsv.Get(jsv.Get(op, "usage"), key)); ok {
				seen = append(seen, n)
				if jsv.Get(op, "result_recorded") == true {
					complete++
				}
			}
		}
		// Node: observed && (seen.length || !operations.length); observed means
		// at least one operation here.
		var subtotal jsv.Value
		if observed && len(seen) > 0 {
			subtotal = measurementSum(seen, key != "cost_usd")
		}
		usage.Set(key, jsv.O("total", nil, "known_subtotal", subtotal, "observed_operations", len(seen), "complete_operations", complete,
			"total_operations", len(operations), "complete", false))
	}
	var measured []float64
	for _, op := range operations {
		if n, ok := finiteNumber(jsv.Get(op, "adapter_elapsed_ms")); ok {
			measured = append(measured, n)
		}
	}
	var known jsv.Value
	if len(measured) > 0 {
		known = measurementSum(measured, false)
	}
	timing := jsv.O("adapter_work_ms", nil, "known_adapter_work_ms", known, "measured_operations", len(measured), "total_operations", len(operations),
		"meaning", "Sum of measured adapter calls, including setup/tools/cleanup; parallel calls overlap. Not model compute time or run wall time.")
	return usage, timing
}
