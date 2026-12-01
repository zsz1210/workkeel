package native

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// This file is the read-only host usage reader of src/workkeel-usage-reader.mjs
// as `task metrics` uses it. Task metrics read every binding but keep only one
// task's runs, and every failure that concerns that task (or no task) ends in
// the same error, so the port decides, for each binding, whether it loads,
// which task it names, whether its later checks pass and, for the task asked
// for, the measurement it projects. A binding with a dispatch ticket is not
// read past its own checks (user decision D7 P9 = A: 2.x dispatch-bound usage
// is ignored, never deleted or rewritten). Any value whose JavaScript reading
// Go cannot reproduce exactly is left to Node.

const hostUsageRoot = ".ai-org/host-usage"

var (
	hostID          = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,95}$`)
	hostSHA         = regexp.MustCompile(`^[a-f0-9]{64}$`)
	hostErrorCode   = regexp.MustCompile(`^host-[a-z-]{1,90}$`)
	hostCheckpoint  = regexp.MustCompile(`^[0-9]{1,32}$`)
	hostControl     = regexp.MustCompile(`[\x00-\x1f]`)
	hostTokenKeys   = []string{"input_tokens", "cached_input_tokens", "cache_write_input_tokens", "output_tokens", "reasoning_output_tokens", "total_tokens"}
	hostActivities  = []string{"planning", "implementation", "review", "repair", "verification"}
	hostStatuses    = []string{"active", "paused", "completed", "interrupted", "stopped", "cancelled", "error"}
	hostSampleKinds = []string{"real-task", "fixture", "paired-experiment", "unspecified"}
	hostSourceState = []string{"unobserved", "partial-source", "observed", "reporter-observed", "unavailable"}
)

const (
	hostBindingLimit  = 1024
	hostRecordLimit   = 1024 * 1024
	hostResponseLimit = 4096
)

// errHostInvalid is a failed check inside the reader's try block: Node
// catches it and records an error for the binding.
var errHostInvalid = errors.New("host usage record invalid")

func hostFail() error { return errHostInvalid }

// hostNumber is number() in the reader: a nonnegative safe integer.
func hostNumber(v jsv.Value) bool {
	n, ok := v.(float64)
	return ok && isSafeIntegerFloat(n) && n >= 0
}

func inList(v jsv.Value, list []string) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	for _, item := range list {
		if s == item {
			return true
		}
	}
	return false
}

// regexTest is RegExp.prototype.test, which converts its argument to a
// string. Strings and numbers convert exactly; other values go to Node.
func regexTest(re *regexp.Regexp, v jsv.Value) (bool, error) {
	switch x := v.(type) {
	case string:
		return re.MatchString(x), nil
	case float64:
		return re.MatchString(jsString(x)), nil
	case nil:
		return re.MatchString("null"), nil
	case bool:
		if x {
			return re.MatchString("true"), nil
		}
		return re.MatchString("false"), nil
	}
	if jsv.IsUndefined(v) {
		return re.MatchString("undefined"), nil
	}
	return false, needNode("host usage value converted to a string")
}

// hostKeys is object(value, keys): a plain object with no other keys.
func hostKeys(v jsv.Value, keys ...string) error {
	o, ok := v.(*jsv.Object)
	if !ok {
		return hostFail()
	}
	for _, k := range o.Keys() {
		if !contains(keys, k) {
			return hostFail()
		}
	}
	return nil
}

func hostIdentity(v jsv.Value) error {
	if s, ok := v.(string); !ok || !hostID.MatchString(s) {
		return hostFail()
	}
	return nil
}

func hostText(v jsv.Value) error {
	if jsv.IsNullish(v) {
		return nil
	}
	s, ok := v.(string)
	if !ok || !jsv.HasNonSpace(s) || jsv.Len(s) > 160 || hostControl.MatchString(s) {
		return hostFail()
	}
	return nil
}

// hostDate is date() in the reader; it returns Date.parse of the value.
func hostDate(v jsv.Value) (float64, error) {
	s, ok := v.(string)
	if !ok || jsv.Len(s) > 40 {
		return 0, hostFail()
	}
	ms, err := parseDate(s)
	if err != nil {
		return 0, err
	}
	return ms, nil
}

func hostTokens(v jsv.Value) error {
	if err := hostKeys(v, append(append([]string{}, hostTokenKeys...), "cost_usd")...); err != nil {
		return err
	}
	if !jsv.IsNullish(jsv.Get(v, "cost_usd")) {
		return hostFail()
	}
	for _, k := range hostTokenKeys {
		if t := jsv.Get(v, k); !jsv.IsNullish(t) && !hostNumber(t) {
			return hostFail()
		}
	}
	return nil
}

func hostSHA256(v jsv.Value) bool {
	s, ok := v.(string)
	return ok && hostSHA.MatchString(s)
}

// hostIntervals is intervals(value, duration) for a duration that is a number.
func hostIntervals(value, duration jsv.Value) error {
	if jsv.IsUndefined(value) {
		return hostFail()
	}
	list, ok := jsv.Arr(value)
	if !ok || len(list) == 0 || len(list) > 128 || !hostNumber(duration) {
		return hostFail()
	}
	type span struct{ start, end float64 }
	previous := -1e300
	var out []span
	for _, v := range list {
		if err := hostKeys(v, "started_at", "completed_at"); err != nil {
			return err
		}
		a, err := hostDate(jsv.Get(v, "started_at"))
		if err != nil {
			return err
		}
		z, err := hostDate(jsv.Get(v, "completed_at"))
		if err != nil {
			return err
		}
		if a < previous || z < a {
			return hostFail()
		}
		previous = a
		if n := len(out); n > 0 && a <= out[n-1].end {
			if z > out[n-1].end {
				out[n-1].end = z
			}
		} else {
			out = append(out, span{a, z})
		}
	}
	total := 0.0
	for _, r := range out {
		total += r.end - r.start
	}
	if total != duration.(float64) {
		return hostFail()
	}
	return nil
}

// assertHostBinding is assertBinding in the reader.
func assertHostBinding(b jsv.Value, bindingID string) error {
	get := func(k string) jsv.Value { return jsv.Get(b, k) }
	source := get("source")
	responses, okResponses := jsv.Arr(get("responses"))
	reports, okReports := jsv.Arr(get("reports"))
	if get("schema_version") != "workkeel.host-usage/v1" || get("binding_id") != bindingID {
		return hostFail()
	}
	taskID := get("task_id")
	if jsv.IsNullish(taskID) {
		taskID = ""
	}
	if ok, err := regexTest(hostID, taskID); err != nil || !ok {
		return firstErr(err, hostFail())
	}
	if !inList(get("status"), hostStatuses) || !inList(jsv.Get(source, "kind"), []string{"codex-rollout", "host-report"}) {
		return hostFail()
	}
	for _, k := range []string{"thread_id", "turn_id"} {
		v := jsv.Get(source, k)
		if jsv.IsNullish(v) {
			v = ""
		}
		if ok, err := regexTest(hostID, v); err != nil || !ok {
			return firstErr(err, hostFail())
		}
	}
	if !okResponses || len(responses) > hostResponseLimit || !okReports || len(reports) > hostResponseLimit {
		return hostFail()
	}
	if !hostSHA256(get("contract_sha256")) || !hostSHA256(get("task_hash")) || !hostNumber(get("task_version")) || get("task_version").(float64) < 1 {
		return hostFail()
	}
	if _, ok := get("capture_turn_from_start").(bool); !ok || !inList(get("sample_kind"), hostSampleKinds) ||
		!hostNumber(get("assigned_responses")) || !hostNumber(get("unassigned_responses")) ||
		get("assigned_responses").(float64) > hostResponseLimit || get("unassigned_responses").(float64) > hostResponseLimit {
		return hostFail()
	}
	actor := get("actor")
	if err := hostKeys(actor, "agent_id", "principal_id"); err != nil {
		return err
	}
	for _, v := range []jsv.Value{jsv.Get(actor, "agent_id"), jsv.Get(actor, "principal_id"), get("claim_id")} {
		if err := hostIdentity(v); err != nil {
			return err
		}
	}
	if err := hostKeys(source, "kind", "path", "thread_id", "turn_id", "start_offset"); err != nil {
		return err
	}
	if offset := jsv.Get(source, "start_offset"); !jsv.IsUndefined(offset) && (!hostNumber(offset) || jsv.Get(source, "kind") != "codex-rollout") {
		return hostFail()
	}
	if a := get("activity_kind"); !jsv.IsNullish(a) && !inList(a, hostActivities) {
		return hostFail()
	}
	if activity := get("activity_reports"); !jsv.IsUndefined(activity) {
		list, ok := jsv.Arr(activity)
		if !ok || len(list) > hostResponseLimit {
			return hostFail()
		}
		seen := map[string]bool{}
		for _, r := range list {
			if err := hostKeys(r, "id", "digest"); err != nil {
				return err
			}
			if err := hostIdentity(jsv.Get(r, "id")); err != nil {
				return err
			}
			id := jsv.Get(r, "id").(string)
			if !hostSHA256(jsv.Get(r, "digest")) || seen[id] {
				return hostFail()
			}
			seen[id] = true
		}
	}
	switch jsv.Get(source, "kind") {
	case "codex-rollout":
		p, ok := jsv.Get(source, "path").(string)
		if !ok || jsv.Len(p) > 4096 || !strings.HasPrefix(p, "/") {
			return hostFail()
		}
	case "host-report":
		if !jsv.IsUndefined(jsv.Get(source, "path")) {
			return hostFail()
		}
	}
	for _, field := range []string{"created_at", "claim_at"} {
		if _, err := hostDate(get(field)); err != nil {
			return err
		}
	}
	for _, field := range []string{"observed_at", "collected_at", "last_source_at", "turn_started_at", "turn_ended_at", "stop_at", "activity_observed_at"} {
		if v := get(field); !jsv.IsNullish(v) {
			if _, err := hostDate(v); err != nil {
				return err
			}
		}
	}
	for _, field := range []string{"tool", "provider", "model", "reasoning"} {
		if err := hostText(get(field)); err != nil {
			return err
		}
	}
	for _, field := range []string{"model_mixed", "reasoning_mixed", "collection_closed"} {
		if v := get(field); !jsv.IsUndefined(v) {
			if _, ok := v.(bool); !ok {
				return hostFail()
			}
		}
	}
	if v := get("source_status"); !jsv.IsUndefined(v) && !inList(v, hostSourceState) {
		return hostFail()
	}
	if v := get("turn_terminal"); v != nil && !inList(v, []string{"completed", "interrupted"}) {
		return hostFail()
	}
	if v := get("error_code"); !jsv.IsNullish(v) {
		if s, ok := v.(string); !ok || !hostErrorCode.MatchString(s) {
			return hostFail()
		}
	}
	if err := hostTokens(get("usage")); err != nil {
		return err
	}
	if v := get("last_cumulative"); v != nil {
		if err := hostTokens(v); err != nil {
			return err
		}
	}
	if v := get("last_ordinal"); v != nil && !hostNumber(v) {
		return hostFail()
	}
	if v := get("turn_duration_ms"); v != nil && !hostNumber(v) {
		return hostFail()
	}
	if d := get("execution_duration_ms"); d == nil {
		if list, ok := jsv.Arr(get("execution_intervals")); !ok || len(list) > 0 {
			return hostFail()
		}
	} else {
		if !hostNumber(d) {
			return hostFail()
		}
		if err := hostIntervals(get("execution_intervals"), d); err != nil {
			return err
		}
	}
	seen := map[string]bool{}
	for _, entry := range responses {
		if err := hostKeys(entry, "key", "digest"); err != nil {
			return err
		}
		key := jsv.Get(entry, "key")
		if !hostSHA256(key) || !hostSHA256(jsv.Get(entry, "digest")) || seen[key.(string)] {
			return hostFail()
		}
		seen[key.(string)] = true
	}
	seen = map[string]bool{}
	for _, entry := range reports {
		if err := hostKeys(entry, "id", "digest"); err != nil {
			return err
		}
		if err := hostIdentity(jsv.Get(entry, "id")); err != nil {
			return err
		}
		id := jsv.Get(entry, "id").(string)
		if !hostSHA256(jsv.Get(entry, "digest")) || seen[id] {
			return hostFail()
		}
		seen[id] = true
	}
	assigned, unassigned := get("assigned_responses").(float64), get("unassigned_responses").(float64)
	kind := jsv.Get(source, "kind")
	if kind == "codex-rollout" && assigned+unassigned != float64(len(responses)) || kind == "host-report" && assigned != float64(len(reports)) {
		return hostFail()
	}
	if checkpoint := get("checkpoint"); checkpoint != nil {
		if err := hostKeys(checkpoint, "ino", "dev", "offset", "anchor"); err != nil {
			return err
		}
		for _, k := range []string{"ino", "dev"} {
			if ok, err := regexTest(hostCheckpoint, jsv.Get(checkpoint, k)); err != nil || !ok {
				return firstErr(err, hostFail())
			}
		}
		if !hostNumber(jsv.Get(checkpoint, "offset")) || !hostSHA256(jsv.Get(checkpoint, "anchor")) {
			return hostFail()
		}
	}
	return nil
}

// needNodeOnly keeps a hand-off to Node and drops any other error.
func needNodeOnly(err error) error {
	if isNeedNode(err) {
		return err
	}
	return nil
}

func firstErr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// readHostFile is readFile in the reader: an O_NOFOLLOW read of a regular
// file of at most max bytes that did not change while it was read.
func readHostFile(path string, max int64) (string, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|noFollowFlags, 0)
	if err != nil {
		return "", hostFail()
	}
	defer func() { _ = file.Close() }()
	before, err := file.Stat()
	if err != nil || !before.Mode().IsRegular() || before.Size() > max {
		return "", hostFail()
	}
	data, err := readAllLimited(file, before.Size()+1)
	if err != nil {
		return "", hostFail()
	}
	after, err := file.Stat()
	if err != nil || int64(len(data)) != before.Size() || after.Size() != before.Size() || mtimeMs(after) != mtimeMs(before) {
		return "", hostFail()
	}
	if !utf8.Valid(data) {
		return "", hostFail()
	}
	// TextDecoder drops a leading byte order mark.
	return utf8String(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))), nil
}

// mtimeMs is Stats.mtimeMs: seconds * 1e3 + nanoseconds / 1e6 as a double,
// so two times Node sees as equal compare equal here too.
func mtimeMs(info os.FileInfo) float64 {
	t := info.ModTime()
	return float64(t.Unix())*1e3 + float64(t.Nanosecond())/1e6
}

// readHostRecord is record() in the reader: the verified value of an envelope.
func readHostRecord(target, ref string) (jsv.Value, error) {
	dir, err := safeDirectory(target, filepath.ToSlash(filepath.Dir(ref)))
	if err != nil {
		return nil, firstErr(needNodeOnly(err), hostFail())
	}
	text, err := readHostFile(filepath.Join(dir, filepath.Base(ref)), hostRecordLimit)
	if err != nil {
		return nil, err
	}
	envelope, err := parseJSON(text)
	if isNeedNode(err) {
		return nil, err
	}
	if err != nil {
		return nil, hostFail()
	}
	if err := hostKeys(envelope, "value", "sha256"); err != nil {
		return nil, err
	}
	value := jsv.Get(envelope, "value")
	if jsv.IsUndefined(value) {
		// Node digests the text "undefined"; a binding or projection without a
		// value fails its next check either way.
		return nil, hostFail()
	}
	if digest(value) != jsv.Get(envelope, "sha256") {
		return nil, hostFail()
	}
	return value, nil
}

// hostInventory is names() in the reader.
func hostInventory(target string) ([]string, error) {
	dir, err := safeDirectory(target, hostUsageRoot)
	if err != nil {
		return nil, firstErr(needNodeOnly(err), hostFail())
	}
	ignore, err := readHostFile(filepath.Join(dir, ".gitignore"), 32)
	if err != nil || ignore != "*\n" {
		return nil, hostFail()
	}
	var out []string
	err = forEachDirEntry(dir, func(entry os.DirEntry) error {
		name := utf8String([]byte(entry.Name()))
		if name == ".gitignore" || name == ".locks" {
			return nil
		}
		if len(out) >= hostBindingLimit || !hostID.MatchString(name) || !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return hostFail()
		}
		out = append(out, name)
		return nil
	})
	if err != nil {
		return nil, hostFail()
	}
	sortStrings(out)
	return out, nil
}

// hostTaskMeasurements is readHostMeasurements in src/workkeel-usage-reader.mjs
// as readTaskMeasurements uses it: the runs of task id, in inventory order.
// A host usage error for task id, or for no task, is the error Node throws.
func (s *session) hostTaskMeasurements(target, id string) ([]jsv.Value, error) {
	unavailable := plain("Native host measurement journal unavailable")
	exists, err := existsEntry(target, hostUsageRoot)
	if err != nil {
		return nil, needNode("host usage inventory")
	}
	if !exists {
		return nil, nil
	}
	entries, err := hostInventory(target)
	if isNeedNode(err) {
		return nil, err
	}
	if err != nil {
		return nil, unavailable
	}
	var runs []jsv.Value
	failed := false
	for _, entry := range entries {
		b, err := readHostRecord(target, hostUsageRoot+"/"+entry+"/binding.json")
		if err == nil {
			err = assertHostBinding(b, entry)
		}
		if isNeedNode(err) {
			return nil, err
		}
		if err != nil {
			// The binding did not load, so its error names no task.
			failed = true
			continue
		}
		if jsv.Truthy(jsv.Get(b, "dispatch")) {
			// 2.x dispatch-bound usage: ignored (D7 P9). It adds no run and
			// no error for any task.
			continue
		}
		taskID, ok := jsv.Get(b, "task_id").(string)
		if !ok {
			return nil, needNode("host usage binding with a non-string task id")
		}
		if taskID != id {
			// Later checks only decide errors and runs of another task.
			continue
		}
		m, err := s.hostBindingMeasurement(target, entry, b.(*jsv.Object))
		if isNeedNode(err) {
			return nil, err
		}
		if err != nil || jsv.Truthy(jsv.Get(b, "error_code")) {
			failed = true
			continue
		}
		runs = append(runs, m)
	}
	if failed {
		return nil, unavailable
	}
	return runs, nil
}

// hostBindingMeasurement is checkTask, the projection check and measurement()
// for one loaded binding without a dispatch ticket.
func (s *session) hostBindingMeasurement(target, entry string, b *jsv.Object) (*jsv.Object, error) {
	task, err := readNativeTask(target, b.Get("task_id"))
	if err != nil {
		if isNeedNode(err) {
			return nil, err
		}
		return nil, hostFail()
	}
	history, _ := jsv.Arr(task.Get("history"))
	version := b.Get("task_version").(float64)
	claim := jsv.Undefined
	if int(version)-1 < len(history) {
		claim = history[int(version)-1]
	}
	if !jsv.StrictEqual(task.Get("contract_sha256"), b.Get("contract_sha256")) ||
		jsv.Get(jsv.Get(jsv.Get(task.Get("contract"), "execution"), "runtime"), "kind") != "host-owned" ||
		jsv.IsNullish(claim) || !jsv.StrictEqual(jsv.Get(claim, "hash"), b.Get("task_hash")) || jsv.Get(claim, "action") != "claim" ||
		!sameActor(jsv.Get(claim, "actor"), b.Get("actor")) || !jsv.StrictEqual(jsv.Get(claim, "at"), b.Get("claim_at")) {
		return nil, hostFail()
	}
	p, err := readHostRecord(target, hostUsageRoot+"/"+entry+"/measurement.json")
	if err != nil {
		return nil, err
	}
	if jsv.IsNullish(p) {
		return nil, hostFail()
	}
	measurement := jsv.Get(p, "measurement")
	if jsv.Get(p, "binding_sha256") != digest(b) || !jsv.StrictEqual(jsv.Get(measurement, "task_id"), b.Get("task_id")) ||
		jsv.Get(measurement, "run_id") != entry {
		return nil, hostFail()
	}
	return hostMeasurement(b), nil
}

// hostScopeTokens is scopeTokens in the reader.
func hostScopeTokens(value jsv.Value) *jsv.Object {
	out := jsv.NewObject()
	for _, k := range hostTokenKeys {
		if v := jsv.Get(value, k); hostNumber(v) {
			out.Set(k, v)
		} else {
			out.Set(k, nil)
		}
	}
	num := func(k string) (float64, bool) { n, ok := out.Get(k).(float64); return n, ok }
	if cached, ok := num("cached_input_tokens"); ok {
		if input, ok := num("input_tokens"); !ok || cached > input {
			out.Set("cached_input_tokens", nil)
		}
	}
	if reasoning, ok := num("reasoning_output_tokens"); ok {
		if output, ok := num("output_tokens"); !ok || reasoning > output {
			out.Set("reasoning_output_tokens", nil)
		}
	}
	input, okIn := num("input_tokens")
	output, okOut := num("output_tokens")
	if okIn && okOut && hostNumber(input+output) {
		out.Set("total_tokens", input+output)
	} else {
		out.Set("total_tokens", nil)
	}
	return out
}

// hostUsageScope is nativeUsageScope in the reader.
func hostUsageScope(b *jsv.Object) *jsv.Object {
	source := jsv.Get(b.Get("source"), "kind") == "codex-rollout"
	healthy := source && b.Get("source_status") == "observed" && !jsv.Truthy(b.Get("error_code")) &&
		jsv.Truthy(b.Get("turn_started_at")) && jsv.Truthy(b.Get("last_cumulative"))
	reference := jsv.NewObject()
	if healthy {
		reference = hostScopeTokens(b.Get("last_cumulative"))
	} else {
		for _, k := range hostTokenKeys {
			reference.Set(k, nil)
		}
	}
	recorded := hostScopeTokens(b.Get("usage"))
	difference := jsv.NewObject()
	for _, k := range hostTokenKeys {
		r, okR := reference.Get(k).(float64)
		u, okU := recorded.Get(k).(float64)
		if okR && okU && r >= u {
			difference.Set(k, r-u)
		} else {
			difference.Set(k, nil)
		}
	}
	outside := hostScopeTokens(difference)
	var status string
	switch {
	case !source:
		status = "not-reported"
	case jsv.Truthy(b.Get("error_code")) || b.Get("source_status") == "unavailable" || b.Get("source_status") == "partial-source":
		status = "unavailable"
	case !healthy:
		status = "unknown"
	case jsv.Truthy(b.Get("collection_closed")) || inList(b.Get("status"), []string{"stopped", "cancelled"}):
		status = "stopped"
	case jsv.Truthy(b.Get("turn_terminal")):
		status = "complete"
	default:
		status = "pending"
	}
	capture := jsv.Truthy(b.Get("capture_turn_from_start"))
	basis := "host-reported-operation"
	if source {
		basis = "after-attachment"
		if capture {
			basis = "after-claim"
		}
	}
	started := b.Get("created_at")
	if capture {
		started = b.Get("claim_at")
	}
	var excluded jsv.Value
	if source && hostNumber(b.Get("unassigned_responses")) {
		excluded = b.Get("unassigned_responses")
	}
	sourceValue := func(k string) jsv.Value {
		if !source {
			return nil
		}
		return nullish(b.Get(k), nil)
	}
	return jsv.O("basis", basis, "started_at", started, "task_coverage_complete", false, "excluded_response_count", excluded,
		"turn_reference", jsv.O("status", status, "usage", reference, "outside_operation_usage", outside,
			"started_at", sourceValue("turn_started_at"), "ended_at", sourceValue("turn_ended_at"),
			"observed_at", sourceValue("last_source_at"), "attribution", "source-turn-only-not-task-total"))
}

// hostMeasurement is measurement() in the reader for a binding without a
// dispatch ticket.
func hostMeasurement(b *jsv.Object) *jsv.Object {
	get := b.Get
	usageScope := hostUsageScope(b)
	final := get("status") == "completed"
	reports, _ := jsv.Arr(get("reports"))
	observed := get("assigned_responses").(float64) > 0 || len(reports) > 0 || jsv.Truthy(get("turn_terminal")) || get("execution_duration_ms") != nil
	intervals := get("execution_intervals")
	if jsv.IsNullish(intervals) {
		intervals = []jsv.Value{}
	}
	list, _ := jsv.Arr(intervals)
	one := func(k string) jsv.Value {
		if len(list) == 1 {
			return jsv.Get(list[0], k)
		}
		return nil
	}
	state := get("status")
	if state == "active" {
		state = "unconfirmed"
	}
	var requestedReasoning jsv.Value
	if jsv.Truthy(get("reasoning")) {
		requestedReasoning = jsv.O("name", "effort", "value", get("reasoning"))
	}
	opUsage := jsv.Obj(jsv.Clone(get("usage")))
	opUsage.Set("cost_usd", nil)
	var timingSource, turnBasis jsv.Value
	if get("execution_duration_ms") != nil {
		timingSource = "reporter-declared execution intervals"
	}
	if get("turn_duration_ms") != nil {
		turnBasis = "host-reported turn duration including tools; not active or model compute time"
	}
	op := jsv.O("operation_id", get("binding_id"), "node", "native-host", "visit", 0, "attempt", 0, "model_id", nil, "selection_reason", "host-owned",
		"requested_model", nil, "runtime_model", nullish(get("model"), nil), "observed_model", nil, "tool", nullish(get("tool"), nil),
		"provider", nullish(get("provider"), nil),
		"requested_reasoning", requestedReasoning, "reported_reasoning", nullish(get("reasoning"), nil),
		"sample_kind", get("sample_kind"), "connection_kind", "native", "state", state,
		"result_recorded", final, "coverage_complete", false, "usage_source", "native-host-report", "usage", opUsage, "usage_scope", usageScope,
		"dispatched_at", one("started_at"), "completed_at", one("completed_at"),
		"ended_at", one("completed_at"), "last_observed_at", nullish(get("observed_at"), nil),
		"adapter_elapsed_ms", nullish(get("execution_duration_ms"), nil), "observed_elapsed_ms", nil, "execution_intervals", intervals,
		"timing_source", timingSource,
		"reported_turn_duration_ms", nullish(get("turn_duration_ms"), nil),
		"reported_turn_duration_basis", turnBasis)
	op.Set("activity_kind", nullish(get("activity_kind"), nil))
	op.Set("actor", jsv.Clone(get("actor")))
	op.Set("selection_match", "unknown")
	usage := jsv.NewObject()
	for _, k := range []string{"input_tokens", "output_tokens", "cost_usd"} {
		// Node counts op.usage[k] !== null, so an absent key counts as observed
		// while its known_subtotal is null.
		raw := opUsage.Get(k)
		v := nullish(raw, nil)
		count := 0
		if raw != nil {
			count = 1
		}
		complete := 0
		if final && raw != nil {
			complete = 1
		}
		total := 0
		if observed {
			total = 1
		}
		usage.Set(k, jsv.O("total", nil, "known_subtotal", v, "observed_operations", count, "complete_operations", complete,
			"total_operations", total, "complete", false))
	}
	runner := get("status")
	if runner == "active" {
		runner = "running"
	}
	collection := "stopped"
	switch {
	case jsv.Truthy(get("collection_closed")):
	case get("status") == "active":
		collection = "running"
	case get("status") == "completed":
		collection = "completed"
	case get("status") == "error":
		collection = "error"
	}
	capture := jsv.Truthy(get("capture_turn_from_start"))
	captureStart, captureLabel, coverage := get("created_at"), "After explicit attachment baseline", "bound-host-interval-only"
	if capture {
		captureStart, captureLabel, coverage = get("claim_at"), "Explicit bound turn, samples before claim excluded", "bound-turn-after-claim-only"
	}
	count := func(c bool) int {
		if c {
			return 1
		}
		return 0
	}
	operations := []jsv.Value{}
	if observed {
		operations = []jsv.Value{op}
	}
	measured := 0
	if get("execution_duration_ms") != nil {
		measured = 1
	}
	return jsv.O("schema_version", "workkeel.host-measurements/v1", "authority", "observation-only", "mutation_status", "no-write",
		"measurement_source", "native-host-report", "run_id", get("binding_id"), "task_id", get("task_id"), "dispatch_execution_id", nil,
		"runner_state", runner, "created_at", get("created_at"),
		"last_observed_at", nullish(get("observed_at"), nil), "collection_closed", jsv.Truthy(get("collection_closed")), "collection_status", collection,
		"capture_start", captureStart, "capture_label", captureLabel,
		"read_at", isoTime(nowMillis()), "coverage_complete", false, "coverage", coverage, "usage_scope", usageScope,
		"reporter_trust", "attributed local report; not provider-authenticated", "source_kind", jsv.Get(get("source"), "kind"),
		"wall_elapsed_ms", nil, "wall_time_basis", "Unavailable; never inferred from task or binding residence.",
		"progress", jsv.O("recorded_attempts", count(observed), "completed_attempts", count(final),
			"unresolved_attempts", count(inList(get("status"), []string{"paused", "interrupted", "error"})), "percent", nil),
		"usage", usage,
		"timing", jsv.O("adapter_work_ms", nullish(get("execution_duration_ms"), nil), "known_adapter_work_ms", nullish(get("execution_duration_ms"), nil),
			"measured_operations", measured, "total_operations", count(observed),
			"meaning", "Reporter-declared execution intervals only; host turn elapsed time is separate."),
		"observations", jsv.O("response_count", get("assigned_responses"), "unassigned_response_count", get("unassigned_responses"),
			"last_observed_at", nullish(get("observed_at"), nil), "last_collected_at", nullish(get("collected_at"), nil),
			"source_status", nullish(get("source_status"), "unobserved"), "error_code", nullish(get("error_code"), nil),
			"reported_turn_duration_ms", nullish(get("turn_duration_ms"), nil),
			"mixed_model", nullish(get("model_mixed"), false), "mixed_reasoning", nullish(get("reasoning_mixed"), false)),
		"operations", operations, "task_acceptance", "not-performed",
		"limitations", jsv.A("Coverage is limited to the explicitly bound host operation; other turns and child agents are not inferred.",
			"Unknown remains null; observations are not a process liveness guarantee or task acceptance."))
}
