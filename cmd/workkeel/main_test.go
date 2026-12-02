package main

import (
	"errors"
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

// TestScripts runs testdata/script/*.txtar. The contract command compares
// each step with its golden (contract_test.go); no Node runs.
func TestScripts(t *testing.T) {
	scriptDir, err := filepath.Abs(filepath.Join("testdata", "script"))
	if err != nil {
		t.Fatal(err)
	}
	goldenDir, err := filepath.Abs(filepath.Join("testdata", "contract"))
	if err != nil {
		t.Fatal(err)
	}
	testscript.Run(t, testscript.Params{
		Dir: scriptDir,
		Setup: func(env *testscript.Env) error {
			// The contract command's golden files (contract_golden_test.go).
			return setupGolden(env, scriptDir, goldenDir)
		},
		Cmds: scriptCmds(),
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
		"contract":    contractCmd,
		"now-env":     nowEnvCmd,
		"stdout-env":  stdoutEnvCmd,
		"env-unquote": envUnquoteCmd,
		"setup-2x":    setup2xCmd,
	}
	for name, cmd := range platformCmds {
		cmds[name] = cmd
	}
	return cmds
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

// legacyDir holds the setup files Workkeel 2.x wrote at init
// (testdata/legacy-2x): the workkeelw.mjs launcher, which ran the Node CLI,
// and its WORKKEEL.md. Workkeel 3 writes no launcher and another WORKKEEL.md
// (WOR-12 9a-6b2, D8).
var legacyDir = func() string {
	dir, err := filepath.Abs(filepath.Join("testdata", "legacy-2x"))
	if err != nil {
		panic(err)
	}
	return dir
}()

// setup2xCmd implements "setup-2x": right after init it writes the setup
// files Workkeel 2.x wrote (mode 0600, as init writes them), so the project
// is shaped as a 2.x init left it. The contract goldens of the steps that
// follow were recorded from 2.x and name commits over these files.
func setup2xCmd(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 0 {
		ts.Fatalf("usage: setup-2x")
	}
	for _, name := range []string{"WORKKEEL.md", "workkeelw.mjs"} {
		data, err := os.ReadFile(filepath.Join(legacyDir, name))
		ts.Check(err)
		path := ts.MkAbs(name)
		ts.Check(os.WriteFile(path, data, 0o600))
		ts.Check(os.Chmod(path, 0o600))
	}
}
