package native

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/zsz1210/workkeel/internal/jsv"
)

const maxContractBytes = 1024 * 1024

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// sha256String is sha256 in src/files.mjs for a JavaScript string: lone
// surrogates are encoded as U+FFFD.
func sha256String(s string) string { return sha256Hex([]byte(wellFormed(s))) }

// wellFormed replaces lone surrogates (WTF-8) with U+FFFD, as Node encodes
// strings to UTF-8.
func wellFormed(s string) string {
	if !strings.Contains(s, "\xed") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := jsv.DecodeRune(s[i:])
		if r >= 0xD800 && r < 0xE000 {
			b.WriteRune(utf8.RuneError)
		} else {
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}

// parseJSON is JSON.parse for every JSON read in this package. Text nested
// deeper than jsv.MaxDepth goes to Node before anything uses it: Node parses it
// but overflows its stack in the recursive code that then reads the value, so
// where it fails, and with which message, is Node's to say. Any other error is
// jsv.ErrSyntax, a JSON.parse SyntaxError.
func parseJSON(text string) (jsv.Value, error) {
	v, err := jsv.Parse(text)
	if errors.Is(err, jsv.ErrTooDeep) {
		return nil, needNode("JSON nested deeper than 256 levels")
	}
	return v, err
}

// parseNestedJSON is JSON.parse for a document whose deep parts Node only
// skips or compares by identity: text nested deeper than jsv.MaxDepth is
// parsed, and each such part is a *jsv.Deep (see jsv.ParseNested). A caller
// that would stringify or walk a value holding one hands it to Node. Any
// error is jsv.ErrSyntax, a JSON.parse SyntaxError.
func parseNestedJSON(text string) (jsv.Value, error) { return jsv.ParseNested(text) }

// nodeRecursionSafe is a nesting depth that Node's recursive JSON.stringify
// and Array.prototype.join reach without overflowing the stack (Node 24
// overflows near 7,700 and 2,800 levels from the top of a fresh stack). A
// deeper value goes to Node, whose stack decides.
const nodeRecursionSafe = 1024

// digest is sha256(formatJson(value)), the record digest used throughout.
func digest(v jsv.Value) string { return sha256String(jsv.FormatJSON(v)) }

// resolvePath is path.resolve(p): an absolute, cleaned path, relative ones
// taken from the process working directory.
func resolvePath(p string) (string, error) {
	if filepath.IsAbs(p) {
		return filepath.Clean(p), nil
	}
	wd, err := getwd()
	if err != nil {
		return "", needNode("getcwd: " + err.Error())
	}
	return filepath.Join(wd, p), nil
}

// A path string from JSON can hold a lone surrogate (WTF-8 here). Node's fs
// functions encode a path to UTF-8 with each lone surrogate as U+FFFD, and the
// error they throw names that encoded path, so the helpers below call the file
// system with wellFormed(path) and name it in their errors. A caller that
// compares a path with a result keeps its own string, as Node does.

// realpath is fs.promises.realpath.
func realpath(path string) (string, error) {
	path = wellFormed(path)
	abs, err := resolvePath(path)
	if err != nil {
		return "", err
	}
	resolved, err := evalSymlinks(abs)
	if err != nil {
		return "", fsError(err, "realpath", path)
	}
	return canonicalCase(resolved), nil
}

// lstat is fs.promises.lstat.
func lstat(path string) (os.FileInfo, error) {
	path = wellFormed(path)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fsError(err, "lstat", path)
	}
	return info, nil
}

var unsafePathChars = regexp.MustCompile(`[\\\x00-\x1f\x7f*?\[\]{}:]`)

// repositoryPath is repositoryPath in src/task-contract.mjs.
func repositoryPath(v jsv.Value, allowRoot bool) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	if allowRoot && s == "." {
		return true
	}
	if s == "" || jsv.Trim(s) != s || unsafePathChars.MatchString(s) || strings.HasPrefix(s, "/") {
		return false
	}
	for _, part := range strings.Split(s, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

type taskFile struct {
	content     string
	digest      string
	bytesDigest string
}

// readTaskFile is readTaskFile in src/task-contract.mjs: a bounded read of a
// regular repository file with no symlink components. A source with a lone
// surrogate is looked up, opened and named in errors as U+FFFD, and its final
// realpath, which then holds U+FFFD, never equals current: Node reports such
// a file as changed while reading.
func readTaskFile(target, source string, preserveBOM bool) (taskFile, error) {
	if !repositoryPath(source, false) {
		return taskFile{}, plain("Contract input must be a normalized repository-relative file path")
	}
	root, err := realpath(target)
	if err != nil {
		return taskFile{}, err
	}
	current := root
	parts := strings.Split(source, "/")
	for i, part := range parts {
		current = filepath.Join(current, part)
		info, err := lstat(current)
		if err != nil {
			return taskFile{}, err
		}
		symlink := info.Mode()&os.ModeSymlink != 0
		if symlink || (i < len(parts)-1 && !info.IsDir()) || (i == len(parts)-1 && !info.Mode().IsRegular()) {
			return taskFile{}, plain("Contract input must be a regular file with no symlink components")
		}
	}
	name := wellFormed(current)
	file, err := os.OpenFile(name, os.O_RDONLY|noFollowFlags, 0)
	if err != nil {
		return taskFile{}, fsError(err, "open", name)
	}
	defer func() { _ = file.Close() }()
	before, err := file.Stat()
	if err != nil {
		return taskFile{}, fsError(err, "fstat", name)
	}
	if !before.Mode().IsRegular() || before.Size() > maxContractBytes {
		return taskFile{}, plain("Contract input must be a regular JSON file of at most 1 MiB")
	}
	data, err := readAllLimited(file, maxContractBytes+1)
	if err != nil {
		return taskFile{}, fsError(err, "read", name)
	}
	if len(data) > maxContractBytes {
		return taskFile{}, plain("Contract input exceeds 1 MiB")
	}
	after, err := file.Stat()
	if err != nil {
		return taskFile{}, fsError(err, "fstat", name)
	}
	entry, err := lstat(current)
	if err != nil {
		return taskFile{}, err
	}
	again, err := realpath(current)
	if err != nil {
		return taskFile{}, err
	}
	if !os.SameFile(before, entry) || entry.Mode()&os.ModeSymlink != 0 || before.Size() != after.Size() ||
		!before.ModTime().Equal(after.ModTime()) || !sameChangeTime(before, after) || again != current {
		return taskFile{}, plain("Contract input changed while reading")
	}
	if !utf8.Valid(data) {
		return taskFile{}, plain("Contract input is not valid UTF-8")
	}
	content := string(data)
	if !preserveBOM {
		content = strings.TrimPrefix(content, "\uFEFF")
	}
	return taskFile{content: content, digest: sha256String(content), bytesDigest: sha256Hex(data)}, nil
}

type contractInput struct {
	document jsv.Value
	digest   string
}

// readTaskContractInput is readTaskContractInput in src/task-contract.mjs.
func readTaskContractInput(target, source string) (contractInput, error) {
	file, err := readTaskFile(target, source, false)
	if err != nil {
		return contractInput{}, err
	}
	doc, err := parseJSON(file.content)
	if isNeedNode(err) {
		return contractInput{}, err
	}
	if err != nil {
		return contractInput{}, plain("Contract input is not valid JSON")
	}
	return contractInput{document: doc, digest: file.digest}, nil
}

// existsEntry is existsEntry in src/workkeel-project.mjs.
func existsEntry(target, relative string) (bool, error) {
	p := wellFormed(filepath.Join(target, relative))
	if _, err := os.Lstat(p); err != nil {
		if errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
			return false, nil
		}
		return false, fsError(err, "lstat", p)
	}
	return true, nil
}

var internalDirectory = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

// safeDirectory is safeDirectory in src/workkeel-project.mjs (read-only form).
func safeDirectory(target, relative string) (string, error) {
	current, err := realpath(target)
	if err != nil {
		return "", err
	}
	if relative == "." {
		return current, nil
	}
	parts, err := internalDirectoryParts(relative)
	if err != nil {
		return "", err
	}
	for _, part := range parts {
		current = filepath.Join(current, part)
		info, err := lstat(current)
		if err != nil {
			return "", err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", plain("Project directories must not contain symlinks or non-directories")
		}
	}
	return current, nil
}

// internalDirectoryParts checks an internal directory path as safeDirectory
// does and returns its components.
func internalDirectoryParts(relative string) ([]string, error) {
	if !internalDirectory.MatchString(relative) {
		return nil, plain("Unsafe internal directory")
	}
	parts := strings.Split(relative, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return nil, plain("Unsafe internal directory")
		}
	}
	return parts, nil
}

// readdirSorted is (await fs.readdir(dir)).sort(): names in UTF-16 order.
func readdirSorted(dir string) ([]string, error) {
	names, err := readDirNames(dir)
	if err != nil {
		return nil, fsError(err, "scandir", dir)
	}
	sortStrings(names)
	return names, nil
}
