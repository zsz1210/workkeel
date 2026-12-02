package native

// The documentation command check: every `workkeel ...` example in the fenced
// code blocks of README*.md and docs/**/*.md (minus Git-ignored files) goes
// through the CLI's own argument parser (parseCommandLine), must match one
// command form of docCommandForms, and must pass the value checks the CLI
// applies to flags. docCommandForms mirrors the allow(...) lists and
// required(...) flags of this package; TestDocCommandFormsMatchAllowLists
// reads both from the Go source and fails when they differ, and
// TestDocCommandFormsRouteThroughRun runs every form through Run.
// Placeholder values such as <id>, ... or $SHA pass the value checks, because
// the example does not name a real value. The only launcher is `workkeel`; an
// example that starts the CLI with Node or npx fails the check.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// docCommandForm is one allow(...) branch of the CLI: the command, its
// actions (none when empty), the flags it accepts and those it requires.
type docCommandForm struct {
	command  string
	actions  []string
	flags    []string
	required []string
	// report marks the stats report form, whose multi-project variant takes
	// no positional target.
	report bool
}

// docForm builds a docCommandForm from a flag spec: "name!" is required
// (required(...) in the CLI), "name?" is optional.
func docForm(command string, actions []string, spec string) docCommandForm {
	f := docCommandForm{command: command, actions: actions, flags: []string{}}
	for _, flag := range strings.Fields(spec) {
		name := strings.TrimRight(flag, "!?")
		f.flags = append(f.flags, name)
		if strings.HasSuffix(flag, "!") {
			f.required = append(f.required, name)
		}
	}
	return f
}

var docLifecycleActions = []string{"claim", "release", "handoff", "review", "rework", "close", "cancel"}

// docCommandForms has one entry per allow(...) branch of run.go, runwrite.go
// and the other command files of this package.
var docCommandForms = func() []docCommandForm {
	report := docForm("stats", nil, "report! days? previous? cutoff! timezone! project? projects-file? strict?")
	report.report = true
	return []docCommandForm{
		docForm("start", nil, "request?"),
		docForm("init", nil, "policy!"),
		docForm("init", nil, "principal? builder? reviewer?"),
		// --project or --projects-file selects the multi-project report, which takes no positional target.
		report,
		docForm("stats", nil, ""),
		docForm("upgrade", nil, "actor?"),
		docForm("policy", []string{"show"}, ""),
		docForm("policy", []string{"update"}, "policy! actor?"),
		docForm("status", nil, "stale-after?"),
		docForm("doctor", nil, ""),
		docForm("intake", []string{"preview"}, "request!"),
		docForm("intake", []string{"apply"}, "request! fingerprint!"),
		docForm("task", []string{"evidence-check"}, "id! request!"),
		docForm("task", []string{"assess"}, "id! request?"),
		docForm("task", []string{"summary"}, "id!"),
		docForm("task", []string{"observe"}, "id! request!"),
		docForm("task", []string{"metrics"}, "id!"),
		docForm("task", []string{"show"}, "id!"),
		docForm("task", []string{"new", "create"}, "goal! acceptance! write? read? include? exclude? risk? id? actor? approval? skill?"),
		docForm("task", []string{"create"}, "source! request!"),
		docForm("task", docLifecycleActions, "id! request!"),
		docForm("task", []string{"create"}, "source! actor?"),
		docForm("task", docLifecycleActions, "id! actor? revision? base? claim? summary? evidence? judgment? rollback? unresolved? mode? expect? attempt? pre-claim?"),
		docForm("context", []string{"prepare"}, "id! request!"),
		docForm("runtime", []string{"plan"}, "id!"),
		docForm("skills", []string{"audit"}, "request!"),
		docForm("instructions", []string{"preview"}, ""),
		docForm("instructions", []string{"apply"}, "fingerprint!"),
	}
}()

// docRemovedLaunchers are the ways Workkeel 2.x documentation started the
// CLI. Workkeel 3 has no Node CLI and no workkeelw.mjs launcher, so an
// example that uses one fails the check.
var docRemovedLaunchers = [][]string{{"node", "./bin/workkeel.mjs"}, {"node", "bin/workkeel.mjs"}, {"node", "./workkeelw.mjs"},
	{"node", "workkeelw.mjs"}, {"./workkeelw.mjs"}}

var (
	docNpxPackage    = regexp.MustCompile(`^(?:@zsz1210/)?workkeel(?:@[\w.-]+)?$`)
	docAssignment    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	docPlaceholderRe = regexp.MustCompile(`<[^>]*>`)
	docVariable      = regexp.MustCompile(`^\$\{?[A-Za-z_][A-Za-z0-9_]*\}?$`)
	docAnglePrefix   = regexp.MustCompile(`^<[^\s<>]+>`)
	docDescriptor    = regexp.MustCompile(`^(?:\d+|&)$`)
	docPrompt        = regexp.MustCompile(`^\s*\$\s+`)
	docContinuation  = regexp.MustCompile(`(^|[^\\])\\$`)
	docLinePrefix    = regexp.MustCompile(`^((?:[ \t]*>)*)([ \t]*)`)
	docFenceClose    = regexp.MustCompile("^(`{3,}|~{3,})\\s*$")
	docFenceOpen     = regexp.MustCompile("^((?:[-*+]|\\d+[.)])[ \\t]+)?(`{3,}|~{3,})(.*)$")
	docListItem      = regexp.MustCompile(`^((?:[-*+]|\d+[.)])[ \t]+)`)
	docReadme        = regexp.MustCompile(`^README(?:\.[\w-]+)?\.md$`)
	docHelpSplit     = regexp.MustCompile(`\s{2,}|\s+\(`)
	docHelpFlag      = regexp.MustCompile(`--([a-z][a-z-]*)`)
)

// docPlaceholder reports an example value that stands for a real one:
// <name>, ..., $NAME or ${NAME}.
func docPlaceholder(value string) bool {
	return docPlaceholderRe.MatchString(value) || strings.Contains(value, "...") || docVariable.MatchString(value)
}

// docShellSegments splits one shell line into words, honouring quotes and
// backslashes, and returns the segments split at ;, &&, || and |. Shell
// redirects and their targets are dropped; <name> placeholders stay words.
func docShellSegments(line string) [][]string {
	r := []rune(line)
	at := func(i int) rune {
		if i >= 0 && i < len(r) {
			return r[i]
		}
		return 0
	}
	digitOrDash := func(c rune) bool { return c == '-' || c >= '0' && c <= '9' }
	segments := [][]string{{}}
	// literal: the current word holds a quoted or escaped character, so it
	// cannot be a file descriptor number.
	word, has, literal := "", false, false
	var quote rune
	end := func() {
		if has {
			segments[len(segments)-1] = append(segments[len(segments)-1], word)
		}
		word, has, literal = "", false, false
	}
scan:
	for i := 0; i < len(r); i++ {
		c := r[i]
		switch {
		case quote != 0:
			switch {
			case c == quote:
				quote = 0
			case c == '\\' && quote == '"' && i+1 < len(r):
				i++
				word += string(r[i])
			default:
				word += string(c)
			}
		case c == '\'' || c == '"':
			quote, has, literal = c, true, true
		case c == '\\' && i+1 < len(r):
			i++
			word += string(r[i])
			has, literal = true, true
		case jsv.IsSpace(c):
			end()
		case c == '#' && !has:
			break scan
		case c == '<' && docAnglePrefix.MatchString(string(r[i:])):
			// Documentation writes placeholders as <name>; keep them as words, not as redirects.
			text := docAnglePrefix.FindString(string(r[i:]))
			word += text
			has = true
			i += len([]rune(text)) - 1
		case c == '>' || c == '<':
			// A shell redirect (>, >>, <, 2>, &>, 2>&1) and its target never
			// reach the CLI. An unquoted file descriptor number or & before it
			// belongs to the redirect; any other word before it ends there and
			// is an argument (WK-1>/dev/null).
			if has && !literal && docDescriptor.MatchString(word) {
				word, has, literal = "", false, false
			} else {
				end()
			}
			for at(i+1) == '>' || at(i+1) == '&' || at(i+1) == '|' {
				i++
			}
			if r[i] == '&' && digitOrDash(at(i+1)) {
				for digitOrDash(at(i + 1)) {
					i++
				}
				continue
			}
			for i+1 < len(r) && jsv.IsSpace(r[i+1]) {
				i++
			}
			var quoted rune
			for i+1 < len(r) && (quoted != 0 || !jsv.IsSpace(r[i+1]) && !strings.ContainsRune(";|&<>", r[i+1])) {
				i++
				if quoted != 0 {
					if r[i] == quoted {
						quoted = 0
					}
				} else if r[i] == '\'' || r[i] == '"' {
					quoted = r[i]
				}
			}
		case c == ';' || c == '|' || c == '&' && at(i+1) == '&':
			end()
			segments = append(segments, []string{})
			if at(i+1) == c {
				i++
			}
		default:
			word += string(c)
			has = true
		}
	}
	end()
	var out [][]string
	for _, segment := range segments {
		if len(segment) > 0 {
			out = append(out, segment)
		}
	}
	return out
}

// docInvocation is one shell segment that starts Workkeel: the launcher
// words and the CLI arguments.
type docInvocation struct {
	launcher string
	args     []string
}

// docWorkkeelArgs returns the invocation of a shell segment that starts
// Workkeel, with a removed launcher kept so the check can report it, or false.
// Leading VAR=value assignments are skipped.
func docWorkkeelArgs(words []string) (docInvocation, bool) {
	i := 0
	for i < len(words) && docAssignment.MatchString(words[i]) {
		i++
	}
	rest := words[i:]
	if len(rest) > 0 && rest[0] == "workkeel" {
		return docInvocation{launcher: "workkeel", args: rest[1:]}, true
	}
	if len(rest) > 1 && rest[0] == "npx" && docNpxPackage.MatchString(rest[1]) {
		return docInvocation{launcher: rest[0] + " " + rest[1], args: rest[2:]}, true
	}
	for _, launcher := range docRemovedLaunchers {
		if len(rest) >= len(launcher) && slices.Equal(rest[:len(launcher)], launcher) {
			return docInvocation{launcher: strings.Join(launcher, " "), args: rest[len(launcher):]}, true
		}
	}
	return docInvocation{}, false
}

// docMarkdownLine is one line of a Markdown source: text is the line, or for
// fenced code the line without quote markers and indentation.
type docMarkdownLine struct {
	text  string
	code  bool
	fence bool
}

// docMarkdownLines classifies each line of a Markdown source as prose or
// fenced code, as markdownLines in scripts/check-doc-links.mjs did. Fences
// open with ``` or ~~~ and may sit inside block quotes and list items. A fence
// closes on a line with at least as many of the same character and nothing
// else, or when its container ends: a line with fewer quote markers, or a
// nonblank line indented less than a list fence.
func docMarkdownLines(markdown string) []docMarkdownLine {
	type fenceState struct {
		marker        string
		depth, indent int
	}
	var result []docMarkdownLine
	var fence *fenceState
	listContent := 0
	for _, line := range strings.Split(markdown, "\n") {
		prefix := docLinePrefix.FindStringSubmatch(line)
		depth := strings.Count(prefix[1], ">")
		indent := len(strings.ReplaceAll(prefix[2], "\t", "    "))
		inner := line[len(prefix[0]):]
		blank := strings.TrimSpace(inner) == ""
		if fence != nil && (depth < fence.depth || fence.indent != 0 && !blank && depth == fence.depth && indent < fence.indent) {
			fence = nil
		}
		if fence != nil {
			if m := docFenceClose.FindStringSubmatch(inner); m != nil && m[1][0] == fence.marker[0] && len(m[1]) >= len(fence.marker) {
				fence = nil
				result = append(result, docMarkdownLine{text: line, fence: true})
			} else {
				result = append(result, docMarkdownLine{text: inner, code: true})
			}
			continue
		}
		if open := docFenceOpen.FindStringSubmatch(inner); open != nil && (open[2][0] != '`' || !strings.Contains(open[3], "`")) {
			// A fence in a list item, or indented under one, ends with that item.
			listIndent := 0
			switch {
			case open[1] != "":
				listIndent = indent + len(open[1])
			case listContent != 0 && indent >= listContent:
				listIndent = listContent
			case indent >= 4:
				listIndent = indent
			}
			fence = &fenceState{marker: open[2], depth: depth, indent: listIndent}
			result = append(result, docMarkdownLine{text: line, fence: true})
			continue
		}
		// Remember the content indent of the current list item; unindented prose ends the list.
		if item := docListItem.FindStringSubmatch(inner); item != nil {
			listContent = indent + len(item[1])
		} else if !blank && indent == 0 {
			listContent = 0
		}
		result = append(result, docMarkdownLine{text: line})
	}
	return result
}

// docExample is one Workkeel example of a Markdown source, with its 1-based line.
type docExample struct {
	line int
	docInvocation
}

// docExtractCommands returns every Workkeel example in the fenced code blocks
// of one Markdown source. A "$ " prompt is dropped and a line ending in a
// backslash continues on the next line.
func docExtractCommands(markdown string) []docExample {
	var commands []docExample
	lines := docMarkdownLines(markdown)
	pendingText, pendingLine, pending := "", 0, false
	for n, line := range lines {
		if !line.code {
			pending = false
			continue
		}
		text := docPrompt.ReplaceAllString(line.text, "")
		if pending {
			text = pendingText + " " + strings.TrimSpace(text)
		}
		if docContinuation.MatchString(text) {
			if !pending {
				pendingLine = n + 1
			}
			pendingText, pending = text[:len(text)-1], true
			continue
		}
		start := n + 1
		if pending {
			start = pendingLine
		}
		pending = false
		for _, segment := range docShellSegments(text) {
			if invocation, ok := docWorkkeelArgs(segment); ok {
				commands = append(commands, docExample{line: start, docInvocation: invocation})
			}
		}
	}
	return commands
}

// docHelpForm is one command and action list of a help synopsis line, with
// the flags the line names.
type docHelpForm struct {
	command string
	actions []string
	flags   []string
}

// docHelpForms reads the command and action pairs, with flags, from the
// synopsis lines of `workkeel help advanced`.
func docHelpForms(helpText string) []docHelpForm {
	var forms []docHelpForm
	for _, raw := range strings.Split(helpText, "\n") {
		if !strings.HasPrefix(raw, "workkeel ") {
			continue
		}
		var previous []string
		synopsis := docHelpSplit.Split(raw, 2)[0][len("workkeel "):]
		for _, part := range strings.Split(synopsis, " | ") {
			words := strings.Fields(part)
			all := words
			if strings.HasPrefix(words[0], "[") || strings.HasPrefix(words[0], "--") {
				all = append(append([]string{}, previous...), words...)
			}
			command, second := all[0], ""
			if len(all) > 1 {
				second = all[1]
			}
			var actions []string
			if second != "" && !strings.HasPrefix(second, "[") && !strings.HasPrefix(second, "--") {
				actions = strings.Split(second, "|")
				previous = []string{command, second}
			} else {
				previous = []string{command}
			}
			var flags []string
			for _, m := range docHelpFlag.FindAllStringSubmatch(strings.Join(all, " "), -1) {
				flags = append(flags, m[1])
			}
			forms = append(forms, docHelpForm{command: command, actions: actions, flags: flags})
		}
	}
	return forms
}

// docOption returns a single-valued option of line ("true" for a boolean
// one), its multi-valued list, and whether it was given.
func docOption(line *commandLine, name string) (string, []string, bool) {
	switch v := line.options["--"+name].(type) {
	case string:
		return v, nil, true
	case []string:
		return "", v, true
	case bool:
		return "true", nil, v
	}
	return "", nil, false
}

// docGiven returns the option names of line without "--", json excluded
// (the parser keeps --json outside the options).
func docGiven(line *commandLine) []string {
	var given []string
	for _, key := range line.order {
		given = append(given, strings.TrimPrefix(key, "--"))
	}
	return given
}

// docFormProblem returns why form does not accept line, "action" when the
// action does not match, or "".
func docFormProblem(form docCommandForm, line *commandLine, given []string) string {
	action, hasAction := line.action.(string)
	if len(form.actions) > 0 && (!hasAction || !slices.Contains(form.actions, action)) || len(form.actions) == 0 && line.action != nil {
		return "action"
	}
	for _, name := range given {
		if !slices.Contains(form.flags, name) {
			return "--" + name + " is not accepted by this form"
		}
	}
	// required() in the CLI rejects an absent flag and an empty value alike.
	for _, name := range form.required {
		value, list, ok := docOption(line, name)
		if !ok || list == nil && value == "" {
			return "--" + name + " is required by this form"
		}
	}
	if form.report && line.targetGiven && (slices.Contains(given, "project") || slices.Contains(given, "projects-file")) {
		return "a multi-project report takes --project or --projects-file, not a positional target"
	}
	return ""
}

// docSummaryActions are the task operations that build a request from flags
// and need --summary.
var docSummaryActions = []string{"release", "handoff", "review", "rework", "close", "cancel"}

// docValueProblems applies the CLI's value checks to the flags of line.
func docValueProblems(line *commandLine) []string {
	var problems []string
	single := func(name string) (string, bool) { return line.str("--" + name) }
	check := func(name string, valid func(string) bool, message string) {
		values := []string{}
		if v, ok := single(name); ok {
			values = append(values, v)
		} else if list, ok := line.options["--"+name].([]string); ok {
			values = list
		}
		for _, value := range values {
			if !docPlaceholder(value) && !valid(value) {
				problems = append(problems, "--"+name+" "+jsv.QuoteString(value)+": "+message)
			}
		}
	}
	commit := revisionPattern.MatchString
	check("base", commit, "must be a full or abbreviated hexadecimal commit ID")
	check("revision", commit, "must be a full or abbreviated hexadecimal commit ID")
	check("expect", func(v string) bool { n := toNumber(v); return isSafeInteger(n) && n >= 0 }, "must be a task version")
	check("judgment", func(v string) bool { return v == "pass" || v == "fail" }, "must be pass or fail")
	check("mode", func(v string) bool { return v == "source" || v == "evidence-only" }, "must be source or evidence-only")
	check("risk", func(v string) bool { return slices.Contains(riskTiers, v) }, "must be one of "+strings.Join(riskTiers, ", "))
	check("stale-after", func(v string) bool { n := toNumber(v); return !math.IsNaN(n) && !math.IsInf(n, 0) && n > 0 }, "must be a positive number of hours")
	check("days", func(v string) bool { return toNumber(v) == 7 }, "must be 7 for the weekly report")
	check("previous", sha256Pattern.MatchString, "must be a report fingerprint (64 hexadecimal characters)")
	check("fingerprint", sha256Pattern.MatchString, "must be a preview fingerprint (64 hexadecimal characters)")
	// newReportWindow: a date parseDate reads, an explicit UTC offset and a
	// year of the time zone table.
	check("cutoff", func(v string) bool {
		at, err := parseDate(v)
		return err == nil && cutoffSuffix.MatchString(v) && cutoffYearSupport(at) == nil
	}, "needs an ISO time with an explicit UTC offset, in a year the report supports")
	check("timezone", func(v string) bool {
		unsupported, invalid := timeZoneSupport(v)
		return unsupported == nil && invalid == nil
	}, "must be an IANA time zone")
	if line.command == "task" {
		check("id", identifier96.MatchString, "is not a valid task ID")
	}
	// --request, --source and --policy name JSON files that readTaskFile
	// reads only when repositoryPath accepts the path.
	for _, name := range []string{"request", "source", "policy"} {
		check(name, func(v string) bool { return repositoryPath(v, false) }, "must be a normalized repository-relative file path")
	}
	_, hasBase := single("base")
	if line.truthy("--pre-claim") && (line.action != "claim" || !hasBase) {
		problems = append(problems, "--pre-claim applies only to task claim with an explicit --base")
	}
	// Flag-form task operations build the request from flags, so the values
	// the task store requires must be present and nonempty.
	text := func(v string) bool { return jsv.Trim(v) != "" }
	needText := func(name, message string) {
		if v, ok := single(name); !ok || !text(v) && !docPlaceholder(v) {
			problems = append(problems, message)
		}
	}
	_, hasRequest := single("request")
	_, hasSource := single("source")
	action, _ := line.action.(string)
	if line.command == "task" && !hasRequest && !hasSource {
		if slices.Contains(docSummaryActions, action) {
			needText("summary", "task "+action+" needs a nonempty --summary")
		}
		if _, ok := single("judgment"); action == "review" && !ok {
			problems = append(problems, "task review needs --judgment pass or fail")
		}
		if action == "close" {
			needText("rollback", "task close needs a nonempty --rollback")
		}
		if _, ok := single("rollback"); action == "handoff" && ok {
			needText("rollback", "task handoff --rollback must not be empty")
		}
		if action == "new" || action == "create" {
			needText("goal", "task new needs a nonempty --goal")
			list, _ := line.options["--acceptance"].([]string)
			if slices.ContainsFunc(list, func(v string) bool { return !text(v) }) {
				problems = append(problems, "task new --acceptance must not be empty")
			}
		}
	}
	return problems
}

// docActor is the actor the contract check completes drafts for.
func docActor() *jsv.Object { return jsv.O("agent_id", "builder", "principal_id", "owner") }

// docContractProblems builds the draft that `task new` builds from flags
// (draftFromFlags), completes it with completeTaskContract under the default
// policy and validates it with validateTaskContract. Placeholders become a
// neutral valid value, so only concrete example values are judged.
func docContractProblems(line *commandLine) []string {
	value := func(name, neutral string) (string, bool) {
		v, ok := line.str("--" + name)
		if ok && docPlaceholder(v) {
			return neutral, true
		}
		return v, ok
	}
	list := func(name, neutral string) ([]jsv.Value, bool) {
		items, ok := line.options["--"+name].([]string)
		if !ok {
			return nil, false
		}
		out := []jsv.Value{}
		for _, item := range items {
			if docPlaceholder(item) {
				item = neutral
			}
			out = append(out, item)
		}
		return out, true
	}
	id, ok := value("id", "WK-0001")
	if !ok {
		id = "WK-0001"
	}
	goal, _ := value("goal", "Goal")
	include, ok := list("include", "scope")
	if !ok {
		include = jsv.A(goal)
	}
	exclude, ok := list("exclude", "scope")
	if !ok {
		exclude = []jsv.Value{}
	}
	criteria, _ := list("acceptance", "Criterion")
	draft := jsv.O("id", id, "goal", goal, "scope", jsv.O("include", include, "exclude", exclude), "acceptance", jsv.O("criteria", criteria))
	write, hasWrite := list("write", "docs")
	read, hasRead := list("read", "docs")
	if hasWrite || hasRead {
		env := jsv.NewObject()
		if hasWrite {
			env.Set("write_paths", write)
		}
		if hasRead {
			env.Set("read_paths", read)
		}
		draft.Set("environment", env)
	}
	if risk, ok := value("risk", "low"); ok {
		draft.Set("verification", jsv.O("risk_tier", risk))
	}
	if skills, ok := list("skill", ".agents/skills/example/SKILL.md"); ok {
		draft.Set("skills", skills)
	}
	if approval, ok := value("approval", "docs/approval.md"); ok {
		draft.Set("authorization", jsv.O("approved_by", "owner", "approval_ref", approval, "operations", jsv.A("read", "write"), "expires_at", nil))
	}
	policy, err := defaultPolicy(jsv.Undefined, jsv.Undefined, jsv.Undefined)
	if err != nil {
		return []string{"task contract: " + errorMessage(err)}
	}
	contract, err := completeTaskContract(draft, policy, docActor())
	if err != nil {
		return []string{"task contract: " + errorMessage(err)}
	}
	result, err := validateTaskContract(contract, float64(time.Now().UnixMilli()), true)
	if err != nil {
		return []string{"task contract: " + errorMessage(err)}
	}
	var problems []string
	for _, e := range result.errors {
		problems = append(problems, "task contract: "+e)
	}
	return problems
}

// docValidateCommand returns the problems with one example's arguments; an
// empty list means the CLI would accept its form and values.
func docValidateCommand(args []string, forms []docCommandForm) []string {
	if len(args) == 0 || slices.Contains([]string{"help", "--help", "-h"}, args[0]) {
		if len(args) > 2 || len(args) == 2 && args[1] != "advanced" {
			return []string{"help takes no argument but advanced"}
		}
		return nil
	}
	if args[0] == "version" || args[0] == "--version" {
		if len(args) > 1 {
			return []string{"version takes no argument"}
		}
		return nil
	}
	if removed, ok := removedCommands[args[0]]; ok {
		return []string{args[0] + " was removed in Workkeel " + removed[0]}
	}
	line, err := parseCommandLine(args)
	if err != nil {
		return []string{errorMessage(err)}
	}
	given := docGiven(line)
	type result struct {
		form    docCommandForm
		problem string
	}
	var results []result
	for _, form := range forms {
		if form.command == line.command {
			results = append(results, result{form, docFormProblem(form, line, given)})
		}
	}
	if len(results) == 0 {
		return []string{"unknown command " + line.command}
	}
	if !slices.ContainsFunc(results, func(r result) bool { return r.problem == "" }) {
		// Report the problem of the form that accepts the most of the given flags.
		var specific []result
		for _, r := range results {
			if r.problem != "action" {
				specific = append(specific, r)
			}
		}
		if len(specific) == 0 {
			action := "(none)"
			if a, ok := line.action.(string); ok {
				action = a
			}
			return []string{"unknown action " + action + " for " + line.command}
		}
		covered := func(r result) int {
			n := 0
			for _, name := range given {
				if slices.Contains(r.form.flags, name) {
					n++
				}
			}
			return n
		}
		sort.SliceStable(specific, func(i, j int) bool { return covered(specific[i]) > covered(specific[j]) })
		return []string{specific[0].problem}
	}
	problems := docValueProblems(line)
	_, hasSource := line.str("--source")
	if len(problems) == 0 && line.command == "task" && (line.action == "new" || line.action == "create") && !hasSource {
		problems = append(problems, docContractProblems(line)...)
	}
	return problems
}

// docExampleProblems is docValidateCommand plus the launcher check: an
// example that starts the CLI with anything but `workkeel` fails.
func docExampleProblems(example docInvocation, forms []docCommandForm) []string {
	var problems []string
	if example.launcher != "workkeel" {
		problems = append(problems, "the launcher `"+example.launcher+"` was removed; Workkeel 3 has no Node CLI, start it with `workkeel`")
	}
	return append(problems, docValidateCommand(example.args, forms)...)
}

// docRepositoryRoot is the repository root, two levels above this package.
func docRepositoryRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// docGitIgnored returns the files Git ignores in directory. Outside a Git
// repository nothing is treated as ignored.
func docGitIgnored(directory string, files []string) map[string]bool {
	ignored := map[string]bool{}
	if len(files) == 0 {
		return ignored
	}
	cmd := exec.Command("git", "-C", directory, "check-ignore", "--stdin", "-z")
	cmd.Stdin = strings.NewReader(strings.Join(files, "\x00"))
	out, err := cmd.Output()
	if err != nil {
		return ignored
	}
	for _, file := range strings.Split(string(out), "\x00") {
		if file != "" {
			ignored[file] = true
		}
	}
	return ignored
}

// docDocumentationFiles returns the files whose code blocks hold user-facing
// examples: README*.md at the root and docs/**/*.md (regular files, symlinks
// skipped), minus Git-ignored files, sorted.
func docDocumentationFiles(t *testing.T, root string) []string {
	t.Helper()
	var candidates []string
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Type().IsRegular() && docReadme.MatchString(entry.Name()) {
			candidates = append(candidates, entry.Name())
		}
	}
	docs := filepath.Join(root, "docs")
	if _, err := os.Stat(docs); err == nil {
		err = filepath.WalkDir(docs, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Type().IsRegular() && strings.HasSuffix(d.Name(), ".md") {
				rel, err := filepath.Rel(root, path)
				if err != nil {
					return err
				}
				candidates = append(candidates, filepath.ToSlash(rel))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	ignored := docGitIgnored(root, candidates)
	var files []string
	for _, file := range candidates {
		if !ignored[file] {
			files = append(files, file)
		}
	}
	sort.Strings(files)
	return files
}

// docFindInvalidCommands returns the number of examples under root and every
// invalid one, as "file:line: launcher args: problem".
func docFindInvalidCommands(t *testing.T, root string, forms []docCommandForm) (int, []string) {
	t.Helper()
	count := 0
	var failures []string
	for _, file := range docDocumentationFiles(t, root) {
		data, err := os.ReadFile(filepath.Join(root, file))
		if err != nil {
			t.Fatal(err)
		}
		for _, example := range docExtractCommands(string(data)) {
			count++
			for _, problem := range docExampleProblems(example.docInvocation, forms) {
				failures = append(failures, file+":"+strconv.Itoa(example.line)+": "+strings.Join(append([]string{example.launcher}, example.args...), " ")+": "+problem)
			}
		}
	}
	return count, failures
}

func TestDocCommandsInReadmeAndDocsPassTheParserAndValidators(t *testing.T) {
	count, failures := docFindInvalidCommands(t, docRepositoryRoot(t), docCommandForms)
	if len(failures) > 0 {
		t.Errorf("documentation command checks failed:\n- %s", strings.Join(failures, "\n- "))
	}
	if count < 45 {
		t.Errorf("only %d examples found", count)
	}
}

func TestDocCommandExtraction(t *testing.T) {
	markdown := strings.Join([]string{
		"workkeel status --bogus outside a fence",
		"```sh",
		"$ workkeel status .",
		"workkeel stats --report --project ../a \\",
		"  --cutoff 2026-10-19T00:00:00Z --timezone UTC",
		"WORKKEEL_CLI_PATH=/x node ./workkeelw.mjs doctor . && npx @zsz1210/workkeel@1.1.0 task show . --id WK-1 # comment",
		"echo workkeel task new",
		"```",
		"~~~",
		"node ./bin/workkeel.mjs task review --id WK-1 --summary 'a b' --judgment pass",
		"~~~",
		"1. In a list:",
		"",
		"    ```sh",
		"    workkeel doctor .",
		"    ```",
		"> ~~~sh",
		"> workkeel status .",
		"> ~~~",
	}, "\n")
	want := []docExample{
		{3, docInvocation{"workkeel", []string{"status", "."}}},
		{4, docInvocation{"workkeel", []string{"stats", "--report", "--project", "../a", "--cutoff", "2026-10-19T00:00:00Z", "--timezone", "UTC"}}},
		{6, docInvocation{"node ./workkeelw.mjs", []string{"doctor", "."}}},
		{6, docInvocation{"npx @zsz1210/workkeel@1.1.0", []string{"task", "show", ".", "--id", "WK-1"}}},
		{10, docInvocation{"node ./bin/workkeel.mjs", []string{"task", "review", "--id", "WK-1", "--summary", "a b", "--judgment", "pass"}}},
		{15, docInvocation{"workkeel", []string{"doctor", "."}}},
		{18, docInvocation{"workkeel", []string{"status", "."}}},
	}
	got := docExtractCommands(markdown)
	if len(got) != len(want) {
		t.Fatalf("got %d examples %v, want %v", len(got), got, want)
	}
	for i := range want {
		if got[i].line != want[i].line || got[i].launcher != want[i].launcher || !slices.Equal(got[i].args, want[i].args) {
			t.Errorf("example %d: got %v, want %v", i, got[i], want[i])
		}
	}
	if _, ok := docWorkkeelArgs([]string{"npx", "left-pad", "status"}); ok {
		t.Error("npx left-pad was read as Workkeel")
	}
	for _, tc := range []struct {
		line string
		want [][]string
	}{
		{`a "b c" 'd\e' f\ g | h; i`, [][]string{{"a", "b c", `d\e`, "f g"}, {"h"}, {"i"}}},
		// Shell redirects and their targets never reach the CLI; <name> placeholders stay words.
		{"workkeel status . > status.json", [][]string{{"workkeel", "status", "."}}},
		{"workkeel status . 2>/dev/null", [][]string{{"workkeel", "status", "."}}},
		{"workkeel status . >>out 2>&1", [][]string{{"workkeel", "status", "."}}},
		{"workkeel status . &> 'a b'", [][]string{{"workkeel", "status", "."}}},
		{"workkeel task show --id <task-id> < in.json | jq .", [][]string{{"workkeel", "task", "show", "--id", "<task-id>"}, {"jq", "."}}},
		{`workkeel task new --goal ">" --acceptance a`, [][]string{{"workkeel", "task", "new", "--goal", ">", "--acceptance", "a"}}},
		// A redirect right after a word ends that word; the word is still an argument.
		{"workkeel task show --id WK-1>/dev/null", [][]string{{"workkeel", "task", "show", "--id", "WK-1"}}},
		{"workkeel task claim --id WK-1 --base deadbeef>claim.json", [][]string{{"workkeel", "task", "claim", "--id", "WK-1", "--base", "deadbeef"}}},
		{"workkeel status .>out 2>&1", [][]string{{"workkeel", "status", "."}}},
		{"workkeel task show --id WK-1<in.json", [][]string{{"workkeel", "task", "show", "--id", "WK-1"}}},
		// Quoted or escaped operators are literal text, and a quoted number is an argument, not a file descriptor.
		{`workkeel task new --goal a\>b --acceptance 'c>d'`, [][]string{{"workkeel", "task", "new", "--goal", "a>b", "--acceptance", "c>d"}}},
		{`workkeel task new --goal "2">x --acceptance y`, [][]string{{"workkeel", "task", "new", "--goal", "2", "--acceptance", "y"}}},
	} {
		got := docShellSegments(tc.line)
		if !slices.EqualFunc(got, tc.want, func(a, b []string) bool { return slices.Equal(a, b) }) {
			t.Errorf("%s: got %q, want %q", tc.line, got, tc.want)
		}
	}
	if problems := docValidateCommand(docShellSegments("workkeel task show --id WK-1>/dev/null")[0][1:], docCommandForms); len(problems) > 0 {
		t.Errorf("redirected example: %v", problems)
	}
}

func TestDocCommandInvalidExamplesAreFlagged(t *testing.T) {
	for _, tc := range []struct{ command, want string }{
		{"frobnicate .", "unknown command frobnicate"},
		{"task frob --id WK-1", "unknown action frob for task"},
		{"task show --id WK-1 --bogus x", "Unknown, repeated or incomplete Workkeel option"},
		{"task show --id WK-1 --id WK-2", "--id is repeated"},
		{"status . extra", "Unexpected argument: extra"},
		{"task show . --id WK-1 --summary x", "--summary is not accepted by this form"},
		{"task new --goal g", "--acceptance is required by this form"},
		{"task claim --id WK-1 --base main", `--base "main": must be a full or abbreviated hexadecimal commit ID`},
		{"task close --id WK-1 --summary s --revision HEAD", `--revision "HEAD": must be a full or abbreviated hexadecimal commit ID`},
		{"task review --id WK-1 --summary s --judgment maybe", `--judgment "maybe": must be pass or fail`},
		{"task new --goal g --acceptance a --risk huge", `--risk "huge": must be one of low, standard, high, critical`},
		{"task claim --id WK-1 --expect 1.5", `--expect "1.5": must be a task version`},
		{"task handoff --id WK-1", "task handoff needs a nonempty --summary"},
		{"task cancel --id WK-1 --summary  ", "task cancel needs a nonempty --summary"},
		{"task review --id WK-1 --summary reviewed", "task review needs --judgment pass or fail"},
		{"task close --id WK-1 --summary accepted", "task close needs a nonempty --rollback"},
		{"task handoff --id WK-1 --summary s --rollback=", "task handoff --rollback must not be empty"},
		{"task new --goal= --acceptance ok", "--goal is required by this form"},
		{"task new --goal g --acceptance=", "task new --acceptance must not be empty"},
		{"intake preview --request=", "--request is required by this form"},
		{"task summary --id=", "--id is required by this form"},
		{"task new --goal g --acceptance a --write ../outside", "task contract: /environment/write_paths must contain normalized repository-relative roots"},
		{"task new --goal g --acceptance a --write src/**", "task contract: /environment/write_paths must contain normalized repository-relative roots"},
		{"task new --goal g --acceptance a --read /etc", "task contract: /environment/read_paths"},
		{"task new --goal g --acceptance a --approval ../x.md", "task contract: /authorization/approval_ref"},
		{"task handoff --id WK-1 --summary s --pre-claim", "--pre-claim applies only to task claim with an explicit --base"},
		{"task show --id ../x", "is not a valid task ID"},
		{"status --stale-after soon", `--stale-after "soon": must be a positive number of hours`},
		{"status --stale-after 0", "must be a positive number of hours"},
		{"stats --report --cutoff 2026-10-19T00:00:00Z --timezone UTC --previous abc", `--previous "abc": must be a report fingerprint`},
		{"stats --report --cutoff 2026-10-19T00:00:00Z --timezone UTC --days 3", `--days "3": must be 7`},
		{"task rework --id WK-1 --summary s --mode fresh", `--mode "fresh": must be source or evidence-only`},
		{"intake apply --request b.json --fingerprint abc", `--fingerprint "abc": must be a preview fingerprint`},
		{"instructions preview --fingerprint <f>", "--fingerprint is not accepted by this form"},
		{"doctor --request r.json", "--request is not accepted by this form"},
		{"task create --source c.json --goal g", "is not accepted by this form"},
		{"stats --report --cutoff 2026-10-19 --timezone UTC", "needs an ISO time with an explicit UTC offset"},
		{"stats --report --cutoff 2026-10-19T00:00:00Z --timezone Mars/Base", "must be an IANA time zone"},
		// Workkeel 3 rejects a UTC offset as --timezone and a cutoff outside the
		// years of its time zone table (user decision D6).
		{"stats --report --cutoff 2026-10-19T00:00:00Z --timezone +09:00", "must be an IANA time zone"},
		{"stats --report --cutoff 2100-01-01T00:00:00Z --timezone UTC", "in a year the report supports"},
		{"stats . --report --project ../a --cutoff 2026-10-19T00:00:00Z --timezone UTC", "a multi-project report takes --project or --projects-file, not a positional target"},
		{"stats --project ../a", "--report is required by this form"},
		{"monitor .", "monitor was removed in Workkeel 2.0.0"},
		{"workspace serve", "workspace was removed in Workkeel 2.0.0"},
		{"workflow plan --request w.json", "workflow was removed in Workkeel 2.0.0"},
		{"headroom view --request v.json", "headroom was removed in Workkeel 2.0.0"},
		{"learning list .", "learning was removed in Workkeel 3.0.0"},
		{"skill-lifecycle activate --request r.json", "skill-lifecycle was removed in Workkeel 3.0.0"},
		{"model-policy show --id p", "model-policy was removed in Workkeel 3.0.0"},
		{"model-policy draft --request p.json", "model-policy was removed in Workkeel 3.0.0"},
		{"retention inventory --request r.json", "retention was removed in Workkeel 3.0.0"},
		{"dispatch plan --request d.json", "dispatch was removed in Workkeel 3.0.0"},
		{"usage report .", "usage was removed in Workkeel 3.0.0"},
		{"goal serve --id g", "goal was removed in Workkeel 3.0.0"},
		{"goal create --request g.json", "goal was removed in Workkeel 3.0.0"},
		{"autonomy serve", "autonomy was removed in Workkeel 3.0.0"},
		{"autonomy show", "autonomy was removed in Workkeel 3.0.0"},
		{"intake preview --request ./brief.json", `--request "./brief.json": must be a normalized repository-relative file path`},
		{"task create --source /tmp/contract.json", `--source "/tmp/contract.json": must be a normalized repository-relative file path`},
		{"init --policy ../policy.json", `--policy "../policy.json": must be a normalized repository-relative file path`},
		{"task claim --id WK-1 --request a/../claim.json", `--request "a/../claim.json": must be a normalized repository-relative file path`},
		{"intake preview --request docs/*.json", `--request "docs/*.json": must be a normalized repository-relative file path`},
		{"task assess --id WK-1 --request C:/a.json", `--request "C:/a.json": must be a normalized repository-relative file path`},
		{"help extra", "help takes no argument but advanced"},
		{"version extra", "version takes no argument"},
	} {
		problems := docValidateCommand(strings.Split(tc.command, " "), docCommandForms)
		if !slices.ContainsFunc(problems, func(p string) bool { return strings.Contains(p, tc.want) }) {
			t.Errorf("%s: %q, want a problem containing %q", tc.command, problems, tc.want)
		}
	}
	// Every launcher but `workkeel` fails, even with valid arguments.
	for _, line := range []string{"node ./bin/workkeel.mjs status .", "node bin/workkeel.mjs status .", "node ./workkeelw.mjs status .",
		"node workkeelw.mjs status .", "./workkeelw.mjs status .", "npx workkeel status .", "npx @zsz1210/workkeel@2.1.0 status ."} {
		invocation, ok := docWorkkeelArgs(docShellSegments(line)[0])
		problems := docExampleProblems(invocation, docCommandForms)
		if !ok || len(problems) != 1 || !strings.Contains(problems[0], "was removed; Workkeel 3 has no Node CLI") {
			t.Errorf("%s: %v %q", line, ok, problems)
		}
	}
}

func TestDocCommandValidExamplesPass(t *testing.T) {
	for _, command := range []string{
		"help", "help advanced", "version", "init .", "status . --stale-after 24", "doctor .",
		"task claim --id WK-1 --base 531f9fd5 --pre-claim", "task claim --id WK-1 --base <sha>", "task rework --id WK-1 --summary s --mode evidence-only",
		"task new --goal g --acceptance a --include src --exclude test",
		"task create --source c.json --actor builder", "task create --goal g --acceptance a", "intake apply --request b.json --fingerprint <fingerprint>",
		"stats --report --cutoff 2026-10-19T00:00:00Z --timezone UTC --days 7 --previous " + strings.Repeat("a", 64),
		"task new --goal g --acceptance a --write src/app --read . --risk standard --approval docs/approval.md --id WK-cart",
		"task new --goal <goal> --acceptance <criterion> --write <path>",
		"task claim . --id WK-1 --request claim.json", "task review . --id WK-1 --request review.json", "task close --id WK-1 --summary s --rollback <plan>",
		"task handoff --id WK-1 --summary s --unresolved x --claim c --revision $SHA",
		"stats --report --projects-file list.txt --cutoff ... --timezone ...",
		"stats --report --project a --projects-file b --cutoff 2026-10-19T00:00:00+09:00 --timezone Asia/Tokyo --strict --json",
		"task new --goal g --acceptance a --acceptance b --write docs --risk low --actor builder",
		"task new --goal g --acceptance a --skill .agents/skills/intake/SKILL.md --skill <skill-path>",
		"init --policy policy/repository-policy.json", "task create --source <contract.json> --request $REQUEST", "intake preview --request .workkeel/request.json",
	} {
		if problems := docValidateCommand(strings.Split(command, " "), docCommandForms); len(problems) > 0 {
			t.Errorf("%s: %q", command, problems)
		}
	}
	for _, value := range []string{"<id>", "...", "${SHA}", "$SHA"} {
		if !docPlaceholder(value) {
			t.Errorf("%q is not a placeholder", value)
		}
	}
	if docPlaceholder("main") {
		t.Error(`"main" is a placeholder`)
	}
}

// docSourceLists reads the non-test Go files of this package and returns the
// flag lists of every allow(...) call and the flags of every required(...)
// call, as flag names without "--". A list passed as `keys...` is resolved
// from the []string literals assigned to that variable in the same function.
func docSourceLists(t *testing.T) (allowLists map[string]bool, requiredFlags map[string]bool) {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	allowLists, requiredFlags = map[string]bool{}, map[string]bool{}
	fset := token.NewFileSet()
	literals := func(where string, exprs []ast.Expr) []string {
		var out []string
		for _, e := range exprs {
			lit, ok := e.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				t.Fatalf("%s: an argument is not a string literal; extend docSourceLists", where)
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil || !strings.HasPrefix(s, "--") {
				t.Fatalf("%s: %s is not a flag name", where, lit.Value)
			}
			out = append(out, strings.TrimPrefix(s, "--"))
		}
		sort.Strings(out)
		return out
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range parsed.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			// The []string literals assigned to each variable of this function.
			assigned := map[string][][]ast.Expr{}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if assign, ok := n.(*ast.AssignStmt); ok && len(assign.Lhs) == len(assign.Rhs) {
					for i, lhs := range assign.Lhs {
						ident, ok := lhs.(*ast.Ident)
						lit, isLit := assign.Rhs[i].(*ast.CompositeLit)
						if ok && isLit {
							assigned[ident.Name] = append(assigned[ident.Name], lit.Elts)
						}
					}
				}
				return true
			})
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				name, ok := call.Fun.(*ast.Ident)
				if !ok || len(call.Args) == 0 {
					return true
				}
				where := fset.Position(call.Pos()).String()
				switch name.Name {
				case "allow":
					if call.Ellipsis.IsValid() {
						ident, ok := call.Args[len(call.Args)-1].(*ast.Ident)
						if !ok || len(call.Args) != 2 || len(assigned[ident.Name]) == 0 {
							t.Fatalf("%s: allow(..., keys...) with keys not assigned from []string literals; extend docSourceLists", where)
						}
						for _, elts := range assigned[ident.Name] {
							allowLists[strings.Join(literals(where, elts), " ")] = true
						}
					} else {
						allowLists[strings.Join(literals(where, call.Args[1:]), " ")] = true
					}
				case "required":
					if len(call.Args) != 2 {
						t.Fatalf("%s: required takes the command line and one flag", where)
					}
					requiredFlags[literals(where, call.Args[1:])[0]] = true
				}
				return true
			})
		}
	}
	return allowLists, requiredFlags
}

// The forms use exactly the flag lists of the CLI's allow(...) calls, and
// every flag the CLI passes to required(...) is required by some form. A CLI
// change without a form change fails here.
func TestDocCommandFormsMatchAllowLists(t *testing.T) {
	source, sourceRequired := docSourceLists(t)
	if len(source) < 15 {
		t.Fatalf("only %d allow lists found", len(source))
	}
	table, tableRequired := map[string]bool{}, map[string]bool{}
	for _, form := range docCommandForms {
		flags := slices.Clone(form.flags)
		sort.Strings(flags)
		table[strings.Join(flags, " ")] = true
		for _, name := range form.required {
			tableRequired[name] = true
		}
		for _, flag := range form.flags {
			if optionType(flag) == "" {
				t.Errorf("form %s %v: --%s is not an option of parseCommandLine", form.command, form.actions, flag)
			}
		}
	}
	for list := range table {
		if !source[list] {
			t.Errorf("form flag list %q is not an allow(...) list of the CLI", list)
		}
	}
	for list := range source {
		if !table[list] {
			t.Errorf("CLI allow(...) list %q has no form", list)
		}
	}
	for flag := range sourceRequired {
		if !tableRequired[flag] {
			t.Errorf("the CLI calls required(line, \"--%s\"), but no form requires --%s", flag, flag)
		}
	}
}

// docAdvancedHelp reads advancedHelpText from internal/cli/cli.go. That
// package imports this one, so the test reads the constant from the source.
func docAdvancedHelp(t *testing.T) string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "cli", "cli.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			value := spec.(*ast.ValueSpec)
			for i, name := range value.Names {
				if name.Name != "advancedHelpText" {
					continue
				}
				lit, ok := value.Values[i].(*ast.BasicLit)
				if !ok {
					t.Fatal("advancedHelpText is not a string literal")
				}
				text, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				return text
			}
		}
	}
	t.Fatal("advancedHelpText not found in internal/cli/cli.go")
	return ""
}

func TestDocCommandFormsCoverAdvancedHelp(t *testing.T) {
	var forms []docHelpForm
	for _, form := range docHelpForms(docAdvancedHelp(t)) {
		if !slices.Contains(form.actions, "<operation>") {
			forms = append(forms, form)
		}
	}
	if len(forms) < 25 {
		t.Fatalf("only %d help forms found", len(forms))
	}
	for _, entry := range forms {
		actions := []any{nil}
		if len(entry.actions) > 0 {
			actions = nil
			for _, a := range entry.actions {
				actions = append(actions, a)
			}
		}
		for _, action := range actions {
			var matching []docCommandForm
			for _, form := range docCommandForms {
				if form.command == entry.command && (action == nil && len(form.actions) == 0 || action != nil && slices.Contains(form.actions, action.(string))) {
					matching = append(matching, form)
				}
			}
			if len(matching) == 0 {
				t.Errorf("help names %s %v, which has no form", entry.command, action)
				continue
			}
			for _, flag := range entry.flags {
				// The help joins preview|apply under one [--fingerprint]; the CLI allows it for apply only.
				if entry.command == "instructions" && action == "preview" && flag == "fingerprint" || flag == "json" {
					continue
				}
				if !slices.ContainsFunc(matching, func(form docCommandForm) bool { return slices.Contains(form.flags, flag) }) {
					t.Errorf("help names %s %v --%s, which no form accepts", entry.command, action, flag)
				}
			}
		}
	}
}

// Every form, run through Run in an initialized project, gets past the
// CLI's allow(...) check with all of its flags, and fails it with one flag
// outside its list. This ties each form's command and action to the allow
// list of the branch the CLI routes them to.
func TestDocCommandFormsRouteThroughRun(t *testing.T) {
	dir := runProject(t)
	const unsupported = "Option is not supported by this command"
	for _, form := range docCommandForms {
		actions := form.actions
		if len(actions) == 0 {
			actions = []string{""}
		}
		// A flag outside the list that does not change the CLI's routing.
		outside := "claim"
		if slices.Contains(form.flags, outside) {
			outside = "goal"
		}
		for _, action := range actions {
			base := []string{form.command}
			if action != "" {
				base = append(base, action)
			}
			base = append(base, dir)
			all := slices.Clone(base)
			for _, flag := range form.flags {
				all = append(all, "--"+flag)
				if optionType(flag) == "string" {
					all = append(all, "x")
				}
			}
			name := strings.Join(append([]string{form.command, action}, form.flags...), " ")
			if _, _, errOut := runNative(t, all...); strings.Contains(errOut, unsupported) {
				t.Errorf("%s: the CLI rejects a flag of the form: %s", name, errOut)
			}
			extra := append(slices.Clone(all), "--"+outside, "x")
			if _, _, errOut := runNative(t, extra...); envelopeMessage(t, errOut) != unsupported {
				t.Errorf("%s --%s: %s, want %q", name, outside, errOut, unsupported)
			}
		}
	}
}

func TestDocCommandFixtureDocumentFailsWithFileAndLine(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "docs", "guide"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"README.ja.md":      "```sh\nworkkeel task claim --id WK-1 --base HEAD\n```\n",
		"docs/guide/a.md":   "text\n\n```sh\nworkkeel status .\n```\n",
		"docs/guide/b.md":   "```sh\nnode ./workkeelw.mjs status .\n```\n",
		"NOTES.md":          "```sh\nworkkeel frob\n```\n",
		"docs/guide/c.json": "```sh\nworkkeel frob\n```\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	count, failures := docFindInvalidCommands(t, dir, docCommandForms)
	want := []string{
		`README.ja.md:2: workkeel task claim --id WK-1 --base HEAD: --base "HEAD": must be a full or abbreviated hexadecimal commit ID`,
		"docs/guide/b.md:2: node ./workkeelw.mjs status .: the launcher `node ./workkeelw.mjs` was removed; Workkeel 3 has no Node CLI, start it with `workkeel`",
	}
	if count != 3 || !slices.Equal(failures, want) {
		t.Fatalf("count %d failures %q, want 3 and %q", count, failures, want)
	}
}

// docInputPathValid is the path rule readTaskFile applies to --request,
// --source and --policy before it reads any file.
func docInputPathValid(value string) bool { return repositoryPath(value, false) }

// The input path check gives the same answer as the CLI's own input reader.
// With a root that does not exist, an accepted path fails at realpath
// (ENOENT), so no named file is read.
func TestDocCommandInputPathCheckMatchesReadTaskFile(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	const pathError = "Contract input must be a normalized repository-relative file path"
	for _, value := range []string{"request.json", "a/b.json", "~/x.json", ".workkeel/r.json", "a b.json", "./r.json", "/tmp/c.json", "../p.json", "a/../b.json",
		"a//b.json", "a/", ".", "", " r.json", "docs/*.json", `a\b.json`, "C:/a.json", "a:b.json", "x[1].json", "{a}.json"} {
		_, err := readTaskFile(missing, value, false)
		if err == nil {
			t.Fatalf("%q: read a file under a missing root", value)
		}
		rejected := errorMessage(err) == pathError
		if !rejected && !os.IsNotExist(err) && !strings.Contains(errorMessage(err), "ENOENT") {
			t.Errorf("%q: %v", value, err)
		}
		if docInputPathValid(value) == rejected {
			t.Errorf("%q: check says %v, readTaskFile rejected %v", value, docInputPathValid(value), rejected)
		}
	}
}
