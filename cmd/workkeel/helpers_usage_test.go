package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Helpers of contract-usage.txtar.

// usageDigest is sha256 of JSON.stringify(v, null, 2) + "\n".
func usageDigest(v jsv.Value) string { return sha256Hex([]byte(formatJSON(v))) }

// usageTask reads task id's record.
func usageTask(id string) (*jsv.Object, error) {
	return readObject(".ai-org/work-items/" + id + ".json")
}

// usageLastEvent is the record's last history event.
func usageLastEvent(t *jsv.Object) (*jsv.Object, error) {
	history, ok := arrayAt(t, "history")
	if !ok || len(history) == 0 {
		return nil, errNotArray("history")
	}
	last := jsv.Obj(history[len(history)-1])
	if last == nil {
		return nil, errNotObject("history.at(-1)")
	}
	return last, nil
}

// usageAt returns new Date(Date.parse(text) + ms).toISOString() for ms.
func usageAt(text jsv.Value) (func(ms int) string, error) {
	s, _ := jsv.Str(text)
	base, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return nil, err
	}
	return func(ms int) string {
		return base.Add(time.Duration(ms) * time.Millisecond).UTC().Format("2006-01-02T15:04:05.000Z")
	}, nil
}

// usageBinding is the 2.1.0 host usage binding the helpers write, for the
// claim t and its last event: base fields first, fields merged over them.
func usageBinding(t, claim *jsv.Object, bindingID string, actor jsv.Value, at func(int) string, fields *jsv.Object) *jsv.Object {
	b := jsv.O("schema_version", "workkeel.host-usage/v1", "binding_id", bindingID, "task_id", t.Get("id"), "contract_sha256", t.Get("contract_sha256"),
		"actor", actor, "claim_id", objectAt(t, "claim").Get("id"), "claim_at", claim.Get("at"),
		"task_version", t.Get("version"), "task_hash", claim.Get("hash"),
		"created_at", at(1), "source", jsv.O("kind", "host-report", "thread_id", "thread-"+bindingID, "turn_id", "run"), "capture_turn_from_start", false,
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
	return mergeObject(b, fields)
}

// usageCopyFile is fs.copyFileSync(src, dst), keeping the mode.
func usageCopyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if err := os.WriteFile(dst, data, info.Mode().Perm()); err != nil {
		return err
	}
	return os.Chmod(dst, info.Mode().Perm())
}

// usageWithoutReadAt is JSON.stringify(v) with every read_at property left
// out.
func usageWithoutReadAt(v jsv.Value) jsv.Value {
	switch x := v.(type) {
	case *jsv.Object:
		out := jsv.NewObject()
		for _, k := range x.Keys() {
			if k != "read_at" {
				out.Set(k, usageWithoutReadAt(x.Get(k)))
			}
		}
		return out
	case []jsv.Value:
		out := make([]jsv.Value, len(x))
		for i, e := range x {
			out[i] = usageWithoutReadAt(e)
		}
		return out
	}
	return v
}

func init() {
	// usage:same A B exits 1 unless the JSON documents A and B are equal,
	// key order included, once every read_at value is removed.
	register("usage:same", "same.mjs", func(h *hctx) error {
		read := func(file string) (string, error) {
			v, err := readJSON(file)
			if err != nil {
				return "", err
			}
			return compactJSON(usageWithoutReadAt(v)), nil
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
	// usage:ticket-task creates two tasks through intake preview and apply;
	// ticket-task pins the dispatch policy. The brief is passed in a file
	// that is removed again. The cross-check skips it: the created records
	// hold the creation time, so two runs never write the same bytes.
	registerNoCross("usage:ticket-task", "ticket-task.mjs", func(h *hctx) error {
		actor := jsv.O("agent_id", "builder", "principal_id", "owner")
		for _, task := range []struct {
			id, write string
			refs      []jsv.Value
		}{{"ticket-task", "src", jsv.A("docs/dispatch-policy.json")}, {"plain-task", "docs", jsv.A()}} {
			brief := jsv.O("schema_version", "workkeel.task-brief/v1", "id", task.id, "goal", "Synthetic dispatch", "actor", actor,
				"acceptance", jsv.A("Bound usage"),
				"environment", jsv.O("cwd", ".", "read_paths", jsv.A("."), "write_paths", jsv.A(task.write), "tools", jsv.A(), "resources", jsv.A(),
					"network", jsv.O("mode", "none", "hosts", jsv.A()), "external_actions", jsv.A(),
					"data", jsv.O("classification", "public", "model_access", "none", "policy_refs", task.refs)),
				"authorization", jsv.O("approved_by", "owner", "approval_ref", nil, "operations", jsv.A("read", "write"), "expires_at", nil))
			const file = ".wkhelper-brief.json"
			if err := writeText(file, compactJSON(brief)); err != nil {
				return err
			}
			out, err := runWorkkeel("intake", "preview", ".", "--request", file)
			if err == nil {
				var preview jsv.Value
				if preview, err = parseJSON(out); err == nil {
					fingerprint, _ := jsv.Str(jsv.Get(preview, "fingerprint"))
					_, err = runWorkkeel("intake", "apply", ".", "--request", file, "--fingerprint", fingerprint)
				}
			}
			if rmErr := os.Remove(file); err == nil {
				err = rmErr
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	// usage:ticket plain|layered writes a 2.1.0 dispatch ticket for
	// ticket-task's claim and a host-report binding that names it, and saves
	// both under $WORK/saved-ticket.
	register("usage:ticket", "ticket.mjs", func(h *hctx) error {
		layered := h.arg(0) == "layered"
		t, err := usageTask("ticket-task")
		if err != nil {
			return err
		}
		claim, err := usageLastEvent(t)
		if err != nil {
			return err
		}
		at, err := usageAt(claim.Get("at"))
		if err != nil {
			return err
		}
		policyText, err := readText("docs/dispatch-policy.json")
		if err != nil {
			return err
		}
		policy, err := parseJSON(policyText)
		if err != nil {
			return err
		}
		models, _ := jsv.Arr(jsv.Get(policy, "models"))
		capabilities := jsv.O("host", "local-host", "models", jsv.A(jsv.O("provider", "local", "model", "m1", "reasoning", jsv.A("high"))))
		const executionID, operationID = "22222222-2222-4222-8222-222222222222", "op-dispatch"
		selected := mergeObject(jsv.Obj(models[0]), jsv.O("selection_reason", "default", "classifier", nil, "policy_sha256", usageDigest(policy)))
		ticket := jsv.O("schema_version", "workkeel.dispatch-ticket/v1", "execution_id", executionID, "display_label", nil, "operation_id", operationID,
			"request_sha256", strings.Repeat("a", 64),
			"task_id", t.Get("id"), "task_version", t.Get("version"), "task_hash", claim.Get("hash"), "contract_sha256", t.Get("contract_sha256"),
			"actor", claim.Get("actor"), "claim_id", objectAt(t, "claim").Get("id"),
			"created_at", at(1), "cwd", ".", "node", jsv.O("id", "n1", "activity_kind", "implementation", "depends_on", jsv.A(),
				"read_paths", jsv.A("src"), "write_paths", jsv.A("src")), "route", jsv.NewObject(),
			"selected", selected, "requested_host", "local-host",
			"host_binding_id", nil, "policy_ref", "docs/dispatch-policy.json", "policy_file_sha256", sha256Hex([]byte(policyText)),
			"policy_parallelism", float64(1), "status", "prepared",
			"usage", jsv.O("input_tokens", nil, "output_tokens", nil, "execution_duration_ms", nil), "authority", "task-claim-only")
		if layered {
			ticket.Set("model_policy", jsv.O("id", "leftover-policy", "version", float64(1)))
			ticket.Set("model_snapshot", jsv.O("selected", jsv.O("model", "m1", "reasoning", "high", "service", nil)))
			ticket.Set("capabilities", capabilities)
			ticket.Set("capability_sha256", usageDigest(capabilities))
		}
		name := executionID + "-" + usageDigest(jsv.O("task_id", t.Get("id"), "operation_id", operationID)) + ".json"
		for _, dir := range []string{".ai-org/dispatch", ".ai-org/host-usage"} {
			if err := removeTree(dir); err != nil {
				return err
			}
		}
		if err := os.MkdirAll(".ai-org/dispatch", 0o777); err != nil {
			return err
		}
		if err := writeText(".ai-org/dispatch/"+name, compactJSON(jsv.O("value", ticket, "sha256", usageDigest(ticket)))); err != nil {
			return err
		}
		dispatch := jsv.O("execution_id", executionID, "display_label", nil, "model", "m1", "reasoning", "high", "selection_reason", "default",
			"activity_kind", "implementation", "created_at", ticket.Get("created_at"))
		if layered {
			dispatch.Set("model_snapshot", ticket.Get("model_snapshot"))
		}
		b := usageBinding(t, claim, "binding", claim.Get("actor"), at, jsv.O("dispatch", dispatch))
		const dir = ".ai-org/host-usage/binding"
		if err := os.MkdirAll(dir, 0o777); err != nil {
			return err
		}
		if err := writeText(".ai-org/host-usage/.gitignore", "*\n"); err != nil {
			return err
		}
		if err := writeText(dir+"/binding.json", compactJSON(jsv.O("value", b, "sha256", usageDigest(b)))); err != nil {
			return err
		}
		p := jsv.O("binding_sha256", usageDigest(b), "measurement", jsv.O("task_id", b.Get("task_id"), "run_id", "binding"))
		if err := writeText(dir+"/measurement.json", compactJSON(jsv.O("value", p, "sha256", usageDigest(p)))); err != nil {
			return err
		}
		saved := filepath.Join(os.Getenv("WORK"), "saved-ticket")
		if err := removeTree(saved); err != nil {
			return err
		}
		if err := os.Mkdir(saved, 0o777); err != nil {
			return err
		}
		if err := usageCopyFile(dir+"/binding.json", saved+"/binding.json"); err != nil {
			return err
		}
		return usageCopyFile(".ai-org/dispatch/"+name, saved+"/ticket.json")
	})
	// usage:review-report FILE writes the reviewer's review report for HEAD.
	register("usage:review-report", "review-report.mjs", func(h *hctx) error {
		revision, err := gitOutput("rev-parse", "HEAD")
		if err != nil {
			return err
		}
		if err := os.MkdirAll(".ai-org/artifacts/demo-task", 0o777); err != nil {
			return err
		}
		return writeText(h.arg(0), formatJSON(jsv.O("schema_version", "workkeel.review-report/v1", "task_id", "demo-task", "revision", revision,
			"judgment", "pass", "reviewer", jsv.O("agent_id", "reviewer", "principal_id", "owner"), "summary", "Meets the criterion")))
	})
	// usage:chain add|temporary|remove ID adds or removes a leftover 2.x
	// review recovery chain for task ID's delivery.
	register("usage:chain", "chain.mjs", func(h *hctx) error {
		action, id := h.arg(0), h.arg(1)
		t, err := usageTask(id)
		if err != nil {
			return err
		}
		delivery := objectAt(t, "delivery")
		if delivery == nil {
			return errNotObject("delivery")
		}
		dir := ".ai-org/review-recovery/" + id + "/" + jsString(delivery.Get("claim_id"))
		if err := removeTree(".ai-org/review-recovery"); err != nil {
			return err
		}
		switch action {
		case "add":
			if err := os.MkdirAll(dir, 0o777); err != nil {
				return err
			}
			return writeText(dir+"/attempt-001.json", compactJSON(jsv.O("value", jsv.O("note", "kept as is"), "sha256", strings.Repeat("0", 64))))
		case "temporary":
			if err := os.MkdirAll(dir, 0o777); err != nil {
				return err
			}
			return writeText(dir+"/.workkeel-durable-abc123", "")
		}
		return nil
	})
	// usage:host MODE writes leftover 2.1.0 host usage records for the
	// claimed tasks.
	register("usage:host", "host.mjs", func(h *hctx) error {
		const root = ".ai-org/host-usage"
		builder := jsv.O("agent_id", "builder", "principal_id", "owner")
		binding := func(id, bindingID string, fields *jsv.Object) (*jsv.Object, error) {
			t, err := usageTask(id)
			if err != nil {
				return nil, err
			}
			claim, err := usageLastEvent(t)
			if err != nil {
				return nil, err
			}
			at, err := usageAt(claim.Get("at"))
			if err != nil {
				return nil, err
			}
			return usageBinding(t, claim, bindingID, builder.Clone(), at, fields), nil
		}
		write := func(b *jsv.Object, projection bool) error {
			dir := root + "/" + jsString(b.Get("binding_id"))
			if err := os.MkdirAll(dir, 0o777); err != nil {
				return err
			}
			if err := writeText(dir+"/binding.json", compactJSON(jsv.O("value", b, "sha256", usageDigest(b)))); err != nil {
				return err
			}
			if projection {
				p := jsv.O("binding_sha256", usageDigest(b), "measurement", jsv.O("task_id", b.Get("task_id"), "run_id", b.Get("binding_id")))
				return writeText(dir+"/measurement.json", compactJSON(jsv.O("value", p, "sha256", usageDigest(p))))
			}
			return nil
		}
		// writeBinding is write(binding(id, bindingID, fields)).
		writeBinding := func(id, bindingID string, fields *jsv.Object) error {
			b, err := binding(id, bindingID, fields)
			if err != nil {
				return err
			}
			return write(b, true)
		}
		at := func(id string, ms int) (string, error) {
			t, err := usageTask(id)
			if err != nil {
				return "", err
			}
			claim, err := usageLastEvent(t)
			if err != nil {
				return "", err
			}
			f, err := usageAt(claim.Get("at"))
			if err != nil {
				return "", err
			}
			return f(ms), nil
		}
		if err := removeTree(root); err != nil {
			return err
		}
		mode := h.arg(0)
		if mode != "clear" {
			if err := os.MkdirAll(root, 0o777); err != nil {
				return err
			}
			if err := writeText(root+"/.gitignore", "*\n"); err != nil {
				return err
			}
		}
		zeros := strings.Repeat("0", 64)
		switch mode {
		case "normal":
			if err := writeBinding("demo-task", "binding", nil); err != nil {
				return err
			}
			if err := os.MkdirAll("../saved", 0o777); err != nil {
				return err
			}
			for _, name := range []string{"binding.json", "measurement.json"} {
				if err := usageCopyFile(root+"/binding/"+name, "../saved/"+name); err != nil {
					return err
				}
			}
		case "rollout":
			started, err := at("demo-task", 1)
			if err != nil {
				return err
			}
			return writeBinding("demo-task", "binding", jsv.O(
				"source", jsv.O("kind", "codex-rollout", "path", "/absent/rollout.jsonl", "thread_id", "thread", "turn_id", "turn"),
				"responses", jsv.A(jsv.O("key", strings.Repeat("b", 64), "digest", strings.Repeat("c", 64)),
					jsv.O("key", strings.Repeat("d", 64), "digest", strings.Repeat("c", 64))),
				"reports", jsv.A(), "assigned_responses", float64(1),
				"unassigned_responses", float64(1), "source_status", "observed", "turn_started_at", started, "turn_terminal", "completed",
				"collection_closed", true, "capture_turn_from_start", true,
				"last_cumulative", jsv.O("input_tokens", float64(30), "cached_input_tokens", float64(40), "output_tokens", float64(5),
					"reasoning_output_tokens", float64(2))))
		case "partial":
			return writeBinding("demo-task", "binding", jsv.O("usage", jsv.O("output_tokens", float64(3)), "status", "interrupted",
				"execution_duration_ms", nil, "execution_intervals", jsv.A(),
				"observed_at", nil, "tool", nil, "reasoning", nil, "activity_kind", "review", "turn_duration_ms", float64(1200)))
		case "two-runs":
			if err := writeBinding("demo-task", "binding", jsv.O("status", "completed")); err != nil {
				return err
			}
			if err := writeBinding("demo-task", "second", jsv.O("usage", jsv.O("input_tokens", float64(9007199254740990), "output_tokens", float64(1)))); err != nil {
				return err
			}
			return writeBinding("other-task", "other", nil)
		case "other-broken":
			if err := writeBinding("demo-task", "binding", nil); err != nil {
				return err
			}
			return writeBinding("other-task", "other", jsv.O("task_hash", zeros))
		case "integrity":
			if err := writeBinding("demo-task", "binding", nil); err != nil {
				return err
			}
			if err := writeBinding("other-task", "other", nil); err != nil {
				return err
			}
			file := root + "/other/binding.json"
			envelope, err := readObject(file)
			if err != nil {
				return err
			}
			envelope.Set("sha256", zeros)
			return writeText(file, compactJSON(envelope))
		case "stale-projection":
			if err := writeBinding("demo-task", "binding", nil); err != nil {
				return err
			}
			observed, err := at("demo-task", 12)
			if err != nil {
				return err
			}
			b, err := binding("demo-task", "binding", jsv.O("observed_at", observed))
			if err != nil {
				return err
			}
			return writeText(root+"/binding/binding.json", compactJSON(jsv.O("value", b, "sha256", usageDigest(b))))
		case "error-code":
			return writeBinding("demo-task", "binding", jsv.O("error_code", "host-source-symlink", "status", "error"))
		case "ignore-policy":
			if err := writeBinding("demo-task", "binding", nil); err != nil {
				return err
			}
			return writeText(root+"/.gitignore", "binding\n")
		case "stray":
			if err := writeBinding("demo-task", "binding", nil); err != nil {
				return err
			}
			return writeText(root+"/stray", "x")
		case "truncated":
			if err := writeBinding("demo-task", "binding", nil); err != nil {
				return err
			}
			return writeText(root+"/binding/binding.json", `{"value":`)
		case "dispatch":
			created, err := at("demo-task", 1)
			if err != nil {
				return err
			}
			if err := writeBinding("demo-task", "binding", jsv.O("dispatch", jsv.O("execution_id", "00000000-0000-4000-8000-000000000000",
				"display_label", nil, "model", "m1", "reasoning", "high", "selection_reason", "default", "activity_kind", "implementation",
				"created_at", created))); err != nil {
				return err
			}
			return writeBinding("other-task", "other", nil)
		}
		return nil
	})
}
