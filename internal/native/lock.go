package native

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/zsz1210/workkeel/internal/jsv"
)

const (
	lockAttempts = 40
	lockWait     = 50 * time.Millisecond
	lockStale    = 300_000 * time.Millisecond
)

// nodeTmpdir is os.tmpdir() on Unix: TMPDIR, TMP or TEMP, else /tmp, without
// a trailing slash.
func nodeTmpdir() string {
	dir := "/tmp"
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		if v := getenv(name); v != "" {
			dir = v
			break
		}
	}
	if len(dir) > 1 && strings.HasSuffix(dir, "/") {
		dir = dir[:len(dir)-1]
	}
	return dir
}

// projectMutationLockPath is projectMutationLockPath in the Workkeel 2.x module
// workkeel-lock.
func projectMutationLockPath(target string) (string, error) {
	abs, err := resolvePath(target)
	if err != nil {
		return "", err
	}
	return filepath.Join(nodeTmpdir(), "workkeel-mutation-"+sha256String(abs)[:20]+".lock"), nil
}

// lockSleep waits between lock attempts; tests may shorten it.
var lockSleep = time.Sleep

// withProjectMutationLock is withProjectMutationLock in the Workkeel 2.x module
// workkeel-lock: one mutation per project at a time, not reentrant. A lock file
// older than five minutes is stale and unlinked (never a directory, as
// fs.unlink cannot remove one). Workkeel 2.x uses the same lock file, so a 2.x
// and a Workkeel 3 command on one project exclude each other.
func withProjectMutationLock[T any](target string, operation func() (T, error)) (T, error) {
	var zero T
	lockPath, err := projectMutationLockPath(target)
	if err != nil {
		return zero, err
	}
	var handle *os.File
	for attempt := 0; attempt < lockAttempts; attempt++ {
		f, err := ops.openFile(lockPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
		if err == nil {
			body := jsv.Compact(jsv.O("pid", float64(os.Getpid()), "created_at", isoTime(nowMillis()))) + "\n"
			if err := ops.write(f, body); err != nil {
				// Node throws here without closing or removing the lock file.
				_ = f.Close()
				return zero, handleError(err, "write")
			}
			handle = f
			break
		}
		if !errors.Is(err, syscall.EEXIST) {
			return zero, fsError(err, "open", lockPath)
		}
		if info, statErr := os.Stat(lockPath); statErr == nil && time.Since(info.ModTime()) > lockStale {
			_ = ops.unlink(lockPath)
			continue
		}
		lockSleep(lockWait)
	}
	if handle == nil {
		return zero, plain("Another Workkeel mutation is still active: " + lockPath)
	}
	return releaseAfter(handle, lockPath, operation)
}

// releaseAfter runs operation and then, as the finally block in Node does,
// closes and unlinks the lock file. A failure to release replaces the
// operation's result, as an exception thrown in finally does; a failed close
// leaves the lock file, as Node does.
func releaseAfter[T any](handle *os.File, lockPath string, operation func() (T, error)) (result T, err error) {
	defer func() {
		var zero T
		if closeErr := ops.closeFile(handle); closeErr != nil {
			result, err = zero, handleError(closeErr, "close")
			return
		}
		if rmErr := ops.unlink(lockPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			result, err = zero, fsError(rmErr, "unlink", lockPath)
		}
	}()
	return operation()
}
