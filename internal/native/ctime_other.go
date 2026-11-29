//go:build !darwin && !linux

package native

import "os"

// sameChangeTime has no change time to compare on this platform. Windows is
// outside the Go port's supported platforms; the modification time and size
// checks still apply.
func sameChangeTime(a, b os.FileInfo) bool { return true }
