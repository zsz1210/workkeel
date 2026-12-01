package main

import "github.com/zsz1210/workkeel/internal/jsv"

// Helpers of contract-negative.txtar.

func init() {
	// negative:claim-request FILE writes a claim request for demo-task at
	// HEAD, for the --request form.
	register("negative:claim-request", func(h *hctx) error {
		head, err := gitOutput("rev-parse", "HEAD")
		if err != nil {
			return err
		}
		return writeText(h.arg(0), compactJSON(jsv.O("operation_id", "op-claim-1", "expected_version", float64(1),
			"actor", jsv.O("agent_id", "builder", "principal_id", "owner"), "base_revision", head))+"\n")
	})
	// negative:observation FILE writes a minimal task observation for
	// demo-task at its current version, timed with a one-digit fraction (an
	// ISO variant, row P10).
	register("negative:observation", func(h *hctx) error {
		item, err := readObject(".ai-org/work-items/demo-task.json")
		if err != nil {
			return err
		}
		return writeText(h.arg(0), compactJSON(jsv.O("schema_version", "workkeel.task-observation/v1", "task_id", "demo-task",
			"task_version", item.Get("version"), "actor", jsv.O("agent_id", "builder", "principal_id", "owner"), "candidate_revision", nil,
			"observed_at", "2026-01-01T00:00:00.1Z", "source", "fixture", "sample_kind", "fixture", "comparison_group", nil,
			"checks", []jsv.Value{}, "links", jsv.O("conversation", nil, "pull_request", nil), "note", "Observed.")))
	})
}
