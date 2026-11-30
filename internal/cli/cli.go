// Package cli is the Go entry for the workkeel command.
//
// The Go rewrite is a strangler. help, help advanced and version are
// answered here; the read-only commands (start, status, doctor, stats,
// policy show, task show|summary|metrics|assess|evidence-check, intake
// preview, instructions preview, context prepare, runtime plan and skills
// audit), the writes (init, upgrade, policy update, instructions apply,
// intake apply and task new|create|claim|release|handoff|review|rework|
// close|cancel|observe, in their flag and request-file forms), the removed
// commands and the errors for an unknown command or action and for arguments
// that do not parse run in package native. The few inputs package native
// leaves to Node are delegated unchanged to the Node implementation in
// bin/workkeel.mjs.
package cli

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"
	"github.com/zsz1210/workkeel/internal/native"
)

// Version is the product version. It must equal TEMPLATE_VERSION in
// src/workkeel-version.mjs; the contract tests compare both outputs.
const Version = "2.1.0"

// helpText must equal HELP in src/workkeel-cli.mjs; the contract tests
// compare both outputs byte for byte.
const helpText = `Workkeel — repository-native task coordination for coding agents

workkeel start [target]                     read-only next-step guidance
workkeel init [target] [--builder family] [--reviewer family]  defaults: claude builder, codex reviewer
workkeel task new [target] --goal text --acceptance text [--write path]
workkeel task claim|handoff|review|rework|close|cancel [target] --id task-id --actor id [--summary text] [--evidence path] [--judgment pass|fail] [--rollback text]
workkeel status [target] [--stale-after hours] | doctor [target]
workkeel upgrade [target] [--actor id]      move the project pin to this CLI
workkeel help advanced                      request-file forms and every option

Commands print JSON. A different Agent reviews; an approving Principal closes.
See docs/getting-started/workkeel.md.
`

// advancedHelpText must equal ADVANCED_HELP in src/workkeel-cli.mjs; the
// contract tests compare both outputs byte for byte.
const advancedHelpText = `Workkeel — repository-native task coordination for coding agents

Core lifecycle, every form:
workkeel start [target] [--request brief.json]
workkeel init [target] [--principal id] [--builder family] [--reviewer family] | [--policy repository-policy.json]  defaults: claude builder, codex reviewer
workkeel policy show [target] | policy update [target] --policy repository-policy.json [--actor id]
workkeel status [target] [--stale-after hours] | doctor [target]
workkeel upgrade [target] [--actor id]
workkeel task new [target] --goal text --acceptance text [--acceptance text] [--write path] [--read path] [--risk tier] [--approval path] [--skill path] [--id id] [--actor id]
workkeel task create [target] --source contract.json --request request.json
workkeel task show [target] --id task-id
workkeel task claim|release|handoff|review|rework|close|cancel [target] --id task-id [--actor id] [--summary text] [--evidence path] [--judgment pass|fail] [--revision sha] [--rollback text] [--expect version]
workkeel task claim [target] --id task-id --base sha --pre-claim   (adopt earlier commits made for this task; see docs)
workkeel task <operation> [target] --id task-id --request request.json   (integration form)
workkeel task observe [target] --id task-id --request observation.json   (writes an observation record; task state unchanged)
workkeel intake preview [target] --request brief.json
workkeel intake apply [target] --request brief.json --fingerprint sha256
workkeel instructions preview|apply [target] [--fingerprint sha256]

Read-only checks and reports:
workkeel task assess [target] --id task-id [--request assessment.json]
workkeel task evidence-check [target] --id task-id --request completion-evidence.json
workkeel task metrics|summary [target] --id task-id
workkeel stats [target]                     review scores and rework by risk tier
workkeel stats [target] --report --cutoff ISO --timezone IANA [--previous sha256] [--strict] [--json]
                                            one-pass improvement suggestions (Markdown)
workkeel stats --report --project path [--project path] [--projects-file list] --cutoff ISO --timezone IANA [--previous sha256] [--strict] [--json]
                                            one merged report over several projects
workkeel runtime plan [target] --id task-id
workkeel context prepare [target] --id task-id --request material-request.json
workkeel skills audit [target] --request skill-use.json

All task commands return JSON. Lifecycle mutation requests contain operation_id,
expected_version and actor.
A CLI with the pinned major version and not older than the pin is compatible.
Otherwise reads warn on stderr and mutations stop until workkeel upgrade.
See docs/getting-started/workkeel.md and docs/README.md.
Native host execution is the default. Runtime plans do not launch models or grant
permissions. Workkeel 2.0.0 removed monitor, workspace, workflow and headroom.
Workkeel 3.0.0 removes learning, skill-lifecycle, model-policy, retention, dispatch,
usage, goal and autonomy.
`

// Main runs the workkeel command with args (without the program name) and
// returns the process exit code.
func Main(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	command, ok := nativeCommand(args)
	if !ok {
		if code, handled := native.Run(args, stdout, stderr); handled {
			return code
		}
		return delegate(args, stdin, stdout, stderr)
	}
	if command == "help-advanced" {
		_, _ = fmt.Fprint(stdout, advancedHelpText+"\n")
		return 0
	}
	root := newRootCommand(stdout)
	root.SetArgs([]string{command})
	root.SetOut(stdout)
	root.SetErr(stderr)
	if err := root.Execute(); err != nil {
		_, _ = fmt.Fprintln(stderr, "workkeel:", err)
		return 1
	}
	return 0
}

// nativeCommand mirrors the routing at the top of workkeelMain in
// src/workkeel-cli.mjs for help, help advanced and version: it looks only at
// the first argument (and at the second for "help advanced"), and ignores the
// rest as Node does. native.Run routes the read-only commands after parsing. Routing is
// decided here rather than by cobra's own lookup, which skips leading flags
// and would send "-h version" to version instead of help.
func nativeCommand(args []string) (string, bool) {
	if len(args) == 0 {
		return "help", true
	}
	switch args[0] {
	case "help", "--help", "-h":
		if len(args) > 1 && args[1] == "advanced" {
			return "help-advanced", true
		}
		return "help", true
	case "version", "--version":
		return "version", true
	}
	return "", false
}

func newRootCommand(stdout io.Writer) *cobra.Command {
	printHelp := func() { _, _ = fmt.Fprint(stdout, helpText+"\n") }
	root := &cobra.Command{
		Use:                "workkeel",
		Short:              "Repository-native task coordination for coding agents",
		SilenceErrors:      true,
		SilenceUsage:       true,
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		CompletionOptions:  cobra.CompletionOptions{DisableDefaultCmd: true},
		Run:                func(*cobra.Command, []string) { printHelp() },
	}
	root.SetHelpFunc(func(*cobra.Command, []string) { printHelp() })
	root.SetHelpCommand(&cobra.Command{
		Use:                "help",
		Short:              "Print the command summary",
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		Run:                func(*cobra.Command, []string) { printHelp() },
	})
	root.AddCommand(&cobra.Command{
		Use:                "version",
		Short:              "Print the Workkeel version",
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		Run: func(*cobra.Command, []string) {
			_, _ = fmt.Fprintln(stdout, Version)
		},
	})
	return root
}
