package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
)

// delegate runs bin/workkeel.mjs with the same arguments, passes stdin,
// stdout and stderr through, and returns the Node exit code.
func delegate(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	entry, err := nodeEntry()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "workkeel:", err)
		return 1
	}
	node, err := nodeBinary()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "workkeel:", err)
		return 1
	}
	cmd := exec.Command(node, append([]string{entry}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr

	// Node stays in this process group so terminal input and job control
	// (Ctrl-Z, fg, bg) keep working. A terminal sends Ctrl-C to the whole
	// foreground process group, so Node already receives that SIGINT and a
	// forwarded copy would arrive twice. SIGINT is therefore forwarded only
	// when this process is not in its terminal's foreground group: a
	// background job, a supervisor, or a script without a terminal. A
	// kill -INT aimed at a foreground entry alone is not forwarded, because it
	// cannot be told apart from Ctrl-C. SIGTERM and SIGHUP are always
	// forwarded.
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)

	if err := cmd.Start(); err != nil {
		_, _ = fmt.Fprintln(stderr, "workkeel: start node:", err)
		return 1
	}
	done := make(chan struct{})
	go func() {
		for {
			select {
			case sig := <-signals:
				if sig == os.Interrupt && terminalForeground() {
					continue
				}
				_ = cmd.Process.Signal(sig)
			case <-done:
				return
			}
		}
	}()
	err = cmd.Wait()
	close(done)
	return exitCode(err, stderr)
}

func exitCode(err error, stderr io.Writer) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		_, _ = fmt.Fprintln(stderr, "workkeel: node:", err)
		return 1
	}
	if status, ok := exitErr.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return 128 + int(status.Signal())
	}
	return exitErr.ExitCode()
}

// nodeEntry finds bin/workkeel.mjs: WORKKEEL_NODE_ENTRY when set, otherwise
// the nearest checkout that contains the executable.
func nodeEntry() (string, error) {
	if entry := os.Getenv("WORKKEEL_NODE_ENTRY"); entry != "" {
		return entry, nil
	}
	executable, err := os.Executable()
	if err == nil {
		executable, err = filepath.EvalSymlinks(executable)
	}
	if err != nil {
		return "", fmt.Errorf("locate executable: %w", err)
	}
	for dir := filepath.Dir(executable); ; dir = filepath.Dir(dir) {
		candidate := filepath.Join(dir, "bin", "workkeel.mjs")
		if info, statErr := os.Stat(candidate); statErr == nil && info.Mode().IsRegular() {
			return candidate, nil
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	return "", errors.New("cannot find bin/workkeel.mjs next to this executable; set WORKKEEL_NODE_ENTRY")
}

// nodeBinary returns WORKKEEL_NODE when set, otherwise node from PATH.
func nodeBinary() (string, error) {
	if node := os.Getenv("WORKKEEL_NODE"); node != "" {
		return node, nil
	}
	node, err := exec.LookPath("node")
	if err != nil {
		return "", fmt.Errorf("find node: %w", err)
	}
	return node, nil
}
