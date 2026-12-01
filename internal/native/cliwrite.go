package native

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// The flag forms of the write commands in the Workkeel 2.x module
// workkeel-cli-flags: task new builds a short draft and task
// claim|handoff|review|rework|close|cancel build a lifecycle request. Each
// request is saved under .git/workkeel before it is sent, so a retried command
// resends exactly the same request.

// setLike are the repeated flags compared as sets (SET_LIKE).
var setLike = []string{"--write", "--read", "--include", "--exclude", "--evidence", "--unresolved", "--skill"}

func optionValue(v any) jsv.Value {
	switch x := v.(type) {
	case []string:
		return jsv.Norm(x)
	case string, bool:
		return x
	}
	return jsv.Undefined
}

// commandKey is commandKey in the Workkeel 2.x module workkeel-cli-flags.
func commandKey(action string, id jsv.Value, options map[string]any) string {
	names := make([]string, 0, len(options))
	for k := range options {
		names = append(names, k)
	}
	// The names are "--" and lowercase ASCII words joined by "-", which
	// localeCompare orders as code units do.
	sort.Strings(names)
	entries := []jsv.Value{}
	for _, name := range names {
		value := options[name]
		if list, ok := value.([]string); ok && contains(setLike, name) {
			sorted := append([]string{}, list...)
			sortStrings(sorted)
			value = sorted
		}
		entries = append(entries, jsv.A(name, optionValue(value)))
	}
	return sha256String(jsv.Compact(jsv.O("action", action, "id", id, "options", entries)))
}

// savedRequestPath is savedRequestPath in the Workkeel 2.x module
// workkeel-cli-flags.
func savedRequestPath(target string, parts ...string) (string, error) {
	out, err := readNativeGit(target, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	return filepath.Join(append([]string{jsv.Trim(out), "workkeel", "cli-operations"}, parts...)...), nil
}

// readSaved is readSaved in the Workkeel 2.x module workkeel-cli-flags: nil
// when absent.
func readSaved(file string) (jsv.Value, bool, error) {
	text, err := readTextFile(file)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return nil, false, nil
		}
		// fs.readFile words other failures (EISDIR on read) its own way.
		return nil, false, stopInput("Cannot read saved CLI request %s: %s; remove it", file, errorMessage(err))
	}
	v, err := parseJSON(text)
	if isStop(err) {
		return nil, false, err
	}
	if err != nil {
		return nil, false, stopInput("Saved CLI request %s is not valid JSON; remove it", file)
	}
	return v, true, nil
}

var attemptName = regexp.MustCompile(`^\d+\.json$`)

type savedAttempt struct {
	number int
	value  *jsv.Object
}

// savedAttempts is savedAttempts in the Workkeel 2.x module workkeel-cli-flags.
func savedAttempts(dir, key string) ([]savedAttempt, error) {
	names, err := readDirNames(dir)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return nil, nil
		}
		return nil, fsError(err, "scandir", dir)
	}
	var numbers []int
	for _, name := range names {
		if !attemptName.MatchString(name) {
			continue
		}
		digits := strings.TrimSuffix(name, ".json")
		n, err := strconv.Atoi(digits)
		if err != nil || strconv.Itoa(n) != digits {
			// Number("01") names 1.json, not this file.
			return nil, stopInput("Saved CLI request %s has a name Workkeel does not write; remove it", filepath.Join(dir, name))
		}
		numbers = append(numbers, n)
	}
	sort.Ints(numbers)
	var out []savedAttempt
	for _, n := range numbers {
		name := strconv.Itoa(n) + ".json"
		v, _, err := readSaved(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		o := jsv.Obj(v)
		if o == nil || o.Get("key") != key {
			return nil, plain("Saved CLI request " + dir + "/" + name + " belongs to another command; remove it")
		}
		out = append(out, savedAttempt{n, o})
	}
	return out, nil
}

// preflightUnsupported reads the task records a write will read
// (preflightRecords) before its CLI request is saved, and returns only a
// stop (an input Workkeel 3 rejects on purpose, user decision D6, or one
// Workkeel 2.x handed to Node), so that error leaves no saved request.
// Everything else is left to the write, which meets it again in Node's
// order.
func preflightUnsupported(target string, ids []jsv.Value, scan bool) error {
	if err := preflightRecords(target, ids, scan); err != nil && isStop(err) {
		return err
	}
	return nil
}

// saveAttempt is saveAttempt in the Workkeel 2.x module workkeel-cli-flags.
func saveAttempt(dir string, number int, value *jsv.Object) (*jsv.Object, error) {
	if err := mkdirAll(dir); err != nil {
		return nil, err
	}
	file := filepath.Join(dir, strconv.Itoa(number)+".json")
	err := durableSavedRequestCreate(file, jsv.Compact(value))
	if err == nil {
		return value, nil
	}
	if errorCode(err) != "EEXIST" {
		return nil, err
	}
	v, _, err := readSaved(file)
	if err != nil {
		return nil, err
	}
	o := jsv.Obj(v)
	if o == nil {
		return nil, stopInput("Saved CLI request %s is not a JSON object; remove it", file)
	}
	return o, nil
}

// targetFields is TARGET_FIELDS in the Workkeel 2.x module workkeel-cli-flags.
var targetFields = map[string][]string{"claim": {}, "cancel": {}, "release": {"claim_id"}, "handoff": {"claim_id", "revision"},
	"review": {"revision"}, "close": {"revision"}, "rework": {"revision"}}

func (c *commandLine) has(key string) bool { _, ok := c.options[key]; return ok }

func (c *commandLine) value(key string) jsv.Value {
	if v, ok := c.options[key]; ok {
		return optionValue(v)
	}
	return jsv.Undefined
}

// currentTarget is currentTarget in the Workkeel 2.x module workkeel-cli-flags.
func currentTarget(action string, item *jsv.Object, request *jsv.Object, options *commandLine) *jsv.Object {
	out := jsv.NewObject()
	for _, field := range targetFields[action] {
		var v jsv.Value
		if action == "rework" {
			if options.has("--revision") {
				v = options.value("--revision")
			} else {
				v = nullish(jsv.Get(item.Get("delivery"), "revision"), nil)
			}
		} else {
			v = nullish(request.Get(field), nil)
		}
		out.Set(field, v)
	}
	return out
}

// recordedTarget is recordedTarget in the Workkeel 2.x module
// workkeel-cli-flags.
func recordedTarget(action string, value *jsv.Object) (*jsv.Object, error) {
	if t := value.Get("target"); jsv.Truthy(t) {
		o := jsv.Obj(t)
		if o == nil {
			return nil, stopInput("A saved CLI request under .git/workkeel/cli-operations has a target that is not an object; remove it")
		}
		return o, nil
	}
	request := jsv.Obj(value.Get("request"))
	out := jsv.NewObject()
	for _, field := range targetFields[action] {
		if request == nil || !request.Has(field) {
			return nil, plain("A saved " + action + " request has no recorded target; remove .git/workkeel/cli-operations for this task or pass explicit flags")
		}
		out.Set(field, request.Get(field))
	}
	return out, nil
}

func noneText(v jsv.Value, none string) string {
	if jsv.IsNullish(v) {
		return none
	}
	return jsString(v)
}

// assertSameTarget is assertSameTarget in the Workkeel 2.x module
// workkeel-cli-flags.
func assertSameTarget(action string, first, next *jsv.Object) error {
	if first == nil {
		return nil
	}
	for _, field := range targetFields[action] {
		if !jsv.StrictEqual(first.Get(field), next.Get(field)) {
			flag := "revision"
			if field == "claim_id" {
				flag = "claim"
			}
			return plain("This command first targeted " + field + " " + jsString(first.Get(field)) + ", but it would now act on " +
				noneText(next.Get(field), "none") + "; rerun with an explicit --" + flag + " for the new target")
		}
	}
	return nil
}

// assertReusable is assertReusable in the Workkeel 2.x module
// workkeel-cli-flags.
func assertReusable(action string, item *jsv.Object, options *commandLine, first, target *jsv.Object) error {
	if err := assertSameTarget(action, first, target); err != nil {
		return err
	}
	for _, pair := range [][2]string{{"--revision", "revision"}, {"--claim", "claim_id"}} {
		flag, field := pair[0], pair[1]
		if !options.has(flag) || !contains(targetFields[action], field) {
			continue
		}
		v := options.value(flag)
		if !jsv.Truthy(v) {
			return plain(flag + " must not be empty")
		}
		if !jsv.StrictEqual(target.Get(field), v) {
			return plain(flag + " " + jsString(v) + " does not match this command's target " + noneText(target.Get(field), "(none)"))
		}
	}
	current := jsv.O("claim_id", nullish(jsv.Get(item.Get("claim"), "id"), nil), "revision", nullish(jsv.Get(item.Get("delivery"), "revision"), nil))
	for _, field := range targetFields[action] {
		if action == "handoff" && field == "revision" {
			continue
		}
		if !jsv.StrictEqual(target.Get(field), current.Get(field)) {
			return plain("This command targets " + field + " " + noneText(target.Get(field), "(none)") + ", but the task's current " + field + " is " + noneText(current.Get(field), "(none)"))
		}
	}
	return nil
}

func latestOperation(item *jsv.Object) jsv.Value {
	if last := lastEvent(item); last != nil {
		return last.Get("operation_id")
	}
	return jsv.Undefined
}

// lifecycleRequestFromFlags is lifecycleRequestFromFlags in the Workkeel 2.x
// module workkeel-cli-flags.
func (s *session) lifecycleRequestFromFlags(target, id, action string, options *commandLine, item *jsv.Object) (*jsv.Object, error) {
	project, err := s.readTaskProject(target)
	if err != nil {
		return nil, err
	}
	key := commandKey(action, id, options.options)
	dir, err := savedRequestPath(target, id, key[:32])
	if err != nil {
		return nil, err
	}
	saved, err := savedAttempts(dir, key)
	if err != nil {
		return nil, err
	}
	latest := latestOperation(item)
	for _, entry := range saved {
		if jsv.StrictEqual(jsv.Get(entry.value.Get("request"), "operation_id"), latest) {
			return requestOf(entry.value)
		}
	}
	if _, ok := targetFields[action]; !ok {
		return nil, plain("Unknown task operation")
	}
	var first *jsv.Object
	if len(saved) > 0 {
		if first, err = recordedTarget(action, saved[0].value); err != nil {
			return nil, err
		}
	}
	derivedField := ""
	if action == "handoff" && !options.has("--revision") {
		derivedField = "revision"
	} else if action == "claim" && !options.has("--base") {
		derivedField = "base_revision"
	}
	var derivedHead jsv.Value = nil
	if derivedField != "" {
		head, err := requireHeadRevision(target)
		if err != nil {
			return nil, err
		}
		derivedHead = head
	}
	history, _ := jsv.Arr(item.Get("history"))
	landed := func(v jsv.Value) bool {
		for _, e := range history {
			if jsv.StrictEqual(jsv.Get(e, "operation_id"), v) {
				return true
			}
		}
		return false
	}
	if first != nil && action == "handoff" && derivedField != "" {
		anyLanded := false
		for _, entry := range saved {
			if landed(jsv.Get(entry.value.Get("request"), "operation_id")) {
				anyLanded = true
			}
		}
		if !anyLanded {
			first = first.Clone()
			first.Set("revision", derivedHead)
		}
	}
	for _, entry := range saved {
		request := entry.value.Get("request")
		if !jsv.StrictEqual(jsv.Get(request, "expected_version"), item.Get("version")) || landed(jsv.Get(request, "operation_id")) ||
			derivedField != "" && !jsv.StrictEqual(jsv.Get(request, derivedField), derivedHead) {
			continue
		}
		recorded, err := recordedTarget(action, entry.value)
		if err != nil {
			return nil, err
		}
		if err := assertReusable(action, item, options, first, recorded); err != nil {
			return nil, err
		}
		return requestOf(entry.value)
	}
	if options.has("--expect") {
		expect, _ := options.str("--expect")
		n := toNumber(expect)
		if !isSafeInteger(n) || n < 0 {
			return nil, plain("--expect must be a task version")
		}
		if !jsv.StrictEqual(n, item.Get("version")) {
			return nil, plain("--expect " + expect + " does not match the task's current version " + jsString(item.Get("version")))
		}
	}
	expected := item.Get("version").(float64)
	attempt := 1
	if len(saved) > 0 {
		attempt = saved[len(saved)-1].number + 1
	}
	actor, err := resolveActor(target, project, options.value("--actor"))
	if err != nil {
		return nil, err
	}
	request := jsv.O("operation_id", fmt.Sprintf("cli-%s-%s-%s-%d", action, jsv.NumberString(expected+1), key[:16], attempt),
		"expected_version", expected, "actor", actor)
	summary := func() error {
		if !jsv.Truthy(options.value("--summary")) {
			return plain("task " + action + " needs --summary")
		}
		request.Set("summary", options.value("--summary"))
		return nil
	}
	evidence := func() jsv.Value {
		if options.has("--evidence") {
			return options.value("--evidence")
		}
		return []jsv.Value{}
	}
	or := func(flag string, fallback jsv.Value) jsv.Value {
		if v := options.value(flag); !jsv.IsNullish(v) {
			return v
		}
		return fallback
	}
	if jsv.Truthy(options.value("--pre-claim")) && (action != "claim" || !options.has("--base")) {
		return nil, plain("--pre-claim applies only to task claim with an explicit --base")
	}
	claimID := jsv.Get(item.Get("claim"), "id")
	delivered := jsv.Get(item.Get("delivery"), "revision")
	switch action {
	case "claim":
		request.Set("base_revision", or("--base", derivedHead))
		if jsv.Truthy(options.value("--pre-claim")) {
			request.Set("pre_claim", true)
		}
	case "release":
		request.Set("claim_id", or("--claim", claimID))
		if err := summary(); err != nil {
			return nil, err
		}
	case "handoff":
		request.Set("claim_id", or("--claim", claimID))
		request.Set("revision", or("--revision", derivedHead))
		if err := summary(); err != nil {
			return nil, err
		}
		request.Set("evidence", evidence())
		request.Set("unresolved", or("--unresolved", []jsv.Value{}))
		if jsv.Truthy(options.value("--rollback")) {
			request.Set("rollback", options.value("--rollback"))
		}
	case "review":
		request.Set("revision", or("--revision", delivered))
		request.Set("judgment", options.value("--judgment"))
		if err := summary(); err != nil {
			return nil, err
		}
		request.Set("evidence", evidence())
		if jsv.Truthy(options.value("--attempt")) {
			request.Set("review_attempt_id", options.value("--attempt"))
		}
	case "rework":
		if err := summary(); err != nil {
			return nil, err
		}
		if jsv.Truthy(options.value("--mode")) {
			request.Set("mode", options.value("--mode"))
		}
	case "close":
		request.Set("revision", or("--revision", delivered))
		if err := summary(); err != nil {
			return nil, err
		}
		request.Set("rollback", options.value("--rollback"))
		request.Set("evidence", evidence())
	case "cancel":
		if err := summary(); err != nil {
			return nil, err
		}
		request.Set("evidence", evidence())
	default:
		return nil, plain("Unknown task operation")
	}
	aim := currentTarget(action, item, request, options)
	if err := assertReusable(action, item, options, first, aim); err != nil {
		return nil, err
	}
	// Every operation but cancel checks the task's risk floor against risk_paths
	// (context in the Workkeel 2.x module workkeel-tasks), and handoff matches the
	// delivered files; an unsupported pattern stops before the request is saved.
	if action != "cancel" {
		if _, err := riskRules(project.policy); err != nil {
			return nil, err
		}
		// The same operations check the stored contract (taskContext); a
		// date or gateway URL Workkeel 3 does not read (user decision D6)
		// stops here too, before the request is saved. validateTaskContract
		// returns no other error.
		if contract, ok := item.Get("contract").(*jsv.Object); ok {
			if _, err := validateTaskContract(contract, float64(nowMillis().UnixMilli()), true); err != nil {
				return nil, err
			}
		}
	}
	// So do the other records the write reads (mutateNativeTask's
	// preflightRecords: dependencies, and for claim the whole store).
	if err := preflightUnsupported(target, []jsv.Value{id}, action == "claim"); err != nil {
		return nil, err
	}
	// close of a task without a review reads its earlier records from Git
	// history (closeTask → revertedReview); check those snapshots too.
	if action == "close" && !jsv.Truthy(item.Get("review")) {
		if _, err := revertedReview(target, item); err != nil && isStop(err) {
			return nil, err
		}
	}
	kept, err := saveAttempt(dir, attempt, jsv.O("key", key, "request", request, "target", aim))
	if err != nil {
		return nil, err
	}
	if kept.Get("key") != key {
		return nil, plain("A concurrent CLI request with another command took this attempt; rerun the command")
	}
	recorded, err := recordedTarget(action, kept)
	if err != nil {
		return nil, err
	}
	reference := first
	if reference == nil {
		reference = aim
	}
	if err := assertReusable(action, item, options, reference, recorded); err != nil {
		return nil, err
	}
	keptRequest, err := requestOf(kept)
	if err != nil {
		return nil, err
	}
	if derivedField != "" && !jsv.StrictEqual(keptRequest.Get(derivedField), derivedHead) {
		return nil, plain("A concurrent CLI request derived a different HEAD; rerun the command")
	}
	return keptRequest, nil
}

func requestOf(saved *jsv.Object) (*jsv.Object, error) {
	r := jsv.Obj(saved.Get("request"))
	if r == nil {
		return nil, stopInput("A saved CLI request under .git/workkeel/cli-operations has no request object; remove it")
	}
	return r, nil
}

var abbreviatedRevision = regexp.MustCompile(`^[a-f0-9]{4,39}$`)

// runLifecycleFromFlags is runLifecycleFromFlags in the Workkeel 2.x module
// workkeel-cli-flags.
func (s *session) runLifecycleFromFlags(target, id, action string, options *commandLine) (*jsv.Object, error) {
	if contains([]string{"claim", "handoff", "review", "close"}, action) {
		if _, err := requireHeadRevision(target); err != nil {
			return nil, err
		}
	}
	if rev, _ := options.str("--revision"); abbreviatedRevision.MatchString(rev) {
		out, err := readNativeGit(target, "rev-parse", "--verify", rev+"^{commit}")
		if err != nil {
			if isStop(err) {
				return nil, err
			}
			return nil, plain("--revision " + rev + " does not name exactly one commit")
		}
		options = options.with("--revision", jsv.Trim(out))
	}
	for round := 0; ; round++ {
		item, err := readNativeTask(target, id)
		if err != nil {
			return nil, err
		}
		// The request is built from the record before any write.
		if err := writerRecordShape(item); err != nil {
			return nil, err
		}
		request, err := s.lifecycleRequestFromFlags(target, id, action, options, item)
		if err != nil {
			return nil, err
		}
		result, err := s.mutateNativeTask(target, id, action, request)
		if err == nil {
			return result, nil
		}
		if isStop(err) || round >= 3 {
			return nil, err
		}
		again, readErr := readNativeTask(target, id)
		if readErr != nil {
			return nil, readErr
		}
		if err := writerRecordShape(again); err != nil {
			return nil, err
		}
		if jsv.StrictEqual(again.Get("version"), item.Get("version")) {
			return nil, err
		}
	}
}

// with returns a copy of the command line with one option replaced in place.
func (c *commandLine) with(key string, v any) *commandLine {
	out := *c
	out.options = map[string]any{}
	for k, x := range c.options {
		out.options[k] = x
	}
	out.order = append([]string{}, c.order...)
	out.set(key, v)
	return &out
}

// completeTaskContract is completeTaskContract in the Workkeel 2.x module
// workkeel-task-draft.
func completeTaskContract(input jsv.Value, policy jsv.Value, actor jsv.Value) (*jsv.Object, error) {
	in := jsv.Obj(input)
	if in == nil {
		return nil, plain("A task contract object is required")
	}
	c := jsv.Clone(in).(*jsv.Object)
	fill := func(target *jsv.Object, pairs ...any) {
		for i := 0; i+1 < len(pairs); i += 2 {
			k := pairs[i].(string)
			if jsv.IsUndefined(target.Get(k)) {
				target.Set(k, pairs[i+1])
			}
		}
	}
	fill(c, "schema_version", taskContractSchema, "state", "intake", "actor", actor, "dependencies", []jsv.Value{}, "handoff", nil, "skills", []jsv.Value{})
	if scope := jsv.Obj(c.Get("scope")); scope != nil {
		fill(scope, "exclude", []jsv.Value{})
	}
	if acceptance := jsv.Obj(c.Get("acceptance")); acceptance != nil {
		fill(acceptance, "evidence", []jsv.Value{})
	}
	if jsv.IsUndefined(c.Get("environment")) {
		c.Set("environment", jsv.NewObject())
	}
	e := jsv.Obj(c.Get("environment"))
	if e != nil {
		fill(e, "cwd", ".", "read_paths", jsv.A("."), "write_paths", jsv.A("."), "tools", []jsv.Value{}, "resources", []jsv.Value{},
			"network", jsv.O("mode", "none", "hosts", []jsv.Value{}), "external_actions", []jsv.Value{}, "data", jsv.NewObject())
		if data := jsv.Obj(e.Get("data")); data != nil {
			refs := []jsv.Value{}
			if r, ok := jsv.Arr(jsv.Get(policy, "requirements_refs")); ok {
				refs = append(refs, r...)
			}
			fill(data, "classification", "internal", "model_access", "none", "policy_refs", refs)
		}
	}
	if jsv.IsUndefined(c.Get("authorization")) && e != nil {
		var operations []jsv.Value
		for _, need := range []struct {
			op string
			v  jsv.Value
		}{{"read", e.Get("read_paths")}, {"write", e.Get("write_paths")}, {"execute", e.Get("tools")},
			{"network", jsv.Get(e.Get("network"), "hosts")}, {"external", e.Get("external_actions")}} {
			n, err := jsLength(need.v)
			if err != nil {
				return nil, err
			}
			if n > 0 {
				operations = append(operations, need.op)
			}
		}
		if len(operations) == 0 {
			operations = jsv.A("read")
		}
		c.Set("authorization", jsv.O("approved_by", nullish(jsv.Get(actor, "principal_id"), nil), "approval_ref", nil,
			"operations", operations, "expires_at", nil))
	}
	fill(c, "execution", jsv.O("runtime", jsv.O("kind", "host-owned", "adapter_id", nil, "required_features", []jsv.Value{}),
		"model_connection", jsv.O("kind", "native")))
	if jsv.IsUndefined(c.Get("verification")) {
		c.Set("verification", jsv.NewObject())
	}
	if v := jsv.Obj(c.Get("verification")); v != nil {
		if jsv.IsUndefined(v.Get("risk_tier")) && e != nil {
			roots, ok := jsv.Arr(e.Get("write_paths"))
			for _, r := range roots {
				if _, isString := r.(string); !isString {
					ok = false
				}
			}
			if !ok || jsv.Obj(e.Get("data")) == nil {
				return nil, stopInput("Unsupported task draft: an environment path list or data field does not have the type Workkeel writes")
			}
			floor, err := contractRiskFloor(policy, c)
			if err != nil {
				return nil, err
			}
			v.Set("risk_tier", floor)
		}
		fill(v, "separation", jsv.Get(policy, "review_separation"), "implementer", nil, "reviewer", nil, "candidate_revision", nil)
	}
	return c, nil
}

// jsLength is value?.length for the draft fields that count operations.
func jsLength(v jsv.Value) (int, error) {
	switch x := v.(type) {
	case []jsv.Value:
		return len(x), nil
	case string:
		return jsv.Len(x), nil
	}
	if jsv.IsNullish(v) {
		return 0, nil
	}
	return 0, stopInput("Unsupported task draft: a text field holds another type")
}

// draftFromFlags is draftFromFlags in the Workkeel 2.x module
// workkeel-cli-flags.
func (s *session) draftFromFlags(target string, options *commandLine) (jsv.Value, jsv.Value, error) {
	project, err := s.readTaskProject(target)
	if err != nil {
		return nil, nil, err
	}
	actor, err := resolveActor(target, project, options.value("--actor"))
	if err != nil {
		return nil, nil, err
	}
	acceptance, _ := options.options["--acceptance"].([]string)
	if !jsv.Truthy(options.value("--goal")) || len(acceptance) == 0 {
		return nil, nil, plain("task new needs --goal and at least one --acceptance")
	}
	key := commandKey("create", nil, options.options)
	dir, err := savedRequestPath(target, "create", key[:32])
	if err != nil {
		return nil, nil, err
	}
	saved, err := savedAttempts(dir, key)
	if err != nil {
		return nil, nil, err
	}
	if len(saved) > 0 {
		return saved[0].value.Get("draft"), saved[0].value.Get("request"), nil
	}
	id, _ := options.str("--id")
	if id == "" {
		items, err := s.listTaskItems(target, listOptions{writerShape: true})
		if err != nil {
			return nil, nil, err
		}
		used := map[string]bool{}
		for _, item := range items {
			used[jsString(item.Get("id"))] = true
		}
		for n := len(used) + 1; id == ""; n++ {
			candidate := fmt.Sprintf("WK-%04d", n)
			if !used[candidate] {
				id = candidate
			}
		}
	}
	or := func(flag string, fallback jsv.Value) jsv.Value {
		if v := options.value(flag); !jsv.IsNullish(v) {
			return v
		}
		return fallback
	}
	draft := jsv.O("id", id, "goal", options.value("--goal"),
		"scope", jsv.O("include", or("--include", jsv.A(options.value("--goal"))), "exclude", or("--exclude", []jsv.Value{})),
		"acceptance", jsv.O("criteria", options.value("--acceptance")))
	if options.has("--write") || options.has("--read") {
		env := jsv.NewObject()
		if options.has("--write") {
			env.Set("write_paths", options.value("--write"))
		}
		if options.has("--read") {
			env.Set("read_paths", options.value("--read"))
		}
		draft.Set("environment", env)
	}
	if jsv.Truthy(options.value("--risk")) {
		draft.Set("verification", jsv.O("risk_tier", options.value("--risk")))
	}
	if options.has("--skill") {
		draft.Set("skills", options.value("--skill"))
	}
	if jsv.Truthy(options.value("--approval")) {
		draft.Set("authorization", jsv.O("approved_by", actor.Get("principal_id"), "approval_ref", options.value("--approval"),
			"operations", jsv.A("read", "write"), "expires_at", nil))
	}
	request := jsv.O("operation_id", "cli-create-"+sha256String(jsv.Compact(jsv.O("id", id, "key", key)))[:24], "expected_version", 0.0, "actor", actor)
	// Creation matches risk_paths; an unsupported pattern stops before the
	// request is saved.
	if _, err := riskRules(project.policy); err != nil {
		return nil, nil, err
	}
	// createNativeTask reads an existing record of this ID (the flag form
	// names no dependencies); a D6 input in it stops before the save.
	if err := preflightUnsupported(target, []jsv.Value{id}, false); err != nil {
		return nil, nil, err
	}
	kept, err := saveAttempt(dir, 1, jsv.O("key", key, "draft", draft, "request", request))
	if err != nil {
		return nil, nil, err
	}
	return kept.Get("draft"), kept.Get("request"), nil
}

// runCreateFromFlags is runCreateFromFlags in the Workkeel 2.x module
// workkeel-cli-flags.
func (s *session) runCreateFromFlags(target string, options *commandLine) (*jsv.Object, error) {
	draft, request, err := s.draftFromFlags(target, options)
	if err != nil {
		return nil, err
	}
	result, err := s.createNativeTask(target, draft, request, nil)
	if err != nil {
		return nil, err
	}
	if state := result.Get("state"); state == "cancelled" || state == "done" {
		return nil, plain("An identical task " + jsString(result.Get("id")) + " already exists and is " + jsString(state) +
			"; change the goal or acceptance text, or pass --id with an unused task ID to file a new task.")
	}
	return result, nil
}
