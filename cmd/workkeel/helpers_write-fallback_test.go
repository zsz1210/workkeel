package main

import (
	"os"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Helpers of contract-write-fallback.txtar.

func init() {
	// write-fallback:bundle SOURCE FILE writes a decision source bundle
	// quoting SOURCE; its one requirement is about a path outside the tasks'
	// write roots.
	register("write-fallback:bundle", "bundle.mjs", func(h *hctx) error {
		source := h.arg(0)
		sum, err := fileSHA256(source)
		if err != nil {
			return err
		}
		return writeText(h.arg(1), formatJSON(jsv.O("schema_version", "workkeel.requirements/v1", "id", "decisions",
			"requirements", jsv.A(jsv.O("id", "settings-layout", "criterion", "The settings page keeps its layout", "paths", jsv.A("settings"),
				"sources", jsv.A(jsv.O("path", source, "sha256", sum, "quote", "keeps its current layout")),
				"superseded_by", nil, "visual", false)))))
	})
	// write-fallback:claim-request ID FILE writes a claim request at HEAD to
	// FILE.
	register("write-fallback:claim-request", "claim-request.mjs", func(h *hctx) error {
		base, err := gitOutput("rev-parse", "HEAD")
		if err != nil {
			return err
		}
		return writeText(h.arg(1), compactJSON(jsv.O("operation_id", "op-claim-1", "expected_version", 1,
			"actor", jsv.O("agent_id", "builder", "principal_id", "owner"), "base_revision", base))+"\n")
	})
	// write-fallback:recovery-dir ID creates the (empty) review recovery chain
	// directory for task ID's delivery.
	register("write-fallback:recovery-dir", "recovery-dir.mjs", func(h *hctx) error {
		item, err := readObject(".ai-org/work-items/" + h.arg(0) + ".json")
		if err != nil {
			return err
		}
		delivery := objectAt(item, "delivery")
		if delivery == nil {
			return errNotObject("delivery")
		}
		return os.MkdirAll(".ai-org/review-recovery/"+jsString(item.Get("id"))+"/"+jsString(delivery.Get("claim_id")), 0o777)
	})
}
