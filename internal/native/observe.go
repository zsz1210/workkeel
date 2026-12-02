package native

import (
	"path/filepath"
	"regexp"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Task observations of the Workkeel 2.x module workkeel-task-summary
// (recordTaskObservation) and the Workkeel 2.x module workkeel-iteration:
// attributed records under .ai-org/observations/<task>, written under the
// project mutation lock. They never change task state or grant acceptance.

var (
	observationSHA      = regexp.MustCompile(`^[a-f0-9]{40}(?:[a-f0-9]{24})?$`)
	observedAtPrefix    = regexp.MustCompile(`^[0-9]{4}-[0-9][0-9]-[0-9][0-9]T`)
	conversationLink    = regexp.MustCompile(`^codex://threads/[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)
	pullRequestLink     = regexp.MustCompile(`^https://github\.com/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+/pull/[1-9][0-9]*$`)
	observationFileName = regexp.MustCompile(`^[a-f0-9]{64}\.json$`)
	progressStages      = []string{"produced", "functionally_verified", "quality_accepted"}
)

const observationLimit = 64

// sha256Text is the /^[a-f0-9]{64}$/ of validateIteration.
var sha256Text = regexp.MustCompile(`^[a-f0-9]{64}$`)

// coercedTest is re.test(v) for any JSON value: String(v) first, as
// RegExp.prototype.test does (an array joins its elements; an object with
// its own toString key is a TypeError).
func coercedTest(re *regexp.Regexp, v jsv.Value) (bool, error) {
	s, err := jsToString(v)
	if err != nil {
		return false, err
	}
	return re.MatchString(s), nil
}

// boundedText is bounded/text in the observation modules: a string with a
// non-space character and at most max UTF-16 code units.
func boundedObservationText(v jsv.Value, max int) bool {
	s, ok := v.(string)
	return ok && jsv.HasNonSpace(s) && jsv.Len(s) <= max
}

// nullOrText is value === null || bounded(value, max).
func nullOrText(v jsv.Value, max int) bool { return v == nil || boundedObservationText(v, max) }

func nonNegativeSafeInteger(v jsv.Value) bool {
	n, ok := v.(float64)
	return isSafeInteger(v) && ok && n >= 0
}

// progressCount is count in the Workkeel 2.x module workkeel-iteration.
func progressCount(v jsv.Value) bool { return v == nil || nonNegativeSafeInteger(v) }

// jsGreater is a > b for the JSON values the progress checks compare:
// null is 0.
func jsGreater(a, b jsv.Value) bool {
	num := func(v jsv.Value) float64 {
		if n, ok := v.(float64); ok {
			return n
		}
		return 0
	}
	return num(a) > num(b)
}

// validateDeliveryProgress is validateDeliveryProgress in
// the Workkeel 2.x module workkeel-iteration.
func validateDeliveryProgress(p jsv.Value, value *jsv.Object) error {
	if err := exactKeys(p, append(append([]string{"total"}, progressStages...), "quality_authority"), nil); err != nil {
		return err
	}
	o := jsv.Obj(p)
	total, ok := o.Get("total").(float64)
	if !isSafeInteger(o.Get("total")) || !ok || total < 1 || total > 10000 || value.Get("candidate_revision") == nil {
		return plain("Progress requires a bounded total and exact revision")
	}
	for _, key := range progressStages {
		s := o.Get(key)
		if err := exactKeys(s, []string{"count", "evidence_ref"}, nil); err != nil {
			return err
		}
		count, ref := jsv.Get(s, "count"), jsv.Get(s, "evidence_ref")
		if !progressCount(count) || jsGreater(count, o.Get("total")) || !nullOrText(ref, 500) || count != nil && ref == nil {
			return plain("Measured progress requires evidence, including measured zero")
		}
	}
	authority := o.Get("quality_authority")
	if !nullOrText(authority, 160) ||
		jsGreater(jsv.Get(o.Get("quality_accepted"), "count"), 0.0) && authority == nil {
		return plain("Quality acceptance requires named authority")
	}
	a, b, c := jsv.Get(o.Get(progressStages[0]), "count"), jsv.Get(o.Get(progressStages[1]), "count"), jsv.Get(o.Get(progressStages[2]), "count")
	if a != nil && b != nil && jsGreater(b, a) || b != nil && c != nil && jsGreater(c, b) || a != nil && c != nil && jsGreater(c, a) {
		return plain("Progress counts contradict stage coverage")
	}
	return nil
}

// validateIteration is validateIteration in the Workkeel 2.x module
// workkeel-iteration.
func validateIteration(i jsv.Value, value *jsv.Object) error {
	if err := exactKeys(i, []string{"id", "issue_id", "hypothesis", "change", "conditions_sha256", "baseline_ref", "result_ref", "resolution", "failure_kind", "metrics"}, nil); err != nil {
		return err
	}
	o := jsv.Obj(i)
	fail := plain("Iteration requires exact candidate, issue and comparable evidence")
	if !isIdentifier96(o.Get("id")) || !isIdentifier96(o.Get("issue_id")) || !boundedObservationText(o.Get("hypothesis"), 2000) ||
		!boundedObservationText(o.Get("change"), 2000) {
		return fail
	}
	conditions, err := coercedTest(sha256Text, o.Get("conditions_sha256"))
	if err != nil {
		return err
	}
	if !conditions || !boundedObservationText(o.Get("baseline_ref"), 500) || !boundedObservationText(o.Get("result_ref"), 500) || value.Get("candidate_revision") == nil {
		return fail
	}
	if !valueIn(o.Get("resolution"), jsv.A("unresolved", "improved", "resolved")) || !valueIn(o.Get("failure_kind"), jsv.A("product", "environment", "none", "unknown")) {
		return plain("Invalid iteration outcome")
	}
	if err := exactKeys(o.Get("metrics"), iterationMetrics, nil); err != nil {
		return err
	}
	for _, k := range iterationMetrics {
		if !progressCount(jsv.Get(o.Get("metrics"), k)) {
			return plain("Invalid iteration measurement")
		}
	}
	return nil
}

// iterationEvidence is iterationEvidence in the Workkeel 2.x module
// workkeel-iteration.
func iterationEvidence(value *jsv.Object) []jsv.Value {
	var refs []jsv.Value
	if p := value.Get("delivery_progress"); jsv.Truthy(p) {
		for _, k := range progressStages {
			if ref := jsv.Get(jsv.Get(p, k), "evidence_ref"); jsv.Truthy(ref) {
				refs = append(refs, ref)
			}
		}
	}
	if it := value.Get("iteration"); jsv.Truthy(it) {
		refs = append(refs, jsv.Get(it, "baseline_ref"), jsv.Get(it, "result_ref"))
	}
	return refs
}

// safeObservationLink is safeObservationLink in the Workkeel 2.x module
// workkeel-task-summary.
func safeObservationLink(v jsv.Value, kind string) bool {
	s, ok := v.(string)
	if !ok || jsv.Len(s) > 500 {
		return false
	}
	if kind == "conversation" {
		return conversationLink.MatchString(s)
	}
	return pullRequestLink.MatchString(s)
}

// validateObservation is validateObservation in the Workkeel 2.x module
// workkeel-task-summary.
func validateObservation(v jsv.Value, task *jsv.Object, now float64) (*jsv.Object, error) {
	if err := exactKeys(v, []string{"schema_version", "task_id", "task_version", "actor", "candidate_revision", "observed_at", "source",
		"sample_kind", "comparison_group", "checks", "links", "note"}, []string{"pre_delivery_review", "delivery_progress", "iteration"}); err != nil {
		return nil, err
	}
	value := jsv.Obj(v)
	version, _ := value.Get("task_version").(float64)
	taskVersion, _ := task.Get("version").(float64)
	if value.Get("schema_version") != "workkeel.task-observation/v1" || !jsv.StrictEqual(value.Get("task_id"), task.Get("id")) ||
		!isSafeInteger(value.Get("task_version")) || version < 1 || version > taskVersion {
		return nil, plain("Invalid task observation binding")
	}
	candidate := value.Get("candidate_revision")
	candidateOK := candidate == nil
	if !candidateOK {
		ok, err := coercedTest(observationSHA, candidate)
		if err != nil {
			return nil, err
		}
		candidateOK = ok
	}
	if !candidateOK || !boundedObservationText(value.Get("source"), 160) || !boundedObservationText(value.Get("note"), 2000) {
		return nil, plain("Invalid observation metadata")
	}
	observedAt, ok := value.Get("observed_at").(string)
	if !ok || !observedAtPrefix.MatchString(observedAt) {
		return nil, plain("Invalid observation timestamp")
	}
	at, err := parseDate(observedAt)
	if err != nil {
		return nil, err
	}
	if at != at || at > now+300000 {
		return nil, plain("Invalid observation timestamp")
	}
	group := value.Get("comparison_group")
	if !valueIn(value.Get("sample_kind"), jsv.A("real-task", "paired-experiment", "fixture", "unspecified")) ||
		!nullOrText(group, 120) {
		return nil, plain("Invalid measurement grouping")
	}
	checks, ok := jsv.Arr(value.Get("checks"))
	if !ok || len(checks) > 40 {
		return nil, plain("Invalid check inventory")
	}
	for _, check := range checks {
		if err := exactKeys(check, []string{"name", "status", "evidence_ref"}, nil); err != nil {
			return nil, err
		}
		ref := jsv.Get(check, "evidence_ref")
		if !boundedObservationText(jsv.Get(check, "name"), 160) || !valueIn(jsv.Get(check, "status"), jsv.A("pass", "fail", "unknown")) ||
			!nullOrText(ref, 500) {
			return nil, plain("Invalid check observation")
		}
	}
	if err := exactKeys(value.Get("links"), []string{"conversation", "pull_request"}, nil); err != nil {
		return nil, err
	}
	for _, kind := range []string{"conversation", "pull_request"} {
		if link := jsv.Get(value.Get("links"), kind); link != nil && !safeObservationLink(link, kind) {
			return nil, plain("Unsupported observation link")
		}
	}
	if value.Has("pre_delivery_review") {
		review := value.Get("pre_delivery_review")
		if err := exactKeys(review, []string{"review_id", "judgment", "findings_count", "evidence_ref"}, nil); err != nil {
			return nil, err
		}
		if !isIdentifier96(jsv.Get(review, "review_id")) || !valueIn(jsv.Get(review, "judgment"), jsv.A("pass", "fail")) ||
			!nonNegativeSafeInteger(jsv.Get(review, "findings_count")) || !boundedObservationText(jsv.Get(review, "evidence_ref"), 500) {
			return nil, plain("Invalid pre-delivery review")
		}
		history, _ := jsv.Arr(task.Get("history"))
		var state jsv.Value
		if i := int(version) - 1; i >= 0 && i < len(history) {
			state = jsv.Get(history[i], "state")
		}
		if candidate == nil || state != "build" {
			return nil, plain("Pre-delivery review requires a candidate and a build-stage task version")
		}
	}
	if value.Has("delivery_progress") {
		if err := validateDeliveryProgress(value.Get("delivery_progress"), value); err != nil {
			return nil, err
		}
	}
	if value.Has("iteration") {
		if err := validateIteration(value.Get("iteration"), value); err != nil {
			return nil, err
		}
	}
	return value, nil
}

// observationEvidence is checkEvidence in the Workkeel 2.x module
// workkeel-task-summary.
func observationEvidence(target string, value *jsv.Object) ([]jsv.Value, error) {
	var refs []jsv.Value
	checks, _ := jsv.Arr(value.Get("checks"))
	for _, c := range checks {
		refs = append(refs, jsv.Get(c, "evidence_ref"))
	}
	if r := value.Get("pre_delivery_review"); jsv.Truthy(r) {
		refs = append(refs, jsv.Get(r, "evidence_ref"))
	}
	refs = append(refs, iterationEvidence(value)...)
	pins := []jsv.Value{}
	for _, ref := range refs {
		if ref == nil {
			continue
		}
		path := ref.(string)
		file, err := readTaskFile(target, path, false)
		if err != nil {
			return nil, err
		}
		if jsv.Trim(file.content) == "" {
			return nil, plain("Check evidence is empty")
		}
		pins = append(pins, jsv.O("path", path, "sha256", file.digest))
	}
	return pins, nil
}

// observationRecords is the validated history observation() in the Workkeel 2.x
// module workkeel-task-summary reads: the records in file-name order, and the
// evidence pins of all of them by path (the Map pins: a path keeps the position
// of its first pin and the value of its last).
type observationRecords struct {
	exists  bool
	records []*jsv.Object
	pins    []jsv.Value
}

// observationHistory is the reading part of observation() in the Workkeel 2.x
// module workkeel-task-summary: the validated records, in directory order
// (writers look records up by unique IDs; the summary sorts them).
func (s *session) observationHistory(target string, task *jsv.Object, now float64) ([]*jsv.Object, error) {
	history, err := s.readObservations(target, task, now)
	return history.records, err
}

func (s *session) readObservations(target string, task *jsv.Object, now float64) (observationRecords, error) {
	ref := ".ai-org/observations/" + jsString(task.Get("id"))
	var out observationRecords
	pinIndex := map[string]int{}
	exists, err := existsEntry(target, ref)
	if err != nil || !exists {
		return out, err
	}
	out.exists = true
	directory, err := safeDirectory(target, ref)
	if err != nil {
		return out, err
	}
	names, err := readdirSorted(directory)
	if err != nil {
		return out, err
	}
	if len(names) > observationLimit {
		return out, plain("Observation history exceeds limit")
	}
	project, err := s.readTaskProject(target)
	if err != nil {
		return out, err
	}
	var records []*jsv.Object
	reviewIDs, iterationIDs := map[string]bool{}, map[string]bool{}
	for _, name := range names {
		if !observationFileName.MatchString(name) {
			return out, plain("Invalid observation file")
		}
		input, err := readTaskContractInput(target, ref+"/"+name)
		if err != nil {
			return out, err
		}
		doc := input.document
		if err := exactKeys(doc, []string{"record", "sha256"}, nil); err != nil {
			return out, err
		}
		record := jsv.Get(doc, "record")
		if err := exactKeys(record, []string{"value", "evidence"}, nil); err != nil {
			return out, err
		}
		if !jsv.StrictEqual(jsv.Get(doc, "sha256"), name[:len(name)-5]) || digest(record) != jsv.Get(doc, "sha256") {
			return out, plain("Observation integrity failure")
		}
		value, err := validateObservation(jsv.Get(record, "value"), task, now)
		if err != nil {
			return out, err
		}
		if err := assertActor(project.policy, value.Get("actor")); err != nil {
			return out, err
		}
		pins, err := observationEvidence(target, value)
		if err != nil {
			return out, err
		}
		if digest(pins) != digest(jsv.Get(record, "evidence")) {
			return out, plain("Observation evidence changed")
		}
		stored, _ := jsv.Arr(jsv.Get(record, "evidence"))
		for _, pin := range stored {
			// The pins equal the recomputed ones, so each path is a string.
			// A JavaScript Map keeps insertion order for every key.
			path := jsString(jsv.Get(pin, "path"))
			if i, ok := pinIndex[path]; ok {
				out.pins[i] = pin
			} else {
				pinIndex[path] = len(out.pins)
				out.pins = append(out.pins, pin)
			}
		}
		if id, ok := jsv.Get(value.Get("pre_delivery_review"), "review_id").(string); ok && id != "" {
			if reviewIDs[id] {
				return out, plain("Duplicate pre-delivery review ID in observation history")
			}
			reviewIDs[id] = true
		}
		if id, ok := jsv.Get(value.Get("iteration"), "id").(string); ok && id != "" {
			if iterationIDs[id] {
				return out, plain("Duplicate iteration ID in observation history")
			}
			iterationIDs[id] = true
		}
		records = append(records, value)
	}
	out.records = records
	return out, nil
}

// recordTaskObservation is recordTaskObservation in the Workkeel 2.x module
// workkeel-task-summary. Every check, and every stop, comes before the first
// directory or file is created.
func (s *session) recordTaskObservation(target, id string, input jsv.Value) (*jsv.Object, error) {
	return withProjectMutationLock(target, func() (*jsv.Object, error) {
		task, err := readNativeTask(target, id)
		if err != nil {
			return nil, err
		}
		if err := writerRecordShape(task); err != nil {
			return nil, err
		}
		project, err := s.readTaskProject(target)
		if err != nil {
			return nil, err
		}
		now := float64(nowMillis().UnixMilli())
		value, err := validateObservation(input, task, now)
		if err != nil {
			return nil, err
		}
		if err := assertActor(project.policy, value.Get("actor")); err != nil {
			return nil, err
		}
		pins, err := observationEvidence(target, value)
		if err != nil {
			return nil, err
		}
		record := jsv.O("value", value, "evidence", pins)
		sum := digest(record)
		records, err := s.observationHistory(target, task, now)
		if err != nil {
			return nil, err
		}
		find := func(field, key string) *jsv.Object {
			want := jsv.Get(value.Get(field), key)
			if !jsv.Truthy(value.Get(field)) {
				return nil
			}
			for _, r := range records {
				if jsv.StrictEqual(jsv.Get(r.Get(field), key), want) {
					return r
				}
			}
			return nil
		}
		previous := find("pre_delivery_review", "review_id")
		if previous != nil && digest(previous) != digest(value) {
			return nil, plain("Pre-delivery review ID already binds a different observation")
		}
		prior := find("iteration", "id")
		if prior != nil && digest(prior) != digest(value) {
			return nil, plain("Iteration ID already binds a different observation")
		}
		if previous == nil && prior == nil && !jsv.StrictEqual(value.Get("task_version"), task.Get("version")) {
			return nil, plain("Stale task observation; inspect the current task")
		}
		ref := ".ai-org/observations/" + id
		directory, err := makeDirectory(target, ref)
		if err != nil {
			return nil, err
		}
		// Keep project-local observations out of product changes and ordinary Git staging.
		ignoreRef := ".ai-org/observations/.gitignore"
		if err := durableAtomicCreate(filepath.Join(target, ignoreRef), "*\n"); err != nil {
			if errorCode(err) != "EEXIST" {
				return nil, err
			}
			file, err := readTaskFile(target, ignoreRef, false)
			if err != nil {
				return nil, err
			}
			if file.content != "*\n" {
				return nil, plain("Observation ignore policy changed; inspect before recording")
			}
		}
		path := ref + "/" + sum + ".json"
		result := func(replayed bool) *jsv.Object {
			return jsv.O("schema_version", "workkeel.observation-result/v1", "path", path, "replayed", replayed, "acceptance_granted", false)
		}
		exists, err := existsEntry(target, path)
		if err != nil {
			return nil, err
		}
		if exists {
			existing, err := readTaskContractInput(target, path)
			if err != nil {
				return nil, err
			}
			if digest(jsv.Get(existing.document, "record")) != sum || !jsv.StrictEqual(jsv.Get(existing.document, "sha256"), sum) {
				return nil, plain("Observation digest mismatch")
			}
			return result(true), nil
		}
		names, err := readDirNames(directory)
		if err != nil {
			return nil, fsError(err, "scandir", directory)
		}
		if len(names) >= observationLimit {
			return nil, plain("Observation limit reached; preserve this history")
		}
		if err := durableAtomicCreate(filepath.Join(directory, sum+".json"), jsv.FormatJSON(jsv.O("record", record, "sha256", sum))); err != nil {
			return nil, err
		}
		return result(false), nil
	})
}

// runTaskObserve is the task observe branch of runCommand in the Workkeel 2.x
// module workkeel-cli: the ID is required before the request is read.
func (s *session) runTaskObserve(line *commandLine) (*jsv.Object, error) {
	if err := allow(line, "--id", "--request"); err != nil {
		return nil, err
	}
	id, err := required(line, "--id")
	if err != nil {
		return nil, err
	}
	ref, err := required(line, "--request")
	if err != nil {
		return nil, err
	}
	input, err := readTaskContractInput(line.target, ref)
	if err != nil {
		return nil, err
	}
	return s.recordTaskObservation(line.target, id, input.document)
}
