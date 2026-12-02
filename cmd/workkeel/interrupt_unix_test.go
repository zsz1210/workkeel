//go:build unix

package main

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/rogpeppe/go-internal/testscript"
)

func init() { platformCmds["interrupt"] = interruptCmd }

// interruptCmd implements "interrupt DELAY program [args...]". It starts the
// program in a new session, so it has no controlling terminal, waits DELAY
// (a Go duration), sends SIGINT to that process alone, and fails unless the
// program then ends by that signal within 20 seconds without printing
// anything. A program that ends before the signal fails the command.
func interruptCmd(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) < 2 {
		ts.Fatalf("usage: interrupt DELAY program [args...]")
	}
	delay, err := time.ParseDuration(args[0])
	if err != nil {
		ts.Fatalf("interrupt: %v", err)
	}
	path, err := exec.LookPath(args[1])
	if err != nil {
		ts.Fatalf("interrupt: %v", err)
	}
	cmd := exec.Command(path, args[2:]...)
	cmd.Dir = ts.MkAbs(".")
	// The script's environment, as exec gives it: the same $TMPDIR (and so
	// the same mutation lock), $HOME and Git configuration.
	cmd.Env = os.Environ()
	for _, name := range []string{"PATH", "HOME", "TMPDIR", "WORK", "GIT_CONFIG_NOSYSTEM", "GIT_CONFIG_GLOBAL",
		"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"} {
		cmd.Env = append(cmd.Env, name+"="+ts.Getenv(name))
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		ts.Fatalf("interrupt: %v", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	// The new session is also a new process group: kill what is left of it
	// on every path, and reap the program.
	defer func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		select {
		case err := <-exited:
			_ = err // the result was read and judged below
		case <-time.After(20 * time.Second):
		}
	}()
	select {
	case err := <-exited:
		ts.Fatalf("interrupt: %s ended before the signal (%v)\n[stdout]\n%s[stderr]\n%s", args[1], err, stdout.String(), stderr.String())
	case <-time.After(delay):
	}
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		ts.Fatalf("interrupt: %v", err)
	}
	select {
	case err = <-exited:
		exited <- err // for the deferred reap
	case <-time.After(20 * time.Second):
		ts.Fatalf("interrupt: %s still running after SIGINT", args[1])
	}
	ts.Logf("[stdout]\n%s[stderr]\n%s", stdout.String(), stderr.String())
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		ts.Fatalf("interrupt: %s: %v, want an end by SIGINT", args[1], err)
	}
	status, ok := exitErr.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != syscall.SIGINT {
		ts.Fatalf("interrupt: %s ended with %v, want an end by SIGINT", args[1], err)
	}
	if stdout.Len() > 0 || stderr.Len() > 0 {
		ts.Fatalf("interrupt: %s printed output before it ended", args[1])
	}
}
