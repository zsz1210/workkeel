package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Helpers of contract-evidence-check.txtar (tree, write, raw, pin-lock and
// big are shared).

func init() {
	// base is the default report; candidate_revision is $HEAD (left out when
	// HEAD is unset, as JSON.stringify drops undefined).
	base := func() *jsv.Object {
		o := jsv.O("schema_version", "workkeel.completion-evidence/v1", "ui_mode", "not-applicable")
		if head, ok := os.LookupEnv("HEAD"); ok {
			o.Set("candidate_revision", head)
		} else {
			o.Set("candidate_revision", jsv.Undefined)
		}
		o.Set("requirements", []jsv.Value{})
		o.Set("self_reviews", []jsv.Value{})
		o.Set("open_findings", []jsv.Value{})
		return o
	}
	marker := regexp.MustCompile(`"@([^"@]+)@"`)

	// report FILE JSON: writes a completion evidence report to FILE, the
	// defaults overlaid with JSON, where "@HEAD@" is $HEAD and "@path@" the
	// SHA-256 of that file (an upper-case name gives an upper-case digest). The
	// file is opened as named, or lower-cased when no file has that name, so a
	// case-sensitive file system reads the same file as macOS.
	register("evidence-check:report", func(h *hctx) error {
		var failed error
		text := marker.ReplaceAllStringFunc(h.arg(1), func(m string) string {
			if failed != nil {
				return m
			}
			name := marker.FindStringSubmatch(m)[1]
			if name == "HEAD" {
				head, ok := os.LookupEnv("HEAD")
				if !ok {
					return "undefined"
				}
				return jsv.QuoteString(head)
			}
			lower := jsv.ToLower(name)
			sum, err := fileSHA256(name)
			if errors.Is(err, fs.ErrNotExist) {
				sum, err = fileSHA256(lower)
			}
			if err != nil {
				failed = err
				return m
			}
			if name != lower {
				sum = strings.ToUpper(sum)
			}
			return jsv.QuoteString(sum)
		})
		if failed != nil {
			return failed
		}
		over, err := parseJSON(text)
		if err != nil {
			return err
		}
		report := base()
		switch o := over.(type) {
		case *jsv.Object:
			report = mergeObject(report, o)
		case nil, bool, float64:
		default:
			return fmt.Errorf("cannot spread %s", compactJSON(over))
		}
		return writeText(h.arg(0), compactJSON(report))
	})

	// sized FILE FIELD N: writes a report with N entries in FIELD
	// ("evidence" sizes one requirement's evidence list).
	register("evidence-check:sized", func(h *hctx) error {
		n, err := strconv.Atoi(h.arg(2))
		if err != nil {
			return err
		}
		report := base()
		field := h.arg(1)
		if field == "evidence" {
			evidence := make([]jsv.Value, n)
			for i := range evidence {
				evidence[i] = jsv.O("path", "docs/guide.md", "sha256", strings.Repeat("0", 64))
			}
			report.Set("requirements", jsv.A(jsv.O("criterion", "The guide exists", "observation", "x", "status", "pass", "evidence", evidence)))
		} else {
			items := make([]jsv.Value, n)
			for i := range items {
				if field == "open_findings" {
					items[i] = fmt.Sprintf("f%d", i)
				} else {
					items[i] = jsv.NewObject()
				}
			}
			report.Set(field, items)
		}
		return writeText(h.arg(0), compactJSON(report))
	})

	// png FILE [text]: writes a small PNG file to FILE, or text bytes.
	register("evidence-check:png", func(h *hctx) error {
		data := "\x89PNG\r\n\x1a\n\x00\x00\x00\x00"
		if h.arg(1) == "text" {
			data = "not a png"
		}
		return writeText(h.arg(0), data)
	})
}
