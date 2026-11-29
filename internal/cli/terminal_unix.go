//go:build unix

package cli

import (
	"os"

	"golang.org/x/sys/unix"
)

// terminalForeground reports whether this process belongs to the foreground
// process group of its controlling terminal. Only then can a SIGINT it
// receives have come from the terminal, which also delivers it to Node.
func terminalForeground() bool {
	tty, err := os.Open("/dev/tty")
	if err != nil {
		return false
	}
	defer func() { _ = tty.Close() }()
	pgrp, err := unix.IoctlGetInt(int(tty.Fd()), unix.TIOCGPGRP)
	return err == nil && pgrp == unix.Getpgrp()
}
