package native

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// workTypes is WORK_TYPES in the Workkeel 2.x module workkeel-material.
var workTypes = []string{"initial", "repair", "takeover", "review", "rereview", "reconsideration"}

var reviewWorkTypes = []string{"review", "rereview", "reconsideration"}

var materialGuidance = map[string]string{
	"initial":         "Implement the current task and its required dependencies.",
	"repair":          "Repair the recorded failures; report remaining issues and affected behavior.",
	"takeover":        "Inspect the confirmed partial state and complete the remaining approved work. Historical checks are not acceptance of new edits.",
	"review":          "Review the exact candidate and relevant complete source against acceptance criteria. Report reproducible findings and unverified outcomes.",
	"rereview":        "Review the repair diff, previous findings and affected dependencies. State this review's coverage; do not upgrade partial coverage to whole-candidate acceptance.",
	"reconsideration": "Reconsider only the named finding on the unchanged candidate, using counterevidence and the complete relevant parser/call chain. Return a point judgment, never a new global PASS.",
}

var materialNeeds = map[string][]string{
	"repair": {"findings"}, "takeover": {"checkpoint"}, "review": {"source", "diff"},
	"rereview": {"source", "findings", "diff"}, "reconsideration": {"source", "findings", "counterevidence"},
}

var (
	exactRevisionPattern = regexp.MustCompile(`^[a-f0-9]{40}(?:[a-f0-9]{24})?$`)
	safeRefChars         = regexp.MustCompile(`^[A-Za-z0-9_.\-/]+$`)
)

// materialText is text() in the Workkeel 2.x module workkeel-material: a
// non-blank string of at most 8000 UTF-8 bytes (Buffer.byteLength).
func materialText(v jsv.Value) bool {
	s, ok := v.(string)
	return ok && jsv.Trim(s) != "" && len(wellFormed(s)) <= 8000
}

// safeMaterialRef is safeRef() in the Workkeel 2.x module workkeel-material.
func safeMaterialRef(v jsv.Value) bool {
	s, ok := v.(string)
	if !ok || !safeRefChars.MatchString(s) || strings.HasPrefix(s, "/") {
		return false
	}
	for _, part := range strings.Split(s, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// posixDirname is path.posix.dirname for the relative paths material reads:
// no leading or trailing slash and no empty components.
func posixDirname(p string) string {
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return "."
	}
	if i == 0 {
		return "/"
	}
	return p[:i]
}

// sourceRevision is sourceRevision in the Workkeel 2.x module
// workkeel-continuation-state.
func sourceRevision(target string) (string, error) {
	env := environ()
	out, err := runGit([]string{"-C", target, "rev-parse", "--verify", "HEAD"}, env, 4096)
	if err != nil {
		return "", err
	}
	revision := jsv.Trim(utf8String(out))
	if !exactRevisionPattern.MatchString(revision) {
		return "", plain("An exact source revision is required")
	}
	return revision, nil
}

// assertCandidateSource is assertCandidateSource in
// the Workkeel 2.x module workkeel-continuation-state.
func assertCandidateSource(target, revision, ref, content string) error {
	env := environ()
	out, err := runGit([]string{"-C", target, "show", revision + ":" + ref}, env, 1024*1024)
	if err != nil {
		return err
	}
	if utf8String(out) != content {
		return plain("Review source differs from pinned candidate: " + ref)
	}
	return nil
}

// requirementInstructions is requirementInstructions in
// the Workkeel 2.x module workkeel-requirements.
func requirementInstructions(set *requirementSet) string {
	if len(set.documents) == 0 {
		return ""
	}
	lines := []string{"Approved decision sources (summaries and existing UI cannot replace these):"}
	for _, r := range set.active {
		sources, _ := jsv.Arr(r.Get("sources"))
		quoted := make([]string, len(sources))
		for i, s := range sources {
			quoted[i] = "Original " + jsString(jsv.Get(s, "path")) + ": " + jsv.Compact(jsv.Get(s, "quote"))
		}
		lines = append(lines, jsString(r.Get("id"))+": "+jsString(r.Get("criterion"))+"\n"+strings.Join(quoted, "\n"))
	}
	lines = append(lines,
		"Before work, compare the assigned instruction, exclusions and selected references with these original decisions. Report semantic conflicts or omissions; do not silently rewrite a decision or treat an old/current implementation as approval.",
		"Read-only discovery assesses these requirements; it does not claim product fulfillment. Prioritize known unmet requirements and user-reported failures before speculative improvements.",
		"Delivery and independent review need separate workkeel.requirement-outcomes/v1 reports for every applicable requirement, exact candidate, original source pins and actual evidence. A hash or passing unrelated test is not semantic or visual proof.")
	return strings.Join(lines, "\n")
}

// assertRequirementAlignment is assertRequirementAlignment in the Workkeel 2.x
// module workkeel-requirements. alignment is jsv.Undefined when the request has
// no requirements_alignment field.
func assertRequirementAlignment(set *requirementSet, alignment jsv.Value) error {
	if len(set.documents) == 0 && jsv.IsUndefined(alignment) {
		return nil
	}
	rows, ok := jsv.Arr(alignment)
	if !ok || len(rows) != len(set.active) {
		return requirementsFail("alignment must cover each active decision")
	}
	seen := map[string]bool{}
	for _, row := range rows {
		if err := exactKeys(row, []string{"id", "status", "observation"}, nil); err != nil {
			return err
		}
		id := jsv.Get(row, "id")
		active := false
		for _, r := range set.active {
			if jsv.StrictEqual(r.Get("id"), id) {
				active = true
				break
			}
		}
		// An active id is a string, so id is one here.
		if !active || seen[id.(string)] || !boundedText(jsv.Get(row, "observation"), 8000) {
			return requirementsFail("invalid requirement alignment")
		}
		seen[id.(string)] = true
		if jsv.Get(row, "status") != "aligned" {
			return requirementsFail("instruction conflict or uncertainty: " + id.(string))
		}
	}
	return nil
}

// materialSource is one entry of the sources Map in prepareTaskMaterial.
type materialSource struct {
	path, use string
	purposes  []string
}

// prepareTaskMaterial is prepareTaskMaterial in the Workkeel 2.x module
// workkeel-material.
func prepareTaskMaterial(target string, contract *jsv.Object, request jsv.Value) (*jsv.Object, error) {
	if err := exactKeys(request, []string{"kind", "instruction", "write_paths", "materials"},
		[]string{"candidate_revision", "prior_revision", "requirements_alignment"}); err != nil {
		return nil, err
	}
	req := request.(*jsv.Object)
	validation, err := validateTaskContract(contract, float64(nowMillis().UnixMilli()), true)
	if err != nil {
		return nil, err
	}
	if !validation.complete() {
		return nil, plain("Material requires a complete current contract")
	}
	kind, _ := req.Get("kind").(string)
	writePaths, writeOK := jsv.Arr(req.Get("write_paths"))
	materials, materialsOK := jsv.Arr(req.Get("materials"))
	if !contains(workTypes, kind) || !materialText(req.Get("instruction")) || !writeOK || !materialsOK || len(materials) > 64 {
		return nil, plain("Invalid work type or bounded material request")
	}
	review := contains(reviewWorkTypes, kind)
	if !review && req.Has("candidate_revision") {
		return nil, plain("Candidate revision is only valid for review work types")
	}
	if kind != "reconsideration" && req.Has("prior_revision") {
		return nil, plain("Prior revision is only valid for reconsideration")
	}
	env := contract.Get("environment")
	approvedWrites, _ := jsv.Arr(jsv.Get(env, "write_paths"))
	var writes []string
	for _, ref := range writePaths {
		s, ok := ref.(string)
		if !ok || contains(writes, s) || !valueIn(s, approvedWrites) {
			return nil, plain("Material write scope must select exact approved roots")
		}
		writes = append(writes, s)
	}
	candidate := req.Get("candidate_revision")
	if review {
		// write_paths.length || !pattern.test(candidate_revision ?? ""): a
		// nonempty write scope short-circuits before the pattern test
		// coerces the candidate to a string, which can throw.
		if len(writes) > 0 {
			return nil, plain("Review material requires a pinned candidate and read-only scope")
		}
		coerced := ""
		if !jsv.IsNullish(candidate) {
			var err error
			if coerced, err = jsToString(candidate); err != nil {
				return nil, err
			}
		}
		if !exactRevisionPattern.MatchString(coerced) {
			return nil, plain("Review material requires a pinned candidate and read-only scope")
		}
		pinned := jsv.Get(contract.Get("verification"), "candidate_revision")
		if jsv.Truthy(pinned) && !jsv.StrictEqual(pinned, candidate) {
			return nil, plain("Review candidate differs from contract")
		}
		head, err := sourceRevision(target)
		if err != nil {
			return nil, err
		}
		if !jsv.StrictEqual(head, candidate) {
			return nil, plain("Review candidate differs from current HEAD")
		}
	}
	if kind == "reconsideration" && !jsv.StrictEqual(req.Get("prior_revision"), candidate) {
		return nil, plain("Reconsideration requires the unchanged prior candidate")
	}

	var order []string
	sources := map[string]*materialSource{}
	add := func(ref, use, purpose string) {
		old, ok := sources[ref]
		if !ok {
			old = &materialSource{path: ref, use: use}
			sources[ref] = old
			order = append(order, ref)
		} else if old.use != "required" {
			old.use = use
		}
		if !contains(old.purposes, purpose) {
			old.purposes = append(old.purposes, purpose)
		}
	}
	var refs []jsv.Value
	policyRefs, _ := jsv.Arr(jsv.Get(jsv.Get(env, "data"), "policy_refs"))
	refs = append(refs, policyRefs...)
	refs = append(refs, jsv.Get(contract.Get("authorization"), "approval_ref"))
	skills, _ := jsv.Arr(contract.Get("skills"))
	refs = append(refs, skills...)
	for _, ref := range refs {
		if ref != nil {
			add(jsString(ref), "required", "contract-required")
		}
	}
	decisions, err := loadTaskRequirements(target, contract, nil)
	if err != nil {
		return nil, err
	}
	alignment := jsv.Undefined
	if req.Has("requirements_alignment") {
		alignment = req.Get("requirements_alignment")
	}
	if err := assertRequirementAlignment(decisions, alignment); err != nil {
		return nil, err
	}
	for _, ref := range decisions.sources {
		add(ref, "required", "original-decision")
	}
	readPaths := stringValues(jsv.Get(env, "read_paths"))
	var purposes []string
	for _, m := range materials {
		if err := exactKeys(m, []string{"path", "use", "purpose"}, []string{"kinds"}); err != nil {
			return nil, err
		}
		material := m.(*jsv.Object)
		use, _ := material.Get("use").(string)
		bad := use != "required" && use != "reference" || !materialText(material.Get("purpose")) || !safeMaterialRef(material.Get("path"))
		var kinds []jsv.Value
		if !bad && material.Has("kinds") {
			var ok bool
			kinds, ok = jsv.Arr(material.Get("kinds"))
			if !ok {
				bad = true
			}
			for _, k := range kinds {
				if s, isString := k.(string); !isString || !contains(workTypes, s) {
					bad = true
				}
			}
		}
		if bad {
			return nil, plain("Invalid material selection")
		}
		if len(kinds) > 0 && !valueIn(kind, kinds) {
			continue
		}
		path := material.Get("path").(string)
		purpose := material.Get("purpose").(string)
		inRead := false
		for _, root := range readPaths {
			if under(path, root) {
				inRead = true
				break
			}
		}
		if _, known := sources[path]; !inRead && !known {
			return nil, plain("Selected material is outside approved read roots")
		}
		add(path, use, purpose)
		if use == "required" && !contains(purposes, purpose) {
			purposes = append(purposes, purpose)
		}
	}
	for _, need := range materialNeeds[kind] {
		if !contains(purposes, need) {
			return nil, plain("Work type requires " + need + " material")
		}
	}
	// Discover applicable root/nested instructions, never a global Skill catalog.
	dirs := []string{"."}
	addDir := func(dir string) {
		if !contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	for _, ref := range append(append([]string{}, order...), writes...) {
		for dir := posixDirname(ref); dir != "."; dir = posixDirname(dir) {
			addDir(dir)
			if dir == "/" {
				break
			}
		}
		if contains(writes, ref) {
			addDir(ref)
		}
	}
	for _, dir := range dirs {
		for _, name := range []string{"AGENTS.md", "WORKKEEL.md"} {
			ref := name
			if dir != "." {
				ref = dir + "/" + name
			}
			p := filepath.Join(target, ref)
			if _, err := lstat(p); err != nil {
				if code := errorCode(err); code != "ENOENT" && code != "ENOTDIR" {
					return nil, err
				}
				continue
			}
			add(ref, "required", "project-instructions")
		}
	}
	manifest := []jsv.Value{}
	total := 0
	candidateText, _ := candidate.(string)
	for _, ref := range order {
		source := sources[ref]
		file, err := readTaskFile(target, source.path, true)
		if err != nil {
			return nil, err
		}
		if jsv.Truthy(candidate) && contains(source.purposes, "source") {
			if err := assertCandidateSource(target, candidateText, source.path, file.content); err != nil {
				return nil, err
			}
		}
		if jsv.Trim(file.content) == "" {
			return nil, plain("Empty material: " + source.path)
		}
		total += len(file.content)
		if total > 1024*1024 {
			return nil, plain("Selected material exceeds 1 MiB; split work without truncating requirements")
		}
		manifest = append(manifest, jsv.O("path", source.path, "use", source.use, "purposes", jsv.Norm(append([]string{}, source.purposes...)),
			"sha256", file.bytesDigest, "bytes", float64(len(file.content))))
	}
	prompt := []string{"Work type: " + kind, req.Get("instruction").(string), materialGuidance[kind],
		"Goal: " + jsv.Compact(contract.Get("goal")),
		"Write roots (within the full contract): " + jsv.Compact(req.Get("write_paths"))}
	if jsv.Truthy(candidate) {
		prompt = append(prompt, "Candidate: "+candidateText)
	}
	prompt = append(prompt, "Acceptance: "+jsv.Compact(jsv.Get(contract.Get("acceptance"), "criteria")))
	if len(decisions.documents) > 0 {
		prompt = append(prompt, requirementInstructions(decisions))
	}
	prompt = append(prompt, "Read required material completely; references can be expanded when relevant. Required nested instructions and matching Skills still apply. Source hashes do not prove reading or test execution.")
	for _, m := range manifest {
		s := m.(*jsv.Object)
		purposes := stringValues(s.Get("purposes"))
		prompt = append(prompt, s.Get("use").(string)+": "+jsv.Compact(s.Get("path"))+" ("+strings.Join(purposes, ", ")+")")
	}
	prompt = append(prompt, "Report work performed, actual checks and unverified outcomes within this work type's scope.")
	body := jsv.O("schema_version", "workkeel.task-material/v1", "contract_sha256", digest(contract), "request", request,
		"sources", manifest, "prompt", strings.Join(prompt, "\n"))
	out := body.Clone()
	out.Set("sha256", digest(body))
	out.Set("authority", "navigation-only")
	return out, nil
}
