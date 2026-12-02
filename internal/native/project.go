package native

import (
	"bytes"
	"regexp"
	"strings"
	"time"

	"github.com/zsz1210/workkeel/internal/jsv"
)

const (
	taskProjectSchema = "workkeel.project/v2"
	baselineCommand   = "git add -A && git commit -m baseline"
	baselineMessage   = "This repository has no commits. Make a baseline commit first (" + baselineCommand + "), then retry."
)

var riskTiers = []string{"low", "standard", "high", "critical"}

// session is the state one CLI command shares: the warnings it collects.
type session struct {
	warnings warnings
	stderr   bytes.Buffer // lines Node prints at once, before the warnings
}

// nowMillis is new Date(): the current time at millisecond precision.
func nowMillis() time.Time { return time.Now().Truncate(time.Millisecond) }

// assertGitRoot is assertGitRoot in the Workkeel 2.x module workkeel-project.
func assertGitRoot(target string) error {
	out, err := readNativeGit(target, "rev-parse", "--show-toplevel")
	if err != nil {
		if isStop(err) {
			return err
		}
		return plain("Task-first coordination requires an initialized Git repository; run `git init` here or choose the repository root")
	}
	root, err := realpath(jsv.Trim(out))
	if err != nil {
		return err
	}
	real, err := realpath(target)
	if err != nil {
		return err
	}
	if root != real {
		return plain("Task-first project must be the Git repository root")
	}
	return nil
}

// requireHeadRevision is requireHeadRevision in the Workkeel 2.x module
// workkeel-project.
func requireHeadRevision(target string) (string, error) {
	out, err := readNativeGit(target, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	if err == nil {
		return jsv.Trim(out), nil
	}
	if code, ok := errorCode(err).(int); !ok || code != 1 {
		return "", err
	}
	if err := assertGitRoot(target); err != nil {
		return "", err
	}
	return "", plain(baselineMessage)
}

var identifier96 = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,95}$`)

func isIdentifier96(v jsv.Value) bool {
	s, ok := v.(string)
	return ok && identifier96.MatchString(s)
}

// uniqueItems is the JSON Schema uniqueItems check.
func uniqueItems(items []jsv.Value) bool {
	for i := range items {
		for j := 0; j < i; j++ {
			if jsv.DeepEqual(items[i], items[j]) {
				return false
			}
		}
	}
	return true
}

// keysWithin reports that o has only allowed keys and every required key.
func keysWithin(o *jsv.Object, allowed, required []string) bool {
	for _, k := range o.Keys() {
		if !contains(allowed, k) {
			return false
		}
	}
	for _, k := range required {
		if !o.Has(k) {
			return false
		}
	}
	return true
}

func identifierList(v jsv.Value) bool {
	items, ok := jsv.Arr(v)
	if !ok || len(items) < 1 || !uniqueItems(items) {
		return false
	}
	for _, item := range items {
		if !isIdentifier96(item) {
			return false
		}
	}
	return true
}

// validPolicySchema is the Ajv check of policySchema in the Workkeel 2.x module
// workkeel-project.
func validPolicySchema(v jsv.Value) bool {
	p := jsv.Obj(v)
	if p == nil || !keysWithin(p, []string{"schema_version", "principals", "agents", "approvers", "review_separation", "risk_paths", "requirements_refs"},
		[]string{"schema_version", "principals", "agents", "approvers", "review_separation"}) {
		return false
	}
	if p.Get("schema_version") != "workkeel.task-policy/v1" || !identifierList(p.Get("principals")) || !identifierList(p.Get("approvers")) {
		return false
	}
	agents, ok := jsv.Arr(p.Get("agents"))
	if !ok || len(agents) < 1 {
		return false
	}
	for _, a := range agents {
		agent := jsv.Obj(a)
		if agent == nil || !keysWithin(agent, []string{"agent_id", "principal_id", "model_family"}, []string{"agent_id", "principal_id"}) {
			return false
		}
		for _, k := range agent.Keys() {
			if !isIdentifier96(agent.Get(k)) {
				return false
			}
		}
	}
	if sep := p.Get("review_separation"); sep != "distinct-agent" && sep != "distinct-principal" {
		return false
	}
	if p.Has("risk_paths") {
		paths := jsv.Obj(p.Get("risk_paths"))
		if paths == nil || !keysWithin(paths, riskTiers, nil) {
			return false
		}
		for _, k := range paths.Keys() {
			items, ok := jsv.Arr(paths.Get(k))
			if !ok || len(items) > 64 || !uniqueItems(items) {
				return false
			}
			for _, item := range items {
				if _, ok := item.(string); !ok {
					return false
				}
			}
		}
	}
	if p.Has("requirements_refs") {
		items, ok := jsv.Arr(p.Get("requirements_refs"))
		if !ok || len(items) > 8 || !uniqueItems(items) {
			return false
		}
		for _, item := range items {
			s, ok := item.(string)
			if !ok || jsv.CodePoints(s) < 1 || jsv.CodePoints(s) > 1024 {
				return false
			}
		}
	}
	return true
}

var (
	riskPatternUnsafe = regexp.MustCompile(`[\\\x00-\x1f\x7f]`)
	requirementUnsafe = regexp.MustCompile(`[\\:\x00-\x1f\x7f*?\[\]{}]`)
)

// validRiskPattern is validRiskPattern in the Workkeel 2.x module
// workkeel-risk.
func validRiskPattern(v jsv.Value) bool {
	s, ok := v.(string)
	if !ok || s == "" || jsv.Len(s) > 256 || jsv.Trim(s) != s || riskPatternUnsafe.MatchString(s) ||
		strings.HasPrefix(s, "/") || strings.HasPrefix(s, "!") {
		return false
	}
	for _, part := range strings.Split(s, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// assertPolicy is assertPolicy in the Workkeel 2.x module workkeel-project.
func assertPolicy(v jsv.Value) error {
	if !validPolicySchema(v) {
		return plain("Invalid task policy; use explicit Principals, Agents, approvers and review separation")
	}
	p := v.(*jsv.Object)
	if paths := jsv.Obj(p.Get("risk_paths")); paths != nil {
		for _, k := range paths.Keys() {
			items, _ := jsv.Arr(paths.Get(k))
			for _, item := range items {
				if !validRiskPattern(item) {
					return plain("Invalid risk path pattern; use repository-relative globs without negation")
				}
			}
		}
	}
	refs, _ := jsv.Arr(p.Get("requirements_refs"))
	for _, r := range refs {
		ref := r.(string)
		bad := jsv.Trim(ref) != ref || requirementUnsafe.MatchString(ref) || strings.HasPrefix(ref, "/")
		for _, part := range strings.Split(ref, "/") {
			if part == "" || part == "." || part == ".." {
				bad = true
			}
		}
		if bad {
			return plain("Invalid required decision source path")
		}
	}
	agents, _ := jsv.Arr(p.Get("agents"))
	principals, _ := jsv.Arr(p.Get("principals"))
	approvers, _ := jsv.Arr(p.Get("approvers"))
	seen := map[string]bool{}
	bad := false
	for _, a := range agents {
		id := jsv.Get(a, "agent_id").(string)
		if seen[id] {
			bad = true
		}
		seen[id] = true
		if !valueIn(jsv.Get(a, "principal_id"), principals) {
			bad = true
		}
	}
	for _, id := range approvers {
		if !valueIn(id, principals) {
			bad = true
		}
	}
	if bad {
		return plain("Policy identities must be unique and reference registered Principals")
	}
	return nil
}

// valueIn is Array.prototype.includes for primitive values.
func valueIn(v jsv.Value, list []jsv.Value) bool {
	for _, x := range list {
		if jsv.StrictEqual(x, v) {
			return true
		}
	}
	return false
}

// assertActor is assertActor in the Workkeel 2.x module workkeel-project.
func assertActor(policy jsv.Value, actor jsv.Value) error {
	fail := plain("Actor must match a registered Agent and Principal; attribution is not authentication")
	o := jsv.Obj(actor)
	if o == nil {
		// A truthy non-object never has exactly the two keys.
		return fail
	}
	keys := append([]string{}, o.Keys()...)
	sortStrings(keys)
	if strings.Join(keys, ",") != "agent_id,principal_id" {
		return fail
	}
	agents, _ := jsv.Arr(jsv.Get(policy, "agents"))
	for _, a := range agents {
		if jsv.StrictEqual(jsv.Get(a, "agent_id"), o.Get("agent_id")) && jsv.StrictEqual(jsv.Get(a, "principal_id"), o.Get("principal_id")) {
			return nil
		}
	}
	return fail
}

type taskProject struct {
	view   *jsv.Object // {...lock, digest}
	policy jsv.Value
	cli    jsv.Value
}

var lockFields = []string{"cli", "policy", "schema_version"}

// readTaskProject is readTaskProject in the Workkeel 2.x module
// workkeel-project.
func (s *session) readTaskProject(target string) (taskProject, error) {
	if err := assertGitRoot(target); err != nil {
		return taskProject{}, err
	}
	input, err := readTaskContractInput(target, "workkeel.lock")
	if err != nil {
		return taskProject{}, err
	}
	p := jsv.Obj(input.document)
	unsupported := plain("Task-first project pin is unsupported; use the recorded Workkeel version")
	if p == nil {
		return taskProject{}, unsupported
	}
	for _, k := range lockFields {
		if !p.Has(k) {
			return taskProject{}, unsupported
		}
	}
	cli := p.Get("cli")
	if p.Get("schema_version") != taskProjectSchema || jsv.Get(cli, "package_name") != packageName ||
		cliCompatibility(jsv.Get(cli, "version")).status == "invalid" {
		return taskProject{}, unsupported
	}
	s.warnings.unknownFields(p, lockFields, "workkeel.lock")
	s.warnings.incompatibleCli(cliCompatibility(jsv.Get(cli, "version")))
	if err := assertPolicy(p.Get("policy")); err != nil {
		return taskProject{}, err
	}
	view := p.Clone()
	view.Set("digest", input.digest)
	return taskProject{view: view, policy: p.Get("policy"), cli: cli}, nil
}

// readProjectCompatibility is readProjectCompatibility: nil when the lock
// cannot be read or names no valid version.
func readProjectCompatibility(target string) (*compatibility, error) {
	input, err := readTaskContractInput(target, "workkeel.lock")
	if err != nil {
		return nil, swallow(err)
	}
	c := cliCompatibility(jsv.Get(jsv.Get(input.document, "cli"), "version"))
	if c.status == "invalid" {
		return nil, nil
	}
	return &c, nil
}
