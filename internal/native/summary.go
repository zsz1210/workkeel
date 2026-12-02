package native

import (
	"math"
	"sort"

	"github.com/zsz1210/workkeel/internal/jsv"
)

var timingPhases = []string{"waiting", "implementation", "review", "rework", "acceptance"}

func isSafeIntegerFloat(f float64) bool {
	return f == math.Trunc(f) && math.Abs(f) <= 9007199254740991
}

// projectTaskTiming is projectTaskTiming in the Workkeel 2.x module
// workkeel-task-timing.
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

// unrecordedReason is the timeline reason of a release, handoff, review,
// rework, close or cancel event that recorded no summary (user decision D7
// R4 = A). Node recovers such a reason, and a review's missing judgment,
// from the saved request files under .ai-org/artifacts/<task-id>; only
// older or integration-form records lack them. Workkeel 3 reads no saved
// request here: reason_source stays "unknown" and a review's outcome stays
// null.
const unrecordedReason = "Not recorded: this event has no summary in the task record"

// taskTimeline is taskTimeline in the Workkeel 2.x module workkeel-task-summary
// without the reason recovery from saved requests (see unrecordedReason).
func taskTimeline(task *jsv.Object) []jsv.Value {
	history, _ := jsv.Arr(task.Get("history"))
	out := []jsv.Value{}
	for _, e := range history {
		action := jsv.Get(e, "action")
		judgment := jsv.Get(e, "judgment")
		recorded := boundedText(jsv.Get(e, "summary"), 8000)
		judged := judgment == "pass" || judgment == "fail"
		actor := jsv.Get(e, "actor")
		var actorOut jsv.Value
		if boundedText(jsv.Get(actor, "agent_id"), 96) && boundedText(jsv.Get(actor, "principal_id"), 96) {
			actorOut = jsv.O("agent_id", jsv.Get(actor, "agent_id"), "principal_id", jsv.Get(actor, "principal_id"))
		}
		var reason, outcome jsv.Value
		source := "unknown"
		if recorded {
			reason, source = jsv.Get(e, "summary"), "event"
		} else if a, ok := action.(string); ok && contains(reasonActions, a) {
			reason = unrecordedReason
		}
		if action == "review" && judged {
			outcome = judgment
		}
		out = append(out, jsv.O("action", action, "at", jsv.Get(e, "at"), "state", jsv.Get(e, "state"), "revision", jsv.Get(e, "revision"),
			"actor", actorOut, "reason", reason, "outcome", outcome, "reason_source", source))
	}
	return out
}

var iterationMetrics = []string{"ai_active_ms", "input_tokens", "output_tokens", "generated_bytes", "retained_bytes"}

// taskObservation is the observed value of readTaskSummary: observation() in
// the Workkeel 2.x module workkeel-task-summary, with every error it throws
// read as "unavailable" (the summary's try/catch). Records are newest first.
type taskObservation struct {
	status  string
	value   jsv.Value
	records []*jsv.Object
	pins    []jsv.Value
}

// readTaskObservation is the try { observation(target, task) } of
// readTaskSummary. A stop is returned as an error, never caught.
func (s *session) readTaskObservation(target string, task *jsv.Object, now float64) (taskObservation, error) {
	history, err := s.readObservations(target, task, now)
	if err != nil {
		if isStop(err) {
			return taskObservation{}, err
		}
		return taskObservation{status: "unavailable"}, nil
	}
	records := history.records
	// records.sort((a, b) => Date.parse(b.observed_at) - Date.parse(a.observed_at)):
	// every time was validated, and Array.prototype.sort is stable.
	times := make(map[*jsv.Object]float64, len(records))
	for _, r := range records {
		at, err := parseDate(jsString(r.Get("observed_at")))
		if err != nil {
			return taskObservation{}, err
		}
		times[r] = at
	}
	sorted := append([]*jsv.Object{}, records...)
	sort.SliceStable(sorted, func(i, j int) bool { return times[sorted[i]] > times[sorted[j]] })
	out := taskObservation{status: "unobserved", records: sorted, pins: history.pins}
	if len(sorted) == 0 {
		return out, nil
	}
	value := sorted[0]
	out.value = value
	switch candidate := value.Get("candidate_revision"); {
	case candidate == nil:
		out.status = "unbound"
	case jsv.StrictEqual(candidate, jsv.Get(task.Get("delivery"), "revision")):
		out.status = "candidate-matched"
	default:
		out.status = "stale"
	}
	return out, nil
}

// preDeliverySummary is preDeliverySummary in the Workkeel 2.x module
// workkeel-task-summary.
func preDeliverySummary(observed taskObservation) *jsv.Object {
	events := []jsv.Value{}
	failures := 0
	var findings int64 // at most 64 safe integers, so no overflow
	for _, r := range observed.records {
		review := jsv.Obj(r.Get("pre_delivery_review"))
		if review == nil {
			continue
		}
		event := review.Clone()
		event.Set("actor", r.Get("actor"))
		event.Set("candidate_revision", r.Get("candidate_revision"))
		event.Set("task_version", r.Get("task_version"))
		event.Set("observed_at", r.Get("observed_at"))
		event.Set("source", r.Get("source"))
		events = append(events, event)
		if review.Get("judgment") == "fail" {
			failures++
		}
		count, _ := review.Get("findings_count").(float64)
		findings += int64(count)
	}
	recorded := len(events) > 0
	status := "unobserved"
	switch {
	case observed.status == "unavailable":
		status = "unavailable"
	case recorded:
		status = "recorded"
	}
	var recordedCount, failuresCount, findingsCount jsv.Value
	if recorded {
		recordedCount, failuresCount = len(events), failures
		if findings <= 9007199254740991 {
			findingsCount = float64(findings)
		}
	}
	return jsv.O("status", status, "metric_scope", "pre-delivery-source-review", "coverage", "recorded-only",
		"independence", "not-asserted", "recorded_count", recordedCount, "failures_count", failuresCount,
		"findings_count", findingsCount, "events", events)
}

// summarizeIterations is summarizeIterations in the Workkeel 2.x module
// workkeel-iteration.
func summarizeIterations(observed taskObservation, candidate jsv.Value) *jsv.Object {
	records := observed.records
	var progressRecord *jsv.Object
	var group jsv.Value
	groupFound := false
	events := []jsv.Value{}
	for _, r := range records {
		if progressRecord == nil && jsv.Truthy(r.Get("delivery_progress")) {
			progressRecord = r
		}
		if !groupFound && r.Get("sample_kind") == "real-task" && jsv.Truthy(r.Get("comparison_group")) &&
			(jsv.Truthy(r.Get("iteration")) || jsv.Truthy(r.Get("delivery_progress"))) {
			group, groupFound = nullish(r.Get("comparison_group"), nil), true
		}
		if it := jsv.Obj(r.Get("iteration")); it != nil {
			event := it.Clone()
			for _, k := range []string{"candidate_revision", "observed_at", "actor", "sample_kind", "comparison_group"} {
				event.Set(k, r.Get(k))
			}
			events = append(events, event)
		}
	}
	// events.filter(...).toReversed().slice(0, 3)
	var actual []*jsv.Object
	for i := len(events) - 1; i >= 0 && len(actual) < 3; i-- {
		e := events[i].(*jsv.Object)
		if e.Get("sample_kind") == "real-task" && group != nil && jsv.StrictEqual(e.Get("comparison_group"), group) {
			actual = append(actual, e)
		}
	}
	status := "unobserved"
	switch {
	case observed.status == "unavailable":
		status = "unavailable"
	case progressRecord != nil || len(events) > 0:
		status = "recorded"
	}
	var progress jsv.Value
	if progressRecord != nil {
		recorded := jsv.Obj(progressRecord.Get("delivery_progress"))
		p := recorded.Clone()
		for _, k := range progressStages {
			stage := jsv.Obj(recorded.Get(k))
			ref := stage.Get("evidence_ref")
			var sha jsv.Value
			for _, pin := range observed.pins {
				if jsv.StrictEqual(jsv.Get(pin, "path"), ref) {
					sha = nullish(jsv.Get(pin, "sha256"), nil)
					break
				}
			}
			entry := stage.Clone()
			entry.Set("evidence_sha256", sha)
			entry.Set("evidence_status", map[bool]string{true: "verified", false: "unreported"}[jsv.Truthy(ref)])
			p.Set(k, entry)
		}
		p.Set("candidate_revision", progressRecord.Get("candidate_revision"))
		p.Set("observed_at", progressRecord.Get("observed_at"))
		p.Set("actor", progressRecord.Get("actor"))
		switch {
		case candidate == nil:
			p.Set("revision_status", "not-delivered")
		case jsv.StrictEqual(candidate, progressRecord.Get("candidate_revision")):
			p.Set("revision_status", "candidate-matched")
		default:
			p.Set("revision_status", "stale")
		}
		progress = p
	}
	var rounds, reruns jsv.Value
	if len(events) > 0 {
		rounds = len(events)
		n := 0
		for _, e := range events {
			if jsv.Get(e, "failure_kind") == "environment" {
				n++
			}
		}
		reruns = n
	}
	coverage := jsv.NewObject()
	for _, k := range iterationMetrics {
		known := 0
		for _, e := range actual {
			if jsv.Get(e.Get("metrics"), k) != nil {
				known++
			}
		}
		coverage.Set(k, jsv.O("known", known, "total", len(actual)))
	}
	return jsv.O("status", status, "authority", "attributed-observation-only", "acceptance_granted", false,
		"progress", progress, "iterations", events, "recorded_rounds", rounds, "environment_reruns", reruns,
		"three_iteration_window", jsv.O("comparison_group", group, "target", 3, "recorded", len(actual), "pending", 3-len(actual),
			"complete", len(actual) >= 3, "metric_coverage", coverage))
}

// readTaskSummary is readTaskSummary in the Workkeel 2.x module
// workkeel-task-summary.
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
		return nil, stopInput("Unsupported task record: its contract has no environment or authorization object")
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
					if isStop(readErr) {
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
			return nil, stopInput("Unsupported task record: authorization.expires_at is not a string")
		}
		ms, err := parseDate(at)
		if err != nil {
			return nil, err
		}
		authorityExpired = ms <= now
	}
	activeAuthorityExpired := authorityExpired && !terminal
	observed, err := s.readTaskObservation(target, task, now)
	if err != nil {
		return nil, err
	}
	observationStatus := observed.status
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
				} else if isStop(err) {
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
	timeline := taskTimeline(task)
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
	preDelivery, progress := preDeliverySummary(observed), summarizeIterations(observed, deliveredRevision)
	actor := nullish(jsv.Get(task.Get("claim"), "actor"), contract.Get("actor"))
	return jsv.O("schema_version", "workkeel.task-summary/v1", "authority", "observation-only", "mutation_status", "no-write",
		"task_id", id, "title", contract.Get("goal"), "goal", contract.Get("goal"), "scope", contract.Get("scope"),
		"execution_scope", jsv.O("read_paths", env.Get("read_paths"), "write_paths", env.Get("write_paths"), "tools", env.Get("tools"), "network", env.Get("network")),
		"task_state", state, "version", task.Get("version"),
		"display_state", runStates[stateText], "needs_attention", len(reasons) > 0,
		"next_action", next, "attention_reasons", reasons, "lifecycle", lifecycle, "updated_at", last.Get("at"), "created_at", jsv.Get(history[0], "at"),
		"actor", actor, "acceptance_criteria", jsv.Get(contract.Get("acceptance"), "criteria"),
		"candidate_revision", deliveredRevision, "candidate_head", candidateHead, "delivery", delivery, "review", review, "closeout", task.Get("closeout"),
		"evidence", evidenceRows, "observation", jsv.O("status", observationStatus, "value", observed.value),
		"quality", jsv.O("rework_count", rejected, "review_judgment", nullish(jsv.Get(review, "judgment"), nil),
			"first_review_pass", firstPass, "formal_rework_count", rejected, "formal_first_review_pass", firstPass,
			"metric_scope", "formal-task-review", "pre_delivery_review", preDelivery, "delivery_progress", progress,
			"approval_status", approvalStatus, "locally_accepted", stateText == "done",
			"evidence_current", policyCurrent && allCurrent, "policy_current", policyCurrent, "lifecycle_elapsed_ms", lifecycleElapsed),
		"timeline", timeline,
		"limitations", jsv.A("Recorded task state is not process liveness.", "Attribution is not provider authentication.", "Check and PR observations never satisfy acceptance gates.")), nil
}
