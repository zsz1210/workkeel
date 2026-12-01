package main

import "github.com/zsz1210/workkeel/internal/jsv"

// Helpers of native-reads.txtar.

func init() {
	// native-reads:review-report FILE writes the reviewer's scored review
	// report for the delivered candidate (HEAD).
	register("native-reads:review-report", "review-report.mjs", func(h *hctx) error {
		revision, err := gitOutput("rev-parse", "HEAD")
		if err != nil {
			return err
		}
		return writeText(h.arg(0), formatJSON(jsv.O(
			"schema_version", "workkeel.review-report/v1", "task_id", "demo-task", "revision", revision, "judgment", "pass",
			"reviewer", jsv.O("agent_id", "reviewer", "principal_id", "owner"),
			"score", jsv.O("model", "fixture-model", "reasoning_effort", "high", "findings", jsv.A(),
				"external_score", jsv.O("reviewer_model", "fixture-model", "rubric", "code",
					"scores", jsv.O("requirements", 5, "correctness", 4, "tests", 4, "maintainability", 5))))))
	})
}
