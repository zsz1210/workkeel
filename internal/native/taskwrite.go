package native

import (
	"crypto/rand"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// The task store writes of the Workkeel 2.x module workkeel-tasks:
// createNativeTask and mutateNativeTask for claim, handoff, review, rework,
// close and cancel, including the requirement outcome reports of tasks with
// decision sources (requirementoutcomes.go). A risk_paths pattern outside the
// grammar riskglob.go matches is an error, raised before anything is written.

const maxRecordBytes = 1024 * 1024

var (
	shaPattern      = regexp.MustCompile(`^(?:[a-f0-9]{40}|[a-f0-9]{64})$`)
	revisionPattern = regexp.MustCompile(`^[a-f0-9]{4,64}$`)
)

// maxReworks is MAX_REWORKS in the Workkeel 2.x module workkeel-risk.
var maxReworks = map[string]int{"low": 2, "standard": 3, "high": 3, "critical": 3}

// elevatedRisk is elevatedRisk in the Workkeel 2.x module workkeel-risk.
func elevatedRisk(tier jsv.Value) bool { return riskRank(tier) >= riskRank("high") }

func sameActor(a, b jsv.Value) bool {
	return jsv.StrictEqual(jsv.Get(a, "agent_id"), jsv.Get(b, "agent_id")) &&
		jsv.StrictEqual(jsv.Get(a, "principal_id"), jsv.Get(b, "principal_id"))
}

// bodyHash is bodyHash in the Workkeel 2.x module workkeel-tasks.
func bodyHash(item *jsv.Object) string { return digest(withoutKey(item, "history")) }

// knownFields is knownFields in the Workkeel 2.x module workkeel-tasks.
func (s *session) knownFields(value jsv.Value, keys []string) (*jsv.Object, error) {
	o := jsv.Obj(value)
	if o == nil {
		return nil, plain("A request object is required")
	}
	s.warnings.unknownFields(o, keys, "request")
	out := jsv.NewObject()
	for _, k := range o.Keys() {
		if contains(keys, k) {
			out.Set(k, o.Get(k))
		}
	}
	return out, nil
}

// assertRequest is assertRequest in the Workkeel 2.x module workkeel-tasks.
func (s *session) assertRequest(input jsv.Value, fields []string) (*jsv.Object, error) {
	request, err := s.knownFields(input, append([]string{"operation_id", "expected_version", "actor"}, fields...))
	if err != nil {
		return nil, err
	}
	ev := request.Get("expected_version")
	if !isIdentifier96(request.Get("operation_id")) || !isSafeInteger(ev) || ev.(float64) < 0 {
		return nil, plain("Operation ID and expected version are required")
	}
	return request, nil
}

func actionRequest(action string, request *jsv.Object) string {
	return digest(jsv.O("action", action, "request", request))
}

// replay is replay in the Workkeel 2.x module workkeel-tasks.
func replay(item *jsv.Object, action string, request *jsv.Object) (bool, error) {
	history, _ := jsv.Arr(item.Get("history"))
	for _, e := range history {
		if jsv.StrictEqual(jsv.Get(e, "operation_id"), request.Get("operation_id")) {
			if jsv.Get(e, "request_sha256") != actionRequest(action, request) {
				return false, plain("Operation ID was already used with different input")
			}
			return true, nil
		}
	}
	return false, nil
}

// operationResult is result in the Workkeel 2.x module workkeel-tasks.
func operationResult(item *jsv.Object, replayed bool) *jsv.Object {
	status := "applied"
	if replayed {
		status = "already-applied"
	}
	return jsv.O("schema_version", "workkeel.operation-result/v1", "id", item.Get("id"), "version", item.Get("version"),
		"state", item.Get("state"), "claim", item.Get("claim"), "candidate_revision", nullish(jsv.Get(item.Get("delivery"), "revision"), nil),
		"replayed", replayed, "mutation_status", status, "execution_authorized", false,
		"boundary_enforcement", "host-responsibility", "external_release", "not-performed")
}

// appendEvent is append in the Workkeel 2.x module workkeel-tasks.
func appendEvent(item *jsv.Object, action string, request *jsv.Object) error {
	version := item.Get("version").(float64) + 1
	item.Set("version", version)
	var previous jsv.Value
	if last := lastEvent(item); last != nil {
		previous = last.Get("hash")
	}
	event := jsv.O("sequence", version, "action", action, "operation_id", request.Get("operation_id"),
		"request_sha256", actionRequest(action, request), "actor", request.Get("actor"), "at", isoTime(nowMillis()),
		"state", item.Get("state"), "revision", nullish(jsv.Get(item.Get("delivery"), "revision"), nil),
		"previous_hash", previous, "record_sha256", bodyHash(item))
	if request.Has("summary") {
		if err := assertText(request.Get("summary")); err != nil {
			return err
		}
		event.Set("summary", request.Get("summary"))
	}
	if action == "review" {
		event.Set("judgment", request.Get("judgment"))
	}
	entry := event.Clone()
	entry.Set("hash", digest(event))
	history, _ := jsv.Arr(item.Get("history"))
	item.Set("history", append(append([]jsv.Value{}, history...), entry))
	return nil
}

// exactRevision is exactRevision in the Workkeel 2.x module workkeel-tasks.
func exactRevision(target string, revision jsv.Value) (string, error) {
	r, ok := revision.(string)
	if !ok || !revisionPattern.MatchString(r) {
		return "", plain("A commit ID (full or abbreviated hexadecimal) is required")
	}
	out, err := gitCheck(target, "rev-parse", "--verify", r+"^{commit}")
	if err != nil {
		return "", err
	}
	full := jsv.Trim(out)
	if !shaPattern.MatchString(full) || !strings.HasPrefix(full, r) {
		return "", plain("Candidate must identify the commit itself")
	}
	return full, nil
}

// deliveredRevision is deliveredRevision in the Workkeel 2.x module
// workkeel-tasks: "" for any name other than the delivered commit.
func deliveredRevision(target string, item *jsv.Object, revision jsv.Value) (string, error) {
	delivered, _ := jsv.Get(item.Get("delivery"), "revision").(string)
	r, ok := revision.(string)
	if !jsv.Truthy(item.Get("delivery")) || !ok || !strings.HasPrefix(delivered, r) {
		return "", nil
	}
	full, err := exactRevision(target, r)
	if err != nil {
		return "", swallow(err)
	}
	if full != delivered {
		return "", nil
	}
	return delivered, nil
}

// authoritySnapshot is authoritySnapshot in the Workkeel 2.x module
// workkeel-tasks.
func authoritySnapshot(target string, refs []string) ([]jsv.Value, error) {
	pins := []jsv.Value{}
	for _, ref := range refs {
		file, err := readTaskFile(target, ref, false)
		if err != nil {
			return nil, err
		}
		if jsv.Trim(file.content) == "" {
			return nil, plain("Approval and policy references must not be empty")
		}
		pins = append(pins, jsv.O("path", ref, "sha256", file.digest))
	}
	return pins, nil
}

type evidenceFile struct {
	path, source, content string
}

// readEvidence is readEvidence in the Workkeel 2.x module workkeel-tasks.
func readEvidence(target string, refsValue jsv.Value, revision jsv.Value, required bool) ([]evidenceFile, error) {
	refs, ok := jsv.Arr(refsValue)
	distinct := ok && len(refs) <= 64
	seen := map[string]bool{}
	for _, r := range refs {
		s, isString := r.(string)
		if !isString || seen[s] {
			distinct = false
			break
		}
		seen[s] = true
	}
	if !distinct {
		return nil, plain("Distinct repository evidence paths are required")
	}
	if required && len(refs) == 0 {
		return nil, plain("Standard and higher risk work needs evidence: a path committed in the candidate or a report such as one under .ai-org/")
	}
	rev, hasRevision := revision.(string)
	hasRevision = hasRevision && rev != ""
	files := []evidenceFile{}
	for _, r := range refs {
		ref := r.(string)
		var content string
		source := "candidate"
		committed := false
		if hasRevision {
			out, err := gitCheck(target, "ls-tree", rev, "--", ":(literal)"+ref)
			if err != nil {
				return nil, err
			}
			committed = strings.HasPrefix(out, "100")
		}
		if committed {
			blob, err := readNativeGitBytes(target, []string{"cat-file", "blob", rev + ":" + ref})
			if err != nil && isStop(err) {
				return nil, err
			}
			if err != nil || !utf8.Valid(blob) {
				return nil, plain("Evidence must be UTF-8 text: " + jsv.QuoteString(ref))
			}
			content = strings.TrimPrefix(string(blob), "\uFEFF")
		} else {
			file, err := readTaskFile(target, ref, false)
			if err != nil {
				return nil, err
			}
			content, source = file.content, "workspace"
		}
		if jsv.Trim(content) == "" {
			return nil, plain("Evidence files must not be empty")
		}
		files = append(files, evidenceFile{ref, source, content})
	}
	return files, nil
}

// refsOf is refsOf in the Workkeel 2.x module workkeel-tasks.
func refsOf(files []evidenceFile) []jsv.Value {
	out := make([]jsv.Value, len(files))
	for i, f := range files {
		out[i] = jsv.O("path", f.path, "source", f.source)
	}
	return out
}

// dependencies is dependencies in the Workkeel 2.x module workkeel-tasks.
func dependencies(target string, item *jsv.Object, seen map[string]bool) ([]jsv.Value, error) {
	id, _ := item.Get("id").(string)
	if seen[id] {
		return nil, plain("Cyclic dependency history")
	}
	branch := map[string]bool{id: true}
	for k := range seen {
		branch[k] = true
	}
	pins := []jsv.Value{}
	deps, _ := jsv.Arr(jsv.Get(item.Get("contract"), "dependencies"))
	for _, depID := range deps {
		dependency, err := readNativeTask(target, depID)
		if err != nil {
			return nil, err
		}
		if err := writerRecordShape(dependency); err != nil {
			return nil, err
		}
		delivery := dependency.Get("delivery")
		if dependency.Get("state") != "done" || !jsv.Truthy(delivery) || jsv.Get(dependency.Get("review"), "judgment") != "pass" ||
			!jsv.StrictEqual(jsv.Get(dependency.Get("closeout"), "revision"), jsv.Get(delivery, "revision")) {
			return nil, plain("Dependencies must be accepted native tasks")
		}
		if _, err := dependencies(target, dependency, branch); err != nil {
			return nil, err
		}
		if base, ok := item.Get("base_revision").(string); ok && base != "" {
			if _, err := gitCheck(target, "merge-base", "--is-ancestor", jsString(jsv.Get(delivery, "revision")), base); err != nil {
				return nil, err
			}
		}
		pins = append(pins, jsv.O("id", depID, "version", dependency.Get("version"), "revision", jsv.Get(delivery, "revision"), "record_sha256", bodyHash(dependency)))
	}
	if jsv.Truthy(item.Get("dependency_pins")) && digest(pins) != digest(item.Get("dependency_pins")) {
		return nil, plain("Accepted dependency snapshot changed")
	}
	return pins, nil
}

// changedFiles is changedFiles in the Workkeel 2.x module workkeel-tasks.
func changedFiles(target, from, revision string) (product, records []string, err error) {
	out, err := gitCheck(target, "diff", "--no-renames", "--name-only", "-z", from, revision, "--")
	if err != nil {
		return nil, nil, err
	}
	for _, file := range splitNonEmpty(out, "\x00") {
		if administrative(file) {
			records = append(records, file)
		} else {
			product = append(product, file)
		}
	}
	return product, records, nil
}

type candidateIssue struct {
	path, code, cause string
}

// candidateFiles is candidateFiles in the Workkeel 2.x module workkeel-tasks;
// only the issues are returned, as assertCandidate reads them.
func candidateFiles(target string, item *jsv.Object, revision string, handoff bool) ([]candidateIssue, error) {
	issues, _, err := candidateFileReport(target, item, revision, handoff)
	return issues, err
}

// candidateFileReport is candidateFiles in the Workkeel 2.x module
// workkeel-tasks: the issues and the administrative paths that drifted.
func candidateFileReport(target string, item *jsv.Object, revision string, handoff bool) ([]candidateIssue, []string, error) {
	base := jsString(item.Get("base_revision"))
	if _, err := gitCheck(target, "merge-base", "--is-ancestor", base, revision); err != nil {
		return nil, nil, err
	}
	if handoff {
		head, err := requireHeadRevision(target)
		if err != nil {
			return nil, nil, err
		}
		if head != revision {
			return nil, nil, plain("Handoff candidate must be the current commit")
		}
	}
	roots := stringValues(jsv.Get(jsv.Get(item.Get("contract"), "environment"), "write_paths"))
	inScope := func(file string) bool {
		for _, root := range roots {
			if under(file, root) {
				return true
			}
		}
		return false
	}
	var issues []candidateIssue
	var drifted []string
	product, _, err := changedFiles(target, base, revision)
	if err != nil {
		return nil, nil, err
	}
	for _, file := range product {
		if !inScope(file) {
			issues = append(issues, candidateIssue{path: file, code: "outside-write-scope"})
		}
	}
	tracked, err := gitCheck(target, "diff", "--no-renames", "--name-only", "-z", revision, "--")
	if err != nil {
		return nil, nil, err
	}
	untracked, err := gitCheck(target, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, nil, err
	}
	for _, group := range []struct{ files, cause string }{{tracked, "tracked"}, {untracked, "untracked"}} {
		for _, file := range splitNonEmpty(group.files, "\x00") {
			if administrative(file) {
				drifted = append(drifted, file)
			} else if inScope(file) {
				issues = append(issues, candidateIssue{path: file, code: "product-drift", cause: group.cause})
			}
		}
	}
	return issues, drifted, nil
}

// assertCandidate is assertCandidate in the Workkeel 2.x module workkeel-tasks.
func assertCandidate(target string, item *jsv.Object, revision string, handoff bool) error {
	issues, err := candidateFiles(target, item, revision, handoff)
	if err != nil || len(issues) == 0 {
		return err
	}
	if issues[0].code != "product-drift" {
		return plain("Candidate changes paths outside approved write roots: " + jsv.QuoteString(issues[0].path))
	}
	var drift []candidateIssue
	for _, issue := range issues {
		if issue.code == "product-drift" {
			drift = append(drift, issue)
		}
	}
	var causes []string
	for _, c := range [][2]string{{"tracked", "tracked files changed since the candidate"}, {"untracked", "untracked files present"}} {
		for _, issue := range drift {
			if issue.cause == c[0] {
				causes = append(causes, c[1])
				break
			}
		}
	}
	paths := []jsv.Value{}
	for i, issue := range drift {
		if i < 10 {
			paths = append(paths, issue.path)
		}
	}
	more := ""
	if len(drift) > 10 {
		more = fmt.Sprintf("; %d more paths", len(drift)-10)
	}
	return plain("Candidate verification failed inside the approved write roots: " + strings.Join(causes, "; ") + "; paths (up to 10): " + jsv.Compact(paths) + more)
}

// deliveryRisk is deliveryRisk in the Workkeel 2.x module workkeel-tasks.
func deliveryRisk(target string, item *jsv.Object, policy jsv.Value, revision string) (tier jsv.Value, paths []jsv.Value, from string, err error) {
	rules, err := riskRules(policy)
	if err != nil {
		return nil, nil, "", err
	}
	attempts, _ := jsv.Arr(item.Get("attempts"))
	base := jsString(item.Get("base_revision"))
	first := base
	if len(attempts) > 0 {
		if b := jsv.Get(attempts[0], "base_revision"); !jsv.IsNullish(b) {
			first = jsString(b)
		}
	}
	from = first
	if first != base {
		out, err := gitCheck(target, "merge-base", first, revision)
		if err != nil {
			return nil, nil, "", err
		}
		from = jsv.Trim(out)
	}
	var older []string
	for _, a := range attempts {
		if jsv.Truthy(jsv.Get(a, "pre_claim")) {
			older = append(older, jsString(jsv.Get(a, "base_revision")))
		}
	}
	if jsv.Truthy(item.Get("pre_claim")) {
		older = append(older, base)
	}
	differs := false
	for _, b := range older {
		if b != from {
			differs = true
		}
	}
	if differs {
		args := []string{"merge-base", "--octopus", from}
		unique := map[string]bool{}
		for _, b := range older {
			if !unique[b] {
				unique[b] = true
				args = append(args, b)
			}
		}
		out, err := gitCheck(target, args...)
		if err != nil {
			return nil, nil, "", err
		}
		from = jsv.Trim(out)
	}
	product, records, err := changedFiles(target, from, revision)
	if err != nil {
		return nil, nil, "", err
	}
	tier, paths = candidateRisk(rules, product, records)
	return tier, paths, from, nil
}

// logCommits is the topo-ordered commit list with parents and subjects the
// commit walks in the Workkeel 2.x module workkeel-tasks read:
// "%H%x1f%P%x1f%s".
type logCommit struct {
	revision string
	parents  []string
	subject  string
}

func logCommits(target, rng string) ([]logCommit, error) {
	out, err := gitCheck(target, "log", "--no-show-signature", "--no-patch", "--format=%H%x1f%P%x1f%s", "--topo-order", "--reverse", rng, "--")
	if err != nil {
		return nil, err
	}
	var commits []logCommit
	for _, line := range splitNonEmpty(out, "\n") {
		fields := strings.Split(line, "\x1f")
		for len(fields) < 3 {
			fields = append(fields, "")
		}
		commits = append(commits, logCommit{fields[0], splitNonEmpty(fields[1], " "), fields[2]})
	}
	return commits, nil
}

// commitFiles lists the files a commit changes, a merge from its side that
// descends from the walk's start.
func commitFiles(target string, c logCommit, parent string) ([]string, error) {
	var out string
	var err error
	if len(c.parents) > 1 {
		from := parent
		if from == "" {
			from = c.parents[0]
		}
		out, err = gitCheck(target, "diff", "--no-renames", "--name-only", "-z", from, c.revision, "--")
	} else {
		out, err = gitCheck(target, "log", "-1", "--no-show-signature", "--no-ext-diff", "--no-textconv", "--format=", "--name-only", "--no-renames", "-z", c.revision, "--")
	}
	if err != nil {
		return nil, err
	}
	return splitNonEmpty(out, "\x00"), nil
}

func descendantParent(c logCommit, descendants map[string]bool) string {
	for _, p := range c.parents {
		if descendants[p] {
			descendants[c.revision] = true
			return p
		}
	}
	return ""
}

// jsSlice is String.prototype.slice(0, n) on UTF-16 code units.
func jsSlice(s string, n int) string {
	units := jsv.UTF16(s)
	if len(units) <= n {
		return s
	}
	return jsv.FromUTF16(units[:n])
}

const maxPreClaimCommits = 100

// preClaimCommits is preClaimCommits in the Workkeel 2.x module workkeel-tasks.
func preClaimCommits(target string, item *jsv.Object, base, head string) (*jsv.Object, []jsv.Value, error) {
	if _, err := readNativeGit(target, "merge-base", "--is-ancestor", base, head); err != nil {
		if isStop(err) {
			return nil, nil, err
		}
		return nil, nil, newError("Claim base %s is not an ancestor of HEAD %s; a pre-claim base must be an earlier commit on the current branch", base, head)
	}
	commits, err := logCommits(target, base+".."+head)
	if err != nil {
		return nil, nil, err
	}
	if len(commits) > maxPreClaimCommits {
		return nil, nil, newError("Claim base %s is %d commits before HEAD; a pre-claim base allows at most %d", base, len(commits), maxPreClaimCommits)
	}
	roots := stringValues(jsv.Get(jsv.Get(item.Get("contract"), "environment"), "write_paths"))
	descendants := map[string]bool{base: true}
	product, _, err := changedFiles(target, base, head)
	if err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{}
	var paths []string
	add := func(f string) {
		if !seen[f] {
			seen[f] = true
			paths = append(paths, f)
		}
	}
	for _, f := range product {
		add(f)
	}
	list := []jsv.Value{}
	for _, c := range commits {
		parent := descendantParent(c, descendants)
		files, err := commitFiles(target, c, parent)
		if err != nil {
			return nil, nil, err
		}
		for _, f := range files {
			if !administrative(f) {
				add(f)
			}
		}
		list = append(list, jsv.O("revision", c.revision, "subject", jsSlice(c.subject, 200)))
	}
	var outside []string
	for _, f := range paths {
		in := false
		for _, root := range roots {
			if under(f, root) {
				in = true
			}
		}
		if !in {
			outside = append(outside, f)
		}
	}
	sortStrings(outside)
	if len(outside) > 0 {
		shown := outside
		if len(shown) > 10 {
			shown = shown[:10]
		}
		return nil, nil, newError("Claim base %s stopped: commits before the claim change paths outside the task's write roots (up to 10): %s. Claim at HEAD, or approve a task whose write roots cover these paths.", base, jsv.Compact(jsv.Norm(shown)))
	}
	return jsv.O("base_revision", base, "head_revision", head, "commits", list), list, nil
}

// assertDelivery is assertDelivery in the Workkeel 2.x module workkeel-tasks.
func assertDelivery(target string, item *jsv.Object) error {
	if !jsv.Truthy(item.Get("delivery")) {
		return plain("No delivered candidate")
	}
	if err := assertCandidate(target, item, jsString(jsv.Get(item.Get("delivery"), "revision")), false); err != nil {
		return err
	}
	_, err := dependencies(target, item, nil)
	return err
}

// assertSeparation is assertSeparation in the Workkeel 2.x module
// workkeel-tasks.
func assertSeparation(item *jsv.Object, actor, policy jsv.Value) error {
	implementer := jsv.Get(item.Get("delivery"), "implementer")
	if jsv.StrictEqual(jsv.Get(actor, "agent_id"), jsv.Get(implementer, "agent_id")) ||
		jsv.Get(jsv.Get(item.Get("contract"), "verification"), "separation") == "distinct-principal" &&
			jsv.StrictEqual(jsv.Get(actor, "principal_id"), jsv.Get(implementer, "principal_id")) {
		return plain("Reviewer identity does not meet separation policy")
	}
	if !elevatedRisk(taskRisk(item)) {
		return nil
	}
	agents, _ := jsv.Arr(jsv.Get(policy, "agents"))
	family := func(who jsv.Value) jsv.Value {
		for _, a := range agents {
			if jsv.StrictEqual(jsv.Get(a, "agent_id"), jsv.Get(who, "agent_id")) {
				return jsv.Get(a, "model_family")
			}
		}
		return jsv.Undefined
	}
	fa, fi := family(actor), family(implementer)
	if !jsv.Truthy(fa) || !jsv.Truthy(fi) || jsv.StrictEqual(fa, fi) {
		return plain("High-risk review requires a registered reviewer Agent from a different model family")
	}
	return nil
}

// assertReviewReport is assertReviewReport in the Workkeel 2.x module
// workkeel-tasks.
func assertReviewReport(item *jsv.Object, request *jsv.Object, revision string, files []evidenceFile) error {
	delivered := map[string]bool{}
	deliveries := []jsv.Value{item.Get("delivery")}
	attempts, _ := jsv.Arr(item.Get("attempts"))
	for _, a := range attempts {
		deliveries = append(deliveries, jsv.Get(a, "delivery"))
	}
	for _, d := range deliveries {
		evidence, _ := jsv.Arr(jsv.Get(d, "evidence"))
		for _, p := range evidence {
			if s, ok := jsv.Get(p, "path").(string); ok {
				delivered[s] = true
			}
		}
	}
	for _, file := range files {
		if !strings.HasSuffix(file.path, ".json") || file.source != "workspace" || delivered[file.path] {
			continue
		}
		report, err := parseJSON(file.content)
		if isStop(err) {
			return err
		}
		if err != nil {
			continue
		}
		summary, ok := jsv.Get(report, "summary").(string)
		if jsv.Get(report, "schema_version") == "workkeel.review-report/v1" && jsv.StrictEqual(jsv.Get(report, "task_id"), item.Get("id")) &&
			jsv.Get(report, "stage") == "review" && jsv.Get(report, "revision") == revision &&
			jsv.StrictEqual(jsv.Get(report, "judgment"), request.Get("judgment")) &&
			sameActor(jsv.Get(report, "reviewer"), request.Get("actor")) && ok && jsv.Trim(summary) != "" {
			return nil
		}
	}
	return plain("High-risk review requires the reviewer's own workkeel.review-report/v1 evidence naming this task, candidate, reviewer and judgment")
}

// assertElevatedClose is assertElevatedClose in the Workkeel 2.x module
// workkeel-tasks.
func assertElevatedClose(target string, item *jsv.Object, actor jsv.Value) error {
	tier := taskRisk(item)
	if !elevatedRisk(tier) {
		return nil
	}
	authorization := jsv.Get(item.Get("contract"), "authorization")
	if !jsv.StrictEqual(jsv.Get(actor, "principal_id"), jsv.Get(authorization, "approved_by")) {
		return plain("High-risk close must be performed by the task's approving Principal")
	}
	if tier != "critical" {
		return nil
	}
	delivery := item.Get("delivery")
	if !jsv.Truthy(jsv.Get(delivery, "rollback")) {
		return plain("Critical close requires the rollback plan delivered at handoff")
	}
	ref := jsString(jsv.Get(authorization, "approval_ref"))
	var pin jsv.Value
	pins, _ := jsv.Arr(item.Get("authority_pins"))
	for _, p := range pins {
		if jsv.Get(p, "path") == ref {
			pin = p
			break
		}
	}
	blob, err := readNativeGitBytes(target, []string{"cat-file", "blob", jsString(jsv.Get(delivery, "revision")) + ":" + ref})
	if err != nil && isStop(err) {
		return err
	}
	if err != nil || !utf8.Valid(blob) || pin == nil || sha256String(strings.TrimPrefix(string(blob), "\uFEFF")) != jsv.Get(pin, "sha256") {
		return plain("Critical close requires the approval record committed in the candidate with its approved content")
	}
	return nil
}

// commitsAfterReview is commitsAfterReview in the Workkeel 2.x module
// workkeel-tasks.
func commitsAfterReview(target, reviewed string) ([]logCommit, error) {
	commits, err := logCommits(target, reviewed+"..HEAD")
	if err != nil {
		return nil, err
	}
	descendants := map[string]bool{reviewed: true}
	var out []logCommit
	for _, c := range commits {
		parent := descendantParent(c, descendants)
		files, err := commitFiles(target, c, parent)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			if !administrative(f) {
				out = append(out, c)
				break
			}
		}
	}
	return out, nil
}

// assertNoUnreviewedCommits is assertNoUnreviewedCommits in the Workkeel 2.x
// module workkeel-tasks.
func assertNoUnreviewedCommits(target string, item *jsv.Object, reverted bool) error {
	reviewed := jsString(jsv.Get(item.Get("review"), "revision"))
	candidateHead, err := taskCandidateHeadStrict(target, item)
	if err != nil {
		return err
	}
	unreviewed, err := commitsAfterReview(target, reviewed)
	if err != nil || len(unreviewed) == 0 {
		return err
	}
	var listed []string
	for i, c := range unreviewed {
		if i < 50 {
			listed = append(listed, jsSlice(c.revision, 12)+" "+jsv.QuoteString(c.subject))
		}
	}
	more := ""
	if len(unreviewed) > 50 {
		more = fmt.Sprintf("; and %d more (git log --oneline %s..HEAD)", len(unreviewed)-50, reviewed)
	}
	paths := ""
	if later, _ := jsv.Arr(candidateHead.Get("later_in_scope_paths")); len(later) > 0 {
		if len(later) > 10 {
			later = later[:10]
		}
		paths = " In-scope changed paths (up to 10): " + jsv.Compact(later) + "."
	}
	record := ""
	if reverted {
		record = " The task record was also reverted to before its recorded passing review; historical review is diagnostic only. Recover the reverted task records before retrying close."
	}
	return newError("Close stopped: HEAD %s has %d unreviewed commit(s) after reviewed candidate %s: %s%s.%s%s Choose one: (1) check out the reviewed revision %s, then close again to accept only what was reviewed; or (2) cancel this task and start a new task for the new commits.",
		jsString(candidateHead.Get("head")), len(unreviewed), reviewed, strings.Join(listed, "; "), more, paths, record, reviewed)
}

// taskCandidateHeadStrict is taskCandidateHead without observe: unavailable
// history between the candidate and HEAD is an error.
func taskCandidateHeadStrict(target string, item *jsv.Object) (*jsv.Object, error) {
	out, err := taskCandidateHead(target, item)
	if err != nil {
		return nil, err
	}
	if out.Get("history_status") == "unavailable" {
		return nil, newError("History between delivered candidate %s and HEAD %s is unavailable, for example in a shallow clone. Fetch the full history (git fetch --unshallow) before closing.",
			jsString(out.Get("delivered")), jsString(out.Get("head")))
	}
	return out, nil
}

// revertedReview is revertedReview in the Workkeel 2.x module workkeel-tasks.
func revertedReview(target string, item *jsv.Object) (*jsv.Object, error) {
	ref, err := fileRef(item.Get("id"))
	if err != nil {
		return nil, err
	}
	out, err := gitCheck(target, "log", "--no-show-signature", "--format=%H", "HEAD", "--", ref)
	if err != nil {
		return nil, err
	}
	history, _ := jsv.Arr(item.Get("history"))
	for _, revision := range splitNonEmpty(jsv.Trim(out), "\n") {
		text, err := readNativeGit(target, "cat-file", "blob", revision+":"+ref)
		if err != nil {
			if isStop(err) {
				return nil, err
			}
			continue
		}
		doc, err := parseJSON(text)
		if isStop(err) {
			return nil, err
		}
		if err != nil {
			continue
		}
		snapshot, err := assertRecord(doc, item.Get("id").(string))
		if err != nil {
			if isStop(err) {
				return nil, err
			}
			continue
		}
		// close may go on with this snapshot; Node reads it unguarded.
		if err := writerRecordShape(snapshot); err != nil {
			return nil, err
		}
		review := snapshot.Get("review")
		snapHistory, _ := jsv.Arr(snapshot.Get("history"))
		if snapshot.Get("state") == "release_gate" && jsv.Get(review, "judgment") == "pass" &&
			jsv.StrictEqual(jsv.Get(review, "revision"), jsv.Get(snapshot.Get("delivery"), "revision")) &&
			digest(snapshot.Get("contract")) == digest(item.Get("contract")) &&
			len(snapHistory) > len(history) && digest(snapHistory[:len(history)]) == digest(history) {
			return snapshot, nil
		}
	}
	return nil, nil
}

// reviewRecoveryStop is REVIEW_RECOVERY_STOP in the Workkeel 2.x module
// workkeel-tasks.
const reviewRecoveryStop = "This task has a review recovery chain from Workkeel 2.x for its current delivery. Workkeel 3.0.0 cannot review or close it; finish the review and close with Workkeel 2.1.0, or cancel the task."

// durableTemporaryName is DURABLE_TEMPORARY_NAME in the Workkeel 2.x module
// files.
var durableTemporaryName = regexp.MustCompile(`^\.workkeel-durable-[A-Za-z0-9-]+$`)

// assertNoRecoveryChain is assertNoRecoveryChain in the Workkeel 2.x module
// workkeel-tasks: a Workkeel 2.x review recovery chain for the current delivery
// stops review and close before any write. A directory holding only durable
// temporary files is no chain.
func assertNoRecoveryChain(target string, item *jsv.Object) error {
	delivery := item.Get("delivery")
	if !jsv.Truthy(delivery) {
		return nil
	}
	ref := ".ai-org/review-recovery/" + jsString(item.Get("id")) + "/" + jsString(jsv.Get(delivery, "claim_id"))
	exists, err := existsEntry(target, ref)
	if err != nil || !exists {
		return err
	}
	dir, err := safeDirectory(target, ref)
	if err != nil {
		return err
	}
	names, err := readDirNames(dir)
	if err != nil {
		return fsError(err, "scandir", dir)
	}
	for _, name := range names {
		if !durableTemporaryName.MatchString(name) {
			return plain(reviewRecoveryStop)
		}
	}
	return nil
}

// preflightRecords is the first step of every lifecycle write under the
// project mutation lock, before the review recovery precheck and the loop
// ledger check. Each task record the write goes on to read, the records named
// by ids, the dependencies they name, transitively, and with scan every
// record in the task store, is read and shape-checked (writerRecordShape), so
// one that is not shaped as the writers produce it stops the command before
// Go uses any of its fields. A record that cannot be read here is left to the
// checks that follow, which fail on it as Node does; a stop is kept. The scan
// lists the store directly rather than through listTaskItems, which reads the
// project and would record its warnings before Node does.
func preflightRecords(target string, ids []jsv.Value, scan bool) error {
	seen := map[string]bool{}
	var visit func(id jsv.Value) error
	visit = func(id jsv.Value) error {
		key, ok := id.(string)
		if !ok || seen[key] || !isIdentifier96(id) {
			return nil
		}
		seen[key] = true
		item, err := readNativeTask(target, id)
		if err != nil {
			return swallow(err)
		}
		if err := writerRecordShape(item); err != nil {
			return err
		}
		deps, _ := jsv.Arr(jsv.Get(item.Get("contract"), "dependencies"))
		for _, dep := range deps {
			if err := visit(dep); err != nil {
				return err
			}
		}
		return nil
	}
	for _, id := range ids {
		if err := visit(id); err != nil {
			return err
		}
	}
	if !scan {
		return nil
	}
	exists, err := existsEntry(target, ".ai-org/work-items")
	if err != nil || !exists {
		return swallow(err)
	}
	dir, err := safeDirectory(target, ".ai-org/work-items")
	if err != nil {
		return swallow(err)
	}
	names, err := readdirSorted(dir)
	if err != nil {
		return swallow(err)
	}
	for _, name := range names {
		if id := strings.TrimSuffix(name, ".json"); id != name {
			if err := visit(id); err != nil {
				return err
			}
		}
	}
	return nil
}

// assertNoRecoveryChainBeforeCharge is assertNoRecoveryChainBeforeCharge in the
// Workkeel 2.x module workkeel-tasks: the chain check review and close make
// before the loop ledger is charged. A task that cannot be read and an
// identical replay are left to the checks under the lock (a stop is kept); a
// failed read of the chain itself is returned. A request that reuses an
// operation ID with other input is checked too; its replay error comes later.
// The loop ledger stop follows it.
func assertNoRecoveryChainBeforeCharge(target, id, action string, request *jsv.Object) error {
	item, err := readNativeTask(target, id)
	if err != nil {
		return swallow(err)
	}
	// Node builds the chain path from delivery.claim_id by string
	// conversion, which throws for some values Go would print.
	if err := writerRecordShape(item); err != nil {
		return err
	}
	if replayed, err := replay(item, action, request); isStop(err) || err == nil && replayed {
		return err
	}
	return assertNoRecoveryChain(target, item)
}

// loopLedgerStop is LOOP_LEDGER_STOP in the Workkeel 2.x module workkeel-tasks.
const loopLedgerStop = "This project has a Workkeel Loop ledger from Workkeel 2.x (.ai-org/loop/run.json). Workkeel 3.0.0 does not run the Workkeel Loop, so task writes stop here; use Workkeel 2.1.0 for this project."

// assertNoLoopLedger is assertNoLoopLedger in the Workkeel 2.x module
// workkeel-tasks. It runs under the project mutation lock, before any write.
// ENOENT for the project root or any path component of .ai-org/loop/run.json
// means no ledger; any other result of the read, a file of any content or an
// error, stops the command. A read that stops (stopError) stops the command.
func assertNoLoopLedger(target string) error {
	_, err := readTaskFile(target, ".ai-org/loop/run.json", false)
	switch {
	case err != nil && errorCode(err) == "ENOENT":
		return nil
	case err != nil && isStop(err):
		return err
	}
	return plain(loopLedgerStop)
}

// uuidV4 is crypto.randomUUID.
func uuidV4() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := fmt.Sprintf("%x", b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

// intakeExpectations are the expectedPolicyDigest and expectedAuthorityPins
// options of createNativeTask, which intake apply passes from its preview.
type intakeExpectations struct {
	policyDigest  string
	authorityPins jsv.Value
}

// createNativeTask is createNativeTask in the Workkeel 2.x module
// workkeel-tasks; expect is nil except for intake apply.
func (s *session) createNativeTask(targetInput string, draft jsv.Value, input jsv.Value, expect *intakeExpectations) (*jsv.Object, error) {
	request, err := s.assertRequest(input, nil)
	if err != nil {
		return nil, err
	}
	if request.Get("expected_version") != 0.0 {
		return nil, plain("Task creation expects version zero")
	}
	target, err := realpath(targetInput)
	if err != nil {
		return nil, err
	}
	return withProjectMutationLock(target, func() (*jsv.Object, error) {
		// An existing record of this ID and the dependencies are read below.
		ids := []jsv.Value{jsv.Get(draft, "id")}
		if deps, ok := jsv.Arr(jsv.Get(draft, "dependencies")); ok {
			ids = append(ids, deps...)
		}
		if err := preflightRecords(target, ids, false); err != nil {
			return nil, err
		}
		// The ledger stop comes where Node checks it, before the task ID check.
		if err := assertNoLoopLedger(target); err != nil {
			return nil, err
		}
		ref, err := fileRef(jsv.Get(draft, "id"))
		if err != nil {
			return nil, err
		}
		project, err := s.readTaskProject(target)
		if err != nil {
			return nil, err
		}
		if err := assertApprover(project.policy, request.Get("actor")); err != nil {
			return nil, err
		}
		contract, err := completeTaskContract(draft, project.policy, request.Get("actor"))
		if err != nil {
			return nil, err
		}
		if expect != nil && digest(project.policy) != expect.policyDigest {
			return nil, plain("Intake policy changed; inspect a fresh preview")
		}
		exists, err := existsEntry(target, ref)
		if err != nil {
			return nil, err
		}
		if exists {
			existing, err := readNativeTask(target, contract.Get("id"))
			if err != nil {
				return nil, err
			}
			if err := writerRecordShape(existing); err != nil {
				return nil, err
			}
			if expect != nil && digest(existing.Get("authority_pins")) != digest(expect.authorityPins) {
				return nil, plain("Existing task authority differs from the preview; inspect the original task")
			}
			if digest(existing.Get("contract")) != digest(contract) {
				return nil, plain("Task ID already exists")
			}
			replayed, err := replay(existing, "create", request)
			if err != nil {
				return nil, err
			}
			if !replayed {
				return nil, plain("Task ID already exists")
			}
			return operationResult(existing, true), nil
		}
		if err := assertContractPolicy(contract, project.policy); err != nil {
			return nil, err
		}
		verification := jsv.Obj(contract.Get("verification"))
		authorization := jsv.Obj(contract.Get("authorization"))
		delegated := elevatedRisk(verification.Get("risk_tier"))
		evidence, _ := jsv.Arr(jsv.Get(contract.Get("acceptance"), "evidence"))
		if !delegated && !jsv.StrictEqual(authorization.Get("approved_by"), jsv.Get(request.Get("actor"), "principal_id")) ||
			contract.Get("state") != "intake" || contract.Get("handoff") != nil || len(evidence) > 0 ||
			verification.Get("implementer") != nil || verification.Get("reviewer") != nil || verification.Get("candidate_revision") != nil {
			return nil, plain("New task must start at intake without fabricated progress")
		}
		deps, _ := jsv.Arr(contract.Get("dependencies"))
		for _, id := range deps {
			dependency, err := readNativeTask(target, id)
			if err != nil {
				return nil, err
			}
			if err := writerRecordShape(dependency); err != nil {
				return nil, err
			}
		}
		env := contract.Get("environment")
		var refs []string
		seen := map[string]bool{}
		candidates := append(append([]jsv.Value{authorization.Get("approval_ref")}, mustArr(jsv.Get(jsv.Get(env, "data"), "policy_refs"))...), mustArr(contract.Get("skills"))...)
		for _, r := range candidates {
			if r == nil {
				continue
			}
			s := r.(string)
			if !seen[s] {
				seen[s] = true
				refs = append(refs, s)
			}
		}
		head, err := headRevision(target)
		if err != nil {
			return nil, err
		}
		pins, err := authoritySnapshot(target, refs)
		if err != nil {
			return nil, err
		}
		item := jsv.O("schema_version", "workkeel.work-item/v1", "id", contract.Get("id"), "version", 0.0, "state", "intake",
			"contract", jsv.Clone(contract), "contract_sha256", digest(contract), "policy_sha256", digest(project.policy),
			"approval", jsv.O("approved_by", authorization.Get("approved_by"), "approved_at_revision", head),
			"authority_pins", pins, "claim", nil, "base_revision", nil,
			"dependency_pins", nil, "delivery", nil, "review", nil, "closeout", nil, "attempts", []jsv.Value{}, "history", []jsv.Value{})
		if expect != nil && digest(item.Get("authority_pins")) != digest(expect.authorityPins) {
			return nil, plain("Intake authority changed; inspect a fresh preview")
		}
		if err := taskContext(target, item, project); err != nil {
			return nil, err
		}
		if err := appendEvent(item, "create", request); err != nil {
			return nil, err
		}
		content := jsv.FormatJSON(item)
		if len(wellFormed(content)) > maxRecordBytes {
			return nil, plain("New task exceeds the bounded record size")
		}
		if _, err := makeDirectory(target, ".ai-org/work-items"); err != nil {
			return nil, err
		}
		if err := durableAtomicCreate(filepath.Join(target, ref), content); err != nil {
			return nil, err
		}
		return operationResult(item, false), nil
	})
}

func mustArr(v jsv.Value) []jsv.Value { a, _ := jsv.Arr(v); return a }

var lifecycleFields = map[string][]string{
	"claim": {"base_revision", "pre_claim"}, "release": {"claim_id", "summary"},
	"handoff": {"claim_id", "revision", "summary", "evidence", "unresolved", "rollback"},
	"review":  {"revision", "judgment", "summary", "evidence", "review_attempt_id"},
	"rework":  {"summary", "mode"}, "close": {"revision", "summary", "rollback", "evidence"}, "cancel": {"summary", "evidence"},
}

// mutateNativeTask is mutateNativeTask in the Workkeel 2.x module
// workkeel-tasks.
func (s *session) mutateNativeTask(targetInput, id, action string, input jsv.Value) (*jsv.Object, error) {
	fields, ok := lifecycleFields[action]
	if !ok {
		return nil, plain("Unknown task operation")
	}
	request, err := s.assertRequest(input, fields)
	if err != nil {
		return nil, err
	}
	target, err := realpath(targetInput)
	if err != nil {
		return nil, err
	}
	return withProjectMutationLock(target, func() (*jsv.Object, error) {
		// A claim reads every record in the store (listTaskItems); the other
		// operations read the task and its dependencies.
		if err := preflightRecords(target, []jsv.Value{id}, action == "claim"); err != nil {
			return nil, err
		}
		// Review and close check the chain first, as Node does.
		if action == "review" || action == "close" {
			if err := assertNoRecoveryChainBeforeCharge(target, id, action, request); err != nil {
				return nil, err
			}
		}
		if err := assertNoLoopLedger(target); err != nil {
			return nil, err
		}
		project, err := s.readTaskProject(target)
		if err != nil {
			return nil, err
		}
		item, err := readNativeTask(target, id)
		if err != nil {
			return nil, err
		}
		// Before any write: a record not shaped as the writers produce it
		// stops the command (Node 2.x failed on it its own way; review 1).
		if err := writerRecordShape(item); err != nil {
			return nil, err
		}
		actor := request.Get("actor")
		if err := assertActor(project.policy, actor); err != nil {
			return nil, err
		}
		replayed, err := replay(item, action, request)
		if err != nil {
			return nil, err
		}
		if replayed {
			return operationResult(item, true), nil
		}
		if !jsv.StrictEqual(item.Get("version"), request.Get("expected_version")) {
			return nil, plain("Stale expected version; inspect current task before retrying")
		}
		if terminalState(item.Get("state")) {
			return nil, plain("Terminal tasks cannot be reopened")
		}
		if contains([]string{"claim", "handoff", "review", "close"}, action) {
			if _, err := requireHeadRevision(target); err != nil {
				return nil, err
			}
		}
		if action != "cancel" {
			if err := taskContext(target, item, project); err != nil {
				return nil, err
			}
		}
		switch action {
		case "claim":
			err = s.claim(target, id, item, request)
		case "release":
			err = release(item, request)
		case "handoff":
			err = handoff(target, item, request, project)
		case "review":
			err = review(target, item, request, project)
		case "rework":
			err = rework(item, request, project)
		case "close":
			err = closeTask(target, item, request, project)
		default:
			err = cancel(target, item, request, project)
		}
		if err != nil {
			return nil, err
		}
		if err := appendEvent(item, action, request); err != nil {
			return nil, err
		}
		content := jsv.FormatJSON(item)
		if len(wellFormed(content)) > maxRecordBytes {
			return nil, plain("Task history exceeds the bounded record size; preserve it and create a successor task")
		}
		if _, err := safeDirectory(target, ".ai-org/work-items"); err != nil {
			return nil, err
		}
		ref, _ := fileRef(id)
		if err := durableAtomicWrite(filepath.Join(target, ref), content); err != nil {
			return nil, err
		}
		return operationResult(item, false), nil
	})
}

func (s *session) claim(target, id string, item *jsv.Object, request *jsv.Object) error {
	if item.Get("state") != "intake" || jsv.Truthy(item.Get("claim")) {
		return plain("Task already claimed or not available for implementation")
	}
	if !sameActor(jsv.Get(item.Get("contract"), "actor"), request.Get("actor")) {
		return plain("Only the approved task Agent may claim")
	}
	preClaim := request.Get("pre_claim")
	if !jsv.IsUndefined(preClaim) && preClaim != true {
		return plain("pre_claim must be true when given")
	}
	base, err := exactRevision(target, request.Get("base_revision"))
	if err != nil {
		return err
	}
	head, err := requireHeadRevision(target)
	if err != nil {
		return err
	}
	var record *jsv.Object
	var commits []jsv.Value
	if head != base && jsv.Truthy(preClaim) {
		record, commits, err = preClaimCommits(target, item, base, head)
		if err != nil {
			return err
		}
	} else if head != base {
		_, ancestorErr := readNativeGit(target, "merge-base", "--is-ancestor", base, head)
		if ancestorErr != nil && isStop(ancestorErr) {
			return ancestorErr
		}
		hint := ""
		if ancestorErr == nil {
			hint = "; if commits after " + base + " were made for this task before the claim, claim again with pre_claim (CLI: --base " + base + " --pre-claim) so review covers them"
		}
		return plain("Claim base must equal current HEAD" + hint)
	}
	probe := item.Clone()
	probe.Set("base_revision", base)
	pins, err := dependencies(target, probe, nil)
	if err != nil {
		return err
	}
	active, err := s.listTaskItems(target, listOptions{writerShape: true})
	if err != nil {
		return err
	}
	roots := stringValues(jsv.Get(jsv.Get(item.Get("contract"), "environment"), "write_paths"))
	for _, a := range active {
		if a.Get("id") == id || a.Get("mode") != "task-first" || a.Get("state") != "build" {
			continue
		}
		other, err := readNativeTask(target, a.Get("id"))
		if err != nil {
			return err
		}
		// A record not shaped as a writer produces it (one without an
		// environment, say) is one Node would fail reading.
		if err := writerRecordShape(other); err != nil {
			return err
		}
		otherRoots := stringValues(jsv.Get(jsv.Get(other.Get("contract"), "environment"), "write_paths"))
		for _, x := range roots {
			for _, y := range otherRoots {
				if under(x, y) || under(y, x) {
					return plain("An active task holds overlapping write roots")
				}
			}
		}
	}
	item.Set("claim", jsv.O("id", "claim-"+uuidV4(), "actor", request.Get("actor"), "at", isoTime(nowMillis())))
	item.Set("base_revision", base)
	item.Set("dependency_pins", pins)
	item.Set("state", "build")
	if record != nil && len(commits) > 0 {
		item.Set("pre_claim", record)
	} else {
		item.Delete("pre_claim")
	}
	return nil
}

// release is the release branch of mutateNativeTask in the Workkeel 2.x module
// workkeel-tasks: the claim is recorded as a released attempt and the task
// returns to intake.
func release(item *jsv.Object, request *jsv.Object) error {
	claim := item.Get("claim")
	if item.Get("state") != "build" || !jsv.Truthy(claim) || !jsv.StrictEqual(jsv.Get(claim, "id"), request.Get("claim_id")) ||
		!sameActor(jsv.Get(claim, "actor"), request.Get("actor")) {
		return plain("Operation requires the current matching implementation claim")
	}
	if err := assertText(request.Get("summary")); err != nil {
		return err
	}
	attempt := jsv.O("kind", "released", "claim", claim, "base_revision", item.Get("base_revision"))
	if jsv.Truthy(item.Get("pre_claim")) {
		attempt.Set("pre_claim", item.Get("pre_claim"))
	}
	attempt.Set("summary", request.Get("summary"))
	attempts, _ := jsv.Arr(item.Get("attempts"))
	item.Set("attempts", append(append([]jsv.Value{}, attempts...), attempt))
	item.Delete("pre_claim")
	item.Set("claim", nil)
	item.Set("state", "intake")
	item.Set("dependency_pins", nil)
	return nil
}

func handoff(target string, item *jsv.Object, request *jsv.Object, project taskProject) error {
	claim := item.Get("claim")
	if item.Get("state") != "build" || !jsv.Truthy(claim) || !jsv.StrictEqual(jsv.Get(claim, "id"), request.Get("claim_id")) ||
		!sameActor(jsv.Get(claim, "actor"), request.Get("actor")) {
		return plain("Operation requires the current matching implementation claim")
	}
	if err := assertText(request.Get("summary")); err != nil {
		return err
	}
	unresolved, isArray := jsv.Arr(request.Get("unresolved"))
	bad := !isArray || len(unresolved) > 32
	for _, x := range unresolved {
		if s, ok := x.(string); !ok || jsv.Trim(s) == "" || jsv.Len(s) > 1000 {
			bad = true
		}
	}
	if bad {
		return plain("Unresolved issues must be a bounded list of nonempty notes")
	}
	revision, err := exactRevision(target, request.Get("revision"))
	if err != nil {
		return err
	}
	attempts, _ := jsv.Arr(item.Get("attempts"))
	for _, a := range attempts {
		if jsv.Get(a, "kind") == "rejected" && jsv.Get(jsv.Get(a, "delivery"), "revision") == revision {
			return plain("Rework requires a new commit, not the rejected revision")
		}
	}
	if err := assertCandidate(target, item, revision, true); err != nil {
		return err
	}
	if _, err := dependencies(target, item, nil); err != nil {
		return err
	}
	declared := jsv.Get(jsv.Get(item.Get("contract"), "verification"), "risk_tier")
	observedTier, observedPaths, comparedFrom, err := deliveryRisk(target, item, project.policy, revision)
	if err != nil {
		return err
	}
	prior := taskRisk(item)
	tier := maxRisk(declared, observedTier, prior)
	if tier == "critical" && len(unresolved) > 0 {
		return plain("Critical work cannot be delivered with unresolved issues")
	}
	if err := assertRequirementOutcomes(target, item, outcomeRequest{revision: revision, actor: request.Get("actor"),
		judgment: request.Get("judgment"), evidence: request.Get("evidence")}, "delivery"); err != nil {
		return err
	}
	files, err := readEvidence(target, request.Get("evidence"), revision, tier != "low")
	if err != nil {
		return err
	}
	if err := assertCriticalApprovalRecord(tier, jsv.Obj(item.Get("contract"))); err != nil {
		return err
	}
	rollback := request.Get("rollback")
	if !jsv.IsUndefined(rollback) || tier == "critical" {
		if assertText(rollback) != nil {
			escalated := ""
			if tier != declared {
				escalated = " (escalated from " + jsString(declared) + ")"
			}
			return plain("Critical handoff.rollback must state bounded nonempty rollback steps" + escalated)
		}
	}
	delivery := jsv.O("revision", revision, "summary", request.Get("summary"), "implementer", request.Get("actor"),
		"claim_id", jsv.Get(claim, "id"), "evidence", refsOf(files))
	if len(unresolved) > 0 {
		delivery.Set("unresolved", jsv.Clone(unresolved))
	}
	if !jsv.IsUndefined(rollback) {
		delivery.Set("rollback", rollback)
	}
	if tier != declared {
		risk := jsv.O("tier", tier, "escalated_from", declared, "paths", observedPaths, "compared_from", comparedFrom,
			"basis", "All changes since the first unaccepted claim base; this can include other work merged meanwhile.")
		if maxRisk(observedTier, prior) != observedTier {
			risk.Set("retained_from_attempts", prior)
		}
		delivery.Set("risk", risk)
	}
	item.Set("delivery", delivery)
	item.Set("claim", nil)
	item.Set("state", "test")
	return nil
}

func review(target string, item *jsv.Object, request *jsv.Object, project taskProject) error {
	if item.Get("state") != "test" || jsv.Truthy(item.Get("review")) {
		return plain("Task is not awaiting a review")
	}
	judgment := request.Get("judgment")
	if judgment != "pass" && judgment != "fail" {
		return plain("Review requires pass or fail")
	}
	if err := assertSeparation(item, request.Get("actor"), project.policy); err != nil {
		return err
	}
	revision, err := deliveredRevision(target, item, request.Get("revision"))
	if err != nil {
		return err
	}
	if revision == "" {
		return plain("Review must match the exact delivered candidate; an abbreviation must name exactly one commit")
	}
	if err := assertNoRecoveryChain(target, item); err != nil {
		return err
	}
	if !jsv.IsUndefined(request.Get("review_attempt_id")) {
		return plain("Review must name the current review recovery attempt, if any")
	}
	if err := assertDelivery(target, item); err != nil {
		return err
	}
	if err := assertText(request.Get("summary")); err != nil {
		return err
	}
	reviewed, err := readEvidence(target, request.Get("evidence"), revision, false)
	if err != nil {
		return err
	}
	if elevatedRisk(taskRisk(item)) {
		if err := assertReviewReport(item, request, revision, reviewed); err != nil {
			return err
		}
	}
	if judgment == "pass" {
		unresolved, _ := jsv.Arr(jsv.Get(item.Get("delivery"), "unresolved"))
		if elevatedRisk(taskRisk(item)) && len(unresolved) > 0 {
			return plain("High-risk review cannot pass while the delivery lists unresolved issues")
		}
		if err := assertRequirementOutcomes(target, item, deliveryOutcomeRequest(item), "delivery"); err != nil {
			return err
		}
		if err := assertRequirementOutcomes(target, item, outcomeRequest{revision: revision, actor: request.Get("actor"),
			judgment: judgment, evidence: request.Get("evidence")}, "review"); err != nil {
			return err
		}
	}
	item.Set("review", jsv.O("actor", request.Get("actor"), "revision", revision, "judgment", judgment,
		"summary", request.Get("summary"), "evidence", refsOf(reviewed)))
	if judgment == "pass" {
		item.Set("state", "release_gate")
	}
	return nil
}

func rework(item *jsv.Object, request *jsv.Object, project taskProject) error {
	if err := assertApprover(project.policy, request.Get("actor")); err != nil {
		return err
	}
	if err := assertText(request.Get("summary")); err != nil {
		return err
	}
	mode := request.Get("mode")
	if !jsv.IsUndefined(mode) && mode != "source" && mode != "evidence-only" {
		return plain("Unknown rework mode")
	}
	if item.Get("state") != "test" || jsv.Get(item.Get("review"), "judgment") != "fail" {
		return plain("Rework requires a failed review and preserves the same approved contract")
	}
	tier := taskRisk(item)
	attempts, _ := jsv.Arr(item.Get("attempts"))
	rounds := 0
	for _, a := range attempts {
		if jsv.Get(a, "kind") == "rejected" {
			rounds++
		}
	}
	limit := maxReworks[jsString(tier)]
	if rounds >= limit {
		return newError("Rework limit reached for %s risk (%d rounds); stop and ask the human to re-scope, approve a new task or cancel", jsString(tier), limit)
	}
	attempt := jsv.O("kind", "rejected", "base_revision", item.Get("base_revision"))
	if jsv.Truthy(item.Get("pre_claim")) {
		attempt.Set("pre_claim", item.Get("pre_claim"))
	}
	attempt.Set("delivery", item.Get("delivery"))
	attempt.Set("review", item.Get("review"))
	attempt.Set("summary", request.Get("summary"))
	if jsv.Truthy(mode) {
		attempt.Set("rework_mode", mode)
	}
	item.Set("attempts", append(append([]jsv.Value{}, attempts...), attempt))
	item.Delete("pre_claim")
	item.Set("delivery", nil)
	item.Set("review", nil)
	item.Set("claim", nil)
	item.Set("state", "intake")
	item.Set("dependency_pins", nil)
	return nil
}

func closeTask(target string, item *jsv.Object, request *jsv.Object, project taskProject) error {
	if err := assertApprover(project.policy, request.Get("actor")); err != nil {
		return err
	}
	revision, err := deliveredRevision(target, item, request.Get("revision"))
	if err != nil {
		return err
	}
	reviewValue := item.Get("review")
	passed := item.Get("state") == "release_gate" && jsv.Get(reviewValue, "judgment") == "pass"
	if !passed || revision == "" {
		if !jsv.Truthy(reviewValue) {
			retained, err := revertedReview(target, item)
			if err != nil {
				return err
			}
			if retained != nil {
				if err := assertNoUnreviewedCommits(target, retained, true); err != nil {
					return err
				}
			}
		}
		missing := false
		if r, ok := request.Get("revision").(string); passed && ok && revisionPattern.MatchString(r) &&
			strings.HasPrefix(jsString(jsv.Get(item.Get("delivery"), "revision")), r) {
			has, err := hasCommit(target, jsString(jsv.Get(item.Get("delivery"), "revision")))
			if err != nil {
				return err
			}
			missing = !has
		}
		if missing {
			return newError("Close requires the independently accepted exact candidate, but delivered candidate %s is missing from this repository, for example in a shallow clone. Fetch the full history (git fetch --unshallow) before closing.",
				jsString(jsv.Get(item.Get("delivery"), "revision")))
		}
		return plain("Close requires the independently accepted exact candidate")
	}
	if err := assertNoRecoveryChain(target, item); err != nil {
		return err
	}
	if !jsv.IsNullish(jsv.Get(reviewValue, "attempt_id")) {
		return plain("Review recovery chain changed after the authored review")
	}
	if err := assertNoUnreviewedCommits(target, item, false); err != nil {
		return err
	}
	if err := assertDelivery(target, item); err != nil {
		return err
	}
	if err := assertElevatedClose(target, item, request.Get("actor")); err != nil {
		return err
	}
	if err := assertRequirementOutcomes(target, item, deliveryOutcomeRequest(item), "delivery"); err != nil {
		return err
	}
	if err := assertRequirementOutcomes(target, item, outcomeRequest{revision: jsv.Get(reviewValue, "revision"),
		actor: jsv.Get(reviewValue, "actor"), judgment: jsv.Get(reviewValue, "judgment"),
		evidence: evidencePaths(jsv.Get(reviewValue, "evidence"))}, "review"); err != nil {
		return err
	}
	if err := assertText(request.Get("summary")); err != nil {
		return err
	}
	if err := assertText(request.Get("rollback")); err != nil {
		return err
	}
	files, err := readEvidence(target, request.Get("evidence"), revision, false)
	if err != nil {
		return err
	}
	item.Set("closeout", jsv.O("actor", request.Get("actor"), "revision", revision, "summary", request.Get("summary"),
		"rollback", request.Get("rollback"), "evidence", refsOf(files), "external_release", "not-performed"))
	item.Set("state", "done")
	return nil
}

func cancel(target string, item *jsv.Object, request *jsv.Object, project taskProject) error {
	if err := assertApprover(project.policy, request.Get("actor")); err != nil {
		return err
	}
	if err := assertText(request.Get("summary")); err != nil {
		return err
	}
	files, err := readEvidence(target, request.Get("evidence"), nullish(jsv.Get(item.Get("delivery"), "revision"), nil), false)
	if err != nil {
		return err
	}
	item.Set("closeout", jsv.O("actor", request.Get("actor"), "summary", request.Get("summary"), "evidence", refsOf(files), "external_release", "not-performed"))
	item.Set("claim", nil)
	item.Set("state", "cancelled")
	return nil
}
