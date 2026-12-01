package main

import (
	"os"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Helpers of contract-writes.txtar (pin-lock is shared).

func init() {
	// writes:edit FILE LINE appends LINE and a newline to FILE.
	register("writes:edit", "edit.mjs", func(h *hctx) error {
		f, err := os.OpenFile(h.arg(0), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666)
		if err != nil {
			return err
		}
		if _, err := f.WriteString(h.arg(1) + "\n"); err != nil {
			_ = f.Close()
			return err
		}
		return f.Close()
	})
	// writes:review-report ID FILE JUDGMENT writes the reviewer's report for
	// the candidate at HEAD.
	register("writes:review-report", "review-report.mjs", func(h *hctx) error {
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
			"schema_version", "workkeel.review-report/v1", "task_id", arg(0), "stage", "review", "revision", revision,
			"judgment", arg(2), "reviewer", jsv.O("agent_id", "reviewer", "principal_id", "owner"),
			"summary", "Checked the candidate.")))
	})
}
