package native

import (
	"math"
	"path/filepath"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

var taskStates = []string{"intake", "build", "test", "release_gate", "done", "cancelled"}

func terminalState(v jsv.Value) bool { return v == "done" || v == "cancelled" }

// fileRef is fileRef in the Workkeel 2.x module workkeel-tasks.
func fileRef(id jsv.Value) (string, error) {
	if !isIdentifier96(id) {
		return "", plain("Invalid task ID")
	}
	return ".ai-org/work-items/" + id.(string) + ".json", nil
}

// assertText is assertText in the Workkeel 2.x module workkeel-tasks.
func assertText(v jsv.Value) error {
	if !boundedText(v, 8000) {
		return plain("A bounded nonempty summary is required")
	}
	return nil
}

func isSafeInteger(v jsv.Value) bool {
	n, ok := v.(float64)
	return ok && n == math.Trunc(n) && math.Abs(n) <= 9007199254740991
}

// withoutKey is {key, ...rest} = value: a copy without that property.
func withoutKey(o *jsv.Object, key string) *jsv.Object {
	c := o.Clone()
	c.Delete(key)
	return c
}

// assertRecord is assertRecord in the Workkeel 2.x module workkeel-tasks.
func assertRecord(doc jsv.Value, id string) (*jsv.Object, error) {
	invalid := plain("Invalid canonical task record")
	item := jsv.Obj(doc)
	if item == nil || item.Get("schema_version") != "workkeel.work-item/v1" || item.Get("id") != id || jsv.Get(item.Get("contract"), "id") != id {
		return nil, invalid
	}
	history, isArray := jsv.Arr(item.Get("history"))
	version := item.Get("version")
	if !isSafeInteger(version) || version.(float64) < 1 || !isArray || float64(len(history)) != version.(float64) ||
		digest(item.Get("contract")) != item.Get("contract_sha256") {
		return nil, invalid
	}
	validation, err := validateTaskContract(item.Get("contract"), 0, false)
	if err != nil {
		return nil, err
	}
	if !validation.valid() {
		return nil, invalid
	}
	state, _ := item.Get("state").(string)
	if !contains(taskStates, state) {
		return nil, invalid
	}
	var previous jsv.Value
	for index, e := range history {
		event := jsv.Obj(e)
		if event == nil {
			return nil, stopInput("Unsupported task record: a history entry is not an object")
		}
		hash := event.Get("hash")
		body := withoutKey(event, "hash")
		if event.Get("sequence") != float64(index+1) || !jsv.StrictEqual(event.Get("previous_hash"), previous) || hash != digest(body) {
			return nil, plain("Task operation history integrity failure")
		}
		if event.Has("summary") {
			if err := assertText(event.Get("summary")); err != nil {
				return nil, err
			}
		}
		if event.Has("judgment") {
			if j := event.Get("judgment"); event.Get("action") != "review" || (j != "pass" && j != "fail") {
				return nil, plain("Invalid recorded review judgment")
			}
		}
		previous = hash
	}
	if jsv.Get(history[len(history)-1], "record_sha256") != digest(withoutKey(item, "history")) {
		return nil, plain("Task state differs from its recorded operation")
	}
	return item, nil
}

// readNativeTask is readNativeTask in the Workkeel 2.x module workkeel-tasks.
func readNativeTask(target string, id jsv.Value) (*jsv.Object, error) {
	ref, err := fileRef(id)
	if err != nil {
		return nil, err
	}
	input, err := readTaskContractInput(target, ref)
	if err != nil {
		return nil, err
	}
	return assertRecord(input.document, id.(string))
}

type listOptions struct {
	// writerShape hands off any record not shaped as the writers produce it
	// (writerRecordShape), for the listings a lifecycle write makes.
	writerShape   bool
	isolateErrors bool
	staleAfter    *float64
	now           float64
	excludeRule   func(string) string
	excluded      *[]jsv.Value
}

func lastEvent(item *jsv.Object) *jsv.Object {
	history, _ := jsv.Arr(item.Get("history"))
	if len(history) == 0 {
		return nil
	}
	return jsv.Obj(history[len(history)-1])
}

// nullish is a ?? b.
func nullish(a, b jsv.Value) jsv.Value {
	if jsv.IsNullish(a) {
		return b
	}
	return a
}

// listTaskItems is listTaskItems in the Workkeel 2.x module workkeel-tasks.
func (s *session) listTaskItems(target string, opts listOptions) ([]*jsv.Object, error) {
	if opts.staleAfter != nil {
		if v := *opts.staleAfter; math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
			return nil, plain("--stale-after must be a positive finite number of hours")
		}
	}
	if _, err := s.readTaskProject(target); err != nil {
		return nil, err
	}
	exists, err := existsEntry(target, ".ai-org/work-items")
	if err != nil || !exists {
		return nil, err
	}
	dir, err := safeDirectory(target, ".ai-org/work-items")
	if err != nil {
		return nil, err
	}
	names, err := readdirSorted(dir)
	if err != nil {
		return nil, err
	}
	items := []*jsv.Object{}
	for _, entry := range names {
		if opts.excludeRule != nil {
			if rule := opts.excludeRule(entry); rule != "" {
				*opts.excluded = append(*opts.excluded, jsv.O("path", ".ai-org/work-items/"+entry, "rule", rule))
				continue
			}
		}
		if !strings.HasSuffix(entry, ".json") {
			return nil, plain("Unexpected file in task store")
		}
		id := strings.TrimSuffix(entry, ".json")
		if !identifier96.MatchString(id) {
			return nil, plain("Invalid task filename")
		}
		summary, err := s.taskSummaryRow(target, id, opts)
		if err != nil {
			if !opts.isolateErrors || isStop(err) {
				return nil, err
			}
			summary = jsv.O("id", id, "title", id, "mode", "unavailable", "state", "unknown")
		}
		items = append(items, summary)
	}
	return items, nil
}

func (s *session) taskSummaryRow(target, id string, opts listOptions) (*jsv.Object, error) {
	input, err := readTaskContractInput(target, ".ai-org/work-items/"+id+".json")
	if err != nil {
		return nil, err
	}
	item, err := assertRecord(input.document, id)
	if err != nil {
		return nil, err
	}
	if opts.writerShape {
		if err := writerRecordShape(item); err != nil {
			return nil, err
		}
	}
	delivery := item.Get("delivery")
	row := jsv.O("id", id, "state", item.Get("state"), "title", jsv.Get(item.Get("contract"), "goal"), "mode", "task-first",
		"version", item.Get("version"), "actor", nullish(jsv.Get(item.Get("claim"), "actor"), nil),
		"candidate_revision", nullish(jsv.Get(delivery, "revision"), nil),
		"risk_tier", taskRisk(item), "risk_escalated", jsv.Truthy(jsv.Get(delivery, "risk")))
	if opts.staleAfter != nil && !terminalState(item.Get("state")) {
		last := lastEvent(item)
		row.Set("last_activity_at", last.Get("at"))
		at, ok := last.Get("at").(string)
		if !ok {
			return nil, stopInput("Unsupported task record: a history time is not a string")
		}
		ms, err := parseDate(at)
		if err != nil {
			return nil, err
		}
		row.Set("stale", (opts.now-ms)/3600000 > *opts.staleAfter)
	}
	return row, nil
}

// assertContractPolicy is assertContractPolicy in the Workkeel 2.x module
// workkeel-tasks.
func assertContractPolicy(contract *jsv.Object, policy jsv.Value) error {
	valid, err := validateTaskContract(contract, float64(nowMillis().UnixMilli()), true)
	if err != nil {
		return err
	}
	if !valid.complete() {
		return plain("Incomplete task contract: " + strings.Join(append(append([]string{}, valid.errors...), valid.incomplete...), "; "))
	}
	if err := assertActor(policy, contract.Get("actor")); err != nil {
		return err
	}
	refs := stringValues(jsv.Get(policy, "requirements_refs"))
	policyRefs, _ := jsv.Arr(jsv.Get(jsv.Get(contract.Get("environment"), "data"), "policy_refs"))
	for _, ref := range refs {
		if !valueIn(ref, policyRefs) {
			return plain("Required project decision source omitted from task")
		}
	}
	approvers, _ := jsv.Arr(jsv.Get(policy, "approvers"))
	if !valueIn(jsv.Get(contract.Get("authorization"), "approved_by"), approvers) {
		return plain("Task approval must name a registered approving Principal")
	}
	if err := assertTaskRisk(policy, contract); err != nil {
		return err
	}
	sep := jsv.Get(contract.Get("verification"), "separation")
	if sep != "distinct-agent" && sep != "distinct-principal" ||
		jsv.Get(policy, "review_separation") == "distinct-principal" && sep != "distinct-principal" {
		return plain("Task review must meet the project separation policy")
	}
	return nil
}

// taskContext is context in the Workkeel 2.x module workkeel-tasks.
func taskContext(target string, item *jsv.Object, project taskProject) error {
	if item.Get("policy_sha256") != digest(project.policy) {
		return plain("Task policy changed after approval")
	}
	contract := jsv.Obj(item.Get("contract"))
	if err := assertContractPolicy(contract, project.policy); err != nil {
		return err
	}
	if _, err := loadTaskRequirements(target, contract, stringValues(jsv.Get(project.policy, "requirements_refs"))); err != nil {
		return err
	}
	cwd, _ := jsv.Get(contract.Get("environment"), "cwd").(string)
	_, err := safeDirectory(target, cwd)
	return err
}

// diagnoseTaskProject is diagnoseTaskProject in the Workkeel 2.x module
// workkeel-tasks.
func (s *session) diagnoseTaskProject(target string) (*jsv.Object, error) {
	errs := []jsv.Value{}
	items := []*jsv.Object{}
	run := func() error {
		project, err := s.readTaskProject(target)
		if err != nil {
			return err
		}
		if _, err := requireHeadRevision(target); err != nil {
			if isStop(err) || err.Error() != baselineMessage {
				return err
			}
			errs = append(errs, jsv.O("message", baselineMessage, "next_action", baselineCommand))
		}
		items, err = s.listTaskItems(target, listOptions{})
		if err != nil {
			return err
		}
		for _, summary := range items {
			if summary.Get("mode") != "task-first" {
				continue
			}
			item, err := readNativeTask(target, summary.Get("id"))
			if err != nil {
				return err
			}
			if terminalState(item.Get("state")) {
				continue
			}
			if err := taskContext(target, item, project); err != nil {
				if isStop(err) {
					return err
				}
				errs = append(errs, jsv.O("id", item.Get("id"), "message", errorMessage(err)))
			}
		}
		return nil
	}
	if err := run(); err != nil {
		if isStop(err) {
			return nil, err
		}
		errs = append(errs, jsv.O("message", errorMessage(err)))
	}
	return jsv.O("schema_version", "workkeel.diagnostics/v1", "valid", len(errs) == 0, "errors", errs, "tasks", items,
		"authority", "observation-only", "mutation_status", "no-write", "execution_authorized", false,
		"boundary_enforcement", "host-responsibility"), nil
}

// gitCheck is git() in the Workkeel 2.x module workkeel-tasks.
func gitCheck(target string, args ...string) (string, error) {
	out, err := readNativeGit(target, args...)
	if err != nil {
		if isStop(err) {
			return "", err
		}
		return "", plain("Git candidate check failed; use a local repository and exact commit: " + errorMessage(err))
	}
	return out, nil
}

func administrative(file string) bool {
	return file == ".ai-org" || strings.HasPrefix(file, ".ai-org/")
}

// headRevision is headRevision in the Workkeel 2.x module workkeel-tasks: HEAD
// or nil.
func headRevision(target string) (jsv.Value, error) {
	out, err := readNativeGit(target, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return nil, swallow(err)
	}
	return jsv.Trim(out), nil
}

func hasCommit(target, revision string) (bool, error) {
	if _, err := readNativeGit(target, "rev-parse", "--verify", "--quiet", revision+"^{commit}"); err != nil {
		return false, swallow(err)
	}
	return true, nil
}

func splitNonEmpty(s, sep string) []string {
	var out []string
	for _, part := range strings.Split(s, sep) {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// candidateHistoryAvailable is candidateHistoryAvailable in the Workkeel 2.x
// module workkeel-tasks.
func candidateHistoryAvailable(target, delivered, head string) (bool, error) {
	ok, err := hasCommit(target, delivered)
	if err != nil || !ok {
		return false, err
	}
	shallow, err := gitCheck(target, "rev-parse", "--is-shallow-repository")
	if err != nil {
		return false, err
	}
	if jsv.Trim(shallow) != "true" {
		return true, nil
	}
	available, err := func() (bool, error) {
		commits := func(args ...string) ([]string, error) {
			out, err := readNativeGit(target, append(append([]string{"log", "--no-show-signature", "--format=%H"}, args...), "--")...)
			if err != nil {
				return nil, err
			}
			return splitNonEmpty(out, "\n"), nil
		}
		ref, err := readNativeGit(target, "rev-parse", "--git-path", "shallow")
		if err != nil {
			return false, err
		}
		shallowFile := filepath.Join(target, jsv.Trim(ref))
		if filepath.IsAbs(jsv.Trim(ref)) {
			shallowFile = jsv.Trim(ref)
		}
		data, err := readTextFile(shallowFile)
		if err != nil {
			return false, err
		}
		boundary := map[string]bool{}
		for _, c := range splitNonEmpty(data, "\n") {
			boundary[c] = true
		}
		rng, err := commits(delivered + ".." + head)
		if err != nil {
			return false, err
		}
		for _, c := range rng {
			if boundary[c] {
				return false, nil
			}
		}
		ancestry, err := commits("--ancestry-path", delivered+".."+head)
		if err != nil {
			return false, err
		}
		if len(ancestry) == len(rng) {
			return true, nil
		}
		own, err := commits(delivered)
		if err != nil {
			return false, err
		}
		for _, c := range own {
			if boundary[c] {
				return false, nil
			}
		}
		return true, nil
	}()
	if err != nil {
		return false, swallow(err)
	}
	return available, nil
}

// taskCandidateHead is taskCandidateHead in the Workkeel 2.x module
// workkeel-tasks with observe.
func taskCandidateHead(target string, item *jsv.Object) (*jsv.Object, error) {
	deliveredValue := nullish(jsv.Get(item.Get("delivery"), "revision"), nil)
	delivered, isDelivered := deliveredValue.(string)
	var head jsv.Value
	var err error
	if jsv.Truthy(deliveredValue) {
		var h string
		h, err = requireHeadRevision(target)
		head = h
	} else {
		head, err = headRevision(target)
	}
	if err != nil {
		return nil, err
	}
	headText, _ := head.(string)
	moved := isDelivered && delivered != "" && headText != delivered
	if moved {
		ok, err := candidateHistoryAvailable(target, delivered, headText)
		if err != nil {
			return nil, err
		}
		if !ok {
			return jsv.O("head", head, "delivered", deliveredValue, "matches", false, "later_in_scope_paths", []jsv.Value{}, "history_status", "unavailable"), nil
		}
	}
	var paths []string
	if moved {
		out, err := gitCheck(target, "log", "--no-show-signature", "--no-ext-diff", "--no-textconv", "--format=", "--name-only", "--no-renames", "--no-merges", "-z", delivered+".."+headText, "--")
		if err != nil {
			return nil, err
		}
		paths = splitNonEmpty(out, "\x00")
		log, err := gitCheck(target, "log", "--no-show-signature", "--no-patch", "--format=%H %P", "--topo-order", "--reverse", delivered+".."+headText, "--")
		if err != nil {
			return nil, err
		}
		descendants := map[string]bool{delivered: true}
		for _, line := range splitNonEmpty(jsv.Trim(log), "\n") {
			fields := strings.Split(line, " ")
			revision, parents := fields[0], fields[1:]
			parent := ""
			for _, p := range parents {
				if descendants[p] {
					parent = p
					break
				}
			}
			if parent != "" {
				descendants[revision] = true
			}
			if len(parents) > 1 {
				from := parent
				if from == "" {
					from = parents[0]
				}
				diff, err := gitCheck(target, "diff", "--no-renames", "--name-only", "-z", from, revision, "--")
				if err != nil {
					return nil, err
				}
				paths = append(paths, splitNonEmpty(diff, "\x00")...)
			}
		}
	}
	roots := stringValues(jsv.Get(jsv.Get(item.Get("contract"), "environment"), "write_paths"))
	seen := map[string]bool{}
	later := []string{}
	for _, file := range paths {
		if administrative(file) || seen[file] {
			continue
		}
		for _, root := range roots {
			if under(file, root) {
				seen[file] = true
				later = append(later, file)
				break
			}
		}
	}
	sortStrings(later)
	matches := isDelivered && headText == delivered && head != nil
	return jsv.O("head", head, "delivered", deliveredValue, "matches", matches, "later_in_scope_paths", later), nil
}

// evidenceStatus is evidenceStatus in the Workkeel 2.x module workkeel-tasks.
func evidenceStatus(target string, revision jsv.Value, entry jsv.Value) (string, error) {
	if jsv.Get(entry, "source") == "candidate" {
		rev, ok := revision.(string)
		if !ok || rev == "" {
			return "unavailable", nil
		}
		out, err := readNativeGit(target, "ls-tree", rev, "--", ":(literal)"+jsString(jsv.Get(entry, "path")))
		if err != nil {
			return "unavailable", swallow(err)
		}
		if strings.HasPrefix(out, "100") {
			return "committed", nil
		}
		return "unavailable", nil
	}
	path, ok := jsv.Get(entry, "path").(string)
	if !ok {
		return "unavailable", nil
	}
	if _, err := readTaskFile(target, path, false); err != nil {
		return "unavailable", swallow(err)
	}
	return "present", nil
}
