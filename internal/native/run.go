package native

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// removedCommands is REMOVED_COMMANDS in src/workkeel-cli.mjs: each removed
// command with the version that removed it and the next action its error
// names. workkeelMain answers them before parsing, so before any project read.
var removedCommands = map[string][2]string{
	"monitor":         {"2.0.0", "Read task state with `workkeel status` and `workkeel task show|summary|metrics`."},
	"workspace":       {"2.0.0", "Run `workkeel status` in each project. Workkeel does not read or change existing workspace state directories."},
	"workflow":        {"2.0.0", "Run each step in your agent host and record it with the task lifecycle (`workkeel task claim|handoff|review|close`). Workkeel does not read or change existing workflow records."},
	"headroom":        {"2.0.0", "Read tool output directly. Workkeel no longer compresses tool output. Execution policies do not need the `headroom` key; an old `headroom` key with mode `off` or `lossless` is still accepted and has no effect."},
	"learning":        {"3.0.0", "Use Workkeel 2.1.0 to read or change learning records. Workkeel does not read, change or delete existing .ai-org/learning records."},
	"skill-lifecycle": {"3.0.0", "Use Workkeel 2.1.0 to read or change Skill lifecycle records. Workkeel does not read, change or delete existing .ai-org/learning/skill-lifecycle records."},
	"model-policy":    {"3.0.0", "Use Workkeel 2.1.0 to read, draft, approve or preview model policies. Workkeel does not read, change or delete existing .ai-org/model-policies records."},
	"retention":       {"3.0.0", "Use Workkeel 2.1.0 to inventory, preview, archive or verify retention archives. Workkeel does not read, change or delete existing .ai-org/retention archives."},
	"dispatch":        {"3.0.0", "Use Workkeel 2.1.0 to prepare, plan, bind or show dispatch tickets. Workkeel does not read, change or delete existing .ai-org/dispatch records."},
	"usage":           {"3.0.0", "Use Workkeel 2.1.0 to bind, report or collect host usage. `workkeel task metrics` still reads existing .ai-org/host-usage records; Workkeel does not change or delete them."},
	"goal":            {"3.0.0", "Use Workkeel 2.1.0 to list, show, run or control goals and the Workkeel Loop. Workkeel starts no goal service and does not read, change or delete existing .ai-org/goals records. While a 2.x .ai-org/loop/run.json exists, task writes stop; Workkeel never changes or deletes it."},
	"autonomy":        {"3.0.0", "Use Workkeel 2.1.0 to show, run or control autonomy. Workkeel does not read, change or delete existing .ai-org/autonomy records, and it starts no autonomy service."},
}

// removedCommand is removedCommand in src/workkeel-cli.mjs.
func removedCommand(w io.Writer, command string) int {
	removed := removedCommands[command]
	_, _ = io.WriteString(w, jsv.Compact(jsv.O("schema_version", "workkeel.operation-error/v1", "code", "command-removed",
		"message", "The `workkeel "+command+"` command was removed in Workkeel "+removed[0]+".", "mutation_status", "no-write",
		"next_action", removed[1]))+"\n")
	return 1
}

var (
	taskWriteActions = []string{"new", "create", "claim", "release", "handoff", "review", "rework", "close", "cancel", "observe"}
	// taskLifecycleActions name the task commands whose failure envelope
	// points at the operation history (bin/workkeel.mjs).
	taskLifecycleActions = []string{"new", "create", "claim", "release", "handoff", "review", "rework", "close", "cancel"}
)

// Run runs args as the Node CLI would for every command workkeelMain parses:
// the read-only start, status, doctor, stats, policy show,
// task show|summary|metrics|assess|evidence-check, intake preview,
// instructions preview, context prepare, runtime plan and skills audit; the
// writes init, upgrade, policy update, instructions apply, intake apply and
// task new|create|claim|release|handoff|review|rework|close|cancel|observe in
// their flag and request-file forms; the removed commands; and the errors
// for an unknown command or action and for arguments that do not parse. It
// returns handled false, having written nothing to stdout or stderr, for
// inputs that need Node, among them a task command with any other action
// that gets past its option checks; the caller then delegates to
// bin/workkeel.mjs. A write that needs Node is detected before the task
// record or project files change; at most a deterministic saved CLI request
// under .git/workkeel is written first, which Node then reuses.
func Run(args []string, stdout, stderr io.Writer) (code int, handled bool) {
	args = decodeArgs(args)
	if len(args) == 0 {
		return 0, false
	}
	if _, ok := removedCommands[args[0]]; ok {
		return removedCommand(stderr, args[0]), true
	}
	var out, errOut bytes.Buffer
	s := &session{}
	line, err := parseCommandLine(args)
	switch {
	case err != nil && isNeedNode(err):
		return 0, false
	case err != nil:
		// Arguments that do not parse fail the same way for every command,
		// named by the raw words.
		action := jsv.Value(nil)
		if len(args) > 1 {
			action = args[1]
		}
		code = 1
		writeFailure(&errOut, s, args[0], action, err)
	case pathMissing():
		// Node finds Git without a PATH and Go does not. Nothing has run
		// yet, so the hand-off is exact whether or not the command uses Git.
		return 0, false
	default:
		written := projectWrites.Load()
		code, err = s.runCommand(line, &out)
		if err != nil && isNeedNode(err) && !isUnsupported(err) && projectWrites.Load() == written {
			// Node would match risk_paths with picomatch; an unsupported
			// pattern is an error in Go even when another input needs Node.
			if stop := s.unsupportedRiskHandOff(line); stop != nil {
				err = stop
			}
		}
		if err != nil && isNeedNode(err) && projectWrites.Load() != written {
			// Never hand a changed tree to Node: it would replay a command
			// that already wrote. Fail here, as Node fails on an error it
			// meets after a write.
			err = afterWriteFailure(err)
		}
		if err != nil {
			if isNeedNode(err) && !isUnsupported(err) {
				return 0, false
			}
			// An unsupported input is the command's error (see
			// unsupportedError); Node is not run.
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
		switch line.action {
		case "apply":
			output, err = s.runIntakeApply(line)
		case "preview":
			output, err = s.runIntakePreview(line)
		default:
			return 0, s.unknownIntakeAction(line)
		}
	case "instructions":
		output, err = s.runInstructions(line)
	case "context":
		if line.action != "prepare" {
			return 0, errUnsupportedCommand
		}
		output, err = s.runContextPrepare(line)
	case "runtime":
		if line.action != "plan" {
			return 0, errUnsupportedCommand
		}
		output, err = s.runRuntimePlan(line)
	case "skills":
		if line.action != "audit" {
			return 0, errUnsupportedCommand
		}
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
		if a, _ := line.action.(string); !contains([]string{"show", "summary", "metrics"}, a) {
			return 0, unknownTaskAction(line)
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
	default:
		return 0, errUnsupportedCommand
	}
	if err != nil {
		return 0, err
	}
	return printOutput(out, output), nil
}

// errUnsupportedCommand is the error the last branch of runCommand in
// src/workkeel-cli.mjs throws: for an unknown command, and for context,
// runtime or skills with an action other than prepare, plan or audit.
var errUnsupportedCommand = plain("Unsupported Workkeel command")

// unknownIntakeAction is the intake branch of runCommand in
// src/workkeel-cli.mjs for an action other than preview or apply: the brief
// is read before the action is refused.
func (s *session) unknownIntakeAction(line *commandLine) error {
	if err := allow(line, "--request", "--fingerprint"); err != nil {
		return err
	}
	ref, err := required(line, "--request")
	if err != nil {
		return err
	}
	if _, err := readTaskContractInput(line.target, ref); err != nil {
		return err
	}
	return plain("Intake requires preview or apply")
}

// unknownTaskAction is the task branch of runCommand in src/workkeel-cli.mjs
// for an action it does not name. Its option checks are answered here. Past
// them Node reads the task and fails in mutateNativeTask or
// runLifecycleFromFlags, in ways that depend on the task and the request, so
// those inputs go to Node; nothing has been written yet.
func unknownTaskAction(line *commandLine) error {
	if line.truthy("--request") {
		if err := allow(line, "--id", "--request"); err != nil {
			return err
		}
		return needNode("task request form with an unknown action")
	}
	if err := allow(line, "--id", "--actor", "--revision", "--base", "--claim", "--summary", "--evidence", "--judgment", "--rollback",
		"--unresolved", "--mode", "--expect", "--attempt", "--pre-claim"); err != nil {
		return err
	}
	if _, err := required(line, "--id"); err != nil {
		return err
	}
	return needNode("task lifecycle flags with an unknown action")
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
// src/workkeel-cli.mjs.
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
	if line.action != "apply" {
		return nil, plain("Instructions requires preview or apply")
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

// unsupportedRiskHandOff is the unsupported risk_paths error when the command
// would evaluate risk_paths in Node (task creation, every lifecycle operation
// but cancel, intake, start with a brief, doctor) and the project policy holds
// a pattern outside the grammar riskglob.go matches, or when the command
// would store a policy with such a pattern (init --policy, policy update;
// 9a-F1); otherwise nil, and the hand-off proceeds. A policy Go cannot read
// stays with Node.
func (s *session) unsupportedRiskHandOff(line *commandLine) error {
	if ref, ok := line.str("--policy"); ok && (line.command == "init" || line.command == "policy" && line.action == "update") {
		// Only a policy Node would store: anything else Node rejects itself.
		policy := policyInputRiskPaths(line.target, ref)
		if policy == nil || assertPolicy(policy) != nil {
			return nil
		}
		return assertSupportedRiskPaths(policy)
	}
	evaluates := false
	switch line.command {
	case "doctor":
		evaluates = true
	case "start":
		evaluates = line.truthy("--request")
	case "intake":
		evaluates = line.action == "preview" || line.action == "apply"
	case "task":
		evaluates = contains([]string{"new", "create", "claim", "release", "handoff", "review", "rework", "close"}, jsString(line.action))
	}
	if !evaluates {
		return nil
	}
	var policy jsv.Value
	if project, err := s.readTaskProject(line.target); err == nil {
		policy = project.policy
	} else {
		// The lock may hold input Go leaves to Node (such as JSON nested
		// deeper than it parses) outside the policy; read the policy alone.
		policy = lockPolicy(filepath.Join(line.target, "workkeel.lock"))
	}
	_, err := riskRules(policy)
	return err
}

// policyInputRiskPaths is the policy document init --policy or policy update
// reads from ref, or nil when Go cannot read it. A policy file nested deeper
// than Go parses is never a valid policy (the schema is strict), so Node
// rejects it on its own.
func policyInputRiskPaths(target, ref string) jsv.Value {
	input, err := readTaskContractInput(target, ref)
	if err != nil {
		return nil
	}
	return input.document
}

// lockPolicy is the "policy" member of the JSON object in the file, or nil.
// Other members are skipped without parsing, at any depth; for a repeated
// key the last one counts, as JSON.parse keeps it.
func lockPolicy(file string) jsv.Value {
	text, err := readTextFile(file)
	if err != nil {
		return nil
	}
	// A leading byte order mark is dropped, as readTaskFile drops it.
	raw := lockMember([]byte(strings.TrimPrefix(text, "\uFEFF")), "policy")
	if raw == nil {
		return nil
	}
	policy, err := parseJSON(utf8String(raw))
	if err != nil {
		return nil
	}
	return policy
}

// lockMember returns the raw text of the last top-level member key of the
// JSON object data, or nil when data is not such an object.
func lockMember(data []byte, key string) []byte {
	i := 0
	space := func() {
		for i < len(data) && (data[i] == ' ' || data[i] == '\t' || data[i] == '\n' || data[i] == '\r') {
			i++
		}
	}
	// str skips a string at i and returns its raw bytes without quotes.
	str := func() ([]byte, bool) {
		if i >= len(data) || data[i] != '"' {
			return nil, false
		}
		start := i + 1
		for i++; i < len(data); i++ {
			switch data[i] {
			case '\\':
				i++
			case '"':
				i++
				return data[start : i-1], true
			}
		}
		return nil, false
	}
	// value skips one value at i, counting brackets outside strings.
	value := func() bool {
		depth := 0
		for i < len(data) {
			switch c := data[i]; c {
			case '"':
				if _, ok := str(); !ok {
					return false
				}
				if depth == 0 {
					return true
				}
				continue
			case '{', '[':
				depth++
			case '}', ']':
				if depth == 0 {
					return true
				}
				depth--
				if depth == 0 {
					i++
					return true
				}
			case ',':
				if depth == 0 {
					return true
				}
			}
			i++
		}
		return depth == 0
	}
	space()
	if i >= len(data) || data[i] != '{' {
		return nil
	}
	i++
	var found []byte
	for {
		space()
		quoted := i
		if _, ok := str(); !ok {
			return nil
		}
		// The key as JSON.parse reads it, escapes included.
		name, err := parseJSON(utf8String(data[quoted:i]))
		if err != nil {
			return nil
		}
		space()
		if i >= len(data) || data[i] != ':' {
			return nil
		}
		i++
		space()
		start := i
		if !value() {
			return nil
		}
		if name == key {
			found = data[start:i]
		}
		space()
		if i < len(data) && data[i] == ',' {
			i++
			continue
		}
		if i < len(data) && data[i] == '}' {
			return found
		}
		return nil
	}
}
