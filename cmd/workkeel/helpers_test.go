package main

import (
	"bytes"
	"crypto/sha256"
	hexenc "encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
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
	run func(h *hctx) error
}

var helpers = map[string]helper{}

// register adds a helper; a name may be registered only once.
func register(name string, run func(h *hctx) error) {
	if _, ok := helpers[name]; ok {
		panic("wkhelper: duplicate helper " + name)
	}
	helpers[name] = helper{run: run}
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

// execCommand is exec.Command; the helpers run programs from the script's PATH.
func execCommand(name string, args ...string) *exec.Cmd { return exec.Command(name, args...) }

// sortJS is Array.prototype.sort on strings: by UTF-16 code units.
func sortJS(s []string) {
	sort.SliceStable(s, func(i, j int) bool { return jsv.Less(s[i], s[j]) })
}
