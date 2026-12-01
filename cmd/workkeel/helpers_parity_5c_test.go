package main

import (
	"crypto/sha256"
	hexenc "encoding/hex"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Helpers of contract-parity-5c.txtar (tree, write, field and rehash are
// shared).

// parity5cTask reads task id's record; a field nested deeper than
// jsv.MaxDepth (deep.mjs's "deep") is read as a *jsv.Deep and must not be
// stringified.
func parity5cTask(id string) (*jsv.Object, error) {
	text, err := readText(".ai-org/work-items/" + id + ".json")
	if err != nil {
		return nil, err
	}
	v, err := jsv.ParseNested(text)
	if err != nil {
		return nil, fmt.Errorf("JSON.parse %s: %w", id, err)
	}
	o := jsv.Obj(v)
	if o == nil {
		return nil, errNotObject(id)
	}
	return o, nil
}

var (
	parity5cVersion = regexp.MustCompile(`"@VERSION:([^@]+)@"`)
	parity5cClaim   = regexp.MustCompile(`@CLAIM:([^@]+)@`)
)

// parity5cPlaceholders replaces "@HEAD@" with Git HEAD, "@VERSION:id@"
// (quotes included) with task id's version and @CLAIM:id@ with its claim ID.
func parity5cPlaceholders(text string) (string, error) {
	var failed error
	if strings.Contains(text, "@HEAD@") {
		head, err := gitOutput("rev-parse", "HEAD")
		if err != nil {
			return "", err
		}
		text = strings.ReplaceAll(text, "@HEAD@", head)
	}
	text = parity5cVersion.ReplaceAllStringFunc(text, func(m string) string {
		t, err := parity5cTask(parity5cVersion.FindStringSubmatch(m)[1])
		if err != nil {
			failed = err
			return m
		}
		return jsString(t.Get("version"))
	})
	text = parity5cClaim.ReplaceAllStringFunc(text, func(m string) string {
		t, err := parity5cTask(parity5cClaim.FindStringSubmatch(m)[1])
		if err != nil {
			failed = err
			return m
		}
		claim := objectAt(t, "claim")
		if claim == nil {
			failed = errNotObject("claim")
			return m
		}
		return jsString(claim.Get("id"))
	})
	return text, failed
}

// parity5cDigest is sha256 of JSON.stringify(v, null, 2) + "\n".
func parity5cDigest(v jsv.Value) string { return sha256Hex([]byte(formatJSON(v))) }

// parity5cRehash sets the last event's record digest over item without
// history, then its hash over the event, and writes item to file.
func parity5cRehash(file string, item *jsv.Object, recordDigest func(body *jsv.Object) string) error {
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
	last.Set("record_sha256", recordDigest(body))
	last.Set("hash", parity5cDigest(last))
	history[len(history)-1] = last
	return writeText(file, formatJSON(item))
}

// parity5cGet is parent[key] for an object or array.
func parity5cGet(parent jsv.Value, key string) jsv.Value {
	if a, ok := jsv.Arr(parent); ok {
		if i, err := strconv.Atoi(key); err == nil && i >= 0 && i < len(a) && strconv.Itoa(i) == key {
			return a[i]
		}
		return jsv.Undefined
	}
	return jsv.Get(parent, key)
}

// parity5cSet is parent[key] = v for an object or an array element.
func parity5cSet(parent jsv.Value, key string, v jsv.Value) error {
	if a, ok := jsv.Arr(parent); ok {
		i, err := strconv.Atoi(key)
		if err != nil || i < 0 || i >= len(a) || strconv.Itoa(i) != key {
			return fmt.Errorf("cannot set %s on an array", key)
		}
		a[i] = v
		return nil
	}
	o := jsv.Obj(parent)
	if o == nil {
		return fmt.Errorf("cannot set %s on a non-object", key)
	}
	o.Set(key, v)
	return nil
}

func init() {
	// parity-5c:brief FILE JSON writes a valid task brief with the top-level
	// fields of JSON replaced; JSON's text is written as given.
	register("parity-5c:brief", "brief.mjs", func(h *hctx) error {
		base := jsv.O(
			"schema_version", "workkeel.task-brief/v1", "id", "brief-task", "goal", "Write the guide",
			"actor", jsv.O("agent_id", "builder", "principal_id", "owner"), "acceptance", jsv.A("The guide exists"),
			"environment", jsv.O("cwd", ".", "read_paths", jsv.A("."), "write_paths", jsv.A("docs"), "tools", jsv.A(), "resources", jsv.A(),
				"network", jsv.O("mode", "none", "hosts", jsv.A()), "external_actions", jsv.A(),
				"data", jsv.O("classification", "internal", "model_access", "none", "policy_refs", jsv.A())),
			"authorization", jsv.O("approved_by", "owner", "approval_ref", nil, "operations", jsv.A("read", "write"), "expires_at", nil))
		trimmed := jsv.Trim(h.arg(1))
		extra := trimmed[1 : len(trimmed)-1]
		overV, err := parseJSON(h.arg(1))
		if err != nil {
			return err
		}
		over := jsv.Obj(overV)
		kept := jsv.NewObject()
		for _, k := range base.Keys() {
			if !over.Has(k) {
				kept.Set(k, base.Get(k))
			}
		}
		text := compactJSON(kept)
		return writeText(h.arg(0), text[:len(text)-1]+","+extra+"}")
	})
	// parity-5c:req FILE JSON writes JSON to FILE with its placeholders
	// replaced.
	register("parity-5c:req", "req.mjs", func(h *hctx) error {
		text, err := parity5cPlaceholders(h.arg(1))
		if err != nil {
			return err
		}
		return writeText(h.arg(0), text)
	})
	// parity-5c:set-field ID PATH JSON sets the dotted PATH of task ID's
	// record to JSON and rehashes the record.
	register("parity-5c:set-field", "set-field.mjs", func(h *hctx) error {
		file := ".ai-org/work-items/" + h.arg(0) + ".json"
		item, err := readObject(file)
		if err != nil {
			return err
		}
		keys := strings.Split(h.arg(1), ".")
		var at jsv.Value = item
		for _, key := range keys[:len(keys)-1] {
			at = parity5cGet(at, key)
		}
		value, err := parseJSON(h.arg(2))
		if err != nil {
			return err
		}
		if err := parity5cSet(at, keys[len(keys)-1], value); err != nil {
			return err
		}
		return parity5cRehash(file, item, func(body *jsv.Object) string { return parity5cDigest(body) })
	})
	// parity-5c:contract ID JSON merges JSON into task ID's contract and
	// updates contract_sha256 and the record hashes.
	register("parity-5c:contract", "contract.mjs", func(h *hctx) error {
		file := ".ai-org/work-items/" + h.arg(0) + ".json"
		item, err := readObject(file)
		if err != nil {
			return err
		}
		over, err := parseJSON(h.arg(1))
		if err != nil {
			return err
		}
		contract := objectAt(item, "contract")
		if contract == nil {
			contract = jsv.NewObject()
		}
		contract = mergeObject(contract, jsv.Obj(over))
		item.Set("contract", contract)
		item.Set("contract_sha256", parity5cDigest(contract))
		return parity5cRehash(file, item, func(body *jsv.Object) string { return parity5cDigest(body) })
	})
	// parity-5c:deep MODE NAME DEPTH [JSON] adds a field "deep" holding DEPTH
	// nested arrays to a task record (record ID DEPTH), a host usage
	// measurement of task ID's claim (measurement ID DEPTH) or a request
	// (request FILE DEPTH JSON). Digests stream the pretty deep value without
	// building it, as the Node helper does.
	register("parity-5c:deep", "deep.mjs", func(h *hctx) error {
		mode, name := h.arg(0), h.arg(1)
		depth, err := strconv.Atoi(h.arg(2))
		if err != nil {
			return err
		}
		const mark = `"@DEEP@"`
		compact := strings.Repeat("[", depth) + strings.Repeat("]", depth)
		withDeep := func(v *jsv.Object) *jsv.Object {
			c := v.Clone()
			c.Set("deep", "@DEEP@")
			return c
		}
		digest := func(value *jsv.Object) string {
			if depth == 0 {
				return parity5cDigest(value)
			}
			text := formatJSON(withDeep(value))
			at := strings.Index(text, mark)
			sum := sha256.New()
			sum.Write([]byte(text[:at]))
			for i := 0; i < depth-1; i++ {
				sum.Write([]byte("[\n" + strings.Repeat("  ", i+2)))
			}
			sum.Write([]byte("[]"))
			for i := depth - 2; i >= 0; i-- {
				sum.Write([]byte("\n" + strings.Repeat("  ", i+1) + "]"))
			}
			sum.Write([]byte(text[at+len(mark):]))
			return hexenc.EncodeToString(sum.Sum(nil))
		}
		store := func(file string, value *jsv.Object, pretty bool) error {
			format := compactJSON
			if pretty {
				format = prettyJSON
			}
			var text string
			if depth != 0 {
				text = strings.Replace(format(withDeep(value)), mark, compact, 1)
			} else {
				text = format(value)
			}
			if pretty {
				text += "\n"
			}
			return writeText(file, text)
		}
		readTask := parity5cTask
		switch mode {
		case "record":
			file := ".ai-org/work-items/" + name + ".json"
			item, err := readTask(name)
			if err != nil {
				return err
			}
			item = item.Clone()
			item.Delete("deep")
			history, ok := arrayAt(item, "history")
			if !ok || len(history) == 0 {
				return errNotArray("history")
			}
			body := item.Clone()
			body.Delete("history")
			last := jsv.Obj(history[len(history)-1]).Clone()
			last.Delete("hash")
			last.Set("record_sha256", digest(body))
			last.Set("hash", parity5cDigest(last))
			history[len(history)-1] = last
			out := body.Clone()
			out.Set("history", history)
			return store(file, out, true)
		case "measurement":
			const root = ".ai-org/host-usage"
			t, err := readTask(name)
			if err != nil {
				return err
			}
			history, ok := arrayAt(t, "history")
			if !ok || len(history) == 0 {
				return errNotArray("history")
			}
			claim := jsv.Obj(history[len(history)-1])
			claimAtText, _ := jsv.Str(claim.Get("at"))
			claimAt, err := time.Parse(time.RFC3339Nano, claimAtText)
			if err != nil {
				return err
			}
			at := func(ms int) string {
				return claimAt.Add(time.Duration(ms) * time.Millisecond).UTC().Format("2006-01-02T15:04:05.000Z")
			}
			b := jsv.O("schema_version", "workkeel.host-usage/v1", "binding_id", "binding", "task_id", t.Get("id"), "contract_sha256", t.Get("contract_sha256"),
				"actor", jsv.O("agent_id", "builder", "principal_id", "owner"), "claim_id", objectAt(t, "claim").Get("id"), "claim_at", claim.Get("at"),
				"task_version", t.Get("version"), "task_hash", claim.Get("hash"),
				"created_at", at(1), "source", jsv.O("kind", "host-report", "thread_id", "thread-binding", "turn_id", "run"), "capture_turn_from_start", false,
				"sample_kind", "fixture", "status", "active",
				"usage", jsv.O("input_tokens", float64(7), "cached_input_tokens", nil, "cache_write_input_tokens", nil, "output_tokens", float64(3),
					"reasoning_output_tokens", nil, "total_tokens", nil),
				"assigned_responses", float64(1), "unassigned_responses", float64(0), "responses", jsv.A(),
				"reports", jsv.A(jsv.O("id", "report-1", "digest", strings.Repeat("a", 64))),
				"last_cumulative", nil, "last_ordinal", nil, "checkpoint", nil, "tool", "node", "provider", "local", "model", "m1", "reasoning", "high",
				"observed_at", at(10), "collected_at", at(11), "turn_started_at", nil, "turn_ended_at", nil, "turn_terminal", nil, "turn_duration_ms", nil,
				"execution_duration_ms", float64(5), "execution_intervals", jsv.A(jsv.O("started_at", at(2), "completed_at", at(7))), "error_code", nil,
				"model_mixed", false, "reasoning_mixed", false, "collection_closed", false, "activity_reports", jsv.A(), "activity_kind", nil,
				"source_status", "reporter-observed")
			if err := removeTree(root); err != nil && !os.IsNotExist(err) {
				return err
			}
			if err := os.MkdirAll(root+"/binding", 0o777); err != nil {
				return err
			}
			if err := writeText(root+"/.gitignore", "*\n"); err != nil {
				return err
			}
			if err := writeText(root+"/binding/binding.json", compactJSON(jsv.O("value", b, "sha256", parity5cDigest(b)))); err != nil {
				return err
			}
			p := jsv.O("binding_sha256", parity5cDigest(b), "measurement", jsv.O("task_id", b.Get("task_id"), "run_id", "binding"))
			sum := digest(p)
			var value string
			if depth != 0 {
				value = strings.Replace(compactJSON(withDeep(p)), mark, compact, 1)
			} else {
				value = compactJSON(p)
			}
			return writeText(root+"/binding/measurement.json", `{"value":`+value+`,"sha256":"`+sum+`"}`)
		case "request":
			text, err := parity5cPlaceholders(h.arg(3))
			if err != nil {
				return err
			}
			v, err := parseJSON(text)
			if err != nil {
				return err
			}
			o := jsv.Obj(v)
			if o == nil {
				return errNotObject("request")
			}
			return store(name, o, false)
		}
		return nil
	})
}
