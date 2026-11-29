package native

import (
	"os"
	"syscall"
)

func sameChangeTime(a, b os.FileInfo) bool {
	sa, okA := a.Sys().(*syscall.Stat_t)
	sb, okB := b.Sys().(*syscall.Stat_t)
	return okA && okB && sa.Ctimespec == sb.Ctimespec
}
