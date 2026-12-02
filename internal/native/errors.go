// Package native implements the Workkeel commands in Go: the read-only
// start, status, doctor, policy show, task show|summary|metrics and stats,
// and the writes init, upgrade, policy update and task
// new|claim|handoff|review|rework|close|cancel with the project mutation lock
// and atomic writes they use. They follow the Workkeel 2.x Node
// implementation (each function names the 2.x module and function it
// follows), whose answers the contract tests keep as goldens: output, error
// messages, exit codes and written files match it, except where Workkeel 3
// decided otherwise (see stopError and unsupportedError).
package native

import (
	"errors"
	"fmt"
	"io/fs"
	"syscall"
)

// errStop is matched by every stopError and unsupportedError.
var errStop = errors.New("native: stop")

// stopError is an input that Workkeel 2.x handed to its Node implementation
// and that Workkeel 3 answers with this error instead (WOR-12 9a-6b, the
// DROP rows): a record shaped in a way Workkeel never writes, an odd saved
// CLI request, JSON nested deeper than jsv.MaxDepth, an unreadable working
// directory, PATH unset or empty when Git is needed, a failed mkdir, Git
// that times out, prints too much or cannot start, and similar. Like an
// unsupportedError it passes every JavaScript catch the port reproduces, so
// it never turns into a different result, and Run prints it as the
// command's error. It is raised before any project file changes; one met
// after a write fails the command as an ordinary error (see Run).
type stopError struct{ msg string }

func (e *stopError) Error() string { return e.msg }
func (e *stopError) Unwrap() error { return errStop }

// stopInput is a stopError with a formatted message.
func stopInput(format string, args ...any) error {
	return &stopError{msg: fmt.Sprintf(format, args...)}
}

// afterWriteFailure turns a stop that comes after a file was written into an
// ordinary failure with the same message.
func afterWriteFailure(err error) error { return plain(err.Error()) }

// unsupportedError is an input that Workkeel 3 rejects on purpose although
// Node (Workkeel 2.x) accepts it: a time zone or cutoff year outside the
// generated ICU table, a date that is not ISO 8601, an assess dimension name
// that is not an ASCII identifier, stats --report on a 0.1.0-beta.1 project.
// It travels like a stopError and is raised before any write.
type unsupportedError struct{ msg string }

func (e *unsupportedError) Error() string { return e.msg }
func (e *unsupportedError) Unwrap() error { return errStop }

// unsupported is an unsupportedError with a formatted message.
func unsupported(format string, args ...any) error {
	return &unsupportedError{msg: fmt.Sprintf(format, args...)}
}

// isUnsupported reports whether err is an unsupportedError.
func isUnsupported(err error) bool {
	var u *unsupportedError
	return errors.As(err, &u)
}

// isStop reports whether err is a stopError or an unsupportedError: an error
// that ends the command whatever catch it meets.
func isStop(err error) bool { return errors.Is(err, errStop) }

// swallow is a JavaScript catch block that ignores the error: it returns nil,
// except that a stop is never ignored.
func swallow(err error) error {
	if err != nil && isStop(err) {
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

// errorCode is errorCode in the Workkeel 2.x module files: the code property of
// a caught value.
func errorCode(err error) any {
	var e *jsError
	if errors.As(err, &e) {
		return e.code
	}
	return nil
}

// errorMessage is errorMessage in the Workkeel 2.x module files.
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
