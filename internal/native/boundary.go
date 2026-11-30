package native

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// The input boundary of this package. Every byte string that enters it from
// outside becomes a Go string in this file, the way Node turns the same
// bytes into a JavaScript string: arguments, environment values, file
// contents read as text, directory entry names, resolved paths, the working
// directory and Git output all go through utf8String (lossy, one U+FFFD per
// invalid sequence). Contract inputs and Git blobs that Node reads with a
// fatal decoder are read as bytes here and checked with utf8.Valid before
// conversion. TestInputBoundary fails when other code reads such input
// directly. The package does not read stdin.

// utf8String decodes bytes as Node's utf8 Buffer decoding does (the WHATWG
// UTF-8 decoder): each maximal invalid subsequence becomes one U+FFFD, so
// the bytes ff fe are two replacement characters, not one. A lossy decoding
// that merged them could make a raw file name equal an approved path.
func utf8String(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var out strings.Builder
	needed, seen := 0, 0
	var cp rune
	lower, upper := byte(0x80), byte(0xBF)
	for i := 0; i < len(b); i++ {
		c := b[i]
		if needed == 0 {
			switch {
			case c <= 0x7F:
				out.WriteByte(c)
			case c >= 0xC2 && c <= 0xDF:
				needed, cp = 1, rune(c&0x1F)
			case c >= 0xE0 && c <= 0xEF:
				switch c {
				case 0xE0:
					lower = 0xA0
				case 0xED:
					upper = 0x9F
				}
				needed, cp = 2, rune(c&0x0F)
			case c >= 0xF0 && c <= 0xF4:
				switch c {
				case 0xF0:
					lower = 0x90
				case 0xF4:
					upper = 0x8F
				}
				needed, cp = 3, rune(c&0x07)
			default:
				out.WriteRune(utf8.RuneError)
			}
			continue
		}
		if c < lower || c > upper {
			// The sequence ends before this byte, which is read again.
			needed, seen, cp, lower, upper = 0, 0, 0, 0x80, 0xBF
			out.WriteRune(utf8.RuneError)
			i--
			continue
		}
		lower, upper = 0x80, 0xBF
		cp = cp<<6 | rune(c&0x3F)
		if seen++; seen == needed {
			out.WriteRune(cp)
			needed, seen, cp = 0, 0, 0
		}
	}
	if needed != 0 {
		out.WriteRune(utf8.RuneError)
	}
	return out.String()
}

// decodeArgs is process.argv: each argument decoded from its bytes.
func decodeArgs(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = utf8String([]byte(a))
	}
	return out
}

// getenv is process.env[name] (or the getenv os.tmpdir and os.homedir use):
// "" when unset, the decoded value otherwise.
func getenv(name string) string { return utf8String([]byte(os.Getenv(name))) }

// lookupEnv is getenv that reports whether the variable is set.
func lookupEnv(name string) (string, bool) {
	v, ok := os.LookupEnv(name)
	return utf8String([]byte(v)), ok
}

// environ is the environment for a child process Node starts with
// process.env: Node passes the decoded values, which differ from the raw
// bytes when they are not UTF-8. That child would see other bytes than a Go
// child, so such an environment goes to Node.
func environ() ([]string, error) {
	env := os.Environ()
	for _, kv := range env {
		if !utf8.ValidString(kv) {
			return nil, needNode("environment entry is not UTF-8")
		}
	}
	return env, nil
}

// readTextFile is fs.readFile(path, "utf8"): the bytes decoded lossily.
func readTextFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return utf8String(data), nil
}

// readAllLimited reads at most n bytes of a file Node reads with a fatal
// decoder; the caller checks utf8.Valid before converting.
func readAllLimited(f *os.File, n int64) ([]byte, error) { return io.ReadAll(io.LimitReader(f, n)) }

// readDirNames is fs.readdir(dir): entry names decoded from their bytes.
func readDirNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = utf8String([]byte(e.Name()))
	}
	return names, nil
}

// forEachDirEntry is a for await loop over fs.opendir(dir): it reads the
// entries in small batches, in directory order and with their types, and stops
// at the first error fn returns, so a bound holds without reading the whole
// directory. Callers decode names with utf8String.
func forEachDirEntry(dir string, fn func(os.DirEntry) error) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	for {
		entries, err := f.ReadDir(64)
		for _, entry := range entries {
			if err := fn(entry); err != nil {
				return err
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// evalSymlinks resolves symlinks; the result is decoded as fs.realpath's is.
func evalSymlinks(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	return utf8String([]byte(resolved)), err
}

// decodedPath decodes a path the kernel reported.
func decodedPath(p string) string { return utf8String([]byte(p)) }

// pathMissing reports a PATH that is unset or empty. Node then gives Git no
// PATH, or the value of Path, and libuv looks the file up in its default
// directories; exec would find nothing. Run hands every native command to Node
// before it starts in that case, and gitCommand checks again.
func pathMissing() bool {
	path, ok := os.LookupEnv("PATH")
	return !ok || path == ""
}

// gitCommand is exec.CommandContext for git. exec finds "git" through this
// process's raw PATH, while Node's execFile finds it through the decoded
// PATH it gives the child; when PATH is not UTF-8 those can name different
// directories, so such a PATH goes to Node before Git is looked up, as does
// a missing one (see pathMissing). Every command that runs Git looks it up
// before it writes anything. An argument can hold a path from JSON with a
// lone surrogate (WTF-8 here); execFile encodes each argument to UTF-8 with
// U+FFFD in its place, so Git gets wellFormed(arg). Error messages keep the
// argument as given, as Node's do.
func gitCommand(ctx context.Context, args []string) (*exec.Cmd, error) {
	if pathMissing() {
		return nil, needNode("PATH is unset or empty")
	}
	if path, ok := os.LookupEnv("PATH"); ok && !utf8.ValidString(path) {
		return nil, needNode("PATH is not UTF-8")
	}
	encoded := make([]string, len(args))
	for i, arg := range args {
		encoded[i] = wellFormed(arg)
	}
	return exec.CommandContext(ctx, "git", encoded...), nil
}
