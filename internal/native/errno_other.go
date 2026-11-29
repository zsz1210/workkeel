//go:build !unix

package native

import (
	"os"
	"syscall"
)

// errnoName has no symbolic names here, so every errno reads as unknown.
func errnoName(syscall.Errno) string { return "" }

// unlink removes a file; Windows-only behavior is a known issue.
func unlink(path string) error { return os.Remove(path) }
