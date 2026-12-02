package native

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// The completion evidence check of the Workkeel 2.x module
// workkeel-completion-evidence: coverage of the approved criteria by evidence
// files with pinned digests. It is not semantic correctness or independent
// acceptance.

const maxCompletionEvidenceBytes = 10 * 1024 * 1024

var (
	digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
	pngSignature  = []byte{137, 80, 78, 71, 13, 10, 26, 10}
)

// completionEvidence is evidence() in checkCompletionEvidence. Every failure
// there is caught by the caller and recorded without its message, so this
// returns only whether the reference holds and whether it is a screenshot;
// the error is a stop only.
func completionEvidence(root, taskID string, readPaths []jsv.Value, ref jsv.Value) (ok, screenshot bool, err error) {
	r := jsv.Obj(ref)
	if r == nil {
		// A truthy primitive or an array has no path string.
		return false, false, nil
	}
	p, isText := r.Get("path").(string)
	if !isText || p == "" || strings.HasPrefix(p, "/") {
		return false, false, nil
	}
	for _, part := range regexp.MustCompile(`[\\/]`).Split(p, -1) {
		if part == "" || part == "." || part == ".." {
			return false, false, nil
		}
	}
	// RegExp.test coerces the digest (`ref.sha256 ?? ''`); only a string can
	// later equal the actual digest, so any other value fails one way or the
	// other.
	sum, isDigest := r.Get("sha256").(string)
	if !isDigest || !digestPattern.MatchString(sum) {
		return false, false, nil
	}
	inside := false
	for _, base := range append(append([]jsv.Value{}, readPaths...), ".ai-org/artifacts/"+taskID) {
		b, _ := base.(string)
		if b == "." || p == b || strings.HasPrefix(p, b+"/") {
			inside = true
			break
		}
	}
	if !inside {
		return false, false, nil
	}
	// A lone surrogate reaches the file system as U+FFFD in Node, so the
	// resolved name never equals the requested one.
	if wellFormed(p) != p {
		return false, false, nil
	}
	file := filepath.Join(root, p)
	resolved, err := realpath(file)
	if err != nil {
		return false, false, swallow(err)
	}
	if !strings.HasPrefix(resolved, root+string(filepath.Separator)) || resolved != file {
		return false, false, nil
	}
	entry, err := lstat(file)
	if err != nil || !entry.Mode().IsRegular() {
		return false, false, swallow(err)
	}
	handle, err := os.OpenFile(file, os.O_RDONLY|noFollowFlags, 0)
	if err != nil {
		return false, false, nil
	}
	defer func() { _ = handle.Close() }()
	before, err := handle.Stat()
	if err != nil {
		return false, false, nil
	}
	opened, err := lstat(file)
	if err != nil {
		return false, false, nil
	}
	again, err := realpath(file)
	if err != nil {
		return false, false, swallow(err)
	}
	if !before.Mode().IsRegular() || before.Size() > maxCompletionEvidenceBytes || !os.SameFile(before, entry) ||
		!os.SameFile(before, opened) || again != file {
		return false, false, nil
	}
	data, err := readAllLimited(handle, before.Size()+1)
	if err != nil {
		return false, false, nil
	}
	after, err := handle.Stat()
	if err != nil {
		return false, false, nil
	}
	current, err := lstat(file)
	if err != nil {
		return false, false, nil
	}
	again, err = realpath(file)
	if err != nil {
		return false, false, swallow(err)
	}
	if int64(len(data)) != before.Size() || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) ||
		!sameChangeTime(before, after) || !os.SameFile(before, current) || again != file {
		return false, false, nil
	}
	if sha256Hex(data) != sum {
		return false, false, nil
	}
	shot := r.Get("kind") == "screenshot"
	if shot && !bytes.HasPrefix(data, pngSignature) {
		return false, false, nil
	}
	return true, shot, nil
}

// checkCompletionEvidence is checkCompletionEvidence in
// the Workkeel 2.x module workkeel-completion-evidence.
func checkCompletionEvidence(target, taskID string, report jsv.Value) (*jsv.Object, error) {
	root, err := realpath(target)
	if err != nil {
		return nil, err
	}
	task, err := readNativeTask(root, taskID)
	if err != nil {
		return nil, err
	}
	head, err := requireHeadRevision(root)
	if err != nil {
		return nil, err
	}
	issues := []jsv.Value{}
	issue := func(code string, criterion jsv.Value) {
		issues = append(issues, jsv.O("code", code, "criterion", criterion))
	}
	rep := jsv.Obj(report)
	if rep == nil || rep.Get("schema_version") != "workkeel.completion-evidence/v1" ||
		!valueIn(rep.Get("ui_mode"), jsv.A("not-applicable", "code-first", "preview-first", "design-led")) {
		return nil, plain("Invalid completion evidence report")
	}
	if rep.Get("candidate_revision") != head {
		issue("candidate-mismatch", nil)
	}
	tracked, err := readNativeGit(root, "diff", "--name-only", "HEAD", "--")
	if err != nil {
		return nil, err
	}
	untracked, err := readNativeGit(root, "ls-files", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	// Lifecycle records can legitimately advance after a candidate commit.
	for _, list := range []string{jsv.Trim(tracked), jsv.Trim(untracked)} {
		drift := false
		for _, file := range strings.Split(list, "\n") {
			if file != "" && !strings.HasPrefix(file, ".ai-org/") && !strings.HasPrefix(file, ".workkeel-private/") {
				drift = true
			}
		}
		if drift {
			issue("candidate-working-tree-drift", nil)
			break
		}
	}
	requirements, okReq := jsv.Arr(rep.Get("requirements"))
	reviews, okRev := jsv.Arr(rep.Get("self_reviews"))
	findings, okFind := jsv.Arr(rep.Get("open_findings"))
	if !okReq || len(requirements) > 64 || !okRev || len(reviews) > 16 || !okFind || len(findings) > 64 {
		return nil, plain("Completion evidence exceeds its bounded contract")
	}
	contract := jsv.Obj(task.Get("contract"))
	if jsv.Obj(contract.Get("environment")) == nil {
		// Task create records a complete contract; Node would meet a
		// TypeError inside each evidence check.
		return nil, stopInput("Unsupported task record: its contract has no environment object")
	}
	criteria, _ := jsv.Arr(jsv.Get(contract.Get("acceptance"), "criteria"))
	readPaths, _ := jsv.Arr(jsv.Get(contract.Get("environment"), "read_paths"))
	visual := rep.Get("ui_mode") != "not-applicable"
	covered := map[string]bool{}
	seen := map[string]bool{}
	evidence := func(ref jsv.Value) (bool, bool, error) {
		ok, shot, err := completionEvidence(root, taskID, readPaths, ref)
		if ok {
			seen[jsv.Get(ref, "path").(string)] = true
		}
		return ok, shot, err
	}
	for _, value := range requirements {
		req := jsv.Obj(value)
		criterion, okCrit := jsv.Get(value, "criterion").(string)
		observation, okObs := jsv.Get(value, "observation").(string)
		refs, okRefs := jsv.Arr(jsv.Get(value, "evidence"))
		if req == nil || !okCrit || !okObs || jsv.Trim(observation) == "" || !okRefs || len(refs) > 32 {
			return nil, plain("Invalid requirement observation")
		}
		if !valueIn(criterion, criteria) {
			issue("unapproved-criterion", criterion)
		}
		if covered[criterion] {
			issue("duplicate-criterion", criterion)
		}
		covered[criterion] = true
		if req.Get("status") != "pass" {
			issue("requirement-not-passing", criterion)
		}
		if len(refs) == 0 {
			issue("requirement-evidence-missing", criterion)
		}
		for _, ref := range refs {
			ok, _, err := evidence(ref)
			if err != nil {
				return nil, err
			}
			if !ok {
				issue("requirement-evidence-invalid", criterion)
			}
		}
	}
	for _, c := range criteria {
		if s, _ := c.(string); !covered[s] {
			issue("approved-criterion-uncovered", c)
		}
	}
	if visual && len(reviews) < 2 {
		issue("repeated-visual-review-missing", nil)
	}
	visualRounds := 0
	ids := map[string]bool{}
	for _, value := range reviews {
		review := jsv.Obj(value)
		id, okID := jsv.Get(value, "id").(string)
		observation, okObs := jsv.Get(value, "observation").(string)
		refs, okRefs := jsv.Arr(jsv.Get(value, "evidence"))
		if review == nil || !okID || !okObs || jsv.Trim(observation) == "" || !okRefs || len(refs) > 32 {
			return nil, plain("Invalid self-review observation")
		}
		ids[id] = true
		if review.Get("candidate_revision") != head {
			issue("self-review-candidate-mismatch", nil)
		}
		screenshot := false
		for _, ref := range refs {
			ok, shot, err := evidence(ref)
			if err != nil {
				return nil, err
			}
			if !ok {
				issue("self-review-evidence-invalid", nil)
			} else if shot {
				screenshot = true
			}
		}
		if visual && !screenshot {
			issue("visual-review-screenshot-missing", nil)
		} else if screenshot {
			visualRounds++
		}
	}
	if len(ids) != len(reviews) {
		issue("duplicate-self-review", nil)
	}
	if len(findings) > 0 {
		issue("unresolved-findings", nil)
	}
	coveredCount := 0
	for _, c := range criteria {
		if s, _ := c.(string); covered[s] {
			coveredCount++
		}
	}
	return jsv.O("schema_version", "workkeel.completion-evidence-check/v1", "task_id", taskID, "candidate_revision", head,
		"approved_criteria", float64(len(criteria)), "covered_criteria", float64(coveredCount), "evidence_files", float64(len(seen)),
		"visual_review_rounds", float64(visualRounds), "coverage_consistent", len(issues) == 0, "issues", issues,
		"semantic_correctness", "requires-review", "independent_acceptance", "not-evaluated", "model_calls", 0.0,
		"mutation_status", "no-write"), nil
}

// runEvidenceCheck is the task evidence-check branch of runCommand in
// the Workkeel 2.x module workkeel-cli: the request is read before the task.
func (s *session) runEvidenceCheck(line *commandLine) (*jsv.Object, error) {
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
	return checkCompletionEvidence(line.target, id, input.document)
}
