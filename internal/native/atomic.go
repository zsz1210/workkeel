package native

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// The atomic writers of src/files.mjs. Each writes a temporary file next to
// the target and then renames (replace) or hard-links (create) it into place,
// so a reader or a crash sees either the old file or the complete new one,
// never a partly written target. A crash can leave the temporary file behind;
// it is never mistaken for the target.

// beforePublish runs after the temporary file is complete and before it is
// renamed or linked to the target. Tests use it to simulate a crash there.
var beforePublish = func(temporary, target string) error { return nil }

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// mkdirAll is fs.mkdir(dir, { recursive: true }). Node words a failed
// recursive mkdir in its own way, so a failure goes to Node; no write of the
// command has happened yet when a directory cannot be made.
func mkdirAll(dir string) error {
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return needNode("mkdir " + dir + ": " + err.Error())
	}
	return nil
}

func temporaryPath(dir, prefix string, n int) string {
	return filepath.Join(dir, fmt.Sprintf("%s-%d-%s", prefix, os.Getpid(), randomHex(n)))
}

// unlinkTemporary is the finally block of the Node writers: remove the
// temporary file, ignoring only a missing one.
func unlinkTemporary(path string, err error) error {
	if rmErr := os.Remove(path); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
		return fsError(rmErr, "unlink", path)
	}
	return err
}

func writeFileMode(path, content string, flag int, mode os.FileMode, sync bool) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|flag, mode)
	if err != nil {
		return fsError(err, "open", path)
	}
	_, err = f.WriteString(wellFormed(content))
	if err == nil && sync {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return fsError(err, "write", path)
	}
	if closeErr != nil {
		return fsError(closeErr, "close", path)
	}
	return nil
}

func rename(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return linkError(err, "rename", from, to)
	}
	return nil
}

func link(from, to string) error {
	if err := os.Link(from, to); err != nil {
		return linkError(err, "link", from, to)
	}
	return nil
}

// linkError is Node's two-path fs error: "CODE: description, syscall 'a' -> 'b'".
func linkError(err error, syscallName, from, to string) error {
	var linkErr *os.LinkError
	if errors.As(err, &linkErr) {
		err = linkErr.Err
	}
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return &jsError{msg: err.Error()}
	}
	name, ok := errnoNames[errno]
	if !ok {
		return needNode("unmapped errno " + errno.Error())
	}
	return &jsError{msg: fmt.Sprintf("%s: %s, %s '%s' -> '%s'", name[0], name[1], syscallName, from, to), code: name[0]}
}

// atomicWrite is atomicWrite in src/files.mjs.
func atomicWrite(target, content string) error {
	dir := filepath.Dir(target)
	if err := mkdirAll(dir); err != nil {
		return err
	}
	temporary := temporaryPath(dir, ".workkeel-tmp", 5)
	if err := writeFileMode(temporary, content, os.O_TRUNC, 0o666, false); err != nil {
		return err
	}
	if err := beforePublish(temporary, target); err != nil {
		return err
	}
	return rename(temporary, target)
}

// atomicCreate is atomicCreate in src/files.mjs: it fails with EEXIST when
// the target exists.
func atomicCreate(target, content string) error {
	dir := filepath.Dir(target)
	if err := mkdirAll(dir); err != nil {
		return err
	}
	temporary := temporaryPath(dir, ".workkeel-tmp", 5)
	if err := writeFileMode(temporary, content, os.O_TRUNC, 0o666, false); err != nil {
		return err
	}
	err := beforePublish(temporary, target)
	if err == nil {
		err = link(temporary, target)
	}
	return unlinkTemporary(temporary, err)
}

// syncDirectory is syncDirectory in src/files.mjs.
func syncDirectory(dir string) error {
	f, err := os.Open(dir)
	if err == nil {
		err = f.Sync()
		_ = f.Close()
	}
	if err == nil {
		return nil
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case syscall.EINVAL, syscall.ENOTSUP, syscall.EPERM, syscall.EISDIR, syscall.EBADF:
			return nil
		}
	}
	return fsError(err, "fsync", dir)
}

// durableWrite is the shared body of durableAtomicWrite and durableAtomicCreate.
func durableWrite(target, content string, publish func(from, to string) error) error {
	dir := filepath.Dir(target)
	if err := mkdirAll(dir); err != nil {
		return err
	}
	temporary := temporaryPath(dir, ".workkeel-durable", 8)
	err := writeFileMode(temporary, content, os.O_EXCL, 0o600, true)
	if err == nil {
		err = beforePublish(temporary, target)
	}
	if err == nil {
		err = publish(temporary, target)
	}
	if err == nil {
		err = syncDirectory(dir)
	}
	return unlinkTemporary(temporary, err)
}

// durableAtomicWrite is durableAtomicWrite in src/files.mjs: the file and its
// directory are synced, so the replacement survives a power loss.
func durableAtomicWrite(target, content string) error { return durableWrite(target, content, rename) }

// durableAtomicCreate is durableAtomicCreate in src/files.mjs.
func durableAtomicCreate(target, content string) error { return durableWrite(target, content, link) }
