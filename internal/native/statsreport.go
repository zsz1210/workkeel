package native

import (
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

const reportRulesVersion = "workkeel.stats-report-rules/3"

var reworkCategories = []string{"requirements", "code-error", "tests", "evidence", "scope", "false-block", "unknown"}

func compactSHA(v jsv.Value) string { return sha256String(jsv.Compact(v)) }

type reportWindow struct {
	until, start, end float64
	timezone          string
	previous          jsv.Value
}

func (w reportWindow) inPeriod(v jsv.Value) (bool, error) {
	s, ok := v.(string)
	if !ok {
		return false, stopInput("Unsupported record: a time in the report period is not a string")
	}
	at, err := parseDate(s)
	if err != nil {
		return false, err
	}
	return at >= w.start && at < w.end, nil
}

func (w reportWindow) before(v jsv.Value) (bool, error) {
	s, ok := v.(string)
	if !ok {
		return false, stopInput("Unsupported record: a time in the report period is not a string")
	}
	at, err := parseDate(s)
	return at < w.end, err
}

var cutoffSuffix = regexp.MustCompile(`(Z|[+-]\d\d:\d\d)$`)

type reportSettings struct {
	days     float64 // NaN-free; 7 when the flag is absent
	cutoff   string
	timezone string
	previous jsv.Value
}

// newReportWindow is reportWindow in the Workkeel 2.x module
// workkeel-stats-report.
func newReportWindow(o reportSettings) (reportWindow, error) {
	if o.days != 7 {
		return reportWindow{}, plain("--days must be 7 for the weekly report")
	}
	end, err := parseDate(o.cutoff)
	if err != nil {
		if !cutoffSuffix.MatchString(o.cutoff) {
			return reportWindow{}, plain("--cutoff needs an explicit UTC offset")
		}
		return reportWindow{}, err
	}
	if !cutoffSuffix.MatchString(o.cutoff) {
		return reportWindow{}, plain("--cutoff needs an explicit UTC offset")
	}
	unsupportedZone, invalidZone := timeZoneSupport(o.timezone)
	if invalidZone != nil {
		return reportWindow{}, invalidZone
	}
	if p, ok := o.previous.(string); ok && !sha256Pattern.MatchString(p) {
		return reportWindow{}, plain("Invalid --previous fingerprint")
	}
	// Node accepts these and goes on; Workkeel 3 stops here (user decision
	// D6), after every check Node makes and before anything is read.
	if unsupportedZone != nil {
		return reportWindow{}, unsupportedZone
	}
	if err := cutoffYearSupport(end); err != nil {
		return reportWindow{}, err
	}
	return reportWindow{until: end, start: end - 7*86400000, end: end, timezone: o.timezone, previous: o.previous}, nil
}

func reportPeriod(w reportWindow) (*jsv.Object, error) {
	local, err := formatCutoffLocal(w.until, w.timezone)
	if err != nil {
		return nil, err
	}
	return jsv.O("days", 7, "since", toISOString(w.start), "until", toISOString(w.until), "timezone", w.timezone,
		"interval", "[since, until)", "cutoff_local", local), nil
}

func reportRules() *jsv.Object {
	return jsv.O("repeat_min", 2, "wall_ms", 7200000, "rework_unit", "one correction iteration; findings do not multiply rounds",
		"first_pass_denominator", "tasks whose first independent review happened in this period; pending first reviews excluded",
		"tokens", "recorded only", "task_types", "code and unknown; explicit non-code excluded")
}

func multiRules() *jsv.Object {
	r := reportRules()
	r.Set("sources", "one cutoff, time zone and period for every source; each source keeps its own counts and errors")
	r.Set("backup_exclusion", `a project path segment or task store entry named "backup" or "backups", or ending with ".bak" or ".backup" (optionally followed by a "." "_" or "-" label) or "~", is not read; a <task-id>.json file is always read`)
	r.Set("duplicates", "a task with the same ID and the same last history hash in several sources is counted once")
	r.Set("failed_source", "a source that cannot be read is not zero; merged counts cover readable sources only and stop_reason is source-error")
	return r
}

var (
	backupDirectory = regexp.MustCompile(`(?i)^backups?$`)
	backupSuffix    = regexp.MustCompile(`(?i)\.(?:bak|backup)(?:[._-][A-Za-z0-9._-]*)?$`)
	taskFileName    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,95}\.json$`)
)

// backupRule is backupRule in the Workkeel 2.x module workkeel-stats-legacy.
func backupRule(name string) string {
	if backupDirectory.MatchString(name) {
		return "backup-directory"
	}
	if backupSuffix.MatchString(name) || strings.HasSuffix(name, "~") {
		return "backup-suffix"
	}
	return ""
}

func backupEntryRule(name string) string {
	if taskFileName.MatchString(name) {
		return ""
	}
	return backupRule(name)
}

func backupPathRule(file string) string {
	abs, _ := resolvePath(file)
	for _, segment := range strings.Split(abs, string(filepath.Separator)) {
		if rule := backupRule(segment); rule != "" {
			return rule
		}
	}
	return ""
}

type observedSource struct {
	format   string
	tasks    []*jsv.Object
	errors   []jsv.Value
	sources  []*jsv.Object
	excluded []jsv.Value
}

var reworkLabel = regexp.MustCompile(`^\[([^\]]+)\]`)

func reworkCategory(note jsv.Value) string {
	s, _ := note.(string)
	if m := reworkLabel.FindStringSubmatch(s); m != nil && contains(reworkCategories, m[1]) {
		return m[1]
	}
	return "unknown"
}

// projectReworkIterations is projectReworkIterations in the Workkeel 2.x module
// workkeel-scoring for a source without goal operations.
func projectReworkIterations(taskID jsv.Value, history []jsv.Value, reviews []*jsv.Object) ([]*jsv.Object, error) {
	at := func(v jsv.Value) (float64, error) {
		s, ok := v.(string)
		if !ok {
			return math.NaN(), stopInput("Unsupported task record: a history time is not a string")
		}
		return parseDate(s)
	}
	var out []*jsv.Object
	var times []float64
	for _, event := range history {
		if jsv.Get(event, "action") != "rework" {
			continue
		}
		eventAt, err := at(jsv.Get(event, "at"))
		if err != nil {
			return nil, err
		}
		var rejected *jsv.Object
		for _, r := range reviews {
			rAt, err := at(r.Get("at"))
			if err != nil {
				return nil, err
			}
			if rAt <= eventAt && r.Get("judgment") == "fail" {
				rejected = r
			}
		}
		var notes []jsv.Value
		if rejected != nil {
			if score := jsv.Obj(rejected.Get("score")); score != nil {
				findings, _ := jsv.Arr(score.Get("findings"))
				for _, f := range findings {
					if jsv.Get(f, "level") != "P3" {
						notes = append(notes, jsv.Get(f, "note"))
					}
				}
			}
		}
		if len(notes) == 0 {
			notes = []jsv.Value{jsv.Get(event, "summary")}
		}
		reasons := make([]jsv.Value, len(notes))
		for i, n := range notes {
			reasons[i] = jsv.O("category", reworkCategory(n), "note", n)
		}
		candidate := jsv.Get(event, "revision")
		if jsv.IsNullish(candidate) {
			candidate = nil
			if rejected != nil {
				candidate = nullish(rejected.Get("candidate"), nil)
			}
		}
		var evidence jsv.Value = []jsv.Value{}
		if rejected != nil {
			evidence = nullish(rejected.Get("evidence"), []jsv.Value{})
		}
		out = append(out, jsv.O("task_id", taskID, "round", nil, "candidate", candidate, "at", jsv.Get(event, "at"),
			"reasons", reasons, "kind", "review-repair", "source", event, "evidence", evidence))
		times = append(times, eventAt)
	}
	// Stable sort by time, as Array.prototype.sort is.
	order := make([]int, len(out))
	for i := range order {
		order[i] = i
	}
	sortStable(order, func(a, b int) bool { return times[a] < times[b] })
	sorted := make([]*jsv.Object, len(out))
	for i, idx := range order {
		sorted[i] = out[idx]
		sorted[i].Set("round", i+1)
	}
	return sorted, nil
}

// legacyProjectStats is the error for stats --report on a 0.1.0-beta.1
// project (user decision D7 R1 = B): Node reads its records with
// the Workkeel 2.x module workkeel-stats-legacy; Workkeel 3 does not.
func legacyProjectStats(target string) error {
	return unsupported("Unsupported 0.1.0-beta.1 project %s: Workkeel 3 does not read workkeel.project/v1 task records; run stats --report for this project with Workkeel 2.x", jsv.Compact(target))
}

// observeSource is observeSource in the Workkeel 2.x module
// workkeel-stats-report, with two differences (user decision D7): a
// 0.1.0-beta.1 project is an error (R1), and .ai-org/goals, the 2.x goal
// operation history, is not read (R2; removed-subsystem data is ignored, never
// deleted or rewritten).
func (s *session) observeSource(target string, w reportWindow) (observedSource, error) {
	out := observedSource{format: "current", errors: []jsv.Value{}, excluded: []jsv.Value{}}
	if input, err := readTaskContractInput(target, "workkeel.lock"); err == nil {
		if jsv.Get(input.document, "schema_version") == "workkeel.project/v1" {
			return out, legacyProjectStats(target)
		}
	} else if isStop(err) {
		return out, err
	}
	summaries, err := s.listTaskItems(target, listOptions{isolateErrors: true, excludeRule: backupEntryRule, excluded: &out.excluded})
	if err != nil {
		if isStop(err) {
			return out, err
		}
		out.errors = append(out.errors, jsv.O("message", errorMessage(err)))
	}
	for _, summary := range summaries {
		record, source, err := s.observeTask(target, w, summary, &out.errors)
		if err != nil {
			if isStop(err) {
				return out, err
			}
			out.errors = append(out.errors, jsv.O("task_id", summary.Get("id"), "message", errorMessage(err)))
			continue
		}
		if record != nil {
			out.tasks = append(out.tasks, record)
			out.sources = append(out.sources, source)
		}
	}
	return out, nil
}

func (s *session) observeTask(target string, w reportWindow, summary *jsv.Object, errs *[]jsv.Value) (*jsv.Object, *jsv.Object, error) {
	if summary.Get("mode") != "task-first" {
		*errs = append(*errs, jsv.O("task_id", summary.Get("id"), "message", "Task record unavailable; period and type unknown"))
		return nil, nil, nil
	}
	item, err := readNativeTask(target, summary.Get("id"))
	if err != nil {
		return nil, nil, err
	}
	all, _ := jsv.Arr(item.Get("history"))
	history, activity := []jsv.Value{}, []jsv.Value{}
	for _, e := range all {
		ok, err := w.before(jsv.Get(e, "at"))
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			continue
		}
		history = append(history, e)
		in, err := w.inPeriod(jsv.Get(e, "at"))
		if err != nil {
			return nil, nil, err
		}
		if in {
			activity = append(activity, e)
		}
	}
	if len(activity) == 0 {
		return nil, nil, nil
	}
	observation, err := taskObservationRecord(target, item, errs, w.end)
	if err != nil {
		return nil, nil, err
	}
	roundValues, _ := jsv.Arr(observation.Get("reviews"))
	var reviews, independent []*jsv.Object
	for _, r := range roundValues {
		round := r.(*jsv.Object)
		ok, err := w.before(round.Get("at"))
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			continue
		}
		reviews = append(reviews, round)
		if round.Get("independent") == true {
			independent = append(independent, round)
		}
	}
	rubricOf := func(r *jsv.Object) jsv.Value { return jsv.Get(jsv.Get(r.Get("score"), "external_score"), "rubric") }
	kind := "unknown"
	for _, r := range reviews {
		if rubricOf(r) == "code" {
			kind = "code"
			break
		}
	}
	if kind == "unknown" {
		for _, r := range reviews {
			if rubricOf(r) == "non-code" {
				return nil, nil, nil
			}
		}
	}
	gaps := []string{}
	if kind == "unknown" {
		gaps = append(gaps, "Task type is not recorded; included conservatively as unknown")
	}
	gaps = append(gaps, "Check history unavailable; unrecorded check repairs are unknown")
	allReworks, err := projectReworkIterations(item.Get("id"), history, reviews)
	if err != nil {
		return nil, nil, err
	}
	reworks := []*jsv.Object{}
	for _, r := range allReworks {
		in, err := w.inPeriod(r.Get("at"))
		if err != nil {
			return nil, nil, err
		}
		if in {
			reworks = append(reworks, r)
		}
	}
	var first, last jsv.Value
	if len(independent) > 0 {
		first, last = independent[0], independent[len(independent)-1]
	}
	var entry jsv.Value
	for _, e := range history {
		if jsv.Get(e, "action") == "handoff" {
			entry = e
			break
		}
	}
	if entry == nil {
		entry = first
	}
	entered := false
	if first != nil {
		entered, err = w.inPeriod(jsv.Get(first, "at"))
		if err != nil {
			return nil, nil, err
		}
	}
	for _, r := range reviews {
		if !jsv.Truthy(r.Get("score")) {
			gaps = append(gaps, "Review round "+jsString(r.Get("round"))+" has no usable actual-reviewer score")
		}
	}
	var firstPass jsv.Value
	if entered && first != nil {
		firstPass = jsv.Get(first, "judgment") == "pass"
	}
	reviewValues := make([]jsv.Value, len(reviews))
	for i, r := range reviews {
		reviewValues[i] = r
	}
	lastState := jsv.Value("unknown")
	if len(history) > 0 {
		lastState = nullish(jsv.Get(history[len(history)-1], "state"), "unknown")
	}
	record := observation.Clone()
	record.Set("type", kind)
	record.Set("reviews", reviewValues)
	record.Set("state", lastState)
	record.Set("first_review_entry", entry)
	record.Set("first_review", first)
	record.Set("last_review", last)
	record.Set("first_pass", firstPass)
	record.Set("entered_first_review", entered)
	record.Set("not_yet_reviewed", entry == nil)
	record.Set("pending_first_review", entry != nil && first == nil)
	record.Set("rework", jsv.O("rounds", nil, "recorded_rounds", len(reworks), "coverage", "partial", "iterations", reworks))
	record.Set("tokens", jsv.O("optimization_target", false, "records", []jsv.Value{}, "coverage", "missing"))
	record.Set("events", activity)
	record.Set("goal_operations", []jsv.Value{})
	record.Set("gaps", gaps)
	source := jsv.O("task_id", item.Get("id"), "task_sha256", nullish(jsv.Get(history[len(history)-1], "hash"), nil), "evidence_sha256", compactSHA(record))
	return record, source, nil
}

type summary struct {
	sourceUnavailable bool
	byRisk            *jsv.Object
	reasons           *jsv.Object
	suggestions       []jsv.Value
	coverage          *jsv.Object
}

func idsOf(rows []*jsv.Object, keep func(*jsv.Object) bool) []jsv.Value {
	out := []jsv.Value{}
	for _, t := range rows {
		if keep(t) {
			out = append(out, t.Get("task_id"))
		}
	}
	return out
}

func plainAverage(xs []float64) jsv.Value {
	if len(xs) == 0 {
		return nil
	}
	sum := 0.0
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}

var nonWord = regexp.MustCompile(`[^\p{L}\p{N}]+`)

// summarize is summarize in the Workkeel 2.x module workkeel-stats-report.
func summarize(tasks []*jsv.Object, errs []jsv.Value, incomplete bool) summary {
	unavailable := len(tasks) == 0 && len(errs) > 0
	byRisk := jsv.NewObject()
	nullIf := func(v jsv.Value) jsv.Value {
		if unavailable {
			return nil
		}
		return v
	}
	for _, risk := range riskTiers {
		var rows []*jsv.Object
		for _, t := range tasks {
			if t.Get("risk") == risk {
				rows = append(rows, t)
			}
		}
		reviewed, passes := 0, 0
		complete := !unavailable && !incomplete
		allRecorded := !unavailable && !incomplete
		var rounds, recorded []float64
		for _, t := range rows {
			if t.Get("entered_first_review") == true {
				reviewed++
				if jsv.Truthy(t.Get("first_pass")) {
					passes++
				}
			}
			rework := t.Get("rework")
			if n, ok := jsv.Get(rework, "rounds").(float64); ok {
				rounds = append(rounds, n)
			} else {
				complete = false
			}
			recorded = append(recorded, jsv.Get(rework, "recorded_rounds").(float64))
			if jsv.Get(rework, "coverage") != "recorded-only" {
				allRecorded = false
			}
		}
		var rate jsv.Value
		if reviewed > 0 {
			rate = float64(passes) / float64(reviewed)
		}
		sum := func(xs []float64) float64 {
			total := 0.0
			for _, x := range xs {
				total += x
			}
			return total
		}
		maxOf := func(xs []float64) float64 {
			m := math.Inf(-1)
			for _, x := range xs {
				m = math.Max(m, x)
			}
			return m
		}
		var total, avg, maxRounds, recordedMax jsv.Value
		if complete {
			total, avg = sum(rounds), plainAverage(rounds)
			if len(rounds) > 0 {
				maxRounds = maxOf(rounds)
			}
		}
		if len(recorded) > 0 {
			recordedMax = maxOf(recorded)
		}
		coverage := "partial"
		if allRecorded {
			coverage = "recorded-only"
		}
		byRisk.Set(risk, jsv.O("tasks", nullIf(len(rows)), "entered_first_review", nullIf(reviewed), "first_review_passed", nullIf(passes),
			"first_pass_rate", rate,
			"not_yet_reviewed", idsOf(rows, func(t *jsv.Object) bool { return jsv.Truthy(t.Get("not_yet_reviewed")) }),
			"pending_first_review", idsOf(rows, func(t *jsv.Object) bool { return jsv.Truthy(t.Get("pending_first_review")) }),
			"failed", idsOf(rows, func(t *jsv.Object) bool {
				reviews, _ := jsv.Arr(t.Get("reviews"))
				return len(reviews) > 0 && jsv.Get(reviews[len(reviews)-1], "judgment") == "fail"
			}),
			"stopped", idsOf(rows, func(t *jsv.Object) bool { return t.Get("state") == "cancelled" }),
			"unfinished", idsOf(rows, func(t *jsv.Object) bool { return !terminalState(t.Get("state")) }),
			"rework", jsv.O("total_rounds", total, "average_rounds", avg, "max_rounds", maxRounds,
				"recorded_total_rounds", nullIf(sum(recorded)), "recorded_average_rounds", plainAverage(recorded), "recorded_max_rounds", recordedMax,
				"coverage", coverage)))
	}
	reasons := jsv.NewObject()
	byCategory := map[string][]*jsv.Object{}
	for _, task := range tasks {
		iterations, _ := jsv.Arr(jsv.Get(task.Get("rework"), "iterations"))
		for _, r := range iterations {
			round := r.(*jsv.Object)
			list, _ := jsv.Arr(round.Get("reasons"))
			for _, reason := range list {
				e := round.Clone()
				e.Set("category", jsv.Get(reason, "category"))
				e.Set("note", jsv.Get(reason, "note"))
				c := jsv.Get(reason, "category").(string)
				byCategory[c] = append(byCategory[c], e)
			}
		}
	}
	type group struct {
		key      string
		evidence []*jsv.Object
	}
	var groups []*group
	index := map[string]*group{}
	for _, c := range reworkCategories {
		list := make([]jsv.Value, len(byCategory[c]))
		for i, e := range byCategory[c] {
			list[i] = e
			key := c
			if c == "unknown" {
				n, _ := jsv.Get(e, "note").(string)
				key = c + ":" + jsv.Trim(nonWord.ReplaceAllString(jsv.ToLower(n), " "))
			}
			g, ok := index[key]
			if !ok {
				g = &group{key: key}
				index[key] = g
				groups = append(groups, g)
			}
			g.evidence = append(g.evidence, e)
		}
		reasons.Set(c, list)
	}
	suggestions := []jsv.Value{}
	for _, g := range groups {
		distinct := map[string]bool{}
		var taskIDs []jsv.Value
		for _, e := range g.evidence {
			root := ""
			if r := e.Get("root"); !jsv.IsNullish(r) {
				root = jsString(r)
			}
			distinct[root+"\x00"+jsString(e.Get("task_id"))+":"+jsString(e.Get("round"))] = true
			if !valueIn(e.Get("task_id"), taskIDs) {
				taskIDs = append(taskIDs, e.Get("task_id"))
			}
		}
		if len(distinct) < 2 {
			continue
		}
		evidence := make([]jsv.Value, len(g.evidence))
		for i, e := range g.evidence {
			evidence[i] = e
		}
		suggestions = append(suggestions, jsv.O("signal", "repeated-rework-reason", "category", g.evidence[0].Get("category"),
			"task_ids", taskIDs, "evidence", evidence))
	}
	reviewRounds, scored := 0, 0
	missing := []jsv.Value{}
	for _, t := range tasks {
		reviews, _ := jsv.Arr(t.Get("reviews"))
		reviewRounds += len(reviews)
		for _, r := range reviews {
			if jsv.Truthy(jsv.Get(r, "score")) {
				scored++
			}
		}
		gaps, _ := jsv.Arr(t.Get("gaps"))
		for _, message := range gaps {
			m := jsv.NewObject()
			if jsv.Truthy(t.Get("root")) {
				m.Set("root", t.Get("root"))
			}
			m.Set("task_id", t.Get("task_id"))
			m.Set("message", message)
			missing = append(missing, m)
		}
	}
	coverage := jsv.O("tasks", len(tasks), "review_rounds", reviewRounds, "scored_rounds", scored, "missing", missing, "errors", errs)
	return summary{sourceUnavailable: unavailable, byRisk: byRisk, reasons: reasons, suggestions: suggestions, coverage: coverage}
}

var reportLimitations = []string{"Counts cover recorded events only; unavailable history is not zero.", "No model calls, task creation or automatic follow-up."}

func nextSteps(suggestions []jsv.Value) []jsv.Value {
	if len(suggestions) > 0 {
		return jsv.A("Submit one L2 proposal for explicit user approval; then stop.")
	}
	return []jsv.Value{}
}

func stopReason(failed bool, previous jsv.Value, fingerprint string, tasks, errs, suggestions int) string {
	switch {
	case failed:
		return "source-error"
	case previous == fingerprint:
		return "unchanged"
	case tasks == 0 && errs == 0:
		return "no-input"
	case suggestions > 0:
		return "complete"
	}
	return "no-candidate"
}

func taskValues(tasks []*jsv.Object) []jsv.Value {
	out := make([]jsv.Value, len(tasks))
	for i, t := range tasks {
		out[i] = t
	}
	return out
}

// readStatsReport is readStatsReport in the Workkeel 2.x module
// workkeel-stats-report.
func (s *session) readStatsReport(target string, settings reportSettings) (*jsv.Object, error) {
	w, err := newReportWindow(settings)
	if err != nil {
		return nil, err
	}
	observed, err := s.observeSource(target, w)
	if err != nil {
		return nil, err
	}
	sum := summarize(observed.tasks, observed.errors, false)
	period, err := reportPeriod(w)
	if err != nil {
		return nil, err
	}
	sources := make([]jsv.Value, len(observed.sources))
	for i, src := range observed.sources {
		sources[i] = src
	}
	fingerprint := compactSHA(jsv.O("period", period, "rules", reportRules(), "version", reportRulesVersion, "sources", sources, "errors", observed.errors))
	input := jsv.O("fingerprint", fingerprint, "sources", sources)
	if len(observed.excluded) > 0 {
		input.Set("excluded", observed.excluded)
	}
	return jsv.O("schema_version", "workkeel.stats-report/v1", "authority", "observation-only", "mutation_status", "no-write", "model_called", false,
		"rules_version", reportRulesVersion, "rules", reportRules(), "period", period, "input", input, "by_risk", sum.byRisk,
		"tasks", taskValues(observed.tasks), "reasons", sum.reasons, "suggestions", sum.suggestions, "coverage", sum.coverage,
		"stop_reason", stopReason(sum.sourceUnavailable, w.previous, fingerprint, len(observed.tasks), len(observed.errors), len(sum.suggestions)),
		"next_steps", nextSteps(sum.suggestions), "limitations", jsv.Norm(reportLimitations)), nil
}

// readSourceList is readSourceList in the Workkeel 2.x module
// workkeel-stats-report.
func readSourceList(file string) ([]string, error) {
	abs, err := resolvePath(file)
	if err != nil {
		return nil, err
	}
	base := filepath.Dir(abs)
	info, err := os.Stat(file)
	if err == nil && info.IsDir() {
		return nil, &jsError{msg: "EISDIR: illegal operation on a directory, read", code: "EISDIR"}
	}
	data, err := readTextFile(file)
	if err != nil {
		return nil, fsError(err, "open", file)
	}
	var out []string
	for _, line := range regexp.MustCompile(`\r?\n`).Split(data, -1) {
		line = jsv.Trim(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if filepath.IsAbs(line) {
			out = append(out, filepath.Clean(line))
		} else {
			out = append(out, filepath.Join(base, line))
		}
	}
	return out, nil
}

// readMultiSourceStatsReport is readMultiSourceStatsReport in the Workkeel 2.x
// module workkeel-stats-report.
func (s *session) readMultiSourceStatsReport(roots []string, settings reportSettings) (*jsv.Object, error) {
	if len(roots) == 0 {
		return nil, plain("At least one --project or --projects-file entry is required")
	}
	w, err := newReportWindow(settings)
	if err != nil {
		return nil, err
	}
	period, err := reportPeriod(w)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	excludedSources := []jsv.Value{}
	type observed struct {
		root string
		observedSource
	}
	var all []observed
	for _, input := range roots {
		root, err := resolvePath(input)
		if err != nil {
			return nil, err
		}
		real, realErr := realpath(root)
		if realErr != nil && isStop(realErr) {
			return nil, realErr
		}
		rule := backupPathRule(root)
		if rule == "" && realErr == nil {
			rule = backupPathRule(real)
		}
		if rule != "" {
			excludedSources = append(excludedSources, jsv.O("root", root, "rule", rule))
			continue
		}
		key := root
		if realErr == nil {
			key = real
		}
		if seen[key] {
			excludedSources = append(excludedSources, jsv.O("root", root, "rule", "duplicate"))
			continue
		}
		seen[key] = true
		result, err := func() (observedSource, error) {
			if realErr != nil {
				return observedSource{}, plain("Source is not a readable directory")
			}
			dir, err := isDirectory(real)
			if err != nil {
				return observedSource{}, err
			}
			if !dir {
				return observedSource{}, plain("Source is not a readable directory")
			}
			return s.observeSource(root, w)
		}()
		if err != nil {
			if isStop(err) {
				return nil, err
			}
			result = observedSource{format: "unknown", errors: jsv.A(jsv.O("message", errorMessage(err))), excluded: []jsv.Value{}}
		}
		all = append(all, observed{root, result})
	}
	sourceLevel := func(e jsv.Value) bool {
		o := jsv.Obj(e)
		return !o.Has("task_id") && !o.Has("path") && !o.Has("source")
	}
	sources := []jsv.Value{}
	failed := 0
	var statuses []string
	for _, o := range all {
		sum := summarize(o.tasks, o.errors, false)
		isFailed := sum.sourceUnavailable
		for _, e := range o.errors {
			if sourceLevel(e) {
				isFailed = true
			}
		}
		status := "ok"
		if isFailed {
			status = "failed"
			failed++
		} else if len(o.errors) > 0 {
			status = "partial"
		}
		statuses = append(statuses, status)
		srcs := make([]jsv.Value, len(o.sources))
		for i, x := range o.sources {
			srcs[i] = x
		}
		coverage := sum.coverage.Clone()
		coverage.Set("excluded", o.excluded)
		sources = append(sources, jsv.O("root", o.root, "format", o.format, "status", status,
			"fingerprint", compactSHA(jsv.O("period", period, "rules", reportRules(), "version", reportRulesVersion, "sources", srcs, "errors", o.errors)),
			"by_risk", sum.byRisk, "coverage", coverage))
	}
	var tasks []*jsv.Object
	inputs, duplicates := []jsv.Value{}, []jsv.Value{}
	kept := map[string]string{}
	for _, o := range all {
		for i, task := range o.tasks {
			input := o.sources[i]
			key := jsString(task.Get("task_id")) + "\x00" + jsString(input.Get("task_sha256"))
			if root, ok := kept[key]; ok {
				duplicates = append(duplicates, jsv.O("task_id", task.Get("task_id"), "task_sha256", input.Get("task_sha256"), "counted_in", root, "skipped_in", o.root))
				continue
			}
			kept[key] = o.root
			withRoot := jsv.O("root", o.root)
			for _, k := range task.Keys() {
				withRoot.Set(k, task.Get(k))
			}
			rework := jsv.Obj(task.Get("rework")).Clone()
			iterations, _ := jsv.Arr(rework.Get("iterations"))
			rooted := make([]jsv.Value, len(iterations))
			for j, r := range iterations {
				x := jsv.O("root", o.root)
				for _, k := range jsv.Obj(r).Keys() {
					x.Set(k, jsv.Get(r, k))
				}
				rooted[j] = x
			}
			rework.Set("iterations", rooted)
			withRoot.Set("rework", rework)
			tasks = append(tasks, withRoot)
			in := jsv.O("root", o.root)
			for _, k := range input.Keys() {
				in.Set(k, input.Get(k))
			}
			inputs = append(inputs, in)
		}
	}
	errs := []jsv.Value{}
	for _, o := range all {
		for _, e := range o.errors {
			x := jsv.O("root", o.root)
			for _, k := range jsv.Obj(e).Keys() {
				x.Set(k, jsv.Get(e, k))
			}
			errs = append(errs, x)
		}
	}
	sum := summarize(tasks, errs, failed > 0)
	rootPrints := make([]jsv.Value, len(sources))
	for i, src := range sources {
		rootPrints[i] = jsv.O("root", jsv.Get(src, "root"), "fingerprint", jsv.Get(src, "fingerprint"))
	}
	fingerprint := compactSHA(jsv.O("period", period, "rules", multiRules(), "version", reportRulesVersion, "sources", rootPrints,
		"excluded_sources", excludedSources, "duplicates", duplicates))
	count := func(status string) int {
		n := 0
		for _, s := range statuses {
			if s == status {
				n++
			}
		}
		return n
	}
	coverage := sum.coverage.Clone()
	coverage.Set("duplicates", duplicates)
	coverage.Set("complete", failed == 0 && len(errs) == 0)
	coverage.Set("sources", jsv.O("requested", len(roots), "read", len(sources), "ok", count("ok"), "partial", count("partial"),
		"failed", failed, "excluded", len(excludedSources)))
	limitations := append(jsv.Norm(reportLimitations).([]jsv.Value), "Merged counts cover readable sources only. A failed source is listed, not counted as zero.")
	return jsv.O("schema_version", "workkeel.stats-multi-report/v1", "authority", "observation-only", "mutation_status", "no-write", "model_called", false,
		"rules_version", reportRulesVersion, "rules", multiRules(), "period", period, "input", jsv.O("fingerprint", fingerprint, "sources", inputs),
		"sources", sources, "excluded_sources", excludedSources, "by_risk", sum.byRisk, "tasks", taskValues(tasks), "reasons", sum.reasons,
		"suggestions", sum.suggestions, "coverage", coverage,
		"stop_reason", stopReason(failed > 0, w.previous, fingerprint, len(tasks), len(errs), len(sum.suggestions)),
		"next_steps", nextSteps(sum.suggestions), "limitations", limitations), nil
}

// strictFailure is strictFailure in the Workkeel 2.x module
// workkeel-stats-report.
func strictFailure(report *jsv.Object) bool {
	reason := report.Get("stop_reason")
	errs, _ := jsv.Arr(jsv.Get(report.Get("coverage"), "errors"))
	return reason == "source-error" || reason == "wall-clock-limit" || len(errs) > 0
}

// formatStatsReport is formatStatsReport in the Workkeel 2.x module
// workkeel-stats-report.
func formatStatsReport(report *jsv.Object) string {
	show := func(v jsv.Value) string {
		if v == nil {
			return "unknown"
		}
		return jsString(v)
	}
	period := report.Get("period")
	input := report.Get("input")
	lines := []string{"# Workkeel stats report", "",
		"Period: " + jsString(jsv.Get(period, "since")) + " to " + jsString(jsv.Get(period, "until")) + " (" + jsString(jsv.Get(period, "timezone")) + "; start included, cutoff excluded).", "",
		"Rules: " + jsString(report.Get("rules_version")) + ". Input fingerprint: `" + jsString(jsv.Get(input, "fingerprint")) + "`.", "",
		"Stop reason: " + jsString(report.Get("stop_reason")) + ".", ""}
	if r := report.Get("stop_reason"); r == "no-input" || r == "unchanged" {
		lines = append(lines, "No new input.", "")
	}
	if sources, ok := jsv.Arr(report.Get("sources")); ok {
		lines = append(lines, "## Sources", "", "| Source | Format | Status | Tasks | Errors |", "| --- | --- | --- | ---: | ---: |")
		for _, src := range sources {
			errs, _ := jsv.Arr(jsv.Get(jsv.Get(src, "coverage"), "errors"))
			lines = append(lines, "| "+jsString(jsv.Get(src, "root"))+" | "+jsString(jsv.Get(src, "format"))+" | "+jsString(jsv.Get(src, "status"))+" | "+
				jsString(jsv.Get(jsv.Get(src, "coverage"), "tasks"))+" | "+jsv.NumberString(float64(len(errs)))+" |")
		}
		excluded, _ := jsv.Arr(report.Get("excluded_sources"))
		for _, e := range excluded {
			lines = append(lines, "| "+jsString(jsv.Get(e, "root"))+" | not read | excluded ("+jsString(jsv.Get(e, "rule"))+") | | |")
		}
		lines = append(lines, "")
	}
	lines = append(lines, "## Weekly metrics", "", "| Risk | Tasks | First passes / entered | First-pass rate | Rework total / average / max | Recorded rounds |",
		"| --- | ---: | ---: | ---: | --- | ---: |")
	byRisk := jsv.Obj(report.Get("by_risk"))
	for _, risk := range byRisk.Keys() {
		row := byRisk.Get(risk)
		rework := jsv.Get(row, "rework")
		lines = append(lines, "| "+risk+" | "+jsString(jsv.Get(row, "tasks"))+" | "+jsString(jsv.Get(row, "first_review_passed"))+" / "+jsString(jsv.Get(row, "entered_first_review"))+
			" | "+show(jsv.Get(row, "first_pass_rate"))+" | "+show(jsv.Get(rework, "total_rounds"))+" / "+show(jsv.Get(rework, "average_rounds"))+" / "+show(jsv.Get(rework, "max_rounds"))+
			" | "+jsString(jsv.Get(rework, "recorded_total_rounds"))+" |")
	}
	coverage := report.Get("coverage")
	missing, _ := jsv.Arr(jsv.Get(coverage, "missing"))
	errs, _ := jsv.Arr(jsv.Get(coverage, "errors"))
	lines = append(lines, "", "## Coverage and candidates", "",
		"Scored review rounds: "+jsString(jsv.Get(coverage, "scored_rounds"))+" / "+jsString(jsv.Get(coverage, "review_rounds"))+". Missing-data records: "+
			jsv.NumberString(float64(len(missing)))+". Source errors: "+jsv.NumberString(float64(len(errs)))+".", "")
	suggestions, _ := jsv.Arr(report.Get("suggestions"))
	if len(suggestions) == 0 {
		lines = append(lines, "No qualifying candidate.", "")
	}
	for _, sg := range suggestions {
		ids, _ := jsv.Arr(jsv.Get(sg, "task_ids"))
		parts := make([]string, len(ids))
		for i, id := range ids {
			parts[i] = jsString(id)
		}
		lines = append(lines, "- "+jsString(jsv.Get(sg, "signal"))+": "+jsString(jsv.Get(sg, "category"))+"; tasks "+strings.Join(parts, ", ")+". Evidence is retained in the complete record below.")
	}
	steps, _ := jsv.Arr(report.Get("next_steps"))
	lines = append(lines, "")
	for _, step := range steps {
		lines = append(lines, jsString(step))
	}
	lines = append(lines, "", "## Complete observation record", "", "```json", jsv.Stringify(report), "```", "")
	return strings.Join(lines, "\n")
}
