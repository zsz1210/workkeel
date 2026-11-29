//go:build unix

package main

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/rogpeppe/go-internal/testscript"
)

func init() { platformCmds["interrupt"] = interruptCmd }

// interruptCmd implements "interrupt N program [args...]". It starts the
// program in a new session, so it has no controlling terminal, waits for a
// "ready" line on its stdout, sends SIGINT to that process alone, and fails
// unless the program then exits with exactly N. Its later stdout and its
// stderr are logged.
func interruptCmd(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) < 2 {
		ts.Fatalf("usage: interrupt N program [args...]")
	}
	want, err := strconv.Atoi(args[0])
	if err != nil {
		ts.Fatalf("interrupt: %v", err)
	}
	path, err := exec.LookPath(args[1])
	if err != nil {
		ts.Fatalf("interrupt: %v", err)
	}
	cmd := exec.Command(path, args[2:]...)
	cmd.Dir = ts.MkAbs(".")
	cmd.Env = append(os.Environ(), "WORKKEEL_NODE_ENTRY="+ts.Getenv("WORKKEEL_NODE_ENTRY"))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		ts.Fatalf("interrupt: %v", err)
	}
	if err := cmd.Start(); err != nil {
		ts.Fatalf("interrupt: %v", err)
	}
	// The new session is also a new process group: on every path, kill Node
	// as well and reap the entry. Once the waiting goroutine below has
	// started, it owns cmd.Wait, so cleanup waits for it to finish instead.
	waitDone := make(chan struct{})
	waiting := false
	defer func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if waiting {
			<-waitDone
		} else {
			_ = cmd.Wait()
		}
	}()

	lines := bufio.NewScanner(stdout)
	ready := make(chan bool, 1)
	go func() { ready <- lines.Scan() && lines.Text() == "ready" }()
	select {
	case ok := <-ready:
		if !ok {
			ts.Fatalf("interrupt: %s did not print ready", args[1])
		}
	case <-time.After(20 * time.Second):
		ts.Fatalf("interrupt: timed out waiting for ready")
	}
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		ts.Fatalf("interrupt: %v", err)
	}
	var rest strings.Builder
	exited := make(chan error, 1)
	waiting = true
	go func() {
		defer close(waitDone)
		for lines.Scan() {
			rest.WriteString(lines.Text() + "\n")
		}
		exited <- cmd.Wait()
	}()
	select {
	case err = <-exited:
	case <-time.After(20 * time.Second):
		ts.Fatalf("interrupt: %s still running after SIGINT", args[1])
	}
	got := 0
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			ts.Fatalf("interrupt: %v", err)
		}
		got = exitErr.ExitCode()
	}
	ts.Logf("[stdout]\n%s[stderr]\n%s", rest.String(), stderr.String())
	if got != want {
		ts.Fatalf("%s exited with %d after SIGINT, want %d", args[1], got, want)
	}
}
