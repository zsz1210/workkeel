package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Helpers of contract-runtime-skills.txtar (tree, write, raw, bom and
// pin-lock are shared).

func init() {
	// runtime-skills:make-task ID JSON creates task ID with task create from
	// a base contract deeply merged with JSON. "@SOON@" becomes a time 2
	// seconds ahead, saved in .workkeel/soon. The cross-check skips it: the
	// created record holds the creation time (and @SOON@ the current time),
	// so two runs never write the same bytes.
	registerNoCross("runtime-skills:make-task", "make-task.mjs", func(h *hctx) error {
		soon := time.Now().Add(2 * time.Second).UTC().Format("2006-01-02T15:04:05.000Z")
		id := h.arg(0)
		over, err := parseJSON(strings.Replace(h.arg(1), "@SOON@", soon, 1))
		if err != nil {
			return err
		}
		base := jsv.O(
			"schema_version", "workkeel.task-contract/v2", "id", id, "goal", "Plan the runtime",
			"scope", jsv.O("include", jsv.A("Plan the runtime"), "exclude", jsv.A()),
			"actor", jsv.O("agent_id", "builder", "principal_id", "owner"), "state", "intake", "dependencies", jsv.A(),
			"acceptance", jsv.O("criteria", jsv.A("The plan exists"), "evidence", jsv.A()),
			"verification", jsv.O("risk_tier", "standard", "separation", "distinct-agent", "implementer", nil, "reviewer", nil, "candidate_revision", nil),
			"handoff", nil,
			"environment", jsv.O("cwd", ".", "read_paths", jsv.A("."), "write_paths", jsv.A("docs"), "tools", jsv.A(), "resources", jsv.A(),
				"network", jsv.O("mode", "none", "hosts", jsv.A()), "external_actions", jsv.A(),
				"data", jsv.O("classification", "internal", "model_access", "none", "policy_refs", jsv.A())),
			"authorization", jsv.O("approved_by", "owner", "approval_ref", nil, "operations", jsv.A("read", "write"), "expires_at", nil),
			"skills", jsv.A(),
			"execution", jsv.O("runtime", jsv.O("kind", "host-owned", "adapter_id", nil, "required_features", jsv.A()),
				"model_connection", jsv.O("kind", "native")))
		contract := deepMerge(base, over)
		if err := os.MkdirAll(".workkeel", 0o777); err != nil {
			return err
		}
		if strings.Contains(h.arg(1), "@SOON@") {
			if err := writeText(".workkeel/soon", soon); err != nil {
				return err
			}
		}
		if err := writeText(".workkeel/"+id+".json", prettyJSON(contract)); err != nil {
			return err
		}
		request := jsv.O("operation_id", "create-"+id, "expected_version", float64(0),
			"actor", jsv.O("agent_id", "builder", "principal_id", "owner"))
		if err := writeText(".workkeel/"+id+"-request.json", compactJSON(request)); err != nil {
			return err
		}
		cmd := execCommand("workkeel", "task", "create", ".", "--source", ".workkeel/"+id+".json", "--request", ".workkeel/"+id+"-request.json")
		cmd.Stderr = h.stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("workkeel task create: %w", err)
		}
		return nil
	})
	// runtime-skills:wait-expired waits until the time saved in
	// .workkeel/soon has passed.
	registerNoCross("runtime-skills:wait-expired", "wait-expired.mjs", func(h *hctx) error {
		text, err := readText(".workkeel/soon")
		if err != nil {
			return err
		}
		at, err := time.Parse(time.RFC3339Nano, text)
		if err != nil {
			return err
		}
		for !time.Now().After(at.Add(10 * time.Millisecond)) {
			time.Sleep(50 * time.Millisecond)
		}
		return nil
	})
	// runtime-skills:edit-record ID sets task ID's state to build without
	// updating its history.
	register("runtime-skills:edit-record", "edit-record.mjs", func(h *hctx) error {
		file := ".ai-org/work-items/" + h.arg(0) + ".json"
		item, err := readObject(file)
		if err != nil {
			return err
		}
		item.Set("state", "build")
		return writeText(file, formatJSON(item))
	})
	// runtime-skills:sized FILE FIELD N writes a Skill audit request with N
	// entries in FIELD (expected, records or evidence).
	register("runtime-skills:sized", "sized.mjs", func(h *hctx) error {
		n, err := strconv.Atoi(h.arg(2))
		if err != nil {
			return err
		}
		repeat := func(f func(i int) jsv.Value) []jsv.Value {
			out := make([]jsv.Value, n)
			for i := range out {
				out[i] = f(i)
			}
			return out
		}
		request := jsv.O("expected", jsv.A(), "selected", jsv.A(), "records", jsv.A())
		switch h.arg(1) {
		case "expected":
			request.Set("expected", repeat(func(i int) jsv.Value { return fmt.Sprintf("skills/s%d/SKILL.md", i) }))
		case "records":
			request.Set("records", repeat(func(int) jsv.Value { return jsv.NewObject() }))
		default:
			request.Set("selected", jsv.A("skills/a/SKILL.md"))
			request.Set("records", jsv.A(jsv.O("skill", "skills/a/SKILL.md", "read_complete", true,
				"application_evidence", repeat(func(int) jsv.Value { return "notes/applied.md" }),
				"verification_evidence", jsv.A("notes/verified.md"))))
		}
		return writeText(h.arg(0), compactJSON(request))
	})
}
