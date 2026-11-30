package native

import (
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// readStartGuide is readStartGuide in src/workkeel-onboarding.mjs.
func (s *session) readStartGuide(target string, requestRef jsv.Value) (*jsv.Object, error) {
	guide := jsv.O("schema_version", "workkeel.start/v1", "mutation_status", "no-write",
		"execution_authorized", false, "ready", false, "stage", "project", "required", []jsv.Value{},
		"next_action", "", "next_command", nil, "errors", []jsv.Value{},
		"limitation", "Readiness is an intake preview, not a claim, model dispatch or acceptance. Commands are argv relative to this project; inspect before running.")
	step := func(stage, nextAction string, nextCommand jsv.Value, required ...string) {
		guide.Set("stage", stage)
		guide.Set("next_action", nextAction)
		guide.Set("next_command", nextCommand)
		guide.Set("required", jsv.Norm(append([]string{}, required...)))
	}
	err := func() error {
		root, err := realpath(target)
		if err != nil {
			return err
		}
		dir, err := isDirectory(root)
		if err != nil {
			return err
		}
		if !dir {
			return plain("Target must be a directory")
		}
		out, err := plainGit("-C", root, "rev-parse", "--show-toplevel")
		if err != nil {
			if isNeedNode(err) {
				return err
			}
			step("git", "Choose a Git repository root, or explicitly initialize this directory with git init.", nil, "Git repository root")
			return nil
		}
		gitRoot := jsv.Trim(out)
		realGitRoot, err := realpath(gitRoot)
		if err != nil {
			return err
		}
		if realGitRoot != root {
			step("git-root", "Run start at the Git repository root.", jsv.A("start", gitRoot))
			return nil
		}
		if _, err := requireHeadRevision(root); err != nil {
			if isNeedNode(err) || err.Error() != baselineMessage {
				return err
			}
			step("baseline", baselineMessage, jsv.A("git", "add", "-A"), baselineCommand)
			return nil
		}
		hasLock, err := existsEntry(root, "workkeel.lock")
		if err != nil {
			return err
		}
		if !hasLock {
			for _, ref := range []string{"WORKKEEL.md", "workkeelw.mjs"} {
				exists, err := existsEntry(root, ref)
				if err != nil {
					return err
				}
				if exists {
					return plain("Existing " + ref + " requires inspection before initialization; no files were overwritten")
				}
			}
			exists, err := existsEntry(root, ".ai-org")
			if err != nil {
				return err
			}
			if exists {
				return plain("Existing .ai-org requires inspection before initialization; no files were overwritten")
			}
			step("init", "Initialize explicitly. init defaults to a claude builder and a codex reviewer Agent under one owner Principal; override with --builder <family> and --reviewer <family>, or use --policy file for a reviewed custom policy.", jsv.A("init", "."))
			return nil
		}
		project, err := s.readTaskProject(root)
		if err != nil {
			return err
		}
		guide.Set("identity_choices", project.policy)
		for _, ref := range []string{"WORKKEEL.md", "workkeelw.mjs"} {
			if _, err := readTaskFile(root, ref, false); err != nil {
				return err
			}
		}
		guide.Set("stage", "instructions")
		instructions, err := s.previewInstructions(root)
		if err != nil {
			return err
		}
		if files, _ := jsv.Arr(instructions.Get("files")); len(files) > 0 {
			guide.Set("instruction_preview", instructions)
			step("instructions", "Inspect the additive instruction preview, then apply its fingerprint. Existing instructions are preserved.",
				jsv.A("instructions", "apply", ".", "--fingerprint", instructions.Get("fingerprint")))
			return nil
		}
		guide.Set("stage", "task")
		if requestRef == nil {
			step("task", "Create a task from the approved goal with task new, replacing each <...> value; choose the actor from identity_choices and add --write path to narrow the write scope. Then follow claim, handoff, review and close in the quick start.",
				jsv.A("task", "new", ".", "--goal", "<goal>", "--acceptance", "<acceptance criterion>", "--actor", "<agent id>"),
				"Approved goal", "Acceptance criteria", "Registered actor")
			return nil
		}
		ref := requestRef.(string)
		input, err := readTaskContractInput(root, ref)
		if err != nil {
			return err
		}
		preview, err := s.previewTaskIntake(root, input.document)
		if err != nil {
			return err
		}
		guide.Set("intake_preview", preview)
		guide.Set("ready", true)
		step("preview", "Inspect the generated contract and authority references; apply this fingerprint to create the task, then follow claim, delivery, review and acceptance in the quick start.",
			jsv.A("intake", "apply", ".", "--request", ref, "--fingerprint", preview.Get("fingerprint")))
		return nil
	}()
	if err != nil {
		if isNeedNode(err) {
			return nil, err
		}
		guide.Set("valid", false)
		errs, _ := jsv.Arr(guide.Get("errors"))
		guide.Set("errors", append(errs, jsv.O("stage", guide.Get("stage"), "message", errorMessage(err))))
		guide.Set("next_action", "Resolve the reported input or project error, then rerun start. Existing files have not been changed.")
	}
	return guide, nil
}

const bridgeBegin, bridgeEnd = "<!-- workkeel:begin -->", "<!-- workkeel:end -->"

var bridges = []struct{ ref, block string }{
	{"AGENTS.md", "<!-- workkeel:begin -->\nRead [WORKKEEL.md](WORKKEEL.md) for this project's task and verification workflow. Before acting, match the task to the available Skills, read the applicable Skill instructions, and report what was applied and verified. Read only task-relevant material; do not load the whole catalog.\n<!-- workkeel:end -->"},
	{"CLAUDE.md", "<!-- workkeel:begin -->\n@AGENTS.md\n<!-- workkeel:end -->"},
}

var previousBridges = map[string][]string{
	"CLAUDE.md": {"<!-- workkeel:begin -->\n@WORKKEEL.md\n\nUse this project's AGENTS.md instructions when present. Match and read applicable Skills before acting; report applied steps and verification, not merely which files were read.\n<!-- workkeel:end -->"},
}

// previewInstructions is previewInstructions in src/workkeel-onboarding.mjs.
func (s *session) previewInstructions(target string) (*jsv.Object, error) {
	if _, err := s.readTaskProject(target); err != nil {
		return nil, err
	}
	files := []jsv.Value{}
	for _, bridge := range bridges {
		exists, err := existsEntry(target, bridge.ref)
		if err != nil {
			return nil, err
		}
		var before *taskFile
		if exists {
			f, err := readTaskFile(target, bridge.ref, true)
			if err != nil {
				return nil, err
			}
			before = &f
		}
		if before != nil && (strings.Contains(before.content, bridgeBegin) || strings.Contains(before.content, bridgeEnd)) {
			single := strings.Count(before.content, bridgeBegin) == 1 && strings.Count(before.content, bridgeEnd) == 1
			if single && strings.Contains(before.content, bridge.block) {
				continue
			}
			previous := ""
			for _, old := range previousBridges[bridge.ref] {
				if strings.Contains(before.content, old) {
					previous = old
					break
				}
			}
			if !single || previous == "" {
				return nil, plain("Existing Workkeel instruction block differs; review it manually instead of overwriting")
			}
			content := strings.Replace(before.content, previous, bridge.block, 1)
			files = append(files, jsv.O("path", bridge.ref, "before_sha256", before.digest, "after_sha256", sha256String(content),
				"content", content, "upgrade", "replaces-previous-workkeel-block"))
			continue
		}
		var content string
		var beforeDigest jsv.Value
		if before != nil {
			sep := "\n\n"
			if strings.HasSuffix(before.content, "\n") {
				sep = "\n"
			}
			content = before.content + sep + bridge.block + "\n"
			beforeDigest = before.digest
		} else {
			content = "# Project instructions\n\n" + bridge.block + "\n"
		}
		files = append(files, jsv.O("path", bridge.ref, "before_sha256", beforeDigest, "after_sha256", sha256String(content), "content", content))
	}
	return jsv.O("schema_version", "workkeel.instructions-preview/v1", "files", files, "fingerprint", digest(files),
		"mutation_status", "no-write", "limitation", "Discovery does not prove that an agent followed the instructions or applied a Skill."), nil
}

// assertApprover is assertApprover in src/workkeel-project.mjs.
func assertApprover(policy, actor jsv.Value) error {
	if err := assertActor(policy, actor); err != nil {
		return err
	}
	approvers, _ := jsv.Arr(jsv.Get(policy, "approvers"))
	if !valueIn(jsv.Get(actor, "principal_id"), approvers) {
		return plain("Operation requires an explicitly registered approving Principal")
	}
	return nil
}

// previewTaskIntake is previewTaskIntake in src/workkeel-intake.mjs.
func (s *session) previewTaskIntake(target string, brief jsv.Value) (*jsv.Object, error) {
	if err := exactKeys(brief, []string{"schema_version", "id", "goal", "actor", "acceptance", "environment", "authorization"},
		[]string{"include", "exclude", "execution", "dependencies", "risk_tier", "skills", "operation_id"}); err != nil {
		return nil, err
	}
	b := brief.(*jsv.Object)
	if b.Get("schema_version") != "workkeel.task-brief/v1" {
		return nil, plain("Unsupported task brief")
	}
	project, err := s.readTaskProject(target)
	if err != nil {
		return nil, err
	}
	policy := project.policy
	if err := assertActor(policy, b.Get("actor")); err != nil {
		return nil, err
	}
	if err := assertApprover(policy, b.Get("actor")); err != nil {
		return nil, err
	}
	execution := b.Get("execution")
	if jsv.IsNullish(execution) {
		execution = jsv.O("runtime", jsv.O("kind", "host-owned", "adapter_id", nil, "required_features", []jsv.Value{}), "model_connection", jsv.O("kind", "native"))
	}
	contract := jsv.O("schema_version", taskContractSchema, "id", b.Get("id"), "goal", b.Get("goal"),
		"actor", b.Get("actor"), "state", "intake",
		"scope", jsv.O("include", nullish(b.Get("include"), jsv.A(b.Get("goal"))), "exclude", nullish(b.Get("exclude"), []jsv.Value{})),
		"dependencies", nullish(b.Get("dependencies"), []jsv.Value{}), "acceptance", jsv.O("criteria", b.Get("acceptance"), "evidence", []jsv.Value{}),
		"verification", jsv.O("risk_tier", nullish(b.Get("risk_tier"), "standard"), "separation", jsv.Get(policy, "review_separation"),
			"implementer", nil, "reviewer", nil, "candidate_revision", nil), "handoff", nil,
		"environment", b.Get("environment"), "authorization", b.Get("authorization"), "skills", nullish(b.Get("skills"), []jsv.Value{}),
		"execution", execution)
	validation, err := validateTaskContract(contract, float64(nowMillis().UnixMilli()), true)
	if err != nil {
		return nil, err
	}
	if !validation.schemaValid {
		return nil, needNode("intake schema error messages")
	}
	if !validation.complete() {
		return nil, plain("Incomplete brief: " + strings.Join(append(append([]string{}, validation.errors...), validation.incomplete...), "; "))
	}
	env := contract.Get("environment")
	policyRefs, _ := jsv.Arr(jsv.Get(jsv.Get(env, "data"), "policy_refs"))
	for _, ref := range stringValues(jsv.Get(policy, "requirements_refs")) {
		if !valueIn(ref, policyRefs) {
			return nil, plain("Required project decision source omitted from task")
		}
	}
	if _, err := loadTaskRequirements(target, contract, stringValues(jsv.Get(policy, "requirements_refs"))); err != nil {
		return nil, err
	}
	if err := assertTaskRisk(policy, contract); err != nil {
		return nil, err
	}
	authorization := contract.Get("authorization")
	if !jsv.StrictEqual(jsv.Get(authorization, "approved_by"), jsv.Get(b.Get("actor"), "principal_id")) {
		return nil, plain("Brief actor must be its registered approving Principal")
	}
	var refs []string
	add := func(v jsv.Value) {
		if ref, ok := v.(string); ok && !contains(refs, ref) {
			refs = append(refs, ref)
		}
	}
	add(jsv.Get(authorization, "approval_ref"))
	for _, ref := range policyRefs {
		add(ref)
	}
	skills, _ := jsv.Arr(contract.Get("skills"))
	for _, ref := range skills {
		add(ref)
	}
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
	operationID := b.Get("operation_id")
	if jsv.IsNullish(operationID) {
		operationID = "intake-" + digest(contract)[:24]
	}
	request := jsv.O("operation_id", operationID, "expected_version", 0, "actor", b.Get("actor"))
	operationText, err := jsToString(operationID)
	if err != nil {
		return nil, err
	}
	if !identifier96.MatchString(operationText) {
		return nil, plain("Invalid intake operation ID")
	}
	return jsv.O("schema_version", "workkeel.task-intake/v1", "contract", contract, "request", request, "pins", pins,
		"policy_digest", digest(policy),
		"fingerprint", digest(jsv.O("contract", contract, "request", request, "policy", policy, "pins", pins)),
		"mutation_status", "no-write", "execution_authorized", false,
		"next_action", "Inspect the generated contract and approval references; apply this exact preview fingerprint to create the task."), nil
}
