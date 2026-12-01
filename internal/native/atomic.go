package native

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
)

// The atomic writers of the Workkeel 2.x module files. Each writes a temporary
// file next to the target and then renames (replace) or hard-links (create) it
// into place, so a reader or a crash sees either the old file or the complete
// new one, never a partly written target. A crash can leave the temporary file
// behind; it is never mistaken for the target. The durable writers also sync
// the temporary file before publishing it and the directory after, as Node
// does.
//
// Every failure is reported as Node reports it: a path operation (open,
// rename, link, unlink) names its path, a file handle operation (write,
// fsync, close) does not, and an error in a finally block replaces the
// error before it. None of them is a stop once a file is written.

// fileOps are the file system operations the writers and the mutation lock
// use, so tests can observe their order and make one of them fail.
type fileOps struct {
	openFile  func(path string, flag int, mode os.FileMode) (*os.File, error)
	write     func(f *os.File, s string) error
	syncFile  func(f *os.File) error
	closeFile func(f *os.File) error
	openDir   func(dir string) (*os.File, error)
	syncDir   func(f *os.File) error
	closeDir  func(f *os.File) error
	rename    func(from, to string) error
	link      func(from, to string) error
	unlink    func(path string) error
	// beforePublish runs after the temporary file is complete and before it
	// is renamed or linked to the target; tests simulate a crash there.
	beforePublish func(temporary, target string) error
}

func writeString(f *os.File, s string) error { _, err := f.WriteString(s); return err }

var osFileOps = fileOps{
	openFile:      os.OpenFile,
	write:         writeString,
	syncFile:      (*os.File).Sync,
	closeFile:     (*os.File).Close,
	openDir:       os.Open,
	syncDir:       (*os.File).Sync,
	closeDir:      (*os.File).Close,
	rename:        os.Rename,
	link:          os.Link,
	unlink:        unlink,
	beforePublish: func(string, string) error { return nil },
}

// ops is the set in use; tests replace parts of it.
var ops = osFileOps

// projectWrites counts the files published into place, except the saved CLI
// requests under .git/workkeel, which saveAttempt publishes with
// durableSavedRequestCreate. Run turns a stop met after a project file
// changed into an ordinary failure (afterWriteFailure).
var projectWrites atomic.Int64

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// mkdirAll is fs.mkdir(dir, { recursive: true }). A failure stops the
// command with the fs error text (Node 2.x worded a failed recursive mkdir
// its own way); after a file changed it is an ordinary failure (see
// projectWrites in Run).
func mkdirAll(dir string) error {
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return stopInput("%s", fsError(err, "mkdir", dir).Error())
	}
	return nil
}

func temporaryPath(dir, prefix string, n int) string {
	return filepath.Join(dir, fmt.Sprintf("%s-%d-%s", prefix, os.Getpid(), randomHex(n)))
}

// unlinkTemporary is the finally block of the Node writers: remove the
// temporary file, ignoring only a missing one. Its own failure replaces err.
func unlinkTemporary(path string, err error) error {
	if rmErr := ops.unlink(path); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
		return fsError(rmErr, "unlink", path)
	}
	return err
}

// writeFile is fs.writeFile(path, content) (flag "w") and, with durable,
// writeAndSync in the Workkeel 2.x module files (flag "wx", mode 0600, then
// fsync). The close in the finally block replaces an earlier error when it
// fails too.
func writeFile(path, content string, durable bool) error {
	flag, mode := os.O_TRUNC, os.FileMode(0o666)
	if durable {
		flag, mode = os.O_EXCL, 0o600
	}
	f, err := ops.openFile(path, os.O_WRONLY|os.O_CREATE|flag, mode)
	if err != nil {
		return fsError(err, "open", path)
	}
	err = ops.write(f, wellFormed(content))
	if err != nil {
		err = handleError(err, "write")
	} else if durable {
		if syncErr := ops.syncFile(f); syncErr != nil {
			err = handleError(syncErr, "fsync")
		}
	}
	if closeErr := ops.closeFile(f); closeErr != nil {
		return handleError(closeErr, "close")
	}
	return err
}

func renameFile(from, to string) error {
	if err := ops.rename(from, to); err != nil {
		return linkError(err, "rename", from, to)
	}
	projectWrites.Add(1)
	return nil
}

func linkFile(from, to string) error {
	if err := linkSavedRequest(from, to); err != nil {
		return err
	}
	projectWrites.Add(1)
	return nil
}

// linkSavedRequest is linkFile for a saved CLI request: the link is not a
// project write.
func linkSavedRequest(from, to string) error {
	if err := ops.link(from, to); err != nil {
		return linkError(err, "link", from, to)
	}
	return nil
}

// atomicWrite is atomicWrite in the Workkeel 2.x module files.
func atomicWrite(target, content string) error {
	dir := filepath.Dir(target)
	if err := mkdirAll(dir); err != nil {
		return err
	}
	temporary := temporaryPath(dir, ".workkeel-tmp", 5)
	if err := writeFile(temporary, content, false); err != nil {
		return err
	}
	if err := ops.beforePublish(temporary, target); err != nil {
		return err
	}
	return renameFile(temporary, target)
}

// atomicCreate is atomicCreate in the Workkeel 2.x module files: it fails with
// EEXIST when the target exists.
func atomicCreate(target, content string) error {
	dir := filepath.Dir(target)
	if err := mkdirAll(dir); err != nil {
		return err
	}
	temporary := temporaryPath(dir, ".workkeel-tmp", 5)
	if err := writeFile(temporary, content, false); err != nil {
		return err
	}
	err := ops.beforePublish(temporary, target)
	if err == nil {
		err = linkFile(temporary, target)
	}
	return unlinkTemporary(temporary, err)
}

// ignoredSyncErrors are the codes syncDirectory in the Workkeel 2.x module
// files ignores, where a directory cannot be opened or synced.
var ignoredSyncErrors = []string{"EINVAL", "ENOTSUP", "EPERM", "EISDIR", "EBADF"}

// syncDirectory is syncDirectory in the Workkeel 2.x module files: open and
// fsync failures with an ignored code pass, others fail, and a failed close in
// its finally block fails the write either way.
func syncDirectory(dir string) error {
	f, err := ops.openDir(dir)
	if err != nil {
		f, err = nil, fsError(err, "open", dir)
	} else if syncErr := ops.syncDir(f); syncErr != nil {
		err = handleError(syncErr, "fsync")
	}
	if code, _ := errorCode(err).(string); err != nil && contains(ignoredSyncErrors, code) {
		err = nil
	}
	if f != nil {
		if closeErr := ops.closeDir(f); closeErr != nil {
			return handleError(closeErr, "close")
		}
	}
	return err
}

// durableWrite is the shared body of durableAtomicWrite and durableAtomicCreate.
func durableWrite(target, content string, publish func(from, to string) error) error {
	dir := filepath.Dir(target)
	if err := mkdirAll(dir); err != nil {
		return err
	}
	temporary := temporaryPath(dir, ".workkeel-durable", 8)
	err := writeFile(temporary, content, true)
	if err == nil {
		err = ops.beforePublish(temporary, target)
	}
	if err == nil {
		err = publish(temporary, target)
	}
	if err == nil {
		err = syncDirectory(dir)
	}
	return unlinkTemporary(temporary, err)
}

// durableAtomicWrite is durableAtomicWrite in the Workkeel 2.x module files:
// the file and its directory are synced, so the replacement survives a power
// loss.
func durableAtomicWrite(target, content string) error {
	return durableWrite(target, content, renameFile)
}

// durableAtomicCreate is durableAtomicCreate in the Workkeel 2.x module files.
func durableAtomicCreate(target, content string) error {
	return durableWrite(target, content, linkFile)
}

// durableSavedRequestCreate is durableAtomicCreate for a saved CLI request
// (saveAttempt): the same writes, but not counted in projectWrites.
func durableSavedRequestCreate(target, content string) error {
	return durableWrite(target, content, linkSavedRequest)
}
