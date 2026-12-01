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
// testdata/node-answers/TEST.json (and TEST.2.json, ... for a large test)
// (WOR-12 9a-6a), so the tests compare the Go port with the Workkeel 2.x Node
// modules without running Node. An answer is the stdout of one Node snippet,
// keyed by the SHA-256 of the snippet, its stdin and its TZ setting. The
// answers were recorded from the Node CLI 2.x at 776ed937 (Workkeel 2.1.0)
// with Node 24.20.0 and are frozen: Node is no longer part of the
// repository, so the snippets are only keys, and a missing answer fails the
// test (WOR-12 9a-6b).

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
	loaded map[string]nodeAnswerFile // by test
}{loaded: map[string]nodeAnswerFile{}}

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

// nodeAnswer returns Node's stored answer to a snippet. tz is "" when TZ is
// left as it is. The directories in dirs, and the package directory, are
// hidden in the key and the stored answer (see hiddenDir); the answer
// returned names them again.
func nodeAnswer(t *testing.T, script string, stdin []byte, tz string, dirs ...hiddenDir) []byte {
	t.Helper()
	hide, show := dirHider(t, dirs)
	stdin = []byte(hide.Replace(string(stdin)))
	return []byte(show.Replace(string(storedNodeAnswer(t, script, stdin, tz))))
}

// storedNodeAnswer returns the stored answer for the snippet, input and TZ
// key; a missing one fails the test.
func storedNodeAnswer(t *testing.T, script string, stdin []byte, tz string) []byte {
	t.Helper()
	sum := sha256.Sum256([]byte(script + "\x00" + string(stdin) + "\x00" + tz))
	key := hex.EncodeToString(sum[:])
	test, _, _ := strings.Cut(t.Name(), "/")
	dir := filepath.Join("testdata", "node-answers")
	path := filepath.Join(dir, test+".json")
	nodeAnswers.Lock()
	file, ok := nodeAnswers.loaded[test]
	if !ok {
		var err error
		file, err = loadNodeAnswers(dir, test)
		if err != nil {
			nodeAnswers.Unlock()
			t.Fatalf("Node answers for %s: %v", test, err)
		}
		nodeAnswers.loaded[test] = file
	}
	want, ok := file[key]
	nodeAnswers.Unlock()
	if !ok {
		t.Fatalf("no stored Node answer %s in %s for this snippet and input", key, path)
	}
	return want
}

// Stored answers are cut into pieces keyed KEY#0, KEY#1, ..., packed in key
// order into files TEST.json, TEST.2.json, ..., so no file is larger than the
// publication check allows (2 MiB); loadNodeAnswers joins them again.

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
