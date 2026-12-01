package main

import (
	"bytes"
	"crypto/sha256"
	hexenc "encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// wkhelper is the script helper program: "exec wkhelper NAME args..." runs the
// helper NAME as its own process, so a script can run it in the background
// (&), read its stdout and stderr and check its exit status like any other
// program. Each helper builds test state the way the script needs it: a
// fixture file, a record edited in place, a held lock. Helpers are registered
// by the helpers_*_test.go files.
//
// A helper reads its environment (WORK, HEAD, ...) from the process, runs in
// the script's current directory and must not change Workkeel state through
// anything but files: the commands under test are run by the script itself.

// helper is one wkhelper command. run returns the exit status; an error is
// printed on stderr as "wkhelper NAME: error" and exits 1.
type helper struct {
	// mjs is the Node helper (in the script's archive) this one replaces;
	// WORKKEEL_HELPER_CROSSCHECK compares the two (see crossCheck).
	mjs string
	// nocross skips the comparison: the helper waits, holds a lock or
	// otherwise cannot be run twice from the same state.
	nocross bool
	run     func(h *hctx) error
}

var helpers = map[string]helper{}

// register adds a helper; a name may be registered only once.
func register(name, mjs string, run func(h *hctx) error) {
	if _, ok := helpers[name]; ok {
		panic("wkhelper: duplicate helper " + name)
	}
	helpers[name] = helper{mjs: mjs, run: run}
}

// registerNoCross adds a helper that the cross-check skips.
func registerNoCross(name, mjs string, run func(h *hctx) error) {
	register(name, mjs, run)
	h := helpers[name]
	h.nocross = true
	helpers[name] = h
}

// hctx is a running helper: its arguments (without the helper name) and its
// standard streams.
type hctx struct {
	name   string
	args   []string
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
	// code is the exit status when run returns nil (process.exitCode).
	code int
}

// arg is args[i], or "" when there are fewer arguments (process.argv[i+2]
// is undefined; helpers that need it fail on their own).
func (h *hctx) arg(i int) string {
	if i < len(h.args) {
		return h.args[i]
	}
	return ""
}

// hasArg reports whether args[i] was given.
func (h *hctx) hasArg(i int) bool { return i < len(h.args) }

func helperMain(args []string) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(os.Stderr, "usage: wkhelper NAME args...")
		return 2
	}
	name, rest := args[0], args[1:]
	hp, ok := helpers[name]
	if !ok {
		_, _ = fmt.Fprintf(os.Stderr, "wkhelper: unknown helper %q\n", name)
		return 2
	}
	if os.Getenv("WORKKEEL_HELPER_CROSSCHECK") != "" && !hp.nocross {
		return crossCheck(name, hp, rest)
	}
	return runHelper(name, hp, rest, os.Stdin, os.Stdout, os.Stderr)
}

func runHelper(name string, hp helper, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	h := &hctx{name: name, args: args, stdin: stdin, stdout: stdout, stderr: stderr}
	if err := hp.run(h); err != nil {
		_, _ = fmt.Fprintf(stderr, "wkhelper %s: %v\n", name, err)
		return 1
	}
	return h.code
}

// --- shared helper functions -------------------------------------------------

// readText is fs.readFileSync(path, "utf8").
func readText(path string) (string, error) {
	data, err := os.ReadFile(path)
	return string(data), err
}

// readJSON is JSON.parse(fs.readFileSync(path, "utf8")).
func readJSON(path string) (jsv.Value, error) {
	text, err := readText(path)
	if err != nil {
		return nil, err
	}
	return parseJSON(text)
}

// parseJSON is JSON.parse(text) with an error that names the text.
func parseJSON(text string) (jsv.Value, error) {
	v, err := jsv.Parse(text)
	if err != nil {
		return nil, fmt.Errorf("JSON.parse: %w: %.80q", err, text)
	}
	return v, nil
}

// readObject reads a JSON file that must hold an object.
func readObject(path string) (*jsv.Object, error) {
	v, err := readJSON(path)
	if err != nil {
		return nil, err
	}
	o := jsv.Obj(v)
	if o == nil {
		return nil, fmt.Errorf("%s: not a JSON object", path)
	}
	return o, nil
}

// writeText is fs.writeFileSync(path, text) (mode 0666 before the umask).
func writeText(path, text string) error { return os.WriteFile(path, []byte(text), 0o666) }

// compactJSON is JSON.stringify(v).
func compactJSON(v jsv.Value) string { return jsv.Compact(v) }

// prettyJSON is JSON.stringify(v, null, 2).
func prettyJSON(v jsv.Value) string { return jsv.Stringify(v) }

// formatJSON is JSON.stringify(v, null, 2) + "\n".
func formatJSON(v jsv.Value) string { return jsv.FormatJSON(v) }

// sha256Hex is the hex SHA-256 of data.
func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hexenc.EncodeToString(sum[:])
}

// fileSHA256 is the hex SHA-256 of the file at path.
func fileSHA256(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return sha256Hex(data), nil
}

// gitOutput runs git in the current directory and returns its trimmed stdout
// (execFileSync("git", args, { encoding: "utf8" }).trim()).
func gitOutput(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, errOut.String())
	}
	return strings.TrimSpace(out.String()), nil
}

// git runs git in the current directory, stdout and stderr discarded unless
// it fails.
func git(args ...string) error {
	_, err := gitOutput(args...)
	return err
}

// mergeObject is { ...base, ...over }: over's keys replace base's in base's
// position, new keys follow in over's order.
func mergeObject(base, over *jsv.Object) *jsv.Object {
	out := base.Clone()
	if over != nil {
		for _, k := range over.Keys() {
			out.Set(k, over.Get(k))
		}
	}
	return out
}

// deepMerge is the recursive merge several helpers use: a non-object (or
// array) over value replaces; objects merge key by key.
func deepMerge(base, over jsv.Value) jsv.Value {
	o := jsv.Obj(over)
	if o == nil {
		return over
	}
	out := jsv.NewObject()
	if b := jsv.Obj(base); b != nil {
		out = b.Clone()
	}
	for _, k := range o.Keys() {
		out.Set(k, deepMerge(jsv.Get(base, k), o.Get(k)))
	}
	return out
}

// envReplacer replaces each @NAME@ (upper-case letters) with $NAME, as
// text.replace(/@([A-Z]+)@/g, (_, name) => process.env[name]) does; an unset
// name becomes "undefined".
func envReplace(text string) string {
	var b strings.Builder
	for i := 0; i < len(text); {
		if text[i] == '@' {
			j := i + 1
			for j < len(text) && text[j] >= 'A' && text[j] <= 'Z' {
				j++
			}
			if j > i+1 && j < len(text) && text[j] == '@' {
				name := text[i+1 : j]
				if v, ok := os.LookupEnv(name); ok {
					b.WriteString(v)
				} else {
					b.WriteString("undefined")
				}
				i = j + 1
				continue
			}
		}
		b.WriteByte(text[i])
		i++
	}
	return b.String()
}

// --- the cross-check (temporary, used while the Node helpers still exist) ----

// crossCheck runs the Node helper $WORK/<mjs> and the Go helper from the same
// starting files and fails unless both leave the same files under $WORK
// (outside every .git directory but .git/workkeel), print the same stdout
// and stderr and exit with the same status. The Go run's result is kept.
// Differences are also appended to $WORKKEEL_HELPER_CROSSCHECK_LOG.
func crossCheck(name string, hp helper, args []string) int {
	work := os.Getenv("WORK")
	mjs := filepath.Join(work, hp.mjs)
	if _, err := os.Stat(mjs); err != nil {
		crossLog(fmt.Sprintf("%s: no Node helper %s\n", name, mjs))
		return runHelper(name, hp, args, os.Stdin, os.Stdout, os.Stderr)
	}
	stdin, _ := io.ReadAll(os.Stdin)
	cwd, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "wkhelper cross-check:", err)
		return 99
	}
	// The starting files are kept beside $WORK; $TMPDIR (inside $WORK, it
	// holds the mutation locks) is left alone and not compared.
	saved, err := os.MkdirTemp(filepath.Dir(work), "wkhelper-cross-")
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "wkhelper cross-check:", err)
		return 99
	}
	defer func() { _ = removeTree(saved) }()
	if err := crossCopy(work, saved); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "wkhelper cross-check:", err)
		return 99
	}
	cmd := exec.Command("node", append([]string{mjs}, args...)...)
	var nodeOut, nodeErr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(stdin), &nodeOut, &nodeErr
	nodeCode := 0
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			_, _ = fmt.Fprintln(os.Stderr, "wkhelper cross-check: node:", err)
			return 99
		}
		nodeCode = exitErr.ExitCode()
	}
	nodeFiles, err := crossTree(work)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "wkhelper cross-check:", err)
		return 99
	}
	if err := crossRestore(saved, work); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "wkhelper cross-check:", err)
		return 99
	}
	// The current directory was removed and copied back: enter the copy.
	if err := os.Chdir(cwd); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "wkhelper cross-check:", err)
		return 99
	}
	var goOut, goErr bytes.Buffer
	goCode := runHelper(name, hp, args, bytes.NewReader(stdin), &goOut, &goErr)
	goFiles, err := crossTree(work)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "wkhelper cross-check:", err)
		return 99
	}
	var problems []string
	if nodeCode != goCode {
		problems = append(problems, fmt.Sprintf("exit: node %d, go %d", nodeCode, goCode))
	}
	if !bytes.Equal(nodeOut.Bytes(), goOut.Bytes()) {
		problems = append(problems, fmt.Sprintf("stdout:\nnode %q\ngo   %q", nodeOut.String(), goOut.String()))
	}
	// Node's error text is not reproduced; a failing helper must fail in both.
	if nodeCode == 0 && !bytes.Equal(nodeErr.Bytes(), goErr.Bytes()) {
		problems = append(problems, fmt.Sprintf("stderr:\nnode %q\ngo   %q", nodeErr.String(), goErr.String()))
	}
	problems = append(problems, crossCompare(nodeFiles, goFiles)...)
	_, _ = os.Stdout.Write(goOut.Bytes())
	_, _ = os.Stderr.Write(goErr.Bytes())
	line := fmt.Sprintf("%s %s %q: ", filepath.Base(work), name, args)
	if len(problems) > 0 {
		crossLog(line + "DIFFER\n  " + strings.Join(problems, "\n  ") + "\n")
		_, _ = fmt.Fprintf(os.Stderr, "wkhelper cross-check %s differs from %s:\n%s\n", name, hp.mjs, strings.Join(problems, "\n"))
		return 99
	}
	crossLog(line + "same\n")
	return goCode
}

func crossLog(text string) {
	path := os.Getenv("WORKKEEL_HELPER_CROSSCHECK_LOG")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	_, _ = f.WriteString(text)
}

// crossTree reads every file under root except inside .git directories
// (.git/workkeel is kept) and the contract harness's snapshot.
func crossTree(root string) (map[string]contractFile, error) {
	files := map[string]contractFile{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			base := d.Name()
			if rel == ".contract-snapshot" || crossSkipTop(rel) || base == ".git" && !crossKeepGit(path) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.Contains("/"+rel, "/.git/") && !strings.Contains(rel, ".git/workkeel/") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			files[rel] = contractFile{mode: fs.ModeSymlink, data: []byte("symlink to " + link)}
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files[rel] = contractFile{mode: info.Mode().Perm(), data: data}
		return nil
	})
	return files, err
}

// crossKeepGit reports whether a .git directory has a workkeel directory to
// compare.
func crossKeepGit(gitDir string) bool {
	_, err := os.Stat(filepath.Join(gitDir, "workkeel"))
	return err == nil
}

func crossCompare(node, goFiles map[string]contractFile) []string {
	var problems []string
	paths := map[string]bool{}
	for p := range node {
		paths[p] = true
	}
	for p := range goFiles {
		paths[p] = true
	}
	sorted := make([]string, 0, len(paths))
	for p := range paths {
		sorted = append(sorted, p)
	}
	sort.Strings(sorted)
	for _, p := range sorted {
		n, inNode := node[p]
		g, inGo := goFiles[p]
		switch {
		case !inGo:
			problems = append(problems, "only node wrote "+p)
		case !inNode:
			problems = append(problems, "only go wrote "+p)
		case n.mode != g.mode:
			problems = append(problems, fmt.Sprintf("%s: mode node %v, go %v", p, n.mode, g.mode))
		case !bytes.Equal(n.data, g.data):
			problems = append(problems, fmt.Sprintf("%s:\nnode %.400q\ngo   %.400q", p, n.data, g.data))
		}
	}
	return problems
}

// objectAt is o[key] when it is an object, else nil.
func objectAt(o *jsv.Object, key string) *jsv.Object {
	if o == nil {
		return nil
	}
	return jsv.Obj(o.Get(key))
}

// arrayAt is o[key] when it is an array.
func arrayAt(o *jsv.Object, key string) ([]jsv.Value, bool) {
	if o == nil {
		return nil, false
	}
	return jsv.Arr(o.Get(key))
}

func errNotObject(path string) error { return fmt.Errorf("%s is not an object", path) }
func errNotArray(path string) error  { return fmt.Errorf("%s is not an array", path) }

// crossSkipTop reports whether rel is a top-level entry of $WORK the
// cross-check leaves alone: $TMPDIR, which holds the mutation locks.
func crossSkipTop(rel string) bool {
	tmp := os.Getenv("TMPDIR")
	work := os.Getenv("WORK")
	if tmp == "" || work == "" {
		return false
	}
	t, err := filepath.Rel(work, tmp)
	return err == nil && filepath.ToSlash(t) == rel
}

// crossCopy copies the top-level entries of work but $TMPDIR to dst.
func crossCopy(work, dst string) error {
	entries, err := os.ReadDir(work)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if crossSkipTop(e.Name()) {
			continue
		}
		src, to := filepath.Join(work, e.Name()), filepath.Join(dst, e.Name())
		info, err := os.Lstat(src)
		if err != nil {
			return err
		}
		switch {
		case info.IsDir():
			err = copyTree(src, to)
		case info.Mode()&fs.ModeSymlink != 0:
			var link string
			if link, err = os.Readlink(src); err == nil {
				err = os.Symlink(link, to)
			}
		default:
			var data []byte
			if data, err = os.ReadFile(src); err == nil {
				if err = os.WriteFile(to, data, info.Mode().Perm()); err == nil {
					err = os.Chmod(to, info.Mode().Perm())
				}
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// crossRestore replaces the top-level entries of work but $TMPDIR with the
// copies in saved.
func crossRestore(saved, work string) error {
	entries, err := os.ReadDir(work)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if crossSkipTop(e.Name()) {
			continue
		}
		path := filepath.Join(work, e.Name())
		remove := os.Remove
		if e.IsDir() {
			remove = removeTree
		}
		if err := remove(path); err != nil {
			return err
		}
	}
	return crossCopy(saved, work)
}

// execCommand is exec.Command; the helpers run programs from the script's PATH.
func execCommand(name string, args ...string) *exec.Cmd { return exec.Command(name, args...) }

// sortJS is Array.prototype.sort on strings: by UTF-16 code units.
func sortJS(s []string) {
	sort.SliceStable(s, func(i, j int) bool { return jsv.Less(s[i], s[j]) })
}
