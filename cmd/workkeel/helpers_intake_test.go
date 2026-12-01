package main

import (
	"github.com/zsz1210/workkeel/internal/jsv"
)

// Helpers of contract-intake.txtar (field, quote-requirements, write, raw
// and bom are shared).

func init() {
	// intake:make-requirements SRC OUT writes a requirements bundle to OUT
	// that quotes the file SRC.
	register("intake:make-requirements", "make-requirements.mjs", func(h *hctx) error {
		src := h.arg(0)
		sum, err := fileSHA256(src)
		if err != nil {
			return err
		}
		doc := jsv.O("schema_version", "workkeel.requirements/v1", "id", "guide-doc", "requirements", jsv.A(
			jsv.O("id", "R1", "criterion", "The guide exists", "paths", jsv.A("docs"),
				"sources", jsv.A(jsv.O("path", src, "sha256", sum, "quote", "The guide must exist")), "superseded_by", nil, "visual", false),
			jsv.O("id", "R0", "criterion", "An old guide rule", "paths", jsv.A("docs"),
				"sources", jsv.A(jsv.O("path", src, "sha256", sum, "quote", "guide")), "superseded_by", "R1", "visual", false)))
		return writeText(h.arg(1), formatJSON(doc))
	})
	// intake:set-field FILE FIELD JSON sets the top-level FIELD of the JSON
	// file FILE to JSON.
	register("intake:set-field", "set-field.mjs", func(h *hctx) error {
		doc, err := readObject(h.arg(0))
		if err != nil {
			return err
		}
		value, err := parseJSON(h.arg(2))
		if err != nil {
			return err
		}
		doc.Set(h.arg(1), value)
		return writeText(h.arg(0), formatJSON(doc))
	})
}
