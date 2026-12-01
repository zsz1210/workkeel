package main

import "github.com/zsz1210/workkeel/internal/jsv"

// Helpers of contract.txtar (pin-lock is shared).

func init() {
	// contract:review-report FILE writes the reviewer's scored review report
	// for the delivered candidate (HEAD).
	register("contract:review-report", "review-report.mjs", func(h *hctx) error {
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
	// contract:fail-report ID FILE NOTE writes the reviewer's failing scored
	// review report for task ID with the finding NOTE.
	register("contract:fail-report", "fail-report.mjs", func(h *hctx) error {
		revision, err := gitOutput("rev-parse", "HEAD")
		if err != nil {
			return err
		}
		arg := func(i int) jsv.Value {
			if h.hasArg(i) {
				return h.arg(i)
			}
			return jsv.Undefined
		}
		return writeText(h.arg(1), formatJSON(jsv.O(
			"schema_version", "workkeel.review-report/v1", "task_id", arg(0), "revision", revision, "judgment", "fail",
			"reviewer", jsv.O("agent_id", "reviewer", "principal_id", "owner"),
			"score", jsv.O("model", "fixture-model", "reasoning_effort", "medium",
				"findings", jsv.A(jsv.O("level", "P2", "note", arg(2)), jsv.O("level", "P3", "note", "Wording")),
				"external_score", jsv.O("reviewer_model", "fixture-model", "rubric", "code",
					"scores", jsv.O("requirements", 3, "correctness", 2, "tests", 2, "maintainability", 4))))))
	})
}
