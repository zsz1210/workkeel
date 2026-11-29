package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/rogpeppe/go-internal/testscript"
	"github.com/zsz1210/workkeel/internal/cli"
)

// TestMain installs the Go entry as the "workkeel" command for the scripts.
// Each script runs it as a separate process, so these are black-box tests.
func TestMain(m *testing.M) {
	testscript.Main(m, map[string]func(){
		"workkeel": func() { os.Exit(cli.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) },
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
	testscript.Run(t, testscript.Params{
		Dir: filepath.Join("testdata", "script"),
		Setup: func(env *testscript.Env) error {
			env.Setenv("NODE_ENTRY", entry)
			env.Setenv("WORKKEEL_NODE_ENTRY", entry)
			return nil
		},
		Cmds: map[string]func(ts *testscript.TestScript, neg bool, args []string){
			"exitcode": exitCodeCmd,
		},
	})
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
