package native

import (
	"github.com/zsz1210/workkeel/internal/jsv"
)

// readOnlyCommand is readOnly in the Workkeel 2.x module workkeel-cli for the
// commands this package routes.
func readOnlyCommand(command string, action jsv.Value) bool {
	switch command {
	case "start", "status", "doctor", "stats":
		return true
	case "policy":
		return action == "show"
	case "task":
		a, _ := action.(string)
		return contains([]string{"show", "assess", "evidence-check", "metrics", "summary"}, a)
	case "intake", "instructions":
		return action == "preview"
	case "context":
		return action == "prepare"
	case "runtime":
		return action == "plan"
	case "skills":
		return action == "audit"
	}
	return false
}

// checkCompatibility is checkCompatibility in the Workkeel 2.x module
// workkeel-cli: reads warn when this CLI is incompatible with the pin;
// mutations stop.
func (s *session) checkCompatibility(target, command string, action jsv.Value) error {
	if readOnlyCommand(command, action) {
		c, err := readProjectCompatibility(target)
		if err != nil {
			return err
		}
		if c != nil {
			s.warnings.incompatibleCli(*c)
		}
		return nil
	}
	project, err := s.readTaskProject(target)
	if err != nil {
		return err
	}
	c := cliCompatibility(jsv.Get(project.cli, "version"))
	if c.status != "compatible" {
		return plain("Workkeel " + c.cli + " cannot change a project pinned to " + jsString(c.lock) + ". " + jsString(c.nextAction))
	}
	return nil
}

// runInit is the init branch of runCommand in the Workkeel 2.x module
// workkeel-cli.
func (s *session) runInit(line *commandLine) (*jsv.Object, error) {
	if line.truthy("--policy") {
		if err := allow(line, "--policy"); err != nil {
			return nil, err
		}
		ref, _ := line.str("--policy")
		input, err := readTaskContractInput(line.target, ref)
		if err != nil {
			return nil, err
		}
		return s.initializeTaskProject(line.target, input.document)
	}
	if err := allow(line, "--principal", "--builder", "--reviewer"); err != nil {
		return nil, err
	}
	policy, err := defaultPolicy(line.value("--principal"), line.value("--builder"), line.value("--reviewer"))
	if err != nil {
		return nil, err
	}
	return s.initializeTaskProject(line.target, policy)
}

// runUpgrade is the upgrade branch of runCommand in the Workkeel 2.x module
// workkeel-cli.
func (s *session) runUpgrade(line *commandLine) (*jsv.Object, error) {
	if err := allow(line, "--actor"); err != nil {
		return nil, err
	}
	project, err := s.readTaskProject(line.target)
	if err != nil {
		return nil, err
	}
	actor, err := resolveActor(line.target, project, line.value("--actor"))
	if err != nil {
		return nil, err
	}
	return s.upgradeTaskProject(line.target, actor)
}

// runPolicyUpdate is the policy update branch of runCommand in the Workkeel 2.x
// module workkeel-cli.
func (s *session) runPolicyUpdate(line *commandLine) (*jsv.Object, error) {
	if err := allow(line, "--policy", "--actor"); err != nil {
		return nil, err
	}
	project, err := s.readTaskProject(line.target)
	if err != nil {
		return nil, err
	}
	ref, err := required(line, "--policy")
	if err != nil {
		return nil, err
	}
	input, err := readTaskContractInput(line.target, ref)
	if err != nil {
		return nil, err
	}
	actor, err := resolveActor(line.target, project, line.value("--actor"))
	if err != nil {
		return nil, err
	}
	return s.updateProjectPolicy(line.target, input.document, actor)
}

// runTaskWrite is the task new, create and lifecycle branches of runCommand in
// the Workkeel 2.x module workkeel-cli: the short-draft flags, the request-file
// (integration) form, task create --source and the lifecycle flags.
func (s *session) runTaskWrite(line *commandLine, action string) (*jsv.Object, error) {
	if action == "new" || action == "create" && !line.truthy("--source") {
		if err := allow(line, "--goal", "--acceptance", "--write", "--read", "--include", "--exclude", "--risk", "--id", "--actor", "--approval", "--skill"); err != nil {
			return nil, err
		}
		return s.runCreateFromFlags(line.target, line)
	}
	if line.truthy("--request") {
		// Integration form: an exact request document, unchanged.
		keys := []string{"--id", "--request"}
		if action == "create" {
			keys = []string{"--source", "--request"}
		}
		if err := allow(line, keys...); err != nil {
			return nil, err
		}
		ref, err := required(line, "--request")
		if err != nil {
			return nil, err
		}
		request, err := readTaskContractInput(line.target, ref)
		if err != nil {
			return nil, err
		}
		if action == "create" {
			source, err := required(line, "--source")
			if err != nil {
				return nil, err
			}
			draft, err := readTaskContractInput(line.target, source)
			if err != nil {
				return nil, err
			}
			return s.createNativeTask(line.target, draft.document, request.document, nil)
		}
		id, err := required(line, "--id")
		if err != nil {
			return nil, err
		}
		return s.mutateNativeTask(line.target, id, action, request.document)
	}
	if action == "create" {
		return s.runCreateFromSource(line)
	}
	if err := allow(line, "--id", "--actor", "--revision", "--base", "--claim", "--summary", "--evidence", "--judgment", "--rollback", "--unresolved", "--mode", "--expect", "--attempt", "--pre-claim"); err != nil {
		return nil, err
	}
	id, err := required(line, "--id")
	if err != nil {
		return nil, err
	}
	output, err := s.runLifecycleFromFlags(line.target, id, action, line)
	if err != nil {
		return nil, err
	}
	if action == "rework" {
		summary, _ := line.str("--summary")
		s.warnUnlabeledRework(summary)
	}
	return output, nil
}

// runCreateFromSource is the task create --source branch of runCommand in the
// Workkeel 2.x module workkeel-cli: the operation ID is derived from the draft.
func (s *session) runCreateFromSource(line *commandLine) (*jsv.Object, error) {
	if err := allow(line, "--source", "--actor"); err != nil {
		return nil, err
	}
	project, err := s.readTaskProject(line.target)
	if err != nil {
		return nil, err
	}
	source, _ := line.str("--source")
	draft, err := readTaskContractInput(line.target, source)
	if err != nil {
		return nil, err
	}
	operationID := "cli-create-" + sha256String(jsv.Compact(draft.document))[:24]
	actor, err := resolveActor(line.target, project, line.value("--actor"))
	if err != nil {
		return nil, err
	}
	return s.createNativeTask(line.target, draft.document, jsv.O("operation_id", operationID, "expected_version", 0, "actor", actor), nil)
}

// warnUnlabeledRework is warnUnlabeledRework in the Workkeel 2.x module
// workkeel-cli. Node prints it at once, before the compatibility warnings.
func (s *session) warnUnlabeledRework(summary string) {
	if m := reworkLabel.FindStringSubmatch(summary); m != nil && contains(reworkCategories, m[1]) {
		return
	}
	labels := make([]jsv.Value, len(reworkCategories))
	text := ""
	for i, c := range reworkCategories {
		labels[i] = "[" + c + "]"
		if i > 0 {
			text += ", "
		}
		text += "[" + c + "]"
	}
	s.stderr.WriteString(jsv.Compact(jsv.O("schema_version", "workkeel.warning/v1", "code", "rework-summary-unlabeled", "accepted_labels", labels,
		"message", "The rework summary does not start with an accepted category label. The rework was recorded unchanged. Accepted labels: "+text+".",
		"next_action", "Start the next rework summary with one accepted label, for example: [code-error] Fix the off-by-one in the parser.")) + "\n")
}
