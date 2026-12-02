package native

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// TestEvidenceFileMatchesNode checks pins with checkEvidenceFile and
// checkEvidencePin of the Workkeel 2.x module workkeel-evidence-file and the Go
// port in the same directory: both must return the same value or throw the same
// message.
func TestEvidenceFileMatchesNode(t *testing.T) {
	dir := t.TempDir()
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	corpus := pngCorpus(t)
	files := map[string][]byte{
		"docs/a.md":                  []byte("A"),
		"docs/empty.md":              nil,
		"docs/shot.png":              corpus["valid-rgb"],
		"docs/SHOT.PNG.png":          corpus["bad-crc"],
		"docs/bad.png":               corpus["bad-crc"],
		"docs/big.txt":               []byte(strings.Repeat("b", maxEvidencePinBytes+1)),
		"docs/max.txt":               []byte(strings.Repeat("m", maxEvidencePinBytes)),
		"other/b.md":                 []byte("B"),
		".ai-org/artifacts/t-1/c.md": []byte("C"),
	}
	for name, data := range files {
		if err := os.MkdirAll(filepath.Join(root, filepath.Dir(name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("a.md", filepath.Join(root, "docs/link.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("docs", filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	sum := func(name string) string { return sha256Hex(files[name]) }
	zero := strings.Repeat("0", 64)
	pins := []any{
		map[string]any{"path": "docs/a.md", "sha256": sum("docs/a.md"), "kind": "observation"},
		map[string]any{"path": "docs/a.md", "sha256": sum("docs/a.md"), "kind": "check"},
		map[string]any{"path": "docs/a.md", "sha256": sum("docs/a.md"), "kind": "photo"},
		map[string]any{"path": "docs/a.md", "sha256": []any{sum("docs/a.md")}, "kind": "check"},
		map[string]any{"path": "docs/a.md", "sha256": []any{[]any{sum("docs/a.md")}}, "kind": "check"},
		map[string]any{"path": "docs/a.md", "sha256": nil, "kind": "check"},
		map[string]any{"path": "docs/a.md", "sha256": zero, "kind": "check"},
		map[string]any{"path": "docs/a.md", "sha256": strings.ToUpper(sum("docs/a.md")), "kind": "check"},
		map[string]any{"path": "docs/shot.png", "sha256": sum("docs/shot.png"), "kind": "screenshot"},
		map[string]any{"path": "docs/shot.png", "sha256": sum("docs/shot.png"), "kind": "observation"},
		map[string]any{"path": "docs/bad.png", "sha256": sum("docs/bad.png"), "kind": "screenshot"},
		map[string]any{"path": "docs/bad.png", "sha256": sum("docs/bad.png"), "kind": "observation"},
		map[string]any{"path": "docs/SHOT.PNG.png", "sha256": sum("docs/SHOT.PNG.png")},
		map[string]any{"path": "docs/empty.md", "sha256": zero, "kind": "check"},
		map[string]any{"path": "docs/big.txt", "sha256": sum("docs/big.txt"), "kind": "check"},
		map[string]any{"path": "docs/max.txt", "sha256": sum("docs/max.txt"), "kind": "check"},
		map[string]any{"path": "docs/none.md", "sha256": zero, "kind": "check"},
		map[string]any{"path": "docs", "sha256": zero, "kind": "check"},
		map[string]any{"path": "docs/link.md", "sha256": sum("docs/a.md"), "kind": "check"},
		map[string]any{"path": "linked/a.md", "sha256": sum("docs/a.md"), "kind": "check"},
		map[string]any{"path": "DOCS/a.md", "sha256": sum("docs/a.md"), "kind": "check"},
		map[string]any{"path": "docs/�.md", "sha256": zero, "kind": "check"},
		map[string]any{"path": "other/b.md", "sha256": sum("other/b.md"), "kind": "check"},
		map[string]any{"path": ".ai-org/artifacts/t-1/c.md", "sha256": sum(".ai-org/artifacts/t-1/c.md"), "kind": "check"},
		map[string]any{"path": ".ai-org/artifacts/t-12/c.md", "sha256": zero, "kind": "check"},
		map[string]any{"path": "docs//a.md", "sha256": zero, "kind": "check"},
		map[string]any{"path": "docs/./a.md", "sha256": zero, "kind": "check"},
		map[string]any{"path": "/docs/a.md", "sha256": zero, "kind": "check"},
		map[string]any{"path": "docs\\a.md", "sha256": zero, "kind": "check"},
		map[string]any{"path": "docs/a:b.md", "sha256": zero, "kind": "check"},
		map[string]any{"path": "docs/a\tb.md", "sha256": zero, "kind": "check"},
		map[string]any{"path": "", "sha256": zero, "kind": "check"},
		map[string]any{"path": 1, "sha256": zero, "kind": "check"},
		map[string]any{"path": []any{"docs/shot.png"}, "sha256": sum("docs/shot.png")},
		map[string]any{"sha256": zero, "kind": "check"},
		"docs/a.md", nil, true, 3, []any{"docs/a.md"},
	}
	readPaths := [][]any{{"docs", ".ai-org/artifacts"}, {"."}, {"docs"}, {}}
	type result struct {
		Value any    `json:"value"`
		Error string `json:"error"`
	}
	input := map[string]any{"target": dir, "pins": pins, "readPaths": readPaths}
	out := nodeIn(t, dir, `const { checkEvidenceFile, checkEvidencePin } = await import(src + "/workkeel-evidence-file.mjs");
const results = [];
for (const readPaths of input.readPaths) for (const pin of input.pins) {
  for (const run of [() => checkEvidenceFile(input.target, readPaths, "t-1", pin), () => checkEvidencePin(input.target, readPaths, pin)]) {
    try { results.push({ value: await run() }); } catch (error) { results.push({ error: error.message }); }
  }
}
process.stdout.write(JSON.stringify(results));`, input)
	var want []result
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	i := 0
	for _, paths := range readPaths {
		readValues := make([]jsv.Value, len(paths))
		copy(readValues, paths)
		for _, pin := range pins {
			data, err := json.Marshal(pin)
			if err != nil {
				t.Fatal(err)
			}
			value, err := jsv.Parse(string(data))
			if err != nil {
				t.Fatal(err)
			}
			for k, run := range []func() (bool, error){
				func() (bool, error) { return checkEvidenceFile(dir, readValues, "t-1", value, maxEvidenceFileBytes) },
				func() (bool, error) { return checkEvidencePin(dir, readValues, value) },
			} {
				var got result
				ok, err := run()
				if err != nil {
					got.Error = err.Error()
				} else {
					got.Value = ok
				}
				if got != want[i] {
					t.Errorf("read %v, pin %s, check %d: Go %+v, Node %+v", paths, data, k, got, want[i])
				}
				i++
			}
		}
	}
	if i != len(want) {
		t.Fatalf("compared %d of %d Node results", i, len(want))
	}
	// The pins must reach every outcome.
	outcomes := map[string]bool{}
	for _, w := range want {
		if w.Error != "" {
			outcomes[strings.SplitN(w.Error, ",", 2)[0]] = true
		} else {
			outcomes[string(must(json.Marshal(w.Value)))] = true
		}
	}
	for _, o := range []string{"true", "false", "Invalid evidence pin", "Evidence is outside task read authority",
		"ENOENT: no such file or directory", "Evidence must be a literal file", "Evidence must be regular",
		"Evidence is empty", "Evidence digest mismatch", screenshotPNGInvalid} {
		if !outcomes[o] {
			t.Errorf("no pin reaches %q: %v", o, outcomes)
		}
	}
}

func must(data []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return data
}

// A path that matches a stored file only when letter case is ignored is a case
// variant; a dangling symlink, a missing file or a missing parent is not.
func TestCaseVariantExists(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "a.md"), []byte("A"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("none.md", filepath.Join(root, "docs", "dangling")); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]bool{
		"DOCS/a.md": true, "docs/A.MD": true, "Docs/A.md": true, "docs/a.md": true,
		"DOCS/none.md": false, "none/a.md": false, "docs/DANGLING": false, "docs/dangling": false,
	} {
		if got := caseVariantExists(root, rel); got != want {
			t.Errorf("caseVariantExists(%q) = %v, want %v", rel, got, want)
		}
	}
}
