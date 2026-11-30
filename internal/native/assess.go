package native

import (
	"regexp"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// The advisory review assessment of src/workkeel-review-assessment.mjs. It
// observes files, the task record and Git; it runs no command, calls no
// model and writes nothing.

const assessMaxBuffer = 1024 * 1024

var (
	proseFile      = regexp.MustCompile(`\.(?:md|txt|rst)$`)
	unknownVersion = []string{"unknown", "latest", "*", "unresolved"}
)

// assessGit is git() in src/workkeel-review-assessment.mjs: readNativeGit
// with a 1 MiB maxBuffer, errors unwrapped.
func assessGit(target string, args ...string) (string, error) {
	return readNativeGitText(target, args, assessMaxBuffer)
}

// asciiLower lowercases A-Z only. A regular expression with the i flag and
// no u flag folds case this way for these words: Canonicalize never maps a
// non-ASCII character to an ASCII one.
func asciiLower(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		b.WriteByte(c)
	}
	return b.String()
}

// assessRecordShape hands off a task record whose fields the assessment and
// the lifecycle writes read are not shaped as the Workkeel writers produce
// them (a record can be hash-consistent and still hold, say, attempts: {}).
// Node would meet a TypeError, or print a coerced value, at these places;
// Go would read the field as empty.
func assessRecordShape(item *jsv.Object) error {
	bad := needNode("task record field shape")
	contract := jsv.Obj(item.Get("contract"))
	if jsv.Obj(contract.Get("environment")) == nil || jsv.Obj(contract.Get("authorization")) == nil {
		return bad
	}
	pins, ok := jsv.Arr(item.Get("authority_pins"))
	if !ok {
		return bad
	}
	for _, p := range pins {
		if _, ok := jsv.Get(p, "path").(string); !ok || jsv.Obj(p) == nil {
			return bad
		}
	}
	if b := item.Get("base_revision"); b != nil {
		if _, ok := b.(string); !ok {
			return bad
		}
	}
	attempts, ok := jsv.Arr(item.Get("attempts"))
	if !ok {
		return bad
	}
	for _, a := range attempts {
		if jsv.Obj(a) == nil {
			return bad
		}
	}
	for _, stage := range []string{"delivery", "review", "closeout"} {
		v := item.Get(stage)
		if !jsv.Truthy(v) {
			continue
		}
		o := jsv.Obj(v)
		if o == nil {
			return bad
		}
		// The collection itself is checked as Node checks it; its entries
		// must be objects with a string path.
		if entries, ok := jsv.Arr(o.Get("evidence")); ok {
			for _, e := range entries {
				if _, ok := jsv.Get(e, "path").(string); !ok || jsv.Obj(e) == nil {
					return bad
				}
			}
		}
	}
	if d := jsv.Obj(item.Get("delivery")); d != nil {
		if _, ok := d.Get("revision").(string); !ok {
			return bad
		}
		if u := d.Get("unresolved"); !jsv.IsNullish(u) {
			list, ok := jsv.Arr(u)
			if !ok {
				return bad
			}
			for _, v := range list {
				if _, ok := v.(string); !ok {
					return bad
				}
			}
		}
	}
	return nil
}

type assessment struct {
	s        *session
	target   string
	id       string
	project  taskProject
	observed []string          // observedFiles keys, in insertion order
	digests  map[string]string // observedFiles
	reasons  []jsv.Value
	missing  []jsv.Value
	reads    int // dependencyReads
}

func (a *assessment) issue(code string, detail jsv.Value, blocking bool) {
	a.reasons = append(a.reasons, jsv.O("code", code, "detail", detail, "blocking", blocking))
}

// read is read() in assessNativeTask.
func (a *assessment) read(ref string) (taskFile, error) {
	if _, seen := a.digests[ref]; !seen && len(a.observed) >= 1024 {
		return taskFile{}, plain("Assessment exceeds 1024 observed files")
	}
	if wellFormed(ref) != ref {
		// Batch 5c: readTaskFile does not yet name such a file as Node does.
		return taskFile{}, needNode("lone surrogate in an assessment path")
	}
	result, err := readTaskFile(a.target, ref, false)
	if err != nil {
		return taskFile{}, err
	}
	if old, seen := a.digests[ref]; seen && old != "" && old != result.bytesDigest {
		return taskFile{}, plain("Assessment input changed during observation")
	}
	if _, seen := a.digests[ref]; !seen {
		a.observed = append(a.observed, ref)
	}
	a.digests[ref] = result.bytesDigest
	return result, nil
}

// caught is a catch block that records the error: it returns the message, or
// the error itself when it is a hand-off.
func caught(err error) (string, error) {
	if isNeedNode(err) {
		return "", err
	}
	return errorMessage(err), nil
}

// checkEvidence is checkEvidence in assessNativeTask.
func (a *assessment) checkEvidence(entries jsv.Value, revision jsv.Value, category string) error {
	list, ok := jsv.Arr(entries)
	if !ok || len(list) > 256 {
		return plain("Invalid or oversized evidence collection")
	}
	for _, p := range list {
		path := jsv.Get(p, "path").(string)
		if jsv.Get(p, "source") == "candidate" {
			status, err := evidenceStatus(a.target, revision, p)
			if err != nil {
				return err
			}
			if status == "unavailable" {
				a.issue(category+"-unavailable", path, true)
			}
			continue
		}
		if _, err := a.read(path); err != nil {
			msg, err := caught(err)
			if err != nil {
				return err
			}
			a.issue(category+"-unavailable", path+": "+msg, true)
		}
	}
	return nil
}

// checkAuthority is checkAuthority in assessNativeTask.
func (a *assessment) checkAuthority(task *jsv.Object) error {
	policy := a.project.policy
	if digest(policy) != task.Get("policy_sha256") {
		a.issue("policy-changed", task.Get("id"), true)
	}
	contract := jsv.Obj(task.Get("contract"))
	validation, err := validateTaskContract(contract, float64(nowMillis().UnixMilli()), true)
	if err != nil {
		return err
	}
	if !validation.complete() {
		a.issue("authority-unresolved", jsString(task.Get("id"))+": "+strings.Join(append(append([]string{}, validation.errors...), validation.incomplete...), "; "), true)
	}
	if err := assertActor(policy, contract.Get("actor")); err != nil {
		a.issue("actor-unresolved", errorMessage(err), true)
	}
	approvers, _ := jsv.Arr(jsv.Get(policy, "approvers"))
	if !valueIn(jsv.Get(contract.Get("authorization"), "approved_by"), approvers) {
		a.issue("approver-unresolved", task.Get("id"), true)
	}
	pins, _ := jsv.Arr(task.Get("authority_pins"))
	for _, p := range pins {
		path := jsv.Get(p, "path").(string)
		if _, err := a.read(path); err != nil {
			msg, err := caught(err)
			if err != nil {
				return err
			}
			a.issue("authority-unavailable", path+": "+msg, true)
		}
	}
	return nil
}

// readTask is read(work item) followed by readNativeTask, with the record
// shape check.
func (a *assessment) readTask(id string) (*jsv.Object, error) {
	if _, err := a.read(".ai-org/work-items/" + id + ".json"); err != nil {
		return nil, err
	}
	item, err := readNativeTask(a.target, id)
	if err != nil {
		return nil, err
	}
	if err := assessRecordShape(item); err != nil {
		return nil, err
	}
	return item, nil
}

// dependencySnapshot is dependencySnapshot in assessNativeTask.
func (a *assessment) dependencySnapshot(task *jsv.Object, ancestors []string) ([]jsv.Value, error) {
	id := jsString(task.Get("id"))
	if contains(ancestors, id) {
		return nil, plain("Cyclic dependency snapshot")
	}
	a.reads++
	if a.reads > 128 || len(ancestors) > 32 {
		return nil, plain("Dependency assessment exceeds its task or depth bound")
	}
	result := []jsv.Value{}
	deps, _ := jsv.Arr(jsv.Get(task.Get("contract"), "dependencies"))
	for _, d := range deps {
		depID := d.(string)
		dep, err := a.readTask(depID)
		if err != nil {
			return nil, err
		}
		if err := a.checkAuthority(dep); err != nil {
			return nil, err
		}
		delivery, review, closeout := jsv.Obj(dep.Get("delivery")), dep.Get("review"), dep.Get("closeout")
		if dep.Get("state") != "done" || delivery == nil || jsv.Get(review, "judgment") != "pass" ||
			!jsv.StrictEqual(jsv.Get(closeout, "revision"), delivery.Get("revision")) {
			return nil, plain("Dependency " + depID + " has no accepted native candidate")
		}
		var all []jsv.Value
		for _, stage := range []jsv.Value{delivery, review, closeout} {
			entries, ok := jsv.Arr(jsv.Get(stage, "evidence"))
			if !ok {
				// Spreading a non-iterable is a TypeError in Node.
				return nil, needNode("dependency evidence is not an array")
			}
			all = append(all, entries...)
		}
		if err := a.checkEvidence(all, delivery.Get("revision"), "dependency-evidence"); err != nil {
			return nil, err
		}
		// new Set([...ancestors, task.id]): the cycle check above keeps id out
		// of ancestors.
		next := append(append([]string{}, ancestors...), id)
		if _, err := a.dependencySnapshot(dep, next); err != nil {
			return nil, err
		}
		if base, _ := task.Get("base_revision").(string); base != "" {
			if _, err := assessGit(a.target, "merge-base", "--is-ancestor", delivery.Get("revision").(string), base); err != nil {
				return nil, err
			}
		}
		result = append(result, jsv.O("id", dep.Get("id"), "version", dep.Get("version"), "revision", delivery.Get("revision"),
			"record_sha256", bodyHash(dep)))
	}
	if jsv.Truthy(task.Get("dependency_pins")) && digest(result) != digest(task.Get("dependency_pins")) {
		return nil, plain("Accepted dependency snapshot changed")
	}
	return result, nil
}

// inspectTaskCandidate is inspectTaskCandidate in src/workkeel-tasks.mjs for
// the request the assessment builds: action handoff or review, no evidence.
func (s *session) inspectTaskCandidate(target, id, action string, request *jsv.Object) (*jsv.Object, error) {
	fields := map[string][]string{"handoff": {"claim_id", "revision", "summary", "evidence", "unresolved", "rollback"},
		"review": {"revision", "judgment", "summary", "evidence", "review_attempt_id"}}
	if _, err := s.assertRequest(request, fields[action]); err != nil {
		return nil, err
	}
	root, err := realpath(target)
	if err != nil {
		return nil, err
	}
	item, err := readNativeTask(root, id)
	if err != nil {
		return nil, err
	}
	if _, err := requireHeadRevision(root); err != nil {
		return nil, err
	}
	if !jsv.StrictEqual(request.Get("expected_version"), item.Get("version")) {
		return nil, plain("Stale expected version; inspect current task before retrying")
	}
	var revision string
	if action == "handoff" {
		revision, err = exactRevision(root, request.Get("revision"))
	} else {
		revision, err = deliveredRevision(root, item, request.Get("revision"))
	}
	if err != nil {
		return nil, err
	}
	if revision == "" {
		return nil, plain("Candidate must match the delivered revision")
	}
	issues, drifted, err := candidateFileReport(root, item, revision, action == "handoff")
	if err != nil {
		return nil, err
	}
	listed := []jsv.Value{}
	for i, issue := range issues {
		if i >= 128 {
			break
		}
		entry := jsv.O("path", issue.path, "code", issue.code)
		if issue.code == "outside-write-scope" {
			entry.Set("next_action", "Preserve the candidate; obtain approval for the actual scope before a new delivery.")
		} else {
			entry.Set("cause", issue.cause)
			entry.Set("next_action", "Preserve the change; commit and verify a new candidate, or keep unrelated generated output outside the write roots.")
		}
		listed = append(listed, entry)
	}
	paths := []jsv.Value{}
	for i, p := range drifted {
		if i >= 128 {
			break
		}
		paths = append(paths, p)
	}
	return jsv.O("schema_version", "workkeel.candidate-files/v1", "authority", "observation-only", "mutation_status", "no-write",
		"execution_authorized", false, "task_id", id, "task_version", item.Get("version"), "action", action,
		"candidate_revision", revision, "candidate_files_passed", len(issues) == 0, "issues", listed,
		"issue_count", float64(len(issues)), "administrative_paths", paths, "administrative_count", float64(len(drifted)),
		"truncated", len(issues) > 128 || len(drifted) > 128, "lifecycle_validation", "not-performed",
		"full_verification", "not-run", "actual_review", "not-performed",
		"limitations", jsv.A("Only candidate files were inspected. This does not authorize or perform a lifecycle operation.",
			"The actual operation rechecks current authority, version, claim, dependencies, evidence and reviewer separation.",
			"Files may change after inspection; preserve the exact candidate and recheck at the operation.")), nil
}

// sortedDimension is normalizedEnvironment for one array dimension: the
// entries sorted by localeCompare of their path or name. ok is false when
// the order could depend on the collation: two entries whose names may
// compare equal under some locale (non-ASCII, or equal once case and
// punctuation are ignored) in input that is not already in code unit order.
func sortedDimension(entries []jsv.Value) (sorted []jsv.Value, ok bool) {
	sorted = append([]jsv.Value{}, entries...)
	keys := map[string]bool{}
	for _, e := range sorted {
		name := dimensionName(e).(string)
		var b strings.Builder
		for i := 0; i < len(name); i++ {
			c := name[i]
			if c >= 0x80 || c < 0x20 || c == 0x7f {
				return nil, false
			}
			if c >= 'A' && c <= 'Z' {
				c += 32
			}
			if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
				b.WriteByte(c)
			}
		}
		if keys[b.String()] {
			return nil, false
		}
		keys[b.String()] = true
	}
	// With all names distinct under the collation, the sorted order is the
	// same total order whatever the input order; any consistent order gives
	// the same comparison result.
	order := make([]int, len(sorted))
	for i := range order {
		order[i] = i
	}
	names := make([]string, len(sorted))
	for i, e := range sorted {
		names[i] = dimensionName(e).(string)
	}
	sortStable(order, func(x, y int) bool { return names[x] < names[y] })
	out := make([]jsv.Value, len(order))
	for i, j := range order {
		out[i] = sorted[j]
	}
	return out, true
}

// sameDimension is hash(normalizedEnvironment({[key]: a})) ===
// hash(normalizedEnvironment({[key]: b})).
func sameDimension(a, b jsv.Value) (bool, error) {
	x, okX := jsv.Arr(a)
	y, okY := jsv.Arr(b)
	if !okX || !okY {
		return digest(a) == digest(b), nil
	}
	if jsv.FormatJSON(x) == jsv.FormatJSON(y) {
		// The same sequence sorts the same way under any comparator.
		return true, nil
	}
	if len(x) != len(y) {
		return false, nil
	}
	// Sorting permutes each list, so lists that are not permutations of each
	// other never compare equal.
	counts := map[string]int{}
	for _, e := range x {
		counts[jsv.FormatJSON(e)]++
	}
	for _, e := range y {
		counts[jsv.FormatJSON(e)]--
	}
	for _, n := range counts {
		if n != 0 {
			return false, nil
		}
	}
	sx, okX := sortedDimension(x)
	sy, okY := sortedDimension(y)
	if !okX || !okY {
		return false, needNode("dimension names need locale collation")
	}
	return jsv.FormatJSON(sx) == jsv.FormatJSON(sy), nil
}

// checkDimensionFiles is checkDimensionFiles in assessNativeTask.
func (a *assessment) checkDimensionFiles(env jsv.Value, failures *[]string) error {
	for _, key := range fileDimensions {
		entries, _ := jsv.Arr(jsv.Get(env, key))
		for _, p := range entries {
			path := jsv.Get(p, "path").(string)
			file, err := a.read(path)
			if err != nil {
				msg, err := caught(err)
				if err != nil {
					return err
				}
				*failures = append(*failures, key+"-unavailable:"+path+":"+msg)
				continue
			}
			if file.bytesDigest != jsv.Get(p, "sha256") {
				*failures = append(*failures, key+"-bytes-changed:"+path)
			}
		}
	}
	for _, key := range versionDimensions {
		entries, _ := jsv.Arr(jsv.Get(env, key))
		for _, v := range entries {
			if contains(unknownVersion, asciiLower(jsv.Trim(jsv.Get(v, "version").(string)))) {
				*failures = append(*failures, key+"-version-unknown")
				break
			}
		}
	}
	return nil
}

func uniqueStrings(list []string) []jsv.Value {
	out := []jsv.Value{}
	seen := map[string]bool{}
	for _, s := range list {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// assessNativeTask is assessNativeTask in src/workkeel-review-assessment.mjs.
func (s *session) assessNativeTask(targetInput, id string, input jsv.Value) (*jsv.Object, error) {
	if err := checkAssessInput(input); err != nil {
		return nil, err
	}
	in := jsv.Obj(input)
	target, err := realpath(targetInput)
	if err != nil {
		return nil, err
	}
	a := &assessment{s: s, target: target, id: id, digests: map[string]string{}}
	if _, err := a.read("workkeel.lock"); err != nil {
		return nil, err
	}
	if a.project, err = s.readTaskProject(target); err != nil {
		return nil, err
	}
	item, err := a.readTask(id)
	if err != nil {
		return nil, err
	}
	policy := a.project.policy
	contract := jsv.Obj(item.Get("contract"))
	environment := jsv.Obj(contract.Get("environment"))
	verification := jsv.Obj(contract.Get("verification"))
	if err := a.checkAuthority(item); err != nil {
		return nil, err
	}
	if _, err := safeDirectory(target, environment.Get("cwd").(string)); err != nil {
		msg, err := caught(err)
		if err != nil {
			return nil, err
		}
		a.issue("working-directory-unavailable", msg, true)
	}
	var dependencies jsv.Value
	if list, err := a.dependencySnapshot(item, nil); err != nil {
		msg, err := caught(err)
		if err != nil {
			return nil, err
		}
		a.issue("dependency-unresolved", msg, true)
	} else {
		dependencies = list
	}
	delivery := jsv.Obj(item.Get("delivery"))
	var deliveredRev jsv.Value
	if delivery != nil {
		deliveredRev = delivery.Get("revision")
	}
	for _, stage := range []string{"delivery", "review", "closeout"} {
		if v := item.Get(stage); jsv.Truthy(v) {
			if err := a.checkEvidence(jsv.Get(v, "evidence"), deliveredRev, stage+"-evidence"); err != nil {
				return nil, err
			}
		}
	}
	risk := taskRisk(item)
	elevated := elevatedRisk(risk)
	if delivery != nil {
		if unresolved, _ := jsv.Arr(delivery.Get("unresolved")); len(unresolved) > 0 {
			a.issue("unresolved-at-delivery", strings.Join(stringValues(unresolved), "; "), elevated)
		}
	}
	if jsv.Get(item.Get("review"), "judgment") == "fail" {
		a.issue("failed-independent-review", "The current candidate has a failed independent review.", true)
	}
	if item.Get("state") == "cancelled" {
		a.issue("cancelled-task", "This task is cancelled.", true)
	}
	blockers, _ := jsv.Arr(in.Get("blockers"))
	for _, b := range blockers {
		a.issue("declared-blocker", b, true)
	}

	impact := jsv.O("value", "unknown", "source", nil, "basis", "unresolved")
	if ref, ok := in.Get("impact_ref").(string); ok {
		var authorityPin jsv.Value
		pins, _ := jsv.Arr(item.Get("authority_pins"))
		for _, p := range pins {
			if jsv.Get(p, "path") == ref {
				authorityPin = p
				break
			}
		}
		if err := func() error {
			file, err := a.read(ref)
			if err != nil {
				return err
			}
			document, err := jsv.Parse(file.content)
			if err != nil {
				return needNode("impact statement JSON.parse error message")
			}
			approvedBy := jsv.Get(contract.Get("authorization"), "approved_by")
			approvers, _ := jsv.Arr(jsv.Get(policy, "approvers"))
			if authorityPin == nil || jsv.Get(authorityPin, "sha256") != file.digest || !assessImpact(document) ||
				jsv.Get(document, "task_id") != id || !jsv.StrictEqual(jsv.Get(document, "approved_by"), approvedBy) ||
				!valueIn(jsv.Get(document, "approved_by"), approvers) {
				return plain("Impact statement must match a current pinned task authority file and approving Principal")
			}
			impact = jsv.O("value", jsv.Get(document, "irreversible_impact"), "source", ref, "basis", "approved-declaration-not-authentication")
			return nil
		}(); err != nil {
			msg, err := caught(err)
			if err != nil {
				return nil, err
			}
			a.issue("impact-authority-unresolved", msg, true)
		}
	}
	if impact.Get("value") == "unknown" {
		a.missing = append(a.missing, "approved irreversible-impact assessment")
		a.issue("irreversible-impact-unknown", "Native v1 does not encode irreversible impact; do not infer it from diff size or network scope.", true)
	}
	assurance := elevated || jsv.Get(environment.Get("data"), "classification") == "sensitive" || impact.Get("value") == "material"
	if assurance {
		a.issue("elevated-review-required", "High or critical risk, sensitive data or material irreversible impact requires elevated review: a reviewer Agent from another model family with its own review report, and close by the approving Principal.", false)
	}
	projectSeparation, contractSeparation := jsv.Get(policy, "review_separation"), verification.Get("separation")
	separation := "distinct-agent"
	if projectSeparation == "distinct-principal" || contractSeparation == "distinct-principal" {
		separation = "distinct-principal"
	}
	if !valueIn(contractSeparation, jsv.A("distinct-agent", "distinct-principal")) ||
		projectSeparation == "distinct-principal" && contractSeparation != "distinct-principal" {
		a.issue("review-floor-unresolved", "The task must meet the current project review separation.", true)
	}

	head, err := requireHeadRevision(target)
	if err != nil {
		return nil, err
	}
	candidate := in.Get("candidate_revision")
	if jsv.IsNullish(candidate) {
		candidate = deliveredRev
	}
	if jsv.IsNullish(candidate) {
		candidate = head
	}
	var inspection *jsv.Object
	var inspectionAction string
	var inspectionRequest *jsv.Object
	changes := []jsv.Value{}
	if err := func() error {
		base, _ := item.Get("base_revision").(string)
		if base == "" {
			return plain("Candidate assessment requires a recorded claim base")
		}
		inspectionAction = "handoff"
		if delivery != nil {
			inspectionAction = "review"
		}
		inspectionRequest = jsv.O("operation_id", "advisory-assessment", "expected_version", item.Get("version"),
			"actor", contract.Get("actor"), "revision", candidate, "evidence", []jsv.Value{})
		result, err := s.inspectTaskCandidate(target, id, inspectionAction, inspectionRequest)
		if err != nil {
			return err
		}
		inspection = result
		if inspection.Get("candidate_files_passed") != true {
			issues, _ := jsv.Arr(inspection.Get("issues"))
			for _, problem := range issues {
				a.issue(jsString(jsv.Get(problem, "code")), jsv.Get(problem, "path"), true)
			}
		}
		raw, err := assessGit(target, "diff", "--no-ext-diff", "--no-textconv", "--raw", "--no-abbrev", "--no-renames", "-z", base, candidate.(string), "--")
		if err != nil {
			return err
		}
		entries := splitNonEmpty(raw, "\x00")
		if len(entries) > 512 {
			return plain("Candidate exceeds 256 changed paths")
		}
		for n := 0; n < len(entries); n += 2 {
			fields := strings.Split(jsSlice1(entries[n]), " ")
			if len(fields) < 5 || n+1 >= len(entries) {
				// Git always writes five fields and a path per entry.
				return needNode("unexpected git diff --raw entry")
			}
			path := entries[n+1]
			changes = append(changes, jsv.O("path", path, "old_mode", fields[0], "new_mode", fields[1], "old_object", fields[2],
				"new_object", fields[3], "status", fields[4]))
			for _, mode := range fields[:2] {
				if !contains([]string{"000000", "100644", "100755"}, mode) {
					a.issue("unsupported-candidate-file-type", path, true)
					break
				}
			}
		}
		if len(changes) > 0 {
			a.issue("actual-changes-require-review", "Inspect actual changed objects and requirements; extension, line count and self-test counts cannot waive independent review.", false)
		}
		for _, c := range changes {
			if proseFile.MatchString(jsv.Get(c, "path").(string)) {
				a.issue("prose-semantics-unresolved", "Prose can contain instructions, specifications or executable examples; non-normative use is not proven.", false)
				break
			}
		}
		return nil
	}(); err != nil {
		msg, err := caught(err)
		if err != nil {
			return nil, err
		}
		a.issue("candidate-unresolved", msg, true)
	}

	var dependencyDigest jsv.Value
	if dependencies != nil {
		dependencyDigest = digest(dependencies)
	}
	observedDimensions := jsv.O("candidate_revision", candidate, "contract_sha256", item.Get("contract_sha256"),
		"policy_sha256", digest(policy), "dependency_snapshot_sha256", dependencyDigest)
	var currentProblems []string
	current := in.Get("current")
	if jsv.IsNullish(current) {
		current = nil
	}
	if current != nil {
		if err := a.checkDimensionFiles(current, &currentProblems); err != nil {
			return nil, err
		}
	} else {
		a.missing = append(a.missing, "current test, oracle, input, runtime, tool, package, command and configuration dimensions")
	}
	criteria, _ := jsv.Arr(jsv.Get(contract.Get("acceptance"), "criteria"))
	measurements := []*jsv.Object{}
	inputMeasurements, _ := jsv.Arr(in.Get("measurements"))
	for _, value := range inputMeasurements {
		m := jsv.Obj(value)
		dimensions := jsv.Obj(m.Get("dimensions"))
		provenance := jsv.Obj(m.Get("provenance"))
		failures := append([]string{}, currentProblems...)
		if current == nil {
			failures = append(failures, "current-dimensions-missing")
		}
		for _, key := range observedDimensions.Keys() {
			if !jsv.StrictEqual(dimensions.Get(key), observedDimensions.Get(key)) {
				failures = append(failures, key+"-mismatch")
			}
		}
		if current != nil {
			for _, f := range environmentFields {
				same, err := sameDimension(jsv.Get(current, f.name), dimensions.Get(f.name))
				if err != nil {
					return nil, err
				}
				if !same {
					failures = append(failures, f.name+"-mismatch")
				}
			}
		}
		if err := a.checkDimensionFiles(dimensions, &failures); err != nil {
			return nil, err
		}
		status := m.Get("status").(string)
		if status != "pass" {
			failures = append(failures, "measurement-"+status)
		}
		if provenance.Get("kind") != "captured" {
			failures = append(failures, "execution-provenance-not-captured")
		}
		if provenance.Get("completed") != true {
			failures = append(failures, "execution-incomplete")
		}
		if !jsv.StrictEqual(provenance.Get("exit_code"), 0.0) {
			failures = append(failures, "execution-not-successful")
		}
		files, _ := jsv.Arr(provenance.Get("files"))
		if len(files) == 0 {
			failures = append(failures, "capture-files-missing")
		}
		if assertActor(policy, provenance.Get("actor")) != nil {
			failures = append(failures, "source-actor-unregistered")
		}
		for _, p := range files {
			path := jsv.Get(p, "path").(string)
			file, err := a.read(path)
			if err != nil {
				msg, err := caught(err)
				if err != nil {
					return nil, err
				}
				failures = append(failures, "capture-unavailable:"+path+":"+msg)
				continue
			}
			if file.bytesDigest != jsv.Get(p, "sha256") {
				failures = append(failures, "capture-bytes-changed:"+path)
			}
		}
		coverage, _ := jsv.Arr(m.Get("coverage"))
		named := map[string]bool{}
		complete := true
		for _, c := range coverage {
			criterion := jsv.Get(c, "criterion").(string)
			if named[criterion] || !valueIn(criterion, criteria) {
				return nil, plain("Coverage must name unique exact approved criteria")
			}
			named[criterion] = true
			if jsv.Get(c, "extent") != "complete" {
				complete = false
			}
		}
		if !complete {
			failures = append(failures, "coverage-incomplete")
		}
		currentCandidate := jsv.StrictEqual(dimensions.Get("candidate_revision"), candidate)
		if status == "fail" && currentCandidate {
			a.issue("current-measurement-failed", m.Get("id"), true)
		}
		candidateStatus, reuse := "historical", "candidate-for-independent-confirmation"
		if currentCandidate {
			candidateStatus = "current"
		}
		if len(failures) > 0 {
			reuse = "ineligible"
		}
		measurements = append(measurements, jsv.O("id", m.Get("id"), "status", status, "candidate_revision", dimensions.Get("candidate_revision"),
			"candidate_status", candidateStatus, "declared_dimensions", dimensions, "coverage", m.Get("coverage"), "provenance", provenance,
			"reuse", reuse, "reasons", uniqueStrings(failures)))
	}
	// Recheck every observed byte and candidate diagnostic. This is not a lock
	// or a durable snapshot; the actual lifecycle operation still checks afresh.
	for _, ref := range a.observed {
		file, err := readTaskFile(target, ref, false)
		if err != nil {
			msg, err := caught(err)
			if err != nil {
				return nil, err
			}
			a.issue("concurrent-input-change", ref+": "+msg, true)
			continue
		}
		if file.bytesDigest != a.digests[ref] {
			a.issue("concurrent-input-change", ref, true)
		}
	}
	again, err := requireHeadRevision(target)
	if err != nil {
		return nil, err
	}
	if again != head {
		a.issue("concurrent-head-change", "HEAD changed during assessment.", true)
	}
	if inspection != nil {
		result, err := s.inspectTaskCandidate(target, id, inspectionAction, inspectionRequest)
		if err != nil {
			msg, err := caught(err)
			if err != nil {
				return nil, err
			}
			a.issue("concurrent-candidate-change", msg, true)
		} else if digest(result) != digest(inspection) {
			a.issue("concurrent-candidate-change", "Candidate diagnostics changed during assessment.", true)
		}
	}
	blocked := false
	for _, r := range a.reasons {
		if jsv.Get(r, "blocking") == true {
			blocked = true
		}
	}
	if blocked || assurance {
		for _, m := range measurements {
			if m.Get("reuse") == "candidate-for-independent-confirmation" {
				m.Set("reuse", "ineligible")
				reasons, _ := jsv.Arr(m.Get("reasons"))
				m.Set("reasons", append(append([]jsv.Value{}, reasons...), "assessment-blocked-or-assurance-required"))
			}
		}
	}
	coverage := []jsv.Value{}
	for _, criterion := range criteria {
		candidates, failed, historical := []jsv.Value{}, []jsv.Value{}, []jsv.Value{}
		for _, m := range measurements {
			covers := false
			list, _ := jsv.Arr(m.Get("coverage"))
			for _, c := range list {
				if jsv.Get(c, "criterion") == criterion {
					covers = true
				}
			}
			if !covers {
				continue
			}
			if m.Get("reuse") == "candidate-for-independent-confirmation" {
				candidates = append(candidates, m.Get("id"))
			}
			if m.Get("status") == "fail" && m.Get("candidate_status") == "current" {
				failed = append(failed, m.Get("id"))
			}
			if m.Get("status") == "fail" && m.Get("candidate_status") == "historical" {
				historical = append(historical, m.Get("id"))
			}
		}
		if len(candidates) == 0 {
			a.missing = append(a.missing, "compatible complete measurement for: "+criterion.(string))
		}
		status := "missing-or-ineligible"
		if len(failed) > 0 {
			status = "failure-reported"
		} else if len(candidates) > 0 {
			status = "declared-coverage-awaiting-independent-confirmation"
		}
		coverage = append(coverage, jsv.O("criterion", criterion, "status", status, "reuse_candidates", candidates,
			"failed_measurements", failed, "historical_failed_measurements", historical))
	}
	route := "focused-independent-review"
	if blocked {
		route = "blocked"
	} else if assurance {
		route = "elevated-independent-review"
	}
	var inspected jsv.Value
	if inspection != nil {
		inspected = inspection
	}
	measured := make([]jsv.Value, len(measurements))
	for i, m := range measurements {
		measured[i] = m
	}
	reasons := a.reasons
	if reasons == nil {
		reasons = []jsv.Value{}
	}
	missing := a.missing
	if missing == nil {
		missing = []jsv.Value{}
	}
	currentDeclared := current
	blockerList := jsv.Value([]jsv.Value{})
	if in.Has("blockers") {
		blockerList = in.Get("blockers")
	}
	return jsv.O("schema_version", "workkeel.review-assessment/v1", "authority", "observation-only", "mutation_status", "no-write",
		"execution_authorized", false, "task_id", id, "task_version", item.Get("version"), "route", route,
		"current_review_floor", jsv.O("separation", separation, "independent_judgment_required", true,
			"mechanical_owner_acceptance", "unsupported-in-v1", "distinct_model_family_required", elevated,
			"review_report_required", elevated, "approving_principal_closes", elevated),
		"repository_observed", jsv.O("dimensions", observedDimensions, "head_revision", head, "base_revision", item.Get("base_revision"),
			"risk_tier", risk, "declared_risk_tier", verification.Get("risk_tier"),
			"data_classification", jsv.Get(environment.Get("data"), "classification"),
			"dependencies", dependencies, "changes", changes, "candidate_inspection", inspected),
		"declarations", jsv.O("irreversible_impact", impact, "current_measurement_environment", currentDeclared, "blockers", blockerList),
		"reasons", reasons, "missing_facts", missing, "coverage", coverage, "measurements", measured,
		"limitations", jsv.A("Advisory observations never authorize or accept work; current lifecycle guards and required suites remain unchanged.",
			"File digests establish byte integrity, not test execution or semantic correctness. Coverage and execution provenance are caller declarations.",
			"Runtime, tool, package, command and configuration completeness require independent confirmation; commands are never executed.",
			"Reuse concerns captured measurements only, never another actor's acceptance judgment. No mechanical exemption is implemented.",
			"This bounded local read is rechecked but is not an atomic or authenticated snapshot.")), nil
}

// jsSlice1 is s.slice(1).
func jsSlice1(s string) string {
	if s == "" {
		return ""
	}
	return s[1:]
}

// runTaskAssess is the task assess branch of runCommand in
// src/workkeel-cli.mjs: without --request the input is {}.
func (s *session) runTaskAssess(line *commandLine) (*jsv.Object, error) {
	if err := allow(line, "--id", "--request"); err != nil {
		return nil, err
	}
	id, err := required(line, "--id")
	if err != nil {
		return nil, err
	}
	var input jsv.Value = jsv.NewObject()
	if ref, ok := line.str("--request"); ok && ref != "" {
		doc, err := readTaskContractInput(line.target, ref)
		if err != nil {
			return nil, err
		}
		input = doc.document
	}
	return s.assessNativeTask(line.target, id, input)
}
