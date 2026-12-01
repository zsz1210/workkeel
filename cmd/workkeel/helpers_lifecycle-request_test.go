package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Helpers of contract-lifecycle-request.txtar (field, tree, wait-file,
// lock-path, clean, rehash, whole, hold, write, raw and pin-lock are shared).

func init() {
	record := func(id string) (*jsv.Object, error) { return readObject(".ai-org/work-items/" + id + ".json") }
	versionRe := regexp.MustCompile(`"@VERSION:([^@]+)@"`)
	claimRe := regexp.MustCompile(`@CLAIM:([^@]+)@`)
	// replaceFunc is String.prototype.replace with a global regular
	// expression and a function that may fail.
	replaceFunc := func(re *regexp.Regexp, text string, fn func(id string) (string, error)) (string, error) {
		var failed error
		out := re.ReplaceAllStringFunc(text, func(m string) string {
			if failed != nil {
				return m
			}
			v, err := fn(re.FindStringSubmatch(m)[1])
			failed = err
			return v
		})
		return out, failed
	}

	// req FILE JSON: writes JSON to FILE, "@HEAD@" being Git HEAD, "@BASE@"
	// $BASE, "@VERSION:id@" (with its quotes) the task's version and
	// "@CLAIM:id@" its claim ID.
	register("lifecycle-request:req", "req.mjs", func(h *hctx) error {
		text := h.arg(1)
		if strings.Contains(text, "@HEAD@") {
			head, err := gitOutput("rev-parse", "HEAD")
			if err != nil {
				return err
			}
			text = strings.ReplaceAll(text, "@HEAD@", head)
		}
		base, ok := os.LookupEnv("BASE")
		if !ok {
			base = "undefined"
		}
		text = strings.ReplaceAll(text, "@BASE@", base)
		text, err := replaceFunc(versionRe, text, func(id string) (string, error) {
			item, err := record(id)
			if err != nil {
				return "", err
			}
			return jsString(item.Get("version")), nil
		})
		if err != nil {
			return err
		}
		text, err = replaceFunc(claimRe, text, func(id string) (string, error) {
			item, err := record(id)
			if err != nil {
				return "", err
			}
			claim := objectAt(item, "claim")
			if claim == nil {
				return "", errNotObject("claim")
			}
			return jsString(claim.Get("id")), nil
		})
		if err != nil {
			return err
		}
		return writeText(h.arg(0), text)
	})

	// set-field ID PATH JSON: sets the dotted PATH of task ID's record to
	// JSON and recomputes the last event's record digest and hash.
	register("lifecycle-request:set-field", "set-field.mjs", func(h *hctx) error {
		file := ".ai-org/work-items/" + h.arg(0) + ".json"
		item, err := readObject(file)
		if err != nil {
			return err
		}
		value, err := parseJSON(h.arg(2))
		if err != nil {
			return err
		}
		keys := strings.Split(h.arg(1), ".")
		var at jsv.Value = item
		for _, key := range keys[:len(keys)-1] {
			if at, err = lifecycleRequestChild(at, key); err != nil {
				return err
			}
		}
		if err := lifecycleRequestSet(at, keys[len(keys)-1], value); err != nil {
			return err
		}
		history, ok := arrayAt(item, "history")
		if !ok || len(history) == 0 {
			return errNotArray("history")
		}
		body := item.Clone()
		body.Delete("history")
		last := jsv.Obj(history[len(history)-1])
		if last == nil {
			return errNotObject("history.at(-1)")
		}
		last = last.Clone()
		last.Delete("hash")
		last.Set("record_sha256", sha256Hex([]byte(formatJSON(body))))
		last.Set("hash", sha256Hex([]byte(formatJSON(last))))
		history[len(history)-1] = last
		return writeText(file, formatJSON(item))
	})

	// field-of ID FIELD: prints field FIELD of task ID's record as JSON.
	register("lifecycle-request:field-of", "field-of.mjs", func(h *hctx) error {
		item, err := record(h.arg(0))
		if err != nil {
			return err
		}
		v := item.Get(h.arg(1))
		text := "undefined"
		if !jsv.IsUndefined(v) {
			text = prettyJSON(v)
		}
		_, err = fmt.Fprint(h.stdout, text+"\n")
		return err
	})

	// many-commits N: makes N commits under lib/.
	register("lifecycle-request:many-commits", "many-commits.mjs", func(h *hctx) error {
		n, err := strconv.Atoi(h.arg(0))
		if err != nil {
			return err
		}
		for i := 0; i < n; i++ {
			if err := writeText("lib/many.js", fmt.Sprintf("export const n = %d;\n", i)); err != nil {
				return err
			}
			if err := git("add", "lib"); err != nil {
				return err
			}
			if err := git("commit", "-q", "-m", fmt.Sprintf("many %d", i)); err != nil {
				return err
			}
		}
		return nil
	})

	// chain add|remove ID: adds or removes a leftover 2.x review recovery
	// chain for the task's delivery.
	register("lifecycle-request:chain", "chain.mjs", func(h *hctx) error {
		item, err := record(h.arg(1))
		if err != nil {
			return err
		}
		delivery := objectAt(item, "delivery")
		if delivery == nil {
			return errNotObject("delivery")
		}
		dir := ".ai-org/review-recovery/" + h.arg(1) + "/" + jsString(delivery.Get("claim_id"))
		if err := os.RemoveAll(".ai-org/review-recovery"); err != nil {
			return err
		}
		if h.arg(0) != "add" {
			return nil
		}
		if err := os.MkdirAll(dir, 0o777); err != nil {
			return err
		}
		return writeText(dir+"/attempt-001.json", compactJSON(jsv.O("value", jsv.O("note", "kept as is"), "sha256", strings.Repeat("0", 64))))
	})

	// leftover DIR NAMES...: plants what a crash before the rename leaves
	// next to each name in DIR.
	register("lifecycle-request:leftover", "leftover.mjs", func(h *hctx) error {
		dir := h.arg(0)
		for i, name := range h.args[1:] {
			units := utf16.Encode([]rune(prettyJSON(jsv.O("schema_version", "partial", "name", name))))
			if len(units) > 20 {
				units = units[:20]
			}
			part := string(utf16.Decode(units))
			n := strconv.Itoa(i + 1)
			for _, f := range []string{".workkeel-tmp-4242-" + lifecycleRequestPad(n, 10), ".workkeel-durable-4242-" + lifecycleRequestPad(n, 16)} {
				if err := os.WriteFile(filepath.Join(dir, f), []byte(part), 0o600); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// lifecycleRequestPad is s.padStart(n, "0").
func lifecycleRequestPad(s string, n int) string {
	if len(s) >= n {
		return s
	}
	return strings.Repeat("0", n-len(s)) + s
}

// lifecycleRequestChild is at[key] for an object or an array.
func lifecycleRequestChild(at jsv.Value, key string) (jsv.Value, error) {
	if o := jsv.Obj(at); o != nil {
		return o.Get(key), nil
	}
	if a, ok := jsv.Arr(at); ok {
		i, err := strconv.Atoi(key)
		if err != nil || i < 0 || i >= len(a) {
			return jsv.Undefined, nil
		}
		return a[i], nil
	}
	return nil, fmt.Errorf("cannot read %q of %s", key, jsString(at))
}

// lifecycleRequestSet is at[key] = value for an object or an array element.
func lifecycleRequestSet(at jsv.Value, key string, value jsv.Value) error {
	if o := jsv.Obj(at); o != nil {
		o.Set(key, value)
		return nil
	}
	if a, ok := jsv.Arr(at); ok {
		i, err := strconv.Atoi(key)
		if err != nil || i < 0 || i >= len(a) {
			return fmt.Errorf("cannot set %q of an array of %d", key, len(a))
		}
		a[i] = value
		return nil
	}
	return fmt.Errorf("cannot set %q of %s", key, jsString(at))
}
