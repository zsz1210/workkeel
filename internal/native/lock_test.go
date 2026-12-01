package native

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// lockTarget returns a project directory and points os.tmpdir() at a fresh
// directory, so the test's lock files are its own.
func lockTarget(t *testing.T) string {
	t.Helper()
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("TMP", "")
	t.Setenv("TEMP", "")
	target, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return target
}

// Two writers in one process: the second waits until the first is done, so
// the operations never overlap.
func TestMutationLockExcludesConcurrentWriters(t *testing.T) {
	target := lockTarget(t)
	var active, maxActive, done int32
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := withProjectMutationLock(target, func() (bool, error) {
				n := atomic.AddInt32(&active, 1)
				for {
					m := atomic.LoadInt32(&maxActive)
					if n <= m || atomic.CompareAndSwapInt32(&maxActive, m, n) {
						break
					}
				}
				time.Sleep(200 * time.Millisecond)
				atomic.AddInt32(&active, -1)
				atomic.AddInt32(&done, 1)
				return true, nil
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if maxActive != 1 || done != 2 {
		t.Fatalf("max concurrent writers %d, finished %d; want 1 and 2", maxActive, done)
	}
	path, _ := projectMutationLockPath(target)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("lock file left behind: %v", err)
	}
}

// The writer that cannot get the lock gives up with Node's error, and the
// holder's lock file is untouched.
func TestMutationLockLoserError(t *testing.T) {
	target := lockTarget(t)
	path, err := projectMutationLockPath(target)
	if err != nil {
		t.Fatal(err)
	}
	waits := 0
	sleep := lockSleep
	lockSleep = func(time.Duration) { waits++ }
	defer func() { lockSleep = sleep }()
	_, err = withProjectMutationLock(target, func() (bool, error) {
		_, inner := withProjectMutationLock(target, func() (bool, error) { return true, nil })
		return true, inner
	})
	want := "Another Workkeel mutation is still active: " + path
	if err == nil || err.Error() != want {
		t.Fatalf("error %v, want %q", err, want)
	}
	if waits != lockAttempts {
		t.Fatalf("waited %d times, want %d", waits, lockAttempts)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("lock file left behind: %v", err)
	}
}

// A lock file older than five minutes is stale: it is removed and the write
// proceeds. A younger one is respected.
func TestMutationLockStale(t *testing.T) {
	target := lockTarget(t)
	path, _ := projectMutationLockPath(target)
	sleep := lockSleep
	lockSleep = func(time.Duration) {}
	defer func() { lockSleep = sleep }()
	for _, c := range []struct {
		age  time.Duration
		ok   bool
		left bool
	}{{4 * time.Minute, false, true}, {6 * time.Minute, true, false}} {
		if err := os.WriteFile(path, []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-c.age)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
		_, err := withProjectMutationLock(target, func() (bool, error) { return true, nil })
		if (err == nil) != c.ok {
			t.Fatalf("lock %v old: error %v", c.age, err)
		}
		if _, statErr := os.Stat(path); (statErr == nil) != c.left {
			t.Fatalf("lock %v old: lock file present %v", c.age, statErr == nil)
		}
	}
}

// Node and Go use the same lock file: while Go holds the lock, Node's
// withProjectMutationLock gives up with the same error and path Go reports.
// This tests Go and a running Node CLI together, so it always runs Node and
// has no stored answer (WOR-12 9a-6a); it goes with the Node CLI in 9a-6b.
func TestMutationLockSharedWithNode(t *testing.T) {
	target := lockTarget(t)
	path, _ := projectMutationLockPath(target)
	var got struct {
		Path  string `json:"path"`
		Error string `json:"error"`
	}
	_, err := withProjectMutationLock(target, func() (bool, error) {
		body, err := os.ReadFile(path)
		if err != nil {
			return false, err
		}
		var lock struct {
			Pid       float64 `json:"pid"`
			CreatedAt string  `json:"created_at"`
		}
		if err := json.Unmarshal(body, &lock); err != nil || int(lock.Pid) != os.Getpid() || lock.CreatedAt == "" {
			t.Errorf("lock contents %q", body)
		}
		input, err := json.Marshal(target)
		if err != nil {
			return false, err
		}
		out := runNode(t, `const { withProjectMutationLock, projectMutationLockPath } = await import(src + "/workkeel-lock.mjs");
let error = null;
try { await withProjectMutationLock(input, async () => {}); } catch (e) { error = e.message; }
process.stdout.write(JSON.stringify({ path: projectMutationLockPath(input), error }));`, input)
		return true, json.Unmarshal(out, &got)
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != path || got.Error != "Another Workkeel mutation is still active: "+path {
		t.Fatalf("node: path %q error %q; go path %q", got.Path, got.Error, path)
	}
}
