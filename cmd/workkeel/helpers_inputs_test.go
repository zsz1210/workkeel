package main

import (
	"fmt"
	"os"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Helpers of contract-inputs.txtar.

// inputsContract is the complete task contract the draft helper starts from.
func inputsContract(id string) *jsv.Object {
	return jsv.O(
		"schema_version", "workkeel.task-contract/v2", "id", id, "goal", "Check an input",
		"scope", jsv.O("include", jsv.A("Check an input"), "exclude", jsv.A()),
		"actor", jsv.O("agent_id", "builder", "principal_id", "owner"), "state", "intake", "dependencies", jsv.A(),
		"acceptance", jsv.O("criteria", jsv.A("The input is read"), "evidence", jsv.A()),
		"verification", jsv.O("risk_tier", "standard", "separation", "distinct-agent", "implementer", nil, "reviewer", nil, "candidate_revision", nil),
		"handoff", nil,
		"environment", jsv.O("cwd", ".", "read_paths", jsv.A("."), "write_paths", jsv.A("docs"), "tools", jsv.A(), "resources", jsv.A(),
			"network", jsv.O("mode", "none", "hosts", jsv.A()), "external_actions", jsv.A(),
			"data", jsv.O("classification", "internal", "model_access", "none", "policy_refs", jsv.A())),
		"authorization", jsv.O("approved_by", "owner", "approval_ref", nil, "operations", jsv.A("read", "write"), "expires_at", nil),
		"skills", jsv.A(),
		"execution", jsv.O("runtime", jsv.O("kind", "host-owned", "adapter_id", nil, "required_features", jsv.A()), "model_connection", jsv.O("kind", "native")),
	)
}

func init() {
	// inputs:draft ID JSON writes .workkeel/ID.json, a complete task
	// contract deeply merged with JSON, and its create request.
	register("inputs:draft", "draft.mjs", func(h *hctx) error {
		id := h.arg(0)
		over, err := parseJSON(h.arg(1))
		if err != nil {
			return err
		}
		contract := deepMerge(inputsContract(id), over)
		if err := os.MkdirAll(".workkeel", 0o777); err != nil {
			return err
		}
		if err := writeText(".workkeel/"+id+".json", prettyJSON(contract)); err != nil {
			return err
		}
		return writeText(".workkeel/"+id+"-request.json", compactJSON(jsv.O("operation_id", "create-"+id, "expected_version", float64(0),
			"actor", jsv.O("agent_id", "builder", "principal_id", "owner"))))
	})
	// inputs:obs OUT ID JSON writes an observation of task ID at its
	// current version to OUT, with JSON merged in.
	register("inputs:obs", "obs.mjs", func(h *hctx) error {
		id := h.arg(1)
		item, err := readObject(".ai-org/work-items/" + id + ".json")
		if err != nil {
			return err
		}
		over, err := parseJSON(h.arg(2))
		if err != nil {
			return err
		}
		obs := jsv.O("schema_version", "workkeel.task-observation/v1", "task_id", id,
			"task_version", item.Get("version"), "actor", jsv.O("agent_id", "builder", "principal_id", "owner"), "candidate_revision", nil,
			"observed_at", "2026-01-01T00:00:00.000Z", "source", "fixture", "sample_kind", "fixture", "comparison_group", nil,
			"checks", jsv.A(), "links", jsv.O("conversation", nil, "pull_request", nil), "note", "Observed.")
		return writeText(h.arg(0), compactJSON(mergeObject(obs, jsv.Obj(over))))
	})
	// inputs:node-create ID JSON stores task ID from .workkeel/ID.json and
	// its request as Node's task create (Workkeel 2.x) stores it, for a
	// contract Workkeel 3 refuses to create (an expires_at with a space, a
	// gateway host that needs IDNA). Go's task create runs on the contract
	// deeply merged with JSON, which replaces only the refused values; the
	// record then gets the drafted contract back with its digests
	// recomputed. Node's record differs from Go's for the merged contract in
	// exactly those values. The record holds the time of the create, so
	// the cross-check cannot compare it.
	registerNoCross("inputs:node-create", "node-create.mjs", func(h *hctx) error {
		id := h.arg(0)
		drafted, err := readJSON(".workkeel/" + id + ".json")
		if err != nil {
			return err
		}
		over, err := parseJSON(h.arg(1))
		if err != nil {
			return err
		}
		// The source must be inside the repository: a file beside the
		// drafted one, removed again.
		source := ".workkeel/" + id + "-go-source.json"
		if err := writeText(source, prettyJSON(deepMerge(drafted, over))); err != nil {
			return err
		}
		defer func() { _ = os.Remove(source) }()
		cmd := execCommand("workkeel", "task", "create", ".", "--source", source, "--request", ".workkeel/"+id+"-request.json")
		cmd.Stderr = h.stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("workkeel task create: %w", err)
		}
		file := ".ai-org/work-items/" + id + ".json"
		item, err := readObject(file)
		if err != nil {
			return err
		}
		item.Set("contract", drafted)
		item.Set("contract_sha256", sha256Hex([]byte(formatJSON(drafted))))
		history, ok := arrayAt(item, "history")
		if !ok || len(history) != 1 {
			return errNotArray("history")
		}
		body := item.Clone()
		body.Delete("history")
		event := jsv.Obj(history[0]).Clone()
		event.Delete("hash")
		event.Set("record_sha256", sha256Hex([]byte(formatJSON(body))))
		event.Set("hash", sha256Hex([]byte(formatJSON(event))))
		item.Set("history", jsv.A(event))
		return writeText(file, formatJSON(item))
	})
	// inputs:rm-task ID removes the record of task ID.
	register("inputs:rm-task", "rm-task.mjs", func(h *hctx) error {
		return os.Remove(".ai-org/work-items/" + h.arg(0) + ".json")
	})
}
