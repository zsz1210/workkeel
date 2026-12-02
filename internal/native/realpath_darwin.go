package native

import (
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

// pathMax is a variable so the F_GETPATH buffer is heap allocated and cannot
// move while the kernel writes to it.
var pathMax = unix.PathMax

// canonicalCase returns resolved with the letter case the file system stores,
// as macOS realpath(3) (and so Node's fs.realpath) returns it on a
// case-insensitive volume. resolved has no symlinks left. The kernel's path
// for the open file is used only when it differs from resolved in case alone;
// a firmlink or an unreadable entry keeps resolved as it is.
func canonicalCase(resolved string) string {
	fd, err := unix.Open(resolved, unix.O_EVTONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		return resolved
	}
	defer func() { _ = unix.Close(fd) }()
	buf := make([]byte, pathMax)
	if _, err := unix.FcntlInt(uintptr(fd), unix.F_GETPATH, int(uintptr(unsafe.Pointer(&buf[0])))); err != nil {
		return resolved
	}
	n := 0
	for n < len(buf) && buf[n] != 0 {
		n++
	}
	kernel := decodedPath(string(buf[:n]))
	if kernel != resolved && strings.EqualFold(kernel, resolved) {
		return kernel
	}
	return resolved
}
