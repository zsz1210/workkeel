//go:build unix

package native

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// traceOps records the file system operations of the writers, in order,
// and lets fail make one of them return an error. It restores ops after
// the test.
type opTrace struct {
	t    *testing.T
	log  []string
	fail func(op, path string) error
}

func traceOps(t *testing.T) *opTrace {
	tr := &opTrace{t: t}
	t.Cleanup(func() { ops = osFileOps })
	step := func(op, path string) error {
		tr.log = append(tr.log, op)
		if tr.fail != nil {
			return tr.fail(op, path)
		}
		return nil
	}
	ops = fileOps{
		openFile: func(path string, flag int, mode os.FileMode) (*os.File, error) {
			if err := step("open-file", path); err != nil {
				return nil, err
			}
			return os.OpenFile(path, flag, mode)
		},
		write: func(f *os.File, s string) error {
			if err := step("write", f.Name()); err != nil {
				return err
			}
			return writeString(f, s)
		},
		syncFile: func(f *os.File) error {
			if err := step("sync-file", f.Name()); err != nil {
				return err
			}
			return f.Sync()
		},
		closeFile: func(f *os.File) error {
			err := f.Close()
			if failed := step("close-file", f.Name()); failed != nil {
				return failed
			}
			return err
		},
		openDir: func(dir string) (*os.File, error) {
			if err := step("open-dir", dir); err != nil {
				return nil, err
			}
			return os.Open(dir)
		},
		syncDir: func(f *os.File) error {
			if err := step("sync-dir", f.Name()); err != nil {
				return err
			}
			return f.Sync()
		},
		closeDir: func(f *os.File) error {
			err := f.Close()
			if failed := step("close-dir", f.Name()); failed != nil {
				return failed
			}
			return err
		},
		rename: func(from, to string) error {
			if err := step("rename", to); err != nil {
				return err
			}
			return os.Rename(from, to)
		},
		link: func(from, to string) error {
			if err := step("link", to); err != nil {
				return err
			}
			return os.Link(from, to)
		},
		unlink: func(path string) error {
			if err := step("unlink", path); err != nil {
				return err
			}
			return unlink(path)
		},
		beforePublish: func(string, string) error { return nil },
	}
	return tr
}

// failAt returns a fail function that makes the n-th (1-based) operation
// named op fail with errno.
func failAt(op string, n int, errno syscall.Errno) func(string, string) error {
	seen := 0
	return func(name, _ string) error {
		if name == op {
			seen++
			if seen == n {
				return &os.PathError{Op: op, Path: "injected", Err: errno}
			}
		}
		return nil
	}
}

// The durable writers sync the file before publishing it and the directory
// after; deleting either fsync, or reordering them, fails this test.
func TestDurableWriteOrder(t *testing.T) {
	cases := []struct {
		name  string
		write func(string, string) error
		want  string
	}{
		{"durable-write", durableAtomicWrite, "open-file write sync-file close-file rename open-dir sync-dir close-dir unlink"},
		{"durable-create", durableAtomicCreate, "open-file write sync-file close-file link open-dir sync-dir close-dir unlink"},
		{"write", atomicWrite, "open-file write close-file rename"},
		{"create", atomicCreate, "open-file write close-file link unlink"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tr := traceOps(t)
			if err := c.write(filepath.Join(t.TempDir(), "x.json"), "{}\n"); err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(tr.log, " "); got != c.want {
				t.Fatalf("operations\n got %s\nwant %s", got, c.want)
			}
		})
	}
}

// Each failure is reported with Node's wording and precedence, and leaves
// the target either untouched or fully replaced, never torn.
func TestDurableWriteFailures(t *testing.T) {
	edquot := fmt.Sprintf("Unknown system error -%d", int(syscall.EDQUOT))
	cases := []struct {
		name      string
		fail      func(string, string) error
		want      string // error message; "" for success; a "^" prefix matches the start only
		published bool   // the target holds the new content
	}{
		{"write ENOSPC", failAt("write", 1, syscall.ENOSPC), "ENOSPC: no space left on device, write", false},
		{"file fsync EIO", failAt("sync-file", 1, syscall.EIO), "EIO: i/o error, fsync", false},
		{"file close after a failed fsync", func(op, p string) error {
			if op == "sync-file" {
				return syscall.EIO
			}
			if op == "close-file" {
				return syscall.EBADF
			}
			return nil
		}, "EBADF: bad file descriptor, close", false},
		{"rename EXDEV", failAt("rename", 1, syscall.EXDEV), "^EXDEV: cross-device link not permitted, rename '", false},
		{"directory fsync ENOSPC", failAt("sync-dir", 1, syscall.ENOSPC), "ENOSPC: no space left on device, fsync", true},
		{"directory fsync EDQUOT", failAt("sync-dir", 1, syscall.EDQUOT), edquot + ": " + edquot + ", fsync", true},
		{"directory fsync EINVAL is ignored", failAt("sync-dir", 1, syscall.EINVAL), "", true},
		{"directory open EPERM is ignored", failAt("open-dir", 1, syscall.EPERM), "", true},
		{"directory open EACCES", failAt("open-dir", 1, syscall.EACCES), "^EACCES: permission denied, open '", true},
		{"directory close EIO", failAt("close-dir", 1, syscall.EIO), "EIO: i/o error, close", true},
		{"directory close after a failed fsync", func(op, p string) error {
			if op == "sync-dir" {
				return syscall.ENOSPC
			}
			if op == "close-dir" {
				return syscall.EIO
			}
			return nil
		}, "EIO: i/o error, close", true},
		{"temporary unlink EACCES", failAt("unlink", 1, syscall.EACCES), "^EACCES: permission denied, unlink '", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, "workkeel.lock")
			if err := os.WriteFile(target, []byte("old\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			tr := traceOps(t)
			tr.fail = c.fail
			err := durableAtomicWrite(target, "new\n")
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("error %v, want success", err)
			case c.want == "":
			case err == nil:
				t.Fatalf("success, want %q", c.want)
			case isStop(err):
				t.Fatalf("asked for Node after a write: %v", err)
			case strings.HasPrefix(c.want, "^") && !strings.HasPrefix(err.Error(), c.want[1:]):
				t.Fatalf("error %q, want it to start with %q", err, c.want[1:])
			case !strings.HasPrefix(c.want, "^") && err.Error() != c.want:
				t.Fatalf("error %q, want %q", err, c.want)
			}
			want := "old\n"
			if c.published {
				want = "new\n"
			}
			if got := readText(t, target); got != want {
				t.Fatalf("target %q, want %q", got, want)
			}
		})
	}
}

// A failed write of the lock body is Node's write error, and the lock file
// stays, as Node leaves it. An empty directory at the lock path is never
// removed, however old: fs.unlink cannot remove it, so the write waits and
// then reports an active mutation.
func TestMutationLockFileSystemFailures(t *testing.T) {
	target := lockTarget(t)
	path, _ := projectMutationLockPath(target)
	tr := traceOps(t)
	tr.fail = failAt("write", 1, syscall.ENOSPC)
	_, err := withProjectMutationLock(target, func() (bool, error) { return true, nil })
	if err == nil || err.Error() != "ENOSPC: no space left on device, write" {
		t.Fatalf("error %v", err)
	}
	if _, statErr := os.Stat(path); statErr != nil {
		t.Fatalf("lock file was removed: %v", statErr)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	tr.fail = failAt("close-file", 1, syscall.EIO)
	_, err = withProjectMutationLock(target, func() (bool, error) { return true, nil })
	if err == nil || err.Error() != "EIO: i/o error, close" {
		t.Fatalf("release error %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	tr.fail = nil
	sleep := lockSleep
	lockSleep = func(time.Duration) {}
	defer func() { lockSleep = sleep }()
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	ran := false
	_, err = withProjectMutationLock(target, func() (bool, error) { ran = true; return true, nil })
	if ran || err == nil || err.Error() != "Another Workkeel mutation is still active: "+path {
		t.Fatalf("ran %v, error %v", ran, err)
	}
	if info, statErr := os.Stat(path); statErr != nil || !info.IsDir() {
		t.Fatalf("the directory at the lock path was removed: %v", statErr)
	}
}

// runProject makes a Git repository initialized by the Go entry and returns
// its path.
func runProject(t *testing.T) string {
	t.Helper()
	return runProjectIn(t, "")
}

// runProjectIn is runProject with the project at sub inside the temporary
// directory.
func runProjectIn(t *testing.T, sub string) string {
	t.Helper()
	lockTarget(t)
	for k, v := range map[string]string{"GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": os.DevNull,
		"GIT_AUTHOR_NAME": "F", "GIT_AUTHOR_EMAIL": "f@example.invalid", "GIT_COMMITTER_NAME": "F", "GIT_COMMITTER_EMAIL": "f@example.invalid"} {
		t.Setenv(k, v)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(dir, sub)
	if out, err := exec.Command("git", "init", "-q", "-b", "main", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if code, out, errOut := runNative(t, "init", dir); code != 0 {
		t.Fatalf("init: code %d %s %s", code, out, errOut)
	}
	return dir
}

func runNative(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := Run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func envelopeMessage(t *testing.T, stderr string) string {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	v, err := jsv.Parse(lines[len(lines)-1])
	if err != nil {
		t.Fatalf("stderr %q: %v", stderr, err)
	}
	message, _ := jsv.Get(v, "message").(string)
	return message
}

// A disk-full or quota error after policy update renamed the new lock into
// place fails the command in Go, with Node's message, and the replaced lock
// stays (as it does with Node). The command is not handed to Node, which
// would see the new policy and report it already applied.
func TestRunFailsNativelyAfterRename(t *testing.T) {
	for _, errno := range []syscall.Errno{syscall.ENOSPC, syscall.EDQUOT} {
		t.Run(errnoName(errno), func(t *testing.T) {
			dir := runProject(t)
			policy := `{"schema_version": "workkeel.task-policy/v1", "principals": ["owner"], "agents": [{"agent_id": "builder", "principal_id": "owner"}, {"agent_id": "reviewer", "principal_id": "owner"}], "approvers": ["owner"], "review_separation": "distinct-agent"}`
			if err := os.WriteFile(filepath.Join(dir, "policy.json"), []byte(policy), 0o644); err != nil {
				t.Fatal(err)
			}
			tr := traceOps(t)
			tr.fail = func(op, path string) error {
				if op == "sync-dir" && path == dir {
					return errno
				}
				return nil
			}
			_, out, errOut := runNative(t, "policy", "update", dir, "--policy", "policy.json", "--actor", "builder")
			name, description, _ := nodeErrno(errno)
			want := name + ": " + description + ", fsync"
			if out != "" || envelopeMessage(t, errOut) != want {
				t.Fatalf("stdout %q stderr %q, want %q", out, errOut, want)
			}
			// The new policy names no model families; the default one did.
			if strings.Contains(readText(t, filepath.Join(dir, "workkeel.lock")), "model_family") {
				t.Fatalf("the renamed lock is not the new policy")
			}
		})
	}
}

// A disk-full error while writing the lock body fails task new natively
// with Node's write error; nothing is handed to Node.
func TestRunFailsNativelyOnLockBodyWrite(t *testing.T) {
	dir := runProject(t)
	tr := traceOps(t)
	tr.fail = func(op, path string) error {
		if op == "write" && strings.Contains(path, "workkeel-mutation-") {
			return syscall.ENOSPC
		}
		return nil
	}
	code, _, errOut := runNative(t, "task", "new", dir, "--goal", "g", "--acceptance", "a", "--id", "t1", "--actor", "builder")
	if code != 1 || envelopeMessage(t, errOut) != "ENOSPC: no space left on device, write" {
		t.Fatalf("code %d stderr %q", code, errOut)
	}
}

// A stop that comes after a project file was written is an ordinary failure:
// here init has written WORKKEEL.md when its lock write stops. A project
// whose path contains the saved-request directory name counts its writes
// too.
func TestRunStopAfterAWriteFails(t *testing.T) {
	for _, sub := range []string{"", "workkeel/cli-operations/project"} {
		t.Run("project="+sub, func(t *testing.T) { stopAfterAWriteFails(t, sub) })
	}
}

func stopAfterAWriteFails(t *testing.T, sub string) {
	lockTarget(t)
	for k, v := range map[string]string{"GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": os.DevNull} {
		t.Setenv(k, v)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(dir, sub)
	if out, err := exec.Command("git", "init", "-q", "-b", "main", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	lock := filepath.Join(dir, "workkeel.lock")
	traceOps(t)
	ops.beforePublish = func(_, target string) error {
		if target == lock {
			return stopInput("injected after the instructions write")
		}
		return nil
	}
	written := projectWrites.Load()
	code, out, errOut := runNative(t, "init", dir)
	if code != 1 || out != "" || envelopeMessage(t, errOut) != "injected after the instructions write" {
		t.Fatalf("code %d stdout %q stderr %q", code, out, errOut)
	}
	if projectWrites.Load() == written {
		t.Fatalf("WORKKEEL.md was not written before the stop")
	}
	// init removes the files it created and left unchanged.
	for _, ref := range []string{"WORKKEEL.md", "workkeel.lock", "workkeelw.mjs"} {
		if _, err := os.Lstat(filepath.Join(dir, ref)); !os.IsNotExist(err) {
			t.Fatalf("%s left behind: %v", ref, err)
		}
	}

	// Before any write, the same stop is the command's error and nothing
	// changes: upgrade of an older pin stops at its lock write, and a
	// launcher Workkeel 2.x wrote stays as it was.
	ops.beforePublish = func(_, _ string) error { return nil }
	if code, _, errOut := runNative(t, "init", dir); code != 0 {
		t.Fatalf("init: %d %s", code, errOut)
	}
	text := strings.Replace(readText(t, lock), `"version": "`+TemplateVersion+`"`, `"version": "2.0.0"`, 1)
	if err := os.WriteFile(lock, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "workkeelw.mjs"), []byte("// old launcher\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ops.beforePublish = func(_, target string) error {
		if target == lock {
			return stopInput("injected before any write")
		}
		return nil
	}
	code, out, errOut = runNative(t, "upgrade", dir, "--actor", "builder")
	if code != 1 || out != "" || envelopeMessage(t, errOut) != "injected before any write" {
		t.Fatalf("before any write: code %d stdout %q stderr %q", code, out, errOut)
	}
	if readText(t, lock) != text || readText(t, filepath.Join(dir, "workkeelw.mjs")) != "// old launcher\n" {
		t.Fatalf("a stop before any write changed the project")
	}
}
