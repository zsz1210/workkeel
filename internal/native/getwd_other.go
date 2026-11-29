//go:build !unix

package native

import "os"

func getwd() (string, error) { return os.Getwd() }

// noFollowFlags is empty where open has no O_NOFOLLOW; readTaskFile still
// refuses symlink components through its lstat checks.
const noFollowFlags = 0
