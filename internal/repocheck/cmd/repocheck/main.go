// Command repocheck runs the repository checks that are not part of go test
// because they inspect the developer's working tree or outgoing history:
//
//	go run ./internal/repocheck/cmd/repocheck publication [--working|--staged|--history [FULL-OBJECT-ID...]]
//	go run ./internal/repocheck/cmd/repocheck source-checkout
//	go run ./internal/repocheck/cmd/repocheck docs
//
// publication and source-checkout print a JSON report on standard output
// (the shape scripts/check-publication.mjs and
// scripts/check-source-checkout.mjs printed) and exit 1 when it has
// failures. docs runs the documentation checks go test also runs and prints
// a text report. A check that cannot run prints its error on standard error
// and exits 1. The repository root is the nearest directory at or above the
// current directory that holds go.mod and public-files.json.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/zsz1210/workkeel/internal/cli"
	"github.com/zsz1210/workkeel/internal/native"
	"github.com/zsz1210/workkeel/internal/repocheck"
)

// usage is printed for unknown or malformed arguments.
const usage = "Usage: repocheck publication [--working|--staged|--history [full-commit-id...]] | source-checkout | docs"

// main runs the command in the current directory.
func main() {
	directory, err := os.Getwd()
	if err != nil {
		say(os.Stderr, "repocheck: "+err.Error())
		os.Exit(1)
	}
	os.Exit(run(os.Args[1:], directory, os.Stdout, os.Stderr))
}

// run runs one check for the repository that contains directory and
// returns the exit status.
func run(args []string, directory string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		say(stderr, usage)
		return 2
	}
	command, rest := args[0], args[1:]
	switch command {
	case "publication":
		return runPublication(rest, directory, stdout, stderr)
	case "source-checkout":
		if len(rest) != 0 {
			say(stderr, "Source checkout check failed: "+usage)
			return 1
		}
		root, err := repocheck.FindRoot(directory)
		if err != nil {
			say(stderr, "Source checkout check failed: "+err.Error())
			return 1
		}
		report, err := repocheck.CheckSourceCheckout(root)
		if err != nil {
			say(stderr, "Source checkout check failed: "+err.Error())
			return 1
		}
		return printReport(stdout, stderr, report, report.Passed)
	case "docs":
		if len(rest) != 0 {
			say(stderr, usage)
			return 2
		}
		return runDocs(directory, stdout, stderr)
	default:
		say(stderr, usage)
		return 2
	}
}

// runPublication runs the publication check in the mode the first argument
// names (--working when there is none).
func runPublication(args []string, directory string, stdout, stderr io.Writer) int {
	fail := func(message string) int {
		say(stderr, "Publication check failed: "+message)
		return 1
	}
	option := "--working"
	if len(args) > 0 {
		option, args = args[0], args[1:]
	}
	mode := map[string]string{"--working": "working", "--staged": "staged", "--history": "history"}[option]
	if mode == "" || mode != "history" && len(args) != 0 {
		return fail("Usage: repocheck publication [--working|--staged|--history [full-commit-id...]]")
	}
	root, err := repocheck.FindRoot(directory)
	if err != nil {
		return fail(err.Error())
	}
	report, err := repocheck.CheckPublication(root, mode, args)
	if err != nil {
		return fail(err.Error())
	}
	return printReport(stdout, stderr, report, report.Passed)
}

// runDocs runs the documentation checks and prints a text report.
func runDocs(directory string, stdout, stderr io.Writer) int {
	root, err := repocheck.FindRoot(directory)
	if err != nil {
		say(stderr, "Documentation checks failed: "+err.Error())
		return 1
	}
	links, err := repocheck.FindBrokenLinks(root)
	if err != nil {
		say(stderr, "Documentation checks failed: "+err.Error())
		return 1
	}
	failures := append(links, repocheck.CheckRepository(root, cli.Version, native.TemplateVersion)...)
	failures = append(failures, repocheck.CheckVisuals(root)...)
	if len(failures) > 0 {
		say(stderr, "Documentation checks failed:\n- "+strings.Join(failures, "\n- "))
		return 1
	}
	say(stdout, fmt.Sprintf("Documentation checks passed (%d repository Skills).", len(repocheck.RepositorySkills)))
	return 0
}

// printReport writes report as two-space indented JSON and returns 0 when
// passed, else 1.
func printReport(stdout, stderr io.Writer, report any, passed bool) int {
	encoder := json.NewEncoder(stdout)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(report); err != nil {
		say(stderr, "repocheck: "+err.Error())
		return 1
	}
	if !passed {
		return 1
	}
	return 0
}

// say writes one line; a failed write to a terminal or pipe is not
// reported, as the exit status already carries the result.
func say(w io.Writer, line string) {
	_, _ = io.WriteString(w, line+"\n")
}
