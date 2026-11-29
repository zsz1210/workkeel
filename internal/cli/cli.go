// Package cli is the Go entry for the workkeel command.
//
// Phase 1 of the Go rewrite is a strangler: help and version are answered
// natively, and every other command is delegated unchanged to the Node
// implementation in bin/workkeel.mjs.
package cli

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"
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
workkeel help advanced                      request-file forms and optional subsystems

Commands print JSON. A different Agent reviews; an approving Principal closes.
See docs/getting-started/workkeel.md.
`

// Main runs the workkeel command with args (without the program name) and
// returns the process exit code.
func Main(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	command, ok := nativeCommand(args)
	if !ok {
		return delegate(args, stdin, stdout, stderr)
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
// src/workkeel-cli.mjs: it looks only at the first argument (and at the
// second for "help advanced"), and ignores the rest as Node does. Routing is
// decided here rather than by cobra's own lookup, which skips leading flags
// and would send "-h version" to version instead of help.
func nativeCommand(args []string) (string, bool) {
	if len(args) == 0 {
		return "help", true
	}
	switch args[0] {
	case "help", "--help", "-h":
		if len(args) > 1 && args[1] == "advanced" {
			return "", false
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
