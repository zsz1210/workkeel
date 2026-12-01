package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rogpeppe/go-internal/testscript"
	"github.com/zsz1210/workkeel/internal/cli"
)

// TestMain installs the Go entry as the "workkeel" command for the scripts.
// Each script runs it as a separate process, so these are black-box tests.
func TestMain(m *testing.M) {
	testscript.Main(m, map[string]func(){
		"workkeel": func() { os.Exit(cli.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) },
		"wkhelper": func() { os.Exit(helperMain(os.Args[1:])) },
	})
}

// TestScripts runs testdata/script/*.txtar. NODE_ENTRY is this checkout's
// bin/workkeel.mjs, so scripts can compare the Go entry with direct Node.
func TestScripts(t *testing.T) {
	entry, err := filepath.Abs(filepath.Join("..", "..", "bin", "workkeel.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(entry); err != nil {
		t.Fatalf("Node entry: %v", err)
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Fatalf("the contract tests compare with Node and need node on PATH: %v", err)
	}
	scriptDir, err := filepath.Abs(filepath.Join("testdata", "script"))
	if err != nil {
		t.Fatal(err)
	}
	goldenDir, err := filepath.Abs(filepath.Join("testdata", "contract"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := contractModeFromEnv(); err != nil {
		t.Fatal(err)
	}
	testscript.Run(t, testscript.Params{
		Dir: scriptDir,
		Setup: func(env *testscript.Env) error {
			env.Setenv("NODE_ENTRY", entry)
			env.Setenv("WORKKEEL_NODE_ENTRY", entry)
			for _, name := range []string{"WORKKEEL_HELPER_CROSSCHECK", "WORKKEEL_HELPER_CROSSCHECK_LOG"} {
				if v := os.Getenv(name); v != "" {
					env.Setenv(name, v)
				}
			}
			// The contract command's golden files (contract_golden_test.go).
			return setupGolden(env, scriptDir, goldenDir)
		},
		Cmds: scriptCmds(),
		// [node-live] holds when the contract mode runs Node (check, record,
		// live), so scripts confirm their stored Node answers only then.
		Condition: func(cond string) (bool, error) {
			if cond != "node-live" {
				return false, fmt.Errorf("unknown condition %q", cond)
			}
			mode, err := contractModeFromEnv()
			return mode != modeReplay, err
		},
		// UPDATE_SCRIPTS=1 go test rewrites checked-in goldens that cmp
		// compares with, from the current output. Review the diff.
		UpdateScripts: os.Getenv("UPDATE_SCRIPTS") != "",
	})
}

// platformCmds holds script commands that only some platforms provide.
var platformCmds = map[string]func(ts *testscript.TestScript, neg bool, args []string){}

func scriptCmds() map[string]func(ts *testscript.TestScript, neg bool, args []string) {
	cmds := map[string]func(ts *testscript.TestScript, neg bool, args []string){
		"exitcode":    exitCodeCmd,
		"copy-entry":  copyEntryCmd,
		"contract":    contractCmd,
		"now-env":     nowEnvCmd,
		"stdout-env":  stdoutEnvCmd,
		"env-unquote": envUnquoteCmd,
	}
	for name, cmd := range platformCmds {
		cmds[name] = cmd
	}
	return cmds
}

// copyEntryCmd implements "copy-entry DEST": it copies the workkeel command
// binary to DEST, so a script can run it from a directory of its choosing.
func copyEntryCmd(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 1 {
		ts.Fatalf("usage: copy-entry DEST")
	}
	source, err := exec.LookPath("workkeel")
	if err != nil {
		ts.Fatalf("copy-entry: %v", err)
	}
	data, err := os.ReadFile(source)
	if err != nil {
		ts.Fatalf("copy-entry: %v", err)
	}
	dest := ts.MkAbs(args[0])
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		ts.Fatalf("copy-entry: %v", err)
	}
	if err := os.WriteFile(dest, data, 0o755); err != nil {
		ts.Fatalf("copy-entry: %v", err)
	}
}

// nowEnvCmd implements "now-env NAME DURATION": it sets NAME to the current
// time plus DURATION as an ISO-8601 UTC timestamp with milliseconds, the form
// Date.prototype.toISOString writes, for commands that need a cutoff after
// the records the script just wrote.
func nowEnvCmd(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 2 {
		ts.Fatalf("usage: now-env NAME DURATION")
	}
	d, err := time.ParseDuration(args[1])
	if err != nil {
		ts.Fatalf("now-env: %v", err)
	}
	now := time.Now().Add(d).UTC().Truncate(time.Millisecond)
	ts.Setenv(args[0], now.Format("2006-01-02T15:04:05.000Z"))
	// Contract goldens name this value instead of keeping the time.
	goldenStateOf(ts).noteNowEnv(args[0], now)
}

// stdoutEnvCmd implements "stdout-env NAME": it sets NAME to the previous
// command's stdout without surrounding white space, such as a commit ID.
func stdoutEnvCmd(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 1 {
		ts.Fatalf("usage: stdout-env NAME")
	}
	ts.Setenv(args[0], strings.TrimSpace(ts.ReadFile("stdout")))
}

// envUnquoteCmd implements "env-unquote NAME VALUE": it sets NAME to VALUE
// with each \xHH replaced by the byte HH, for values that are not UTF-8.
func envUnquoteCmd(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 2 {
		ts.Fatalf("usage: env-unquote NAME VALUE")
	}
	ts.Setenv(args[0], unquoteBytes(ts, args[1]))
}

// exitCodeCmd implements "exitcode N program [args...]": it runs the program
// like exec and fails unless it exits with exactly N.
func exitCodeCmd(ts *testscript.TestScript, neg bool, args []string) {
	if neg {
		ts.Fatalf("unsupported: ! exitcode")
	}
	if len(args) < 2 {
		ts.Fatalf("usage: exitcode N program [args...]")
	}
	want, err := strconv.Atoi(args[0])
	if err != nil {
		ts.Fatalf("exitcode: %v", err)
	}
	got := 0
	if err := ts.Exec(args[1], args[2:]...); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			ts.Fatalf("exitcode: %v", err)
		}
		got = exitErr.ExitCode()
	}
	if got != want {
		ts.Fatalf("%s exited with %d, want %d", args[1], got, want)
	}
}
