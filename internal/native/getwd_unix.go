//go:build unix

package native

import "golang.org/x/sys/unix"

// getwd is process.cwd(): getcwd(3), never $PWD, which can name the
// directory through a symlink or in another letter case.
func getwd() (string, error) {
	wd, err := unix.Getwd()
	return decodedPath(wd), err
}

// noFollowFlags are the open flags readTaskFile adds: O_NOFOLLOW and
// O_NONBLOCK, as Node opens contract inputs.
const noFollowFlags = unix.O_NOFOLLOW | unix.O_NONBLOCK
