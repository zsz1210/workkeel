package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Helpers of contract-material.txtar.

func init() {
	// material:make-requirements SRC OUT writes a requirements bundle to OUT
	// that quotes the file SRC.
	register("material:make-requirements", "make-requirements.mjs", func(h *hctx) error {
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
	// material:request FILE JSON writes JSON to FILE, each @NAME@ replaced
	// with $NAME.
	register("material:request", "request.mjs", func(h *hctx) error {
		return writeText(h.arg(0), envReplace(h.arg(1)))
	})
	// material:sized FILE instruction TEXT N | FILE materials N writes an
	// initial request with an instruction of TEXT repeated N times, or N
	// materials.
	register("material:sized", "sized.mjs", func(h *hctx) error {
		request := jsv.O("kind", "initial", "instruction", "x", "write_paths", jsv.A(), "materials", jsv.A())
		if h.arg(1) == "instruction" {
			n, err := materialCount(h.arg(3))
			if err != nil {
				return err
			}
			request.Set("instruction", strings.Repeat(h.arg(2), n))
		} else {
			n, err := materialCount(h.arg(2))
			if err != nil {
				return err
			}
			materials := make([]jsv.Value, n)
			for i := range materials {
				materials[i] = jsv.O("path", "docs/guide.md", "use", "reference", "purpose", "x")
			}
			request.Set("materials", materials)
		}
		return writeText(h.arg(0), compactJSON(request))
	})
}

// materialCount is Number(text) for the counts the script passes: a
// non-negative integer.
func materialCount(text string) (int, error) {
	n, err := strconv.Atoi(text)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("bad count %q", text)
	}
	return n, nil
}
