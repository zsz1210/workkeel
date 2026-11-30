package native

import (
	"github.com/zsz1210/workkeel/internal/jsv"
)

// outcomeRequest is the request argument of assertRequirementOutcomes: the
// candidate revision, the actor, the review judgment (jsv.Undefined for a
// delivery) and the evidence paths, any JSON value for a handoff request.
type outcomeRequest struct {
	revision jsv.Value
	actor    jsv.Value
	judgment jsv.Value
	evidence jsv.Value
}

// deliveryOutcomeRequest is the delivery request review and close rebuild
// from the task record.
func deliveryOutcomeRequest(item *jsv.Object) outcomeRequest {
	delivery := item.Get("delivery")
	return outcomeRequest{revision: jsv.Get(delivery, "revision"), actor: jsv.Get(delivery, "implementer"),
		judgment: jsv.Undefined, evidence: evidencePaths(jsv.Get(delivery, "evidence"))}
}

// evidencePaths is evidence.map(p => p.path) for a recorded evidence list.
func evidencePaths(v jsv.Value) jsv.Value {
	pins, _ := jsv.Arr(v)
	out := make([]jsv.Value, len(pins))
	for i, p := range pins {
		out[i] = jsv.Get(p, "path")
	}
	return out
}

// iterateEvidence is `for (const ref of request.evidence)`: an array yields
// its items and a string its code points (a lone surrogate on its own); any
// other value is not iterable.
func iterateEvidence(v jsv.Value) ([]jsv.Value, error) {
	switch x := v.(type) {
	case []jsv.Value:
		return x, nil
	case string:
		var out []jsv.Value
		for i := 0; i < len(x); {
			_, size := jsv.DecodeRune(x[i:])
			out = append(out, x[i:i+size])
			i += size
		}
		return out, nil
	}
	return nil, plain("request.evidence is not iterable")
}

// assertRequirementOutcomes is assertRequirementOutcomes in
// src/workkeel-requirements.mjs: with applicable decisions, exactly one
// workkeel.requirement-outcomes/v1 report for the phase and the candidate
// among the evidence, bound to the task, contract, candidate, decision pins
// and actor, that observes every applicable requirement with checked
// evidence. It runs before any write.
func assertRequirementOutcomes(target string, item *jsv.Object, request outcomeRequest, phase string) error {
	set, err := loadTaskRequirements(target, jsv.Obj(item.Get("contract")), nil)
	if err != nil {
		return err
	}
	if len(set.applicable) == 0 {
		return nil
	}
	refs, err := iterateEvidence(request.evidence)
	if err != nil {
		return err
	}
	var reports []jsv.Value
	for _, r := range refs {
		// readTaskFile and JSON.parse run in a try block: a file that cannot
		// be read or parsed is skipped. JSON.parse has no depth limit, so
		// deeply nested text is parsed too (parseNestedJSON); only its
		// shallow fields are read below.
		ref, ok := r.(string)
		if !ok {
			continue
		}
		file, err := readTaskFile(target, ref, false)
		if err != nil {
			if isNeedNode(err) {
				return err
			}
			continue
		}
		report, err := parseNestedJSON(file.content)
		if err != nil {
			continue
		}
		if jsv.Get(report, "schema_version") == "workkeel.requirement-outcomes/v1" && jsv.Get(report, "phase") == phase &&
			jsv.StrictEqual(jsv.Get(report, "candidate_revision"), request.revision) {
			reports = append(reports, report)
		}
	}
	if len(reports) != 1 {
		return requirementsFail("one " + phase + " requirement outcome report is required")
	}
	report := reports[0]
	if err := exactKeys(report, []string{"schema_version", "task_id", "contract_sha256", "candidate_revision", "requirements_sha256",
		"phase", "actor", "requirements", "open_findings"}, nil); err != nil {
		return err
	}
	actor := jsv.Get(report, "actor")
	if err := exactKeys(actor, []string{"agent_id", "principal_id"}, nil); err != nil {
		return err
	}
	if !jsv.StrictEqual(jsv.Get(report, "task_id"), item.Get("id")) ||
		!jsv.StrictEqual(jsv.Get(report, "contract_sha256"), item.Get("contract_sha256")) ||
		!jsv.StrictEqual(jsv.Get(report, "candidate_revision"), request.revision) ||
		!jsv.StrictEqual(jsv.Get(report, "requirements_sha256"), set.sha256) ||
		!jsv.StrictEqual(jsv.Get(actor, "agent_id"), jsv.Get(request.actor, "agent_id")) ||
		!jsv.StrictEqual(jsv.Get(actor, "principal_id"), jsv.Get(request.actor, "principal_id")) {
		return requirementsFail("requirement report authority, actor or candidate mismatch")
	}
	rows, rowsOK := jsv.Arr(jsv.Get(report, "requirements"))
	findings, findingsOK := jsv.Arr(jsv.Get(report, "open_findings"))
	coverage := rowsOK && len(rows) == len(set.applicable) && findingsOK && len(findings) <= 64
	for _, f := range findings {
		if !boundedText(f, 8000) {
			coverage = false
		}
	}
	if !coverage {
		return requirementsFail("invalid requirement outcome coverage")
	}
	passing := phase == "delivery" || request.judgment == "pass"
	if passing && len(findings) > 0 {
		return requirementsFail("unresolved requirement findings")
	}
	seen := map[string]bool{}
	readPaths, _ := jsv.Arr(jsv.Get(jsv.Get(item.Get("contract"), "environment"), "read_paths"))
	taskID, _ := item.Get("id").(string)
	for _, row := range rows {
		if err := exactKeys(row, []string{"id", "status", "observation", "sources", "evidence"}, nil); err != nil {
			return err
		}
		var requirement *jsv.Object
		for _, r := range set.applicable {
			if jsv.StrictEqual(r.Get("id"), jsv.Get(row, "id")) {
				requirement = r
				break
			}
		}
		status := jsv.Get(row, "status")
		evidence, evidenceOK := boundedList(jsv.Get(row, "evidence"), 32)
		if requirement == nil {
			return requirementsFail("invalid or missing requirement observation")
		}
		id := requirement.Get("id").(string)
		if seen[id] || !boundedText(jsv.Get(row, "observation"), 8000) ||
			status != "pass" && status != "fail" && status != "partial" && status != "unverified" || !evidenceOK {
			return requirementsFail("invalid or missing requirement observation")
		}
		seen[id] = true
		if passing && status != "pass" {
			return requirementsFail("requirement is not passing: " + id)
		}
		// executionDigest(row.sources) stringifies the value recursively. A
		// value nested deeper than 256 levels never equals the shallow source
		// pins; up to nodeRecursionSafe levels Node stringifies it and finds
		// them different, deeper its stack may overflow, which only Node can
		// say.
		rowSources := jsv.Get(row, "sources")
		if deepest := jsv.DeepestNesting(rowSources); deepest > nodeRecursionSafe {
			return needNode("requirement report sources nested deeper than Node's recursion bound")
		} else if deepest > 0 {
			return requirementsFail("original decision sources were not identified")
		}
		sources, _ := jsv.Arr(requirement.Get("sources"))
		pins := make([]jsv.Value, len(sources))
		for i, s := range sources {
			pins[i] = jsv.O("path", jsv.Get(s, "path"), "sha256", jsv.Get(s, "sha256"))
		}
		if digest(jsv.Get(row, "sources")) != digest(pins) {
			return requirementsFail("original decision sources were not identified")
		}
		screenshot := false
		for _, pin := range evidence {
			shot, err := checkEvidenceFile(target, readPaths, taskID, pin, maxEvidenceFileBytes)
			if err != nil {
				return err
			}
			screenshot = shot || screenshot
		}
		if passing && requirement.Get("visual") == true && !screenshot {
			return requirementsFail("visual evidence missing: " + id)
		}
	}
	return nil
}
