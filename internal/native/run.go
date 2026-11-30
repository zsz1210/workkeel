package native

import (
	"bytes"
	"io"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// removedCommands are the commands workkeelMain answers before parsing.
// Run hands them to Node, which prints the command-removed error.
var removedCommands = []string{"monitor", "workspace", "workflow", "headroom", "learning", "skill-lifecycle", "model-policy", "retention", "dispatch", "usage", "goal", "autonomy"}

var (
	taskReadActions  = []string{"show", "summary", "metrics", "assess", "evidence-check"}
	taskWriteActions = []string{"new", "create", "claim", "release", "handoff", "review", "rework", "close", "cancel", "observe"}
	// taskLifecycleActions name the task commands whose failure envelope
	// points at the operation history (bin/workkeel.mjs).
	taskLifecycleActions = []string{"new", "create", "claim", "release", "handoff", "review", "rework", "close", "cancel"}
)

// nativeRoute reports whether a parsed command is one this package runs.
func nativeRoute(command string, action jsv.Value) bool {
	switch command {
	case "start", "status", "doctor", "stats", "init", "upgrade":
		return true
	case "policy":
		// Every action: Node answers one other than show or update with an
		// error.
		return true
	case "task":
		a, _ := action.(string)
		return contains(taskReadActions, a) || contains(taskWriteActions, a)
	case "intake":
		return action == "preview" || action == "apply"
	case "instructions":
		return action == "preview" || action == "apply"
	case "context":
		return action == "prepare"
	case "runtime":
		return action == "plan"
	case "skills":
		return action == "audit"
	}
	return false
}

// Run runs args as the Node CLI would when they name a command this package
// implements: the read-only start, status, doctor, stats, policy show,
// task show|summary|metrics|assess|evidence-check, intake preview,
// instructions preview, context prepare, runtime plan and skills audit, and
// the writes init, upgrade, policy update, instructions apply, intake apply
// and task new|create|claim|release|handoff|review|rework|close|cancel|observe
// in their flag and request-file forms. It returns handled false, having written nothing to stdout or stderr, for
// every other command and for inputs that need Node; the caller then
// delegates to bin/workkeel.mjs. A write that needs Node is detected before
// the task record or project files change; at most a deterministic saved
// CLI request under .git/workkeel is written first, which Node then reuses.
func Run(args []string, stdout, stderr io.Writer) (code int, handled bool) {
	args = decodeArgs(args)
	if len(args) == 0 || contains(removedCommands, args[0]) {
		return 0, false
	}
	var out, errOut bytes.Buffer
	s := &session{}
	line, err := parseCommandLine(args)
	switch {
	case err != nil && isNeedNode(err):
		return 0, false
	case err != nil:
		// Arguments that do not parse fail the same way for every command;
		// answer here only for the native commands, named by the raw words.
		action := jsv.Value(nil)
		if len(args) > 1 {
			action = args[1]
		}
		if !nativeRoute(args[0], action) {
			return 0, false
		}
		code = 1
		writeFailure(&errOut, s, args[0], action, err)
	case !nativeRoute(line.command, line.action):
		return 0, false
	case pathMissing():
		// Node finds Git without a PATH and Go does not. Nothing has run
		// yet, so the hand-off is exact whether or not the command uses Git.
		return 0, false
	default:
		written := projectWrites.Load()
		code, err = s.runCommand(line, &out)
		if err != nil && isNeedNode(err) && projectWrites.Load() != written {
			// Never hand a changed tree to Node: it would replay a command
			// that already wrote. Fail here, as Node fails on an error it
			// meets after a write.
			err = afterWriteFailure(err)
		}
		if err != nil {
			if isNeedNode(err) {
				return 0, false
			}
			out.Reset()
			code = 1
			writeFailure(&errOut, s, line.command, line.action, err)
		} else {
			errOut.Write(s.stderr.Bytes())
			writeWarnings(&errOut, s)
		}
	}
	_, _ = stdout.Write(out.Bytes())
	_, _ = stderr.Write(errOut.Bytes())
	return code, true
}

// writeWarnings is printWarnings in src/workkeel-cli.mjs.
func writeWarnings(w *bytes.Buffer, s *session) {
	for _, warning := range s.warnings.list {
		line := jsv.O("schema_version", "workkeel.warning/v1")
		for _, k := range warning.Keys() {
			line.Set(k, warning.Get(k))
		}
		w.WriteString(jsv.Compact(line) + "\n")
	}
	s.warnings.list = nil
}

// writeFailure prints the warnings collected so far and then the operation
// error envelope bin/workkeel.mjs prints for an uncaught error. command and
// action are the parsed ones, or the raw words when the arguments do not parse.
func writeFailure(w *bytes.Buffer, s *session, command string, action jsv.Value, err error) {
	writeWarnings(w, s)
	next := "Read the message, fix the cause, then rerun the command."
	if a, ok := action.(string); command == "task" && ok && contains(taskLifecycleActions, a) {
		next = "Inspect task state and operation history before retrying the same operation ID."
	}
	w.WriteString(jsv.Compact(jsv.O("schema_version", "workkeel.operation-error/v1", "message", errorMessage(err),
		"mutation_status", "inspect-before-retry", "next_action", next)) + "\n")
}

// allow is allow in src/workkeel-cli.mjs.
func allow(line *commandLine, keys ...string) error {
	for _, k := range line.order {
		if !contains(keys, k) {
			return plain("Option is not supported by this command")
		}
	}
	return nil
}

// required is required in src/workkeel-cli.mjs.
func required(line *commandLine, key string) (string, error) {
	v, _ := line.str(key)
	if v == "" {
		return "", plain("Missing " + key)
	}
	return v, nil
}

func (line *commandLine) truthy(key string) bool {
	switch v := line.options[key].(type) {
	case string:
		return v != ""
	case []string:
		return true
	case bool:
		return v
	}
	return false
}

// runCommand is the read-only part of runCommand in src/workkeel-cli.mjs.
// It writes the command's stdout to out and returns the exit code.
func (s *session) runCommand(line *commandLine, out *bytes.Buffer) (int, error) {
	target := line.target
	multiSource := line.command == "stats" && (line.truthy("--project") || line.truthy("--projects-file"))
	if !multiSource && line.command != "init" && line.command != "upgrade" {
		hasLock, err := existsEntry(target, "workkeel.lock")
		if err != nil {
			return 0, err
		}
		if hasLock {
			if err := s.checkCompatibility(target, line.command, line.action); err != nil {
				return 0, err
			}
		}
	}
	var output *jsv.Object
	var err error
	if line.command == "start" {
		if err := allow(line, "--request"); err != nil {
			return 0, err
		}
		var request jsv.Value
		if v, ok := line.str("--request"); ok {
			request = v
		}
		output, err = s.readStartGuide(target, request)
		if err != nil {
			return 0, err
		}
		return printOutput(out, output), nil
	}
	if line.command == "init" {
		output, err = s.runInit(line)
		if err != nil {
			return 0, err
		}
		return printOutput(out, output), nil
	}
	if multiSource && line.truthy("--report") {
		return s.statsReport(line, out, true)
	}
	hasLock, err := existsEntry(target, "workkeel.lock")
	if err != nil {
		return 0, err
	}
	if !hasLock {
		return 0, plain("Initialize the project with workkeel init before using task commands")
	}
	switch line.command {
	case "upgrade":
		output, err = s.runUpgrade(line)
	case "policy":
		if line.action == "update" {
			output, err = s.runPolicyUpdate(line)
			break
		}
		if line.action != "show" {
			return 0, plain("Policy requires show or update")
		}
		if err := allow(line); err != nil {
			return 0, err
		}
		project, err := s.readTaskProject(target)
		if err != nil {
			return 0, err
		}
		out.WriteString(jsv.Stringify(project.policy) + "\n")
		return policyExit(project.policy), nil
	case "status":
		if err := allow(line, "--stale-after"); err != nil {
			return 0, err
		}
		opts := listOptions{now: float64(nowMillis().UnixMilli())}
		staleText, stale := line.str("--stale-after")
		if stale {
			n := toNumber(staleText)
			opts.staleAfter = &n
		}
		tasks, err := s.listTaskItems(target, opts)
		if err != nil {
			return 0, err
		}
		output = jsv.O("schema_version", "workkeel.status/v1", "tasks", tasks, "authority", "observation-only", "mutation_status", "no-write")
		if stale {
			ids := []jsv.Value{}
			for _, t := range tasks {
				if t.Get("stale") == true {
					ids = append(ids, t.Get("id"))
				}
			}
			output.Set("stale_tasks", ids)
		}
	case "doctor":
		if err := allow(line); err != nil {
			return 0, err
		}
		output, err = s.diagnoseTaskProject(target)
	case "stats":
		if line.truthy("--report") {
			return s.statsReport(line, out, false)
		}
		if err := allow(line); err != nil {
			return 0, err
		}
		output, err = s.readScoreStats(target)
	case "intake":
		if line.action == "apply" {
			output, err = s.runIntakeApply(line)
			break
		}
		output, err = s.runIntakePreview(line)
	case "instructions":
		output, err = s.runInstructions(line)
	case "context":
		output, err = s.runContextPrepare(line)
	case "runtime":
		output, err = s.runRuntimePlan(line)
	case "skills":
		output, err = s.runSkillsAudit(line)
	case "task":
		if line.action == "observe" {
			output, err = s.runTaskObserve(line)
			break
		}
		if a, _ := line.action.(string); contains(taskWriteActions, a) {
			output, err = s.runTaskWrite(line, a)
			break
		}
		if line.action == "evidence-check" {
			output, err = s.runEvidenceCheck(line)
			break
		}
		if line.action == "assess" {
			output, err = s.runTaskAssess(line)
			break
		}
		if err := allow(line, "--id"); err != nil {
			return 0, err
		}
		id, err := required(line, "--id")
		if err != nil {
			return 0, err
		}
		switch line.action {
		case "summary":
			output, err = s.readTaskSummary(target, id)
		case "metrics":
			output, err = s.readTaskMeasurements(target, id)
		default:
			output, err = readNativeTask(target, id)
		}
		if err != nil {
			return 0, err
		}
	}
	if err != nil {
		return 0, err
	}
	return printOutput(out, output), nil
}

// printOutput is console.log(JSON.stringify(output, null, 2)) and the exit
// code rule at the end of runCommand.
func printOutput(out *bytes.Buffer, output *jsv.Object) int {
	out.WriteString(jsv.Stringify(output) + "\n")
	return policyExit(output)
}

func policyExit(v jsv.Value) int {
	if jsv.StrictEqual(jsv.Get(v, "valid"), false) || jsv.StrictEqual(jsv.Get(v, "coverage_consistent"), false) {
		return 1
	}
	return 0
}

// statsReport is statsReport in src/workkeel-cli.mjs.
func (s *session) statsReport(line *commandLine, out *bytes.Buffer, multiSource bool) (int, error) {
	if err := allow(line, "--report", "--days", "--previous", "--cutoff", "--timezone", "--project", "--projects-file", "--strict"); err != nil {
		return 0, err
	}
	settings := reportSettings{days: 7}
	if v, ok := line.str("--days"); ok {
		settings.days = toNumber(v)
	}
	cutoff, _ := line.str("--cutoff")
	timezone, _ := line.str("--timezone")
	if cutoff == "" || timezone == "" {
		return 0, plain("Weekly report requires --cutoff and --timezone")
	}
	settings.cutoff, settings.timezone = cutoff, timezone
	if v, ok := line.str("--previous"); ok {
		settings.previous = v
	}
	var report *jsv.Object
	var err error
	if multiSource {
		if line.targetGiven {
			return 0, plain("Name every project with --project or --projects-file, not as a positional target")
		}
		roots, _ := line.options["--project"].([]string)
		roots = append([]string{}, roots...)
		if file, _ := line.str("--projects-file"); file != "" {
			listed, err := readSourceList(file)
			if err != nil {
				return 0, err
			}
			roots = append(roots, listed...)
		}
		report, err = s.readMultiSourceStatsReport(roots, settings)
	} else {
		report, err = s.readStatsReport(line.target, settings)
	}
	if err != nil {
		return 0, err
	}
	if line.json {
		out.WriteString(jsv.Stringify(report) + "\n")
	} else {
		out.WriteString(formatStatsReport(report))
	}
	if line.truthy("--strict") && strictFailure(report) {
		return 3, nil
	}
	return 0, nil
}

// runIntakeApply is the intake branch of runCommand in src/workkeel-cli.mjs
// for intake apply: the brief is read before --fingerprint is required, and
// a stale fingerprint stops before the task is created.
func (s *session) runIntakeApply(line *commandLine) (*jsv.Object, error) {
	if err := allow(line, "--request", "--fingerprint"); err != nil {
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
	fingerprint, err := required(line, "--fingerprint")
	if err != nil {
		return nil, err
	}
	preview, err := s.previewTaskIntake(line.target, input.document)
	if err != nil {
		return nil, err
	}
	if preview.Get("fingerprint") != fingerprint {
		return nil, plain("Stale intake preview; inspect a fresh preview before applying")
	}
	return s.createNativeTask(line.target, preview.Get("contract"), preview.Get("request"),
		&intakeExpectations{policyDigest: preview.Get("policy_digest").(string), authorityPins: preview.Get("pins")})
}

// runIntakePreview is the intake branch of runCommand in src/workkeel-cli.mjs
// for intake preview.
func (s *session) runIntakePreview(line *commandLine) (*jsv.Object, error) {
	if err := allow(line, "--request"); err != nil {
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
	return s.previewTaskIntake(line.target, input.document)
}

// runInstructions is the instructions branch of runCommand in
// src/workkeel-cli.mjs for preview and apply.
func (s *session) runInstructions(line *commandLine) (*jsv.Object, error) {
	if line.action == "preview" {
		if err := allow(line); err != nil {
			return nil, err
		}
		return s.previewInstructions(line.target)
	}
	if err := allow(line, "--fingerprint"); err != nil {
		return nil, err
	}
	fingerprint, err := required(line, "--fingerprint")
	if err != nil {
		return nil, err
	}
	return s.applyInstructions(line.target, fingerprint)
}

// runContextPrepare is the context prepare branch of runCommand in
// src/workkeel-cli.mjs: the task is read before the request.
func (s *session) runContextPrepare(line *commandLine) (*jsv.Object, error) {
	if err := allow(line, "--id", "--request"); err != nil {
		return nil, err
	}
	id, err := required(line, "--id")
	if err != nil {
		return nil, err
	}
	item, err := readNativeTask(line.target, id)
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
	return prepareTaskMaterial(line.target, jsv.Obj(item.Get("contract")), input.document)
}
