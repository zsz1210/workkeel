//go:build unix

package native

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// errnoName is the symbolic name of an errno, such as "ENOSPC".
func errnoName(errno syscall.Errno) string { return unix.ErrnoName(errno) }

// unlink is unlink(2): unlike os.Remove it never removes a directory, as
// fs.unlink does not.
func unlink(path string) error { return unix.Unlink(path) }
