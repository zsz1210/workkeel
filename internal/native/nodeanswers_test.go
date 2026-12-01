package native

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

// Node's answers to the cross-checks in this package are kept in
// testdata/node-answers/TEST.json (and TEST.2.json, ... for a large test;
// see writeNodeAnswers) (WOR-12 9a-6a), so the tests compare the Go
// port with the Node modules without running Node. An answer is the stdout
// of one Node snippet, keyed by the SHA-256 of the snippet, its stdin and its
// TZ setting; the snippet's prelude (which names this checkout's src/) is not
// part of the key. WORKKEEL_NODE_ANSWERS chooses the mode:
//
//   - replay (the default): return the stored answer; a missing one fails.
//   - check: run Node as well and fail if its answer differs from the stored
//     one (drift), then return the stored answer.
//   - record: run Node and store its answers; each test's file is rewritten
//     with the answers this run asked for.
//
// The answers come from the Node CLI 2.x at 776ed937 (Workkeel 2.1.0) with
// Node 24.20.0. Re-record with:
//
//	WORKKEEL_NODE_ANSWERS=record go test ./internal/native/ ./internal/jsv/
//	WORKKEEL_NODE_ANSWERS=check go test ./internal/native/ ./internal/jsv/

const nodeAnswersEnv = "WORKKEEL_NODE_ANSWERS"

// nodeAnswerFile is one test's answers by key. Answers that are not UTF-8
// are stored as {"base64": ...}.
type nodeAnswerFile map[string]nodeAnswerText

type nodeAnswerText []byte

func (a nodeAnswerText) MarshalJSON() ([]byte, error) {
	if utf8.Valid(a) {
		return marshalAnswer(string(a))
	}
	return marshalAnswer(map[string]string{"base64": base64.StdEncoding.EncodeToString(a)})
}

func (a *nodeAnswerText) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*a = []byte(s)
		return nil
	}
	var obj struct {
		Base64 string `json:"base64"`
	}
	if err := json.Unmarshal(b, &obj); err != nil {
		return err
	}
	data, err := base64.StdEncoding.DecodeString(obj.Base64)
	*a = data
	return err
}

func marshalAnswer(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(v)
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), err
}

var nodeAnswers = struct {
	sync.Mutex
	loaded   map[string]nodeAnswerFile // replay, check: by test
	recorded map[string]nodeAnswerFile // record: by test
}{loaded: map[string]nodeAnswerFile{}, recorded: map[string]nodeAnswerFile{}}

// hiddenDir is a directory that a snippet's input or answer may name. Stored
// answers and keys name it by Name (and its real path by Name_REAL), so they
// are the same in every checkout and temporary directory.
type hiddenDir struct{ Path, Name string }

// dirHider returns replacers that hide the directories (the package
// directory always, as $PKG) and show them again. Both the plain path and its
// JSON-escaped form are replaced.
func dirHider(t *testing.T, dirs []hiddenDir) (hide, show *strings.Replacer) {
	t.Helper()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dirs = append([]hiddenDir{{cwd, "$PKG"}}, dirs...)
	type pair struct{ path, name string }
	var hidden, shown []pair
	for _, d := range dirs {
		// The real path is named $X_REAL; when the path is real already
		// (as on most Linux hosts), $X_REAL in a stored answer shows as it.
		real, err := filepath.EvalSymlinks(d.Path)
		if err != nil {
			real = d.Path
		}
		hidden = append(hidden, pair{d.Path, d.Name})
		if real != d.Path {
			hidden = append(hidden, pair{real, d.Name + "_REAL"})
		}
		shown = append(shown, pair{d.Path, d.Name}, pair{real, d.Name + "_REAL"})
	}
	// Longer first, so no path is cut by one it contains; on show, longer
	// names first, so $X_REAL is not read as $X.
	sort.SliceStable(hidden, func(i, j int) bool { return len(hidden[i].path) > len(hidden[j].path) })
	var h []string
	for _, p := range hidden {
		q, _ := json.Marshal(p.path)
		h = append(h, string(q[1:len(q)-1]), p.name, p.path, p.name)
	}
	sort.SliceStable(shown, func(i, j int) bool { return len(shown[i].name) > len(shown[j].name) })
	var s []string
	for _, p := range shown {
		s = append(s, p.name, p.path)
	}
	return strings.NewReplacer(h...), strings.NewReplacer(s...)
}

// nodeAnswer returns Node's answer to a snippet: stored, or from run
// (check, record). tz is "" when TZ is left as it is. The directories in
// dirs, and the package directory, are hidden in the key and the stored
// answer (see hiddenDir); the answer returned names them again.
func nodeAnswer(t *testing.T, script string, stdin []byte, tz string, run func() []byte, dirs ...hiddenDir) []byte {
	t.Helper()
	hide, show := dirHider(t, dirs)
	stdin = []byte(hide.Replace(string(stdin)))
	exec := run
	run = func() []byte { return []byte(hide.Replace(string(exec()))) }
	shown := func(b []byte) []byte { return []byte(show.Replace(string(b))) }
	return shown(storedNodeAnswer(t, script, stdin, tz, run, shown))
}

// hasNodeAnswer tells whether an answer is stored for the snippet, input and
// TZ key (with the package directory hidden, as nodeAnswer does).
func hasNodeAnswer(t *testing.T, script string, stdin []byte, tz string) bool {
	t.Helper()
	hide, _ := dirHider(t, nil)
	sum := sha256.Sum256([]byte(script + "\x00" + hide.Replace(string(stdin)) + "\x00" + tz))
	test, _, _ := strings.Cut(t.Name(), "/")
	nodeAnswers.Lock()
	defer nodeAnswers.Unlock()
	file, ok := nodeAnswers.loaded[test]
	if !ok {
		var err error
		if file, err = loadNodeAnswers(filepath.Join("testdata", "node-answers"), test); err != nil {
			return false
		}
		nodeAnswers.loaded[test] = file
	}
	_, ok = file[hex.EncodeToString(sum[:])]
	return ok
}

// storedNodeAnswer returns the stored answer (record mode: run's answer,
// stored). Check mode compares the stored answer with run's after show, which
// names the directories again: a stored $X_REAL and a live $X are the same
// path where it is real already.
func storedNodeAnswer(t *testing.T, script string, stdin []byte, tz string, run func() []byte, show func([]byte) []byte) []byte {
	t.Helper()
	sum := sha256.Sum256([]byte(script + "\x00" + string(stdin) + "\x00" + tz))
	key := hex.EncodeToString(sum[:])
	test, _, _ := strings.Cut(t.Name(), "/")
	dir := filepath.Join("testdata", "node-answers")
	path := filepath.Join(dir, test+".json")
	mode := os.Getenv(nodeAnswersEnv)
	switch mode {
	case "record":
		out := run()
		nodeAnswers.Lock()
		defer nodeAnswers.Unlock()
		file, ok := nodeAnswers.recorded[test]
		if !ok {
			file = nodeAnswerFile{}
			nodeAnswers.recorded[test] = file
		}
		if old, ok := file[key]; ok && !bytes.Equal(old, out) {
			t.Fatalf("Node answered the same snippet, input and TZ key %s two ways in one recording", key)
		}
		file[key] = out
		if err := writeNodeAnswers(dir, test, file); err != nil {
			t.Fatal(err)
		}
		return out
	case "", "replay", "check":
	default:
		t.Fatalf("%s=%q: want replay, check or record", nodeAnswersEnv, mode)
	}
	nodeAnswers.Lock()
	file, ok := nodeAnswers.loaded[test]
	if !ok {
		var err error
		file, err = loadNodeAnswers(dir, test)
		if err != nil {
			nodeAnswers.Unlock()
			t.Fatalf("Node answers for %s: %v; record them with %s=record", test, err, nodeAnswersEnv)
		}
		nodeAnswers.loaded[test] = file
	}
	want, ok := file[key]
	nodeAnswers.Unlock()
	if !ok {
		t.Fatalf("no stored Node answer %s in %s for this snippet and input; record it with %s=record", key, path, nodeAnswersEnv)
	}
	if mode == "check" {
		if got, want := show(run()), show(want); !bytes.Equal(got, want) {
			at := 0
			for at < len(got) && at < len(want) && got[at] == want[at] {
				at++
			}
			show := func(b []byte) []byte { return b[max(0, at-80):min(len(b), at+80)] }
			t.Fatalf("Node answer drift: %s answer %s (%d bytes stored, %d from node) differs at byte %d:\nstored: %q\nnode:   %q",
				path, key, len(want), len(got), at, show(want), show(got))
		}
	}
	return want
}

// Stored answers are cut into pieces of at most answerPiece bytes, keyed
// KEY#0, KEY#1, ..., and the pieces are packed in key order into files of at
// most answerFile bytes, TEST.json, TEST.2.json, ..., so no file is larger
// than the publication check allows (2 MiB).
const (
	answerPiece = 256 << 10
	answerFile  = 1536 << 10
)

// writeNodeAnswers writes a test's answers and removes files of an earlier,
// larger recording.
func writeNodeAnswers(dir, test string, file nodeAnswerFile) error {
	keys := make([]string, 0, len(file))
	for k := range file {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var files [][]byte
	var buf bytes.Buffer
	flush := func() {
		if buf.Len() > 0 {
			files = append(files, append([]byte("{\n"), append(bytes.TrimSuffix(buf.Bytes(), []byte(",\n")), "\n}\n"...)...))
			buf.Reset()
		}
	}
	for _, k := range keys {
		for i, piece := range answerPieces(file[k]) {
			v, err := piece.MarshalJSON()
			if err != nil {
				return err
			}
			entry := fmt.Sprintf("  %q: %s,\n", fmt.Sprintf("%s#%d", k, i), bytes.ReplaceAll(v, []byte("\n"), []byte("\n  ")))
			if buf.Len()+len(entry) > answerFile {
				flush()
			}
			buf.WriteString(entry)
		}
	}
	flush()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	old, err := filepath.Glob(filepath.Join(dir, test+".*.json"))
	if err != nil {
		return err
	}
	for _, p := range append(old, filepath.Join(dir, test+".json")) {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	for i, data := range files {
		name := test + ".json"
		if i > 0 {
			name = fmt.Sprintf("%s.%d.json", test, i+1)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// answerPieces cuts an answer into pieces, at UTF-8 character boundaries
// when it is UTF-8.
func answerPieces(a nodeAnswerText) []nodeAnswerText {
	if len(a) == 0 {
		return []nodeAnswerText{a}
	}
	valid := utf8.Valid(a)
	var out []nodeAnswerText
	for len(a) > 0 {
		n := min(answerPiece, len(a))
		for valid && n < len(a) && !utf8.RuneStart(a[n]) {
			n--
		}
		out = append(out, a[:n])
		a = a[n:]
	}
	return out
}

// loadNodeAnswers reads a test's answer files and joins the pieces.
func loadNodeAnswers(dir, test string) (nodeAnswerFile, error) {
	more, err := filepath.Glob(filepath.Join(dir, test+".*.json"))
	if err != nil {
		return nil, err
	}
	pieces := map[string]map[int]nodeAnswerText{}
	for _, p := range append([]string{filepath.Join(dir, test+".json")}, more...) {
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		var part map[string]nodeAnswerText
		if err := json.Unmarshal(data, &part); err != nil {
			return nil, fmt.Errorf("%s: %v", p, err)
		}
		for k, v := range part {
			key, index, ok := strings.Cut(k, "#")
			i, err := strconv.Atoi(index)
			if !ok || err != nil {
				return nil, fmt.Errorf("%s: bad answer key %q", p, k)
			}
			if pieces[key] == nil {
				pieces[key] = map[int]nodeAnswerText{}
			}
			pieces[key][i] = v
		}
	}
	file := nodeAnswerFile{}
	for key, ps := range pieces {
		var a []byte
		for i := 0; i < len(ps); i++ {
			p, ok := ps[i]
			if !ok {
				return nil, fmt.Errorf("answer %s: piece %d is missing", key, i)
			}
			a = append(a, p...)
		}
		file[key] = a
	}
	return file, nil
}

// A stored answer may name $TEMP_REAL (recorded where the temporary directory
// is a symbolic link, as on macOS); where the path is real already, it shows
// as that path.
func TestDirHiderShowsRealNameForRealPath(t *testing.T) {
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	hide, show := dirHider(t, []hiddenDir{{real, "$TEMP"}})
	if got := show.Replace("$TEMP_REAL/a and $TEMP/b"); got != real+"/a and "+real+"/b" {
		t.Fatalf("shown %q", got)
	}
	if got := hide.Replace(real + "/a"); got != "$TEMP/a" {
		t.Fatalf("hidden %q", got)
	}
}
