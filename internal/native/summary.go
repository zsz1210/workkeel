package native

import (
	"math"

	"github.com/zsz1210/workkeel/internal/jsv"
)

var timingPhases = []string{"waiting", "implementation", "review", "rework", "acceptance"}

func isSafeIntegerFloat(f float64) bool {
	return f == math.Trunc(f) && math.Abs(f) <= 9007199254740991
}

// projectTaskTiming is projectTaskTiming in src/workkeel-task-timing.mjs.
func projectTaskTiming(task *jsv.Object, now float64) (*jsv.Object, error) {
	nullPhases := jsv.NewObject()
	for _, p := range timingPhases {
		nullPhases.Set(p, nil)
	}
	result := jsv.O("coverage", "unavailable", "reason", "invalid-history", "as_of", nil,
		"ongoing", !terminalState(task.Get("state")), "elapsed_ms", nil, "phases", nullPhases,
		"human_effort_ms", nil, "baseline_elapsed_ms", nil, "saved_time_ms", nil,
		"meaning", "Disjoint lifecycle stage elapsed time, including waits and downtime. Not active effort. Adapter calls may overlap these intervals.")
	result.Set("as_of", toISOString(now))
	history, ok := jsv.Arr(task.Get("history"))
	if !ok || len(history) == 0 || jsv.Get(history[0], "action") != "create" || jsv.Get(history[0], "state") != "intake" ||
		!jsv.StrictEqual(jsv.Get(history[len(history)-1], "state"), task.Get("state")) {
		return result, nil
	}
	times := make([]float64, len(history))
	for i, e := range history {
		times[i] = math.NaN()
		if at, ok := jsv.Get(e, "at").(string); ok {
			t, err := parseDate(at)
			if err != nil {
				return nil, err
			}
			times[i] = t
		}
	}
	for i, at := range times {
		if !isSafeIntegerFloat(at) || at > now || (i > 0 && at < times[i-1]) {
			result.Set("reason", "invalid-chronology")
			return result, nil
		}
	}
	totals := map[string]float64{}
	reworking := false
	for i, e := range history {
		if jsv.Get(e, "action") == "rework" {
			reworking = true
		}
		state := jsv.Get(e, "state")
		if terminalState(state) {
			if i != len(history)-1 {
				return result, nil
			}
			continue
		}
		var phase string
		switch state {
		case "intake":
			phase = "waiting"
		case "build":
			phase = "implementation"
			if reworking {
				phase = "rework"
			}
		case "test":
			phase = "review"
		case "release_gate":
			phase = "acceptance"
		default:
			return result, nil
		}
		end := now
		if i+1 < len(times) {
			end = times[i+1]
		}
		totals[phase] += end - times[i]
		if !isSafeIntegerFloat(totals[phase]) {
			return result, nil
		}
	}
	last := now
	if terminalState(task.Get("state")) {
		last = times[len(times)-1]
	}
	elapsed := last - times[0]
	sum := 0.0
	for _, p := range timingPhases {
		sum += totals[p]
	}
	if !isSafeIntegerFloat(elapsed) || elapsed < 0 || sum != elapsed {
		return result, nil
	}
	phases := jsv.NewObject()
	for _, p := range timingPhases {
		phases.Set(p, totals[p])
	}
	out := result.Clone()
	out.Set("coverage", "complete-history")
	out.Set("reason", nil)
	out.Set("elapsed_ms", elapsed)
	out.Set("phases", phases)
	return out, nil
}

var reasonActions = []string{"release", "handoff", "review", "rework", "close", "cancel"}

// taskTimeline is taskTimeline in src/workkeel-task-summary.mjs. Recovering a
// reason from saved request files is left to Node.
func taskTimeline(task *jsv.Object) ([]jsv.Value, error) {
	history, _ := jsv.Arr(task.Get("history"))
	out := []jsv.Value{}
	for _, e := range history {
		action := jsv.Get(e, "action")
		judgment := jsv.Get(e, "judgment")
		recorded := boundedText(jsv.Get(e, "summary"), 8000)
		judged := judgment == "pass" || judgment == "fail"
		if a, ok := action.(string); ok && contains(reasonActions, a) && (!recorded || a == "review" && !judged) {
			return nil, needNode("timeline reason recovery from saved requests")
		}
		actor := jsv.Get(e, "actor")
		var actorOut jsv.Value
		if boundedText(jsv.Get(actor, "agent_id"), 96) && boundedText(jsv.Get(actor, "principal_id"), 96) {
			actorOut = jsv.O("agent_id", jsv.Get(actor, "agent_id"), "principal_id", jsv.Get(actor, "principal_id"))
		}
		var reason, outcome jsv.Value
		source := "unknown"
		if recorded {
			reason, source = jsv.Get(e, "summary"), "event"
		}
		if action == "review" && judged {
			outcome = judgment
		}
		out = append(out, jsv.O("action", action, "at", jsv.Get(e, "at"), "state", jsv.Get(e, "state"), "revision", jsv.Get(e, "revision"),
			"actor", actorOut, "reason", reason, "outcome", outcome, "reason_source", source))
	}
	return out, nil
}

var iterationMetrics = []string{"ai_active_ms", "input_tokens", "output_tokens", "generated_bytes", "retained_bytes"}

// unobservedQuality is preDeliverySummary and summarizeIterations in
// src/workkeel-task-summary.mjs and src/workkeel-iteration.mjs for a task with
// no observation records.
func unobservedQuality(status string) (*jsv.Object, *jsv.Object) {
	reviewStatus := "unobserved"
	if status == "unavailable" {
		reviewStatus = "unavailable"
	}
	review := jsv.O("status", reviewStatus, "metric_scope", "pre-delivery-source-review", "coverage", "recorded-only",
		"independence", "not-asserted", "recorded_count", nil, "failures_count", nil, "findings_count", nil, "events", []jsv.Value{})
	coverage := jsv.NewObject()
	for _, k := range iterationMetrics {
		coverage.Set(k, jsv.O("known", 0, "total", 0))
	}
	progress := jsv.O("status", reviewStatus, "authority", "attributed-observation-only", "acceptance_granted", false,
		"progress", nil, "iterations", []jsv.Value{}, "recorded_rounds", nil, "environment_reruns", nil,
		"three_iteration_window", jsv.O("comparison_group", nil, "target", 3, "recorded", 0, "pending", 3, "complete", false, "metric_coverage", coverage))
	return review, progress
}

// readTaskSummary is readTaskSummary in src/workkeel-task-summary.mjs.
func (s *session) readTaskSummary(target string, id jsv.Value) (*jsv.Object, error) {
	nowTime := nowMillis()
	now := float64(nowTime.UnixMilli())
	task, err := readNativeTask(target, id)
	if err != nil {
		return nil, err
	}
	contract := jsv.Obj(task.Get("contract"))
	env := jsv.Obj(contract.Get("environment"))
	authorization := jsv.Obj(contract.Get("authorization"))
	if env == nil || authorization == nil {
		return nil, needNode("task summary of a contract without environment or authorization")
	}
	candidateHead, err := taskCandidateHead(target, task)
	if err != nil {
		return nil, err
	}
	state := task.Get("state")
	terminal := terminalState(state)
	unreadableHistory := func(revision jsv.Value) (bool, error) {
		rev, ok := revision.(string)
		if !terminal || !ok || rev == "" {
			return false, nil
		}
		ok, err := hasCommit(target, rev)
		return !ok, err
	}
	attemptEvidenceChanged := false
	attempts, _ := jsv.Arr(task.Get("attempts"))
	rejected := 0
	for _, a := range attempts {
		if jsv.Get(a, "kind") != "rejected" {
			continue
		}
		rejected++
		for _, stage := range []string{"delivery", "review"} {
			evidence, _ := jsv.Arr(jsv.Get(jsv.Get(a, stage), "evidence"))
			for _, entry := range evidence {
				want, ok := jsv.Get(entry, "sha256").(string)
				if !ok {
					continue
				}
				revision := jsv.Get(jsv.Get(a, "delivery"), "revision")
				candidate := jsv.Get(entry, "source") == "candidate"
				if candidate {
					skip, err := unreadableHistory(revision)
					if err != nil {
						return nil, err
					}
					if skip {
						continue
					}
				}
				var current jsv.Value
				var readErr error
				if candidate {
					if rev, ok := revision.(string); ok && rev != "" {
						var blob []byte
						blob, readErr = readNativeGitBytes(target, []string{"cat-file", "blob", rev + ":" + jsString(jsv.Get(entry, "path"))})
						if readErr == nil {
							current = sha256Hex(blob)
						}
					} else {
						current = revision
					}
				} else {
					// A non-string path fails readTaskFile's path check.
					path, _ := jsv.Get(entry, "path").(string)
					var file taskFile
					file, readErr = readTaskFile(target, path, false)
					if readErr == nil {
						current = file.digest
					}
				}
				if readErr != nil {
					if isNeedNode(readErr) {
						return nil, readErr
					}
					attemptEvidenceChanged = true
				} else if current != want {
					attemptEvidenceChanged = true
				}
			}
		}
	}
	project, err := s.readTaskProject(target)
	if err != nil {
		return nil, err
	}
	policyCurrent := digest(project.policy) == task.Get("policy_sha256")
	authorityExpired := false
	if expires := authorization.Get("expires_at"); expires != nil {
		at, isString := expires.(string)
		if !isString {
			return nil, needNode("non-string expires_at")
		}
		ms, err := parseDate(at)
		if err != nil {
			return nil, err
		}
		authorityExpired = ms <= now
	}
	activeAuthorityExpired := authorityExpired && !terminal
	observationStatus := "unobserved"
	if exists, err := existsEntry(target, ".ai-org/observations/"+jsString(id)); err != nil {
		if isNeedNode(err) {
			return nil, err
		}
		observationStatus = "unavailable"
	} else if exists {
		return nil, needNode("task observation records")
	}
	history, _ := jsv.Arr(task.Get("history"))
	last := jsv.Obj(history[len(history)-1])
	runStates := map[string]string{"intake": "ready", "build": "working", "test": "review", "release_gate": "acceptance", "done": "done", "cancelled": "cancelled"}
	nextByState := map[string]string{"intake": "Claim this approved task to begin.", "build": "Inspect the recorded run and continue within the active claim.",
		"test": "Review the delivered candidate with a distinct Agent.", "release_gate": "Record acceptance and rollback for the reviewed candidate.",
		"done": "Accepted locally. External merge or release is a separate observation.", "cancelled": "Task cancelled; preserve its evidence."}
	stateText := state.(string)
	next := nextByState[stateText]
	review := task.Get("review")
	delivery := task.Get("delivery")
	reviewFailed := jsv.Get(review, "judgment") == "fail"
	if reviewFailed {
		next = "Resolve the review findings and request same-scope rework."
	}
	if observationStatus == "unavailable" {
		next = "Inspect the observation record and its referenced evidence."
	}
	evidenceRows := []jsv.Value{}
	deliveredRevision := nullish(jsv.Get(delivery, "revision"), nil)
	deliveredHistoryUnavailable, err := unreadableHistory(jsv.Get(delivery, "revision"))
	if err != nil {
		return nil, err
	}
	anyUnavailable, allCurrent := false, true
	for _, stage := range []string{"delivery", "review", "closeout"} {
		evidence, _ := jsv.Arr(jsv.Get(task.Get(stage), "evidence"))
		for _, entry := range evidence {
			var status string
			if jsv.Get(entry, "source") == "candidate" && deliveredHistoryUnavailable {
				status = "history-unavailable"
			} else if status, err = evidenceStatus(target, deliveredRevision, entry); err != nil {
				return nil, err
			}
			var currentDigest jsv.Value
			if status == "present" {
				path, _ := jsv.Get(entry, "path").(string)
				if file, err := readTaskFile(target, path, false); err == nil {
					currentDigest = file.digest
				} else if isNeedNode(err) {
					return nil, err
				}
			}
			if status == "unavailable" {
				anyUnavailable = true
			}
			if status == "unavailable" || status == "history-unavailable" {
				allCurrent = false
			}
			evidenceRows = append(evidenceRows, jsv.O("stage", stage, "path", jsv.Get(entry, "path"),
				"source", nullish(jsv.Get(entry, "source"), "workspace"), "status", status, "current_digest", currentDigest))
		}
	}
	unresolved, _ := jsv.Arr(jsv.Get(delivery, "unresolved"))
	if anyUnavailable {
		next = "Recover the exact recorded evidence before continuing this task."
	}
	if stateText == "test" && len(unresolved) > 0 {
		next = "Review the delivered candidate and decide on its listed unresolved issues."
	}
	if !policyCurrent {
		next = "Inspect the project policy change and re-establish task authority before continuing."
	}
	if activeAuthorityExpired {
		next = "Task approval has expired. Obtain renewed approval through a new task before continuing."
	}
	reasons := []string{}
	laterPaths, _ := jsv.Arr(candidateHead.Get("later_in_scope_paths"))
	if !terminal && len(laterPaths) > 0 {
		reasons = append(reasons, "head-moved-past-candidate")
	}
	if !terminal && candidateHead.Get("history_status") == "unavailable" {
		reasons = append(reasons, "candidate-history-unavailable")
	}
	if attemptEvidenceChanged {
		reasons = append(reasons, "attempt-evidence-changed")
	}
	if activeAuthorityExpired {
		reasons = append(reasons, "approval-expired")
	}
	if !policyCurrent {
		reasons = append(reasons, "policy-changed")
	}
	if anyUnavailable {
		reasons = append(reasons, "evidence-unavailable")
	}
	if len(unresolved) > 0 {
		reasons = append(reasons, "unresolved-at-delivery")
	}
	if observationStatus == "unavailable" {
		reasons = append(reasons, "observation-unavailable")
	}
	if reviewFailed {
		reasons = append(reasons, "review-failed")
	} else if stateText == "test" {
		reasons = append(reasons, "awaiting-review")
	}
	if stateText == "release_gate" {
		reasons = append(reasons, "awaiting-acceptance")
	}
	lifecycle, err := projectTaskTiming(task, now)
	if err != nil {
		return nil, err
	}
	if lifecycle.Get("coverage") != "complete-history" {
		reasons = append(reasons, "timing-unavailable")
	}
	timeline, err := taskTimeline(task)
	if err != nil {
		return nil, err
	}
	var firstPass jsv.Value
	switch {
	case rejected > 0:
		firstPass = false
	case jsv.Truthy(review):
		firstPass = jsv.Get(review, "judgment") == "pass"
	}
	approvalStatus := "current"
	if authorityExpired {
		approvalStatus = "expired"
	}
	var lifecycleElapsed jsv.Value
	if terminal {
		lifecycleElapsed = lifecycle.Get("elapsed_ms")
	}
	preDelivery, progress := unobservedQuality(observationStatus)
	actor := nullish(jsv.Get(task.Get("claim"), "actor"), contract.Get("actor"))
	return jsv.O("schema_version", "workkeel.task-summary/v1", "authority", "observation-only", "mutation_status", "no-write",
		"task_id", id, "title", contract.Get("goal"), "goal", contract.Get("goal"), "scope", contract.Get("scope"),
		"execution_scope", jsv.O("read_paths", env.Get("read_paths"), "write_paths", env.Get("write_paths"), "tools", env.Get("tools"), "network", env.Get("network")),
		"task_state", state, "version", task.Get("version"),
		"display_state", runStates[stateText], "needs_attention", len(reasons) > 0,
		"next_action", next, "attention_reasons", reasons, "lifecycle", lifecycle, "updated_at", last.Get("at"), "created_at", jsv.Get(history[0], "at"),
		"actor", actor, "acceptance_criteria", jsv.Get(contract.Get("acceptance"), "criteria"),
		"candidate_revision", deliveredRevision, "candidate_head", candidateHead, "delivery", delivery, "review", review, "closeout", task.Get("closeout"),
		"evidence", evidenceRows, "observation", jsv.O("status", observationStatus, "value", nil),
		"quality", jsv.O("rework_count", rejected, "review_judgment", nullish(jsv.Get(review, "judgment"), nil),
			"first_review_pass", firstPass, "formal_rework_count", rejected, "formal_first_review_pass", firstPass,
			"metric_scope", "formal-task-review", "pre_delivery_review", preDelivery, "delivery_progress", progress,
			"approval_status", approvalStatus, "locally_accepted", stateText == "done",
			"evidence_current", policyCurrent && allCurrent, "policy_current", policyCurrent, "lifecycle_elapsed_ms", lifecycleElapsed),
		"timeline", timeline,
		"limitations", jsv.A("Recorded task state is not process liveness.", "Attribution is not provider authentication.", "Check and PR observations never satisfy acceptance gates.")), nil
}
