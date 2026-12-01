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

// afterWriteFailure turns a request for Node that comes after a file was
// written into an ordinary failure with the reason.
func afterWriteFailure(err error) error {
	var n *needNodeError
	if errors.As(err, &n) {
		return plain(n.reason)
	}
	return plain(err.Error())
}

// unsupportedError is an input that Workkeel 3 rejects on purpose although
// Node (Workkeel 2.x) accepts it: a time zone or cutoff year outside the
// generated ICU table, a date that is not ISO 8601, an assess dimension name
// that is not an ASCII identifier, stats --report on a 0.1.0-beta.1 project.
// It matches ErrNeedNode, so it passes every JavaScript catch the port
// reproduces exactly as a hand-off does and never turns into a different
// result; Run then prints it as the command's error instead of running Node.
// Like a hand-off it is raised before any write.
type unsupportedError struct{ msg string }

func (e *unsupportedError) Error() string { return e.msg }
func (e *unsupportedError) Unwrap() error { return ErrNeedNode }

// unsupported is an unsupportedError with a formatted message.
func unsupported(format string, args ...any) error {
	return &unsupportedError{msg: fmt.Sprintf(format, args...)}
}

// isUnsupported reports whether err is an unsupportedError.
func isUnsupported(err error) bool {
	var u *unsupportedError
	return errors.As(err, &u)
}

// isNeedNode reports whether err asks for the Node implementation, or is an
// unsupportedError, which travels the same way (see Run).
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

// nodeErrno names an errno the way Node's fs errors do: the libuv name and
// description, or "Unknown system error -N" for both when libuv has none
// (EDQUOT, for example). ok is false when err carries no errno.
func nodeErrno(err error) (code, description string, ok bool) {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		if !errors.Is(err, fs.ErrNotExist) {
			return "", "", false
		}
		errno = syscall.ENOENT
	}
	if message, known := uvMessages[errnoName(errno)]; known {
		return errnoName(errno), message, true
	}
	unknown := fmt.Sprintf("Unknown system error -%d", int(errno))
	return unknown, unknown, true
}

// fsError converts a Go file system error to the error Node's fs module
// throws for the same failure on a path: "CODE: description, syscall 'path'".
func fsError(err error, syscallName, path string) error {
	code, description, ok := nodeErrno(err)
	if !ok {
		return &jsError{msg: err.Error()}
	}
	return &jsError{msg: fmt.Sprintf("%s: %s, %s '%s'", code, description, syscallName, path), code: code}
}

// handleError is the error Node throws for a failed operation on an open
// file handle (write, fsync, close): "CODE: description, syscall", no path.
func handleError(err error, syscallName string) error {
	code, description, ok := nodeErrno(err)
	if !ok {
		return &jsError{msg: err.Error()}
	}
	return &jsError{msg: fmt.Sprintf("%s: %s, %s", code, description, syscallName), code: code}
}

// linkError is Node's two-path fs error: "CODE: description, syscall 'a' -> 'b'".
func linkError(err error, syscallName, from, to string) error {
	code, description, ok := nodeErrno(err)
	if !ok {
		return &jsError{msg: err.Error()}
	}
	return &jsError{msg: fmt.Sprintf("%s: %s, %s '%s' -> '%s'", code, description, syscallName, from, to), code: code}
}
