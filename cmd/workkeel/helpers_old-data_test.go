package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Helpers of contract-old-data.txtar.

func init() {
	// without is JSON.stringify(v, (key, value) => keys.includes(key) ?
	// undefined : value): every property with one of the names is dropped,
	// at any depth.
	var without func(v jsv.Value, keys ...string) jsv.Value
	without = func(v jsv.Value, keys ...string) jsv.Value {
		switch x := v.(type) {
		case *jsv.Object:
			out := jsv.NewObject()
			for _, k := range x.Keys() {
				drop := false
				for _, d := range keys {
					drop = drop || k == d
				}
				if !drop {
					out.Set(k, without(x.Get(k), keys...))
				}
			}
			return out
		case []jsv.Value:
			out := make([]jsv.Value, len(x))
			for i, e := range x {
				out[i] = without(e, keys...)
			}
			return out
		}
		return v
	}
	// executionDigest is src/workkeel-execution-policy.mjs executionDigest:
	// the SHA-256 of formatJson(value).
	executionDigest := func(v jsv.Value) string { return sha256Hex([]byte(formatJSON(v))) }

	// old-data:same A B exits 1 unless the JSON documents A and B are equal,
	// key order included, once every read_at and as_of value is removed.
	register("old-data:same", "same.mjs", func(h *hctx) error {
		read := func(file string) (string, error) {
			v, err := readJSON(file)
			if err != nil {
				return "", err
			}
			return compactJSON(without(v, "read_at", "as_of")), nil
		}
		a, err := read(h.arg(0))
		if err != nil {
			return err
		}
		b, err := read(h.arg(1))
		if err != nil {
			return err
		}
		if a != b {
			_, _ = fmt.Fprintf(h.stderr, "%s and %s differ\n", h.arg(0), h.arg(1))
			h.code = 1
		}
		return nil
	})
	// old-data:timeline NODE GO compares Node's task summary with Go's and
	// prints the reason, outcome and reason_source of each timeline event,
	// Node's then Go's.
	register("old-data:timeline", "timeline.mjs", func(h *hctx) error {
		read := func(file string) (jsv.Value, error) {
			text, err := readText(file)
			if err != nil {
				return nil, err
			}
			return parseJSON(oldDataQuotePlaceholders(text))
		}
		node, err := read(h.arg(0))
		if err != nil {
			return err
		}
		goV, err := read(h.arg(1))
		if err != nil {
			return err
		}
		text := func(v jsv.Value) string { return compactJSON(without(v, "as_of")) }
		rest := func(v jsv.Value, drop ...string) string {
			o := jsv.Obj(v)
			if o == nil {
				return text(jsv.NewObject())
			}
			c := o.Clone()
			for _, d := range drop {
				c.Delete(d)
			}
			return text(c)
		}
		fail := func(message string) error {
			_, _ = fmt.Fprintln(h.stderr, message)
			h.code = 1
			return nil
		}
		if rest(node, "timeline") != rest(goV, "timeline") {
			return fail("the summaries differ outside the timeline")
		}
		nt, ok := jsv.Arr(jsv.Get(node, "timeline"))
		if !ok {
			return errNotArray("timeline")
		}
		gt, ok := jsv.Arr(jsv.Get(goV, "timeline"))
		if !ok {
			return errNotArray("timeline")
		}
		if len(nt) != len(gt) {
			return fail("the timelines differ in length")
		}
		show := func(e jsv.Value) string {
			parts := make([]string, 3)
			for i, k := range []string{"reason", "outcome", "reason_source"} {
				if v := jsv.Get(e, k); !jsv.IsUndefined(v) {
					parts[i] = compactJSON(v)
				}
			}
			return strings.Join(parts, " ")
		}
		lines := make([]string, len(nt))
		for i, n := range nt {
			g := gt[i]
			if rest(n, "reason", "outcome", "reason_source") != rest(g, "reason", "outcome", "reason_source") {
				return fail(fmt.Sprintf("timeline event %d differs outside reason, outcome and reason_source", i))
			}
			lines[i] = fmt.Sprintf("%s: node %s | go %s", jsString(jsv.Get(n, "action")), show(n), show(g))
		}
		_, err = fmt.Fprint(h.stdout, strings.Join(lines, "\n")+"\n")
		return err
	})
	// old-data:old-history ID [recover] rewrites task ID as an older or
	// integration-form record reads it, and with "recover" copies each such
	// event's saved CLI request to .ai-org/artifacts/ID/ACTION-N.json.
	register("old-data:old-history", "old-history.mjs", func(h *hctx) error {
		id := h.arg(0)
		file := ".ai-org/work-items/" + id + ".json"
		task, err := readObject(file)
		if err != nil {
			return err
		}
		history, ok := arrayAt(task, "history")
		if !ok {
			return errNotArray("history")
		}
		var previous jsv.Value
		for _, ev := range history {
			event := jsv.Obj(ev)
			if event == nil {
				return errNotObject("history event")
			}
			event.Delete("summary")
			event.Delete("judgment")
			event.Delete("hash")
			event.Set("previous_hash", previous)
			hash := executionDigest(event)
			event.Set("hash", hash)
			previous = hash
		}
		if err := writeText(file, formatJSON(task)); err != nil {
			return err
		}
		if h.arg(1) != "recover" {
			return nil
		}
		// new Map(history.map(e => [e.operation_id, e])): a later event wins;
		// an event without an operation ID has the key undefined.
		byOperation := map[string]*jsv.Object{}
		key := func(v jsv.Value) (string, bool) {
			if jsv.IsUndefined(v) {
				return "u", true
			}
			if s, ok := jsv.Str(v); ok {
				return "s" + s, true
			}
			return "", false
		}
		for _, ev := range history {
			event := jsv.Obj(ev)
			if k, ok := key(event.Get("operation_id")); ok {
				byOperation[k] = event
			}
		}
		var saved []string
		var walk func(dir string) error
		walk = func(dir string) error {
			entries, err := os.ReadDir(dir)
			if err != nil {
				return err
			}
			for _, e := range entries {
				p := filepath.Join(dir, e.Name())
				if e.IsDir() {
					if err := walk(p); err != nil {
						return err
					}
				} else {
					saved = append(saved, p)
				}
			}
			return nil
		}
		if err := walk(".git/workkeel/cli-operations/" + id); err != nil {
			return err
		}
		if err := os.MkdirAll(".ai-org/artifacts/"+id, 0o777); err != nil {
			return err
		}
		sortJS(saved)
		n := 0
		for _, p := range saved {
			doc, err := readJSON(p)
			if err != nil {
				return err
			}
			if jsv.IsNullish(doc) {
				return fmt.Errorf("%s: cannot read request of %s", p, compactJSON(doc))
			}
			request := jsv.Get(doc, "request")
			k, ok := key(jsv.Get(request, "operation_id"))
			if !ok {
				continue
			}
			event := byOperation[k]
			if event == nil {
				continue
			}
			action, _ := jsv.Str(event.Get("action"))
			switch action {
			case "release", "handoff", "review", "rework", "close", "cancel":
			default:
				continue
			}
			n++
			if err := writeText(fmt.Sprintf(".ai-org/artifacts/%s/%s-%d.json", id, action, n), compactJSON(request)); err != nil {
				return err
			}
		}
		return nil
	})
	// old-data:goals valid|broken ID writes a leftover Workkeel 2.x goal with
	// one completed verification operation for task ID a minute ago; "broken"
	// gives it a digest that does not match. It depends on the time.
	registerNoCross("old-data:goals", "goals.mjs", func(h *hctx) error {
		at := time.Now().Add(-time.Minute).UTC().Format("2006-01-02T15:04:05.000Z")
		goal := jsv.O("id", "leftover-goal", "operations", jsv.A(jsv.O("id", "verify-a", "at", at,
			"input", jsv.O("task_id", h.arg(1), "phase", "verification", "cycle", 0, "candidate", nil),
			"status", "completed", "result", jsv.O("checks", jsv.A(jsv.O("id", "one", "status", "fail")),
				"usage", jsv.O("input_tokens", 20, "output_tokens", 5, "cost_usd", 0)))))
		if err := os.MkdirAll(".ai-org/goals/leftover-goal", 0o777); err != nil {
			return err
		}
		if err := writeText(".ai-org/goals/.gitignore", "*\n"); err != nil {
			return err
		}
		sum := executionDigest(goal)
		if h.arg(0) == "broken" {
			sum = strings.Repeat("0", 64)
		}
		return writeText(".ai-org/goals/leftover-goal/state.json", compactJSON(jsv.O("value", goal, "sha256", sum)))
	})
	// old-data:legacy-lock LOCK writes a 0.1.0-beta.1 workkeel.lock
	// (workkeel.project/v1) with the policy of LOCK.
	register("old-data:legacy-lock", "legacy-lock.mjs", func(h *hctx) error {
		lock, err := readJSON(h.arg(0))
		if err != nil {
			return err
		}
		if jsv.IsNullish(lock) {
			return fmt.Errorf("%s: cannot read policy", h.arg(0))
		}
		return writeText("workkeel.lock", formatJSON(jsv.O("schema_version", "workkeel.project/v1",
			"cli", jsv.O("package_name", "@zsz1210/workkeel", "version", "0.1.0-beta.1"),
			"policy", jsv.Get(lock, "policy"), "legacy_manifest", nil)))
	})
}

// oldDataQuotePlaceholders is text.replace(/(?<=[:\[,]\s*)(<(?:[^<>"]|<[^<>"]*>)*>)/g, '"$1"'):
// it quotes each placeholder such as <volatile-3> that stands where a JSON
// value starts.
func oldDataQuotePlaceholders(text string) string {
	// after reports whether text[:i] ends with one of : [ , and JavaScript
	// white space after it.
	after := func(i int) bool {
		for i > 0 {
			r, size := utf8.DecodeLastRuneInString(text[:i])
			switch {
			case r == ':' || r == '[' || r == ',':
				return true
			case jsv.IsSpace(r):
				i -= size
			default:
				return false
			}
		}
		return false
	}
	// match returns the end of a placeholder starting at text[i] == '<', or -1.
	match := func(i int) int {
		j := i + 1
		for j < len(text) {
			switch text[j] {
			case '>':
				return j + 1
			case '"':
				return -1
			case '<':
				k := j + 1
				for k < len(text) && text[k] != '<' && text[k] != '>' && text[k] != '"' {
					k++
				}
				if k >= len(text) || text[k] != '>' {
					return -1
				}
				j = k + 1
			default:
				j++
			}
		}
		return -1
	}
	var b strings.Builder
	for i := 0; i < len(text); {
		if text[i] == '<' && after(i) {
			if end := match(i); end >= 0 {
				b.WriteString(`"` + text[i:end] + `"`)
				i = end
				continue
			}
		}
		b.WriteByte(text[i])
		i++
	}
	return b.String()
}
