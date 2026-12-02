package native

import (
	"math"
	"strings"
	"unicode/utf8"

	"github.com/zsz1210/workkeel/internal/jsv"
)

var rubrics = []struct {
	name     string
	criteria []string
}{
	{"code", []string{"requirements", "correctness", "tests", "maintainability"}},
	{"non-code", []string{"requirements"}},
}

// objectPrototypeNames are the names a property read finds on
// Object.prototype; RUBRICS[name] for one of them is not undefined.
var objectPrototypeNames = []string{"constructor", "__proto__", "__defineGetter__", "__defineSetter__", "__lookupGetter__",
	"__lookupSetter__", "hasOwnProperty", "isPrototypeOf", "propertyIsEnumerable", "toString", "valueOf", "toLocaleString"}

var findingLevels = []string{"P1", "P2", "P3"}

func label(v jsv.Value) bool {
	if v == nil {
		return true
	}
	s, ok := v.(string)
	return ok && jsv.Trim(s) != "" && jsv.Len(s) <= 200
}

func note(v jsv.Value) bool {
	s, ok := v.(string)
	return ok && jsv.Trim(s) != "" && jsv.Len(s) <= 1000
}

// scoreKeys is keys() in the Workkeel 2.x module workkeel-scoring. Node finds
// the first key outside allowed and tests it for truthiness, so when that first
// key is "" no unknown field is reported, even if a later key is also not
// allowed.
func scoreKeys(v jsv.Value, allowed, required []string) error {
	o := jsv.Obj(v)
	if o == nil {
		return plain("must be an object")
	}
	for _, k := range o.Keys() {
		if !contains(allowed, k) {
			if k != "" {
				return plain("unknown field " + k)
			}
			break
		}
	}
	for _, k := range required {
		if !o.Has(k) {
			return plain("missing field " + k)
		}
	}
	return nil
}

func isInteger(v jsv.Value) bool {
	n, ok := v.(float64)
	return ok && !math.IsInf(n, 0) && n == math.Trunc(n)
}

// validateReviewScore is validateReviewScore in the Workkeel 2.x module
// workkeel-scoring.
func validateReviewScore(score jsv.Value) (*jsv.Object, error) {
	if err := scoreKeys(score, []string{"model", "reasoning_effort", "external_score", "findings"}, []string{"external_score"}); err != nil {
		return nil, err
	}
	sc := score.(*jsv.Object)
	for _, k := range []string{"model", "reasoning_effort"} {
		if v := sc.Get(k); !jsv.IsUndefined(v) && !label(v) {
			return nil, plain(k + " must be a short label or null")
		}
	}
	ext := sc.Get("external_score")
	if err := scoreKeys(ext, []string{"reviewer_model", "rubric", "scores", "total"}, []string{"rubric", "scores"}); err != nil {
		return nil, err
	}
	e := ext.(*jsv.Object)
	if v := e.Get("reviewer_model"); !jsv.IsUndefined(v) && !label(v) {
		return nil, plain("reviewer_model must be a short label or null")
	}
	key := jsString(e.Get("rubric"))
	if contains(objectPrototypeNames, key) {
		return nil, stopInput("Review rubric %q is not supported: choose another name", key)
	}
	var criteria []string
	for _, r := range rubrics {
		if r.name == key {
			criteria = r.criteria
		}
	}
	if criteria == nil {
		return nil, plain("rubric must be one of code, non-code")
	}
	if err := scoreKeys(e.Get("scores"), criteria, criteria); err != nil {
		return nil, err
	}
	scores := e.Get("scores").(*jsv.Object)
	total := 0.0
	for _, c := range criteria {
		v := scores.Get(c)
		if !isInteger(v) || v.(float64) < 1 || v.(float64) > 5 {
			return nil, plain("each score is an integer from 1 to 5")
		}
	}
	for _, c := range criteria {
		total += scores.Get(c).(float64)
	}
	if t := e.Get("total"); !jsv.IsUndefined(t) && !jsv.StrictEqual(t, total) {
		return nil, plain("total must equal the sum of the scores")
	}
	findingsValue := nullish(sc.Get("findings"), []jsv.Value{})
	list, ok := jsv.Arr(findingsValue)
	if !ok || len(list) > 64 {
		return nil, plain("findings must be a bounded list")
	}
	findings := []jsv.Value{}
	for _, f := range list {
		if err := scoreKeys(f, []string{"level", "note"}, []string{"level", "note"}); err != nil {
			return nil, err
		}
		level, _ := jsv.Get(f, "level").(string)
		if !contains(findingLevels, level) || !note(jsv.Get(f, "note")) {
			return nil, plain("finding needs a P1-P3 level and a short note")
		}
	}
	for _, f := range list {
		findings = append(findings, jsv.O("level", jsv.Get(f, "level"), "note", jsv.Get(f, "note")))
	}
	normalized := jsv.NewObject()
	for _, c := range criteria {
		normalized.Set(c, scores.Get(c))
	}
	return jsv.O("model", nullish(sc.Get("model"), nil), "reasoning_effort", nullish(sc.Get("reasoning_effort"), nil),
		"external_score", jsv.O("reviewer_model", nullish(e.Get("reviewer_model"), nil), "rubric", e.Get("rubric"), "scores", normalized,
			"total", total, "max", len(criteria)*5),
		"findings", findings), nil
}

// readReviewEvidence is readReviewEvidence in the Workkeel 2.x module
// workkeel-scoring.
func readReviewEvidence(target string, review, ref jsv.Value) (string, error) {
	path, _ := jsv.Get(ref, "path").(string)
	if jsv.Get(ref, "source") != "candidate" {
		file, err := readTaskFile(target, path, false)
		if err != nil {
			return "", err
		}
		return file.content, nil
	}
	blob, err := readNativeGitBytes(target, []string{"cat-file", "blob", jsString(jsv.Get(review, "revision")) + ":" + path})
	if err != nil {
		return "", err
	}
	if !utf8.Valid(blob) {
		return "", plain("The encoded data was not valid for encoding utf-8")
	}
	return strings.TrimPrefix(string(blob), "\uFEFF"), nil
}

// deliveredPaths is the set of every path any delivery of the task recorded.
func deliveredPaths(item *jsv.Object) map[string]bool {
	deliveries := []jsv.Value{item.Get("delivery")}
	attempts, _ := jsv.Arr(item.Get("attempts"))
	for _, a := range attempts {
		deliveries = append(deliveries, jsv.Get(a, "delivery"))
	}
	out := map[string]bool{}
	for _, d := range deliveries {
		evidence, _ := jsv.Arr(jsv.Get(d, "evidence"))
		for _, p := range evidence {
			if s, ok := jsv.Get(p, "path").(string); ok {
				out[s] = true
			}
		}
	}
	return out
}

// reviewScore is reviewScore in the Workkeel 2.x module workkeel-scoring; a nil
// result is null.
func reviewScore(target string, item *jsv.Object, review jsv.Value, errs *[]jsv.Value) (*jsv.Object, error) {
	delivered := deliveredPaths(item)
	var found []*jsv.Object
	evidence, _ := jsv.Arr(jsv.Get(review, "evidence"))
	for _, ref := range evidence {
		path, ok := jsv.Get(ref, "path").(string)
		if !ok {
			return nil, stopInput("Unsupported task record: a review evidence path is not a string")
		}
		if !strings.HasSuffix(path, ".json") || delivered[path] {
			continue
		}
		content, err := readReviewEvidence(target, review, ref)
		if err != nil {
			if isStop(err) {
				return nil, err
			}
			continue
		}
		report, err := parseJSON(content)
		if isStop(err) {
			return nil, err
		}
		if err != nil {
			continue
		}
		if jsv.Get(report, "schema_version") != "workkeel.review-report/v1" || jsv.IsUndefined(jsv.Get(report, "score")) {
			continue
		}
		reviewer, actor := jsv.Get(report, "reviewer"), jsv.Get(review, "actor")
		if !jsv.StrictEqual(jsv.Get(report, "task_id"), item.Get("id")) || !jsv.StrictEqual(jsv.Get(report, "revision"), jsv.Get(review, "revision")) ||
			!jsv.StrictEqual(jsv.Get(report, "judgment"), jsv.Get(review, "judgment")) ||
			!jsv.StrictEqual(jsv.Get(reviewer, "agent_id"), jsv.Get(actor, "agent_id")) ||
			!jsv.StrictEqual(jsv.Get(reviewer, "principal_id"), jsv.Get(actor, "principal_id")) {
			*errs = append(*errs, jsv.O("task_id", item.Get("id"), "path", path, "message", "Score source differs from the actual reviewer, task, candidate or judgment"))
			continue
		}
		score := jsv.Get(report, "score")
		if o := jsv.Obj(score); o != nil {
			o.Delete("self_eval")
		}
		normalized, err := validateReviewScore(score)
		if err != nil {
			if isStop(err) {
				return nil, err
			}
			*errs = append(*errs, jsv.O("task_id", item.Get("id"), "path", path, "message", "Invalid score: "+errorMessage(err)))
			return nil, nil
		}
		found = append(found, normalized)
	}
	distinct := map[string]bool{}
	for _, f := range found {
		distinct[jsv.Compact(f)] = true
	}
	if len(distinct) > 1 {
		*errs = append(*errs, jsv.O("task_id", item.Get("id"), "message", "Conflicting reviewer scores; left unknown"))
		return nil, nil
	}
	if len(found) == 0 {
		return nil, nil
	}
	return found[0], nil
}

func rejectedAttempts(item *jsv.Object) []jsv.Value {
	attempts, _ := jsv.Arr(item.Get("attempts"))
	var out []jsv.Value
	for _, a := range attempts {
		if jsv.Get(a, "kind") == "rejected" {
			out = append(out, a)
		}
	}
	return out
}

// taskScoreRecord is taskScoreRecord in the Workkeel 2.x module
// workkeel-scoring.
func taskScoreRecord(target string, item *jsv.Object, errs *[]jsv.Value) (*jsv.Object, error) {
	rejected := rejectedAttempts(item)
	var reviews []jsv.Value
	for _, a := range rejected {
		reviews = append(reviews, jsv.Get(a, "review"))
	}
	if jsv.Truthy(item.Get("review")) {
		reviews = append(reviews, item.Get("review"))
	}
	if len(reviews) == 0 {
		return nil, nil
	}
	scored := make([]*jsv.Object, len(reviews))
	for i, review := range reviews {
		s, err := reviewScore(target, item, review, errs)
		if err != nil {
			return nil, err
		}
		scored[i] = s
	}
	reasons := []jsv.Value{}
	for i, attempt := range rejected {
		var listed []jsv.Value
		if scored[i] != nil {
			findings, _ := jsv.Arr(scored[i].Get("findings"))
			for _, f := range findings {
				if jsv.Get(f, "level") != "P3" {
					listed = append(listed, f)
				}
			}
		}
		if len(listed) > 0 {
			for _, f := range listed {
				reasons = append(reasons, jsv.O("round", i+1, "level", jsv.Get(f, "level"), "note", jsv.Get(f, "note")))
			}
		} else {
			reasons = append(reasons, jsv.O("round", i+1, "level", nil, "note", jsv.Get(attempt, "summary")))
		}
	}
	last := -1
	for i := len(scored) - 1; i >= 0; i-- {
		if scored[i] != nil {
			last = i
			break
		}
	}
	var model, effort, external jsv.Value
	if last >= 0 {
		latest := scored[last]
		model, effort = nullish(latest.Get("model"), nil), nullish(latest.Get("reasoning_effort"), nil)
		ext := jsv.Obj(latest.Get("external_score")).Clone()
		ext.Set("review_round", last+1)
		external = ext
	}
	return jsv.O("task_id", item.Get("id"), "risk", taskRisk(item), "model", model, "reasoning_effort", effort,
		"external_score", external, "rework", jsv.O("rounds", len(rejected), "reasons", reasons)), nil
}

// average is average in the Workkeel 2.x module workkeel-scoring.
func average(values []float64) jsv.Value {
	if len(values) == 0 {
		return nil
	}
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	return jsRound(sum/float64(len(values))*100) / 100
}

// readScoreStats is readScoreStats in the Workkeel 2.x module workkeel-scoring.
func (s *session) readScoreStats(target string) (*jsv.Object, error) {
	errs := []jsv.Value{}
	var records []*jsv.Object
	summaries, err := s.listTaskItems(target, listOptions{isolateErrors: true})
	if err != nil {
		return nil, err
	}
	for _, summary := range summaries {
		if summary.Get("mode") != "task-first" {
			errs = append(errs, jsv.O("task_id", summary.Get("id"), "message", "Task record unavailable"))
			continue
		}
		item, err := readNativeTask(target, summary.Get("id"))
		if err != nil {
			return nil, err
		}
		record, err := taskScoreRecord(target, item, &errs)
		if err != nil {
			return nil, err
		}
		if record != nil {
			records = append(records, record)
		}
	}
	byRisk := jsv.NewObject()
	for _, tier := range riskTiers {
		var rows []*jsv.Object
		for _, r := range records {
			if r.Get("risk") == tier {
				rows = append(rows, r)
			}
		}
		if len(rows) == 0 {
			continue
		}
		scores := jsv.NewObject()
		for _, rubric := range rubrics {
			var scored []*jsv.Object
			for _, r := range rows {
				if ext := jsv.Obj(r.Get("external_score")); ext != nil && ext.Get("rubric") == rubric.name {
					scored = append(scored, ext)
				}
			}
			if len(scored) == 0 {
				continue
			}
			totals := make([]float64, len(scored))
			for i, sc := range scored {
				totals[i] = sc.Get("total").(float64)
			}
			byCriterion := jsv.NewObject()
			for _, c := range rubric.criteria {
				values := make([]float64, len(scored))
				for i, sc := range scored {
					values[i] = jsv.Get(sc.Get("scores"), c).(float64)
				}
				byCriterion.Set(c, average(values))
			}
			scores.Set(rubric.name, jsv.O("tasks", len(scored), "max", len(rubric.criteria)*5, "average_total", average(totals),
				"average_by_criterion", byCriterion))
		}
		levels := map[string]int{"P1": 0, "P2": 0, "unclassified": 0}
		rounds := make([]float64, len(rows))
		maxRounds := math.Inf(-1)
		total, reworked := 0.0, 0
		for i, r := range rows {
			rework := r.Get("rework")
			reasons, _ := jsv.Arr(jsv.Get(rework, "reasons"))
			for _, reason := range reasons {
				level, ok := jsv.Get(reason, "level").(string)
				if !ok {
					level = "unclassified"
				}
				levels[level]++
			}
			rounds[i] = jsv.Get(rework, "rounds").(float64)
			total += rounds[i]
			maxRounds = math.Max(maxRounds, rounds[i])
			if rounds[i] != 0 {
				reworked++
			}
		}
		byRisk.Set(tier, jsv.O("tasks", len(rows), "scores", scores, "rework", jsv.O("total_rounds", total, "average_rounds", average(rounds),
			"max_rounds", maxRounds, "tasks_reworked", reworked,
			"reasons_by_level", jsv.O("P1", levels["P1"], "P2", levels["P2"], "unclassified", levels["unclassified"]))))
	}
	return jsv.O("schema_version", "workkeel.stats/v1", "authority", "observation-only", "mutation_status", "no-write",
		"by_risk", byRisk, "records", records, "errors", errs,
		"limitations", jsv.A("Scores are statistics only. They never trigger rework or block acceptance; the risk-tier review rules decide that.",
			"Only the actual reviewer's own workkeel.review-report/v1 file for that candidate and judgment is scored; author or delivered reports are ignored. Rework reasons without P-level findings use the rework summary.")), nil
}

// taskObservationRecord is taskObservationRecord in the Workkeel 2.x module
// workkeel-scoring.
func taskObservationRecord(target string, item *jsv.Object, errs *[]jsv.Value, cutoff float64) (*jsv.Object, error) {
	var available []jsv.Value
	for _, a := range rejectedAttempts(item) {
		available = append(available, jsv.Get(a, "review"))
	}
	if jsv.Truthy(item.Get("review")) {
		available = append(available, item.Get("review"))
	}
	history, _ := jsv.Arr(item.Get("history"))
	before := func(e jsv.Value) (bool, error) {
		at, ok := jsv.Get(e, "at").(string)
		if !ok {
			return false, stopInput("Unsupported task record: a history time is not a string")
		}
		ms, err := parseDate(at)
		return ms < cutoff, err
	}
	rounds := []jsv.Value{}
	index := 0
	for _, event := range history {
		if jsv.Get(event, "action") != "review" {
			continue
		}
		ok, err := before(event)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		actor := jsv.Get(event, "actor")
		review := jsv.Undefined
		for _, r := range available {
			ra := jsv.Get(r, "actor")
			if jsv.StrictEqual(jsv.Get(r, "revision"), jsv.Get(event, "revision")) && jsv.StrictEqual(jsv.Get(r, "judgment"), jsv.Get(event, "judgment")) &&
				jsv.StrictEqual(jsv.Get(ra, "agent_id"), jsv.Get(actor, "agent_id")) && jsv.StrictEqual(jsv.Get(ra, "principal_id"), jsv.Get(actor, "principal_id")) {
				review = r
				break
			}
		}
		agent := jsv.Get(actor, "agent_id")
		independent := !jsv.StrictEqual(agent, jsv.Get(jsv.Get(item.Get("contract"), "actor"), "agent_id")) && jsv.Truthy(agent)
		if jsv.IsUndefined(review) {
			*errs = append(*errs, jsv.O("task_id", item.Get("id"), "message", "Historical review evidence unavailable", "round", index+1))
		}
		var score jsv.Value
		if jsv.Truthy(review) && independent {
			s, err := reviewScore(target, item, review, errs)
			if err != nil {
				return nil, err
			}
			if s != nil {
				score = s
			}
		}
		evidence := jsv.Get(review, "evidence")
		if jsv.IsNullish(evidence) {
			evidence = []jsv.Value{}
		}
		rounds = append(rounds, jsv.O("round", index+1, "at", jsv.Get(event, "at"), "candidate", jsv.Get(event, "revision"), "reviewer", actor,
			"independent", independent, "judgment", jsv.Get(event, "judgment"), "score", score, "evidence", evidence, "source", event))
		index++
	}
	candidates := []jsv.Value{}
	for _, e := range history {
		if jsv.Get(e, "action") != "handoff" {
			continue
		}
		ok, err := before(e)
		if err != nil {
			return nil, err
		}
		if ok {
			candidates = append(candidates, jsv.Get(e, "revision"))
		}
	}
	has := func(v jsv.Value) bool {
		for _, c := range candidates {
			if jsv.StrictEqual(c, v) {
				return true
			}
		}
		return false
	}
	historical := item.Clone()
	if !has(jsv.Get(item.Get("delivery"), "revision")) {
		historical.Set("delivery", nil)
	}
	kept := []jsv.Value{}
	attempts, _ := jsv.Arr(item.Get("attempts"))
	for _, a := range attempts {
		if has(jsv.Get(jsv.Get(a, "delivery"), "revision")) {
			kept = append(kept, a)
		}
	}
	historical.Set("attempts", kept)
	return jsv.O("task_id", item.Get("id"), "risk", taskRisk(historical), "reviews", rounds), nil
}
