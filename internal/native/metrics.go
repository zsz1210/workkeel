package native

import (
	"regexp"

	"github.com/zsz1210/workkeel/internal/jsv"
)

var executionID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

func validExecutionID(id string) bool {
	return executionID.MatchString(id) && id != "constructor" && id != "prototype"
}

// readTaskMeasurements is readTaskMeasurements in src/workkeel-measurements.mjs.
// Execution journals and native host usage records are read by Node; a task
// without them has no runs and every measurement unknown.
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
			return nil, needNode("workflow execution journal")
		}
	}
	host, err := existsEntry(target, ".ai-org/host-usage")
	if err != nil {
		return nil, needNode("host usage inventory")
	}
	if host {
		return nil, needNode("native host usage journal")
	}
	usage := jsv.NewObject()
	for _, key := range []string{"input_tokens", "output_tokens", "cost_usd"} {
		usage.Set(key, jsv.O("total", nil, "known_subtotal", nil, "observed_operations", 0, "complete_operations", 0,
			"total_operations", 0, "complete", false))
	}
	timing := jsv.O("adapter_work_ms", nil, "known_adapter_work_ms", nil, "measured_operations", 0, "total_operations", 0,
		"meaning", "Sum of measured adapter calls, including setup/tools/cleanup; parallel calls overlap. Not model compute time or run wall time.")
	return jsv.O("schema_version", "workkeel.task-measurements/v1", "authority", "observation-only", "mutation_status", "no-write",
		"task_id", id, "task_state", task.Get("state"), "read_at", isoTime(nowMillis()),
		"coverage", "unobserved", "usage", usage, "timing", timing, "runs", []jsv.Value{},
		"limitations", jsv.A("Native host reports cover only explicitly bound operations; unbound sessions and agents are excluded.",
			"Unknown is null, never an inferred zero. Live snapshots are point-in-time observations, not transactional across runs.",
			"Partial snapshots are not final totals. No token-to-subscription-quota or dollar conversion.",
			"Measurements do not accept tasks or establish model quality.")), nil
}
