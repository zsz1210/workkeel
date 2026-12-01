package repocheck

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// repositoryFiles returns the regular files under root that are
// documentation and policy inputs, as slash-separated relative paths. In a
// Git work tree whose top level is root these are the files Git sees:
// tracked, or untracked and not ignored (git ls-files --cached --others
// --exclude-standard), so Git-ignored local state such as .workkeel-private/
// is left out, and so are nested repositories and worktrees. Outside a Git
// repository nothing is ignored and every regular file is listed. Symlinks
// are never listed or followed.
func repositoryFiles(root string) ([]string, error) {
	top, err := gitRun(root, "rev-parse", "--show-toplevel")
	if err != nil || !sameDirectory(strings.TrimSpace(top), root) {
		return walkFiles(root)
	}
	out, err := gitRun(root, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	var files []string
	seen := map[string]bool{}
	for _, file := range splitNonEmpty(out, "\x00") {
		if seen[file] {
			continue
		}
		seen[file] = true
		info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(file)))
		if err == nil && info.Mode().IsRegular() {
			files = append(files, file)
		}
	}
	return files, nil
}

// sameDirectory reports whether two paths name the same directory.
func sameDirectory(a, b string) bool {
	left, err := os.Stat(a)
	if err != nil {
		return false
	}
	right, err := os.Stat(b)
	return err == nil && os.SameFile(left, right)
}

// FindRoot returns the repository root at or above start: the first
// directory that holds both go.mod and public-files.json.
func FindRoot(start string) (string, error) {
	directory, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		if regularFile(filepath.Join(directory, "go.mod")) && regularFile(filepath.Join(directory, ManifestPath)) {
			return directory, nil
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			return "", errors.New("no repository root (a directory with go.mod and " + ManifestPath + ") at or above " + start)
		}
		directory = parent
	}
}

// regularFile reports whether name is an existing regular file.
func regularFile(name string) bool {
	info, err := os.Stat(name)
	return err == nil && info.Mode().IsRegular()
}
