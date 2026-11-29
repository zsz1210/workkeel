package native

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// crashEnv tells the test binary, run again as a child, to write and die.
const crashEnv = "WORKKEEL_TEST_CRASH_WRITE"

// TestCrashChild is the child half of the crash tests: it starts a write and
// kills itself with SIGKILL after the temporary file is complete and before
// the rename or link, as a power loss or kill -9 would.
func TestCrashChild(t *testing.T) {
	spec := os.Getenv(crashEnv)
	if spec == "" {
		t.Skip("child process of the crash tests")
	}
	kind, target, _ := strings.Cut(spec, ":")
	beforePublish = func(string, string) error {
		_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
		select {}
	}
	writers := map[string]func(string, string) error{
		"durable-write": durableAtomicWrite, "durable-create": durableAtomicCreate, "write": atomicWrite, "create": atomicCreate,
	}
	_ = writers[kind](target, `{"version": "new", "padding": "`+strings.Repeat("x", 1<<16)+`"}`+"\n")
	t.Fatal("the write returned instead of crashing")
}

// crashWrite runs one write in a child process that dies before publishing.
func crashWrite(t *testing.T, kind, target string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashChild$")
	cmd.Env = append(os.Environ(), crashEnv+"="+kind+":"+target)
	err := cmd.Run()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("child: %v", err)
	}
	if status, ok := exitErr.Sys().(syscall.WaitStatus); !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
		t.Fatalf("child did not die by SIGKILL: %v", err)
	}
}

func leftovers(t *testing.T, dir, prefix string) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, prefix+"*"))
	if err != nil {
		t.Fatal(err)
	}
	return matches
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// A crash before the rename leaves the old target whole and the complete new
// content only in the temporary file; the next write replaces the target and
// is not disturbed by the leftover.
func TestAtomicWriteCrashLeavesTargetWhole(t *testing.T) {
	for _, c := range []struct{ kind, prefix string }{{"durable-write", ".workkeel-durable-"}, {"write", ".workkeel-tmp-"}} {
		t.Run(c.kind, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, "record.json")
			old := `{"version": "old"}` + "\n"
			if err := os.WriteFile(target, []byte(old), 0o600); err != nil {
				t.Fatal(err)
			}
			crashWrite(t, c.kind, target)
			if got := readText(t, target); got != old {
				t.Fatalf("target after the crash = %.40q, want the old content", got)
			}
			left := leftovers(t, dir, c.prefix)
			if len(left) != 1 {
				t.Fatalf("leftover temporary files %v, want one", left)
			}
			if c.kind == "durable-write" && !strings.HasPrefix(readText(t, left[0]), `{"version": "new"`) {
				t.Fatalf("durable temporary file is not the synced new content")
			}
			write := durableAtomicWrite
			if c.kind == "write" {
				write = atomicWrite
			}
			if err := write(target, `{"version": "next"}`+"\n"); err != nil {
				t.Fatal(err)
			}
			if got := readText(t, target); got != `{"version": "next"}`+"\n" {
				t.Fatalf("target after the next write = %q", got)
			}
			if len(leftovers(t, dir, c.prefix)) != 1 {
				t.Fatalf("the next write touched the leftover")
			}
		})
	}
}

// A crash before the link of a create leaves no target, and a later create
// succeeds; a create over an existing target fails with EEXIST and removes
// its own temporary file.
func TestAtomicCreateCrashLeavesNoTarget(t *testing.T) {
	for _, c := range []struct{ kind, prefix string }{{"durable-create", ".workkeel-durable-"}, {"create", ".workkeel-tmp-"}} {
		t.Run(c.kind, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, "1.json")
			crashWrite(t, c.kind, target)
			if _, err := os.Lstat(target); !os.IsNotExist(err) {
				t.Fatalf("target exists after a crash before the link: %v", err)
			}
			create := durableAtomicCreate
			if c.kind == "create" {
				create = atomicCreate
			}
			if err := create(target, "{}"); err != nil {
				t.Fatal(err)
			}
			err := create(target, `{"other": true}`)
			if errorCode(err) != "EEXIST" {
				t.Fatalf("create over an existing target: %v", err)
			}
			if got := readText(t, target); got != "{}" {
				t.Fatalf("target = %q, want the first create", got)
			}
			if left := leftovers(t, dir, c.prefix); len(left) != 1 {
				t.Fatalf("leftover temporary files %v, want only the crashed one", left)
			}
		})
	}
}

// A failure before publishing removes the durable temporary file and keeps
// the target; durable files are created owner-only, as Node creates them.
func TestDurableWriteFailureCleansUp(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "workkeel.lock")
	if err := durableAtomicWrite(target, "first\n"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("durable target mode %v, want 0600", info.Mode().Perm())
	}
	publish := beforePublish
	beforePublish = func(string, string) error { return errors.New("injected failure") }
	defer func() { beforePublish = publish }()
	if err := durableAtomicWrite(target, "second\n"); err == nil || err.Error() != "injected failure" {
		t.Fatalf("error %v", err)
	}
	if got := readText(t, target); got != "first\n" {
		t.Fatalf("target = %q after a failed write", got)
	}
	if left := leftovers(t, dir, ".workkeel-durable-"); len(left) != 0 {
		t.Fatalf("temporary files left after a failed write: %v", left)
	}
}
