// Package native implements Workkeel commands in Go: the read-only start,
// status, doctor, policy show, task show|summary|metrics and stats, and the
// writes init, upgrade, policy update and task
// new|claim|handoff|review|rework|close|cancel with the project mutation lock
// and atomic writes they use. The Node modules under src/ are the
// specification; each function names the Node function it follows. Output,
// error messages, exit codes and written files must match Node.
//
// A few rarely used inputs need Node-only behavior that this package does not
// reproduce (see needNode). The command then returns ErrNeedNode before it
// prints anything, and the caller runs the Node CLI instead. A write returns
// it before the task record or project files change.
package native

import (
	"errors"
	"fmt"
	"io/fs"
	"syscall"
)

// ErrNeedNode reports that this input needs the Node implementation. Nothing
// has been printed when it is returned.
var ErrNeedNode = errors.New("native: input needs the Node implementation")

type needNodeError struct{ reason string }

func (e *needNodeError) Error() string { return "native: needs Node: " + e.reason }
func (e *needNodeError) Unwrap() error { return ErrNeedNode }

// needNode marks an input the Go port does not reproduce exactly.
func needNode(reason string) error { return &needNodeError{reason} }

// isNeedNode reports whether err asks for the Node implementation.
func isNeedNode(err error) bool { return errors.Is(err, ErrNeedNode) }

// swallow is a JavaScript catch block that ignores the error: it returns nil,
// except that a request for Node is never ignored.
func swallow(err error) error {
	if err != nil && isNeedNode(err) {
		return err
	}
	return nil
}

// jsError is a JavaScript Error: a message and an optional code property.
type jsError struct {
	msg  string
	code any // string errno name, int exit status, or nil
}

func (e *jsError) Error() string { return e.msg }

func newError(format string, args ...any) error {
	return &jsError{msg: fmt.Sprintf(format, args...)}
}

// plain is new Error(message) without formatting.
func plain(msg string) error { return &jsError{msg: msg} }

// errorCode is errorCode in src/files.mjs: the code property of a caught value.
func errorCode(err error) any {
	var e *jsError
	if errors.As(err, &e) {
		return e.code
	}
	return nil
}

// errorMessage is errorMessage in src/files.mjs.
func errorMessage(err error) string { return err.Error() }

var errnoNames = map[syscall.Errno][2]string{
	syscall.ENOENT:       {"ENOENT", "no such file or directory"},
	syscall.ENOTDIR:      {"ENOTDIR", "not a directory"},
	syscall.EACCES:       {"EACCES", "permission denied"},
	syscall.EPERM:        {"EPERM", "operation not permitted"},
	syscall.ELOOP:        {"ELOOP", "too many symbolic links encountered"},
	syscall.ENAMETOOLONG: {"ENAMETOOLONG", "name too long"},
	syscall.EISDIR:       {"EISDIR", "illegal operation on a directory"},
	syscall.EMFILE:       {"EMFILE", "too many open files"},
	syscall.EIO:          {"EIO", "i/o error"},
	syscall.ENXIO:        {"ENXIO", "no such device or address"},
	syscall.EAGAIN:       {"EAGAIN", "resource temporarily unavailable"},
	syscall.EINVAL:       {"EINVAL", "invalid argument"},
	syscall.EBUSY:        {"EBUSY", "resource busy or locked"},
	syscall.EEXIST:       {"EEXIST", "file already exists"},
	syscall.EBADF:        {"EBADF", "bad file descriptor"},
	syscall.ENOMEM:       {"ENOMEM", "not enough memory"},
	syscall.EFBIG:        {"EFBIG", "file too large"},
}

// fsError converts a Go file system error to the error Node's fs module
// throws for the same failure: "CODE: description, syscall 'path'".
func fsError(err error, syscallName, path string) error {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		if errors.Is(err, fs.ErrNotExist) {
			errno = syscall.ENOENT
		} else {
			return &jsError{msg: err.Error()}
		}
	}
	name, ok := errnoNames[errno]
	if !ok {
		return needNode("unmapped errno " + errno.Error())
	}
	return &jsError{msg: fmt.Sprintf("%s: %s, %s '%s'", name[0], name[1], syscallName, path), code: name[0]}
}
