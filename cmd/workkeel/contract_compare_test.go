package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A symbolic link is a tree entry compared by its target: a retargeted link,
// or a link where the other run left a file, is a difference.
func TestReadContractTreeSymlinks(t *testing.T) {
	read := func(setup func(dir string)) map[string]contractFile {
		dir := t.TempDir()
		setup(dir)
		files, err := readContractTree(dir)
		if err != nil {
			t.Fatal(err)
		}
		return files
	}
	link := func(target string) func(string) {
		return func(dir string) {
			if err := os.Symlink(target, filepath.Join(dir, "run.json")); err != nil {
				t.Fatal(err)
			}
		}
	}
	a, b := read(link("../README.md")), read(link("missing.json"))
	if got := string(a["run.json"].data); got != "symlink to ../README.md" {
		t.Fatalf("entry %q", got)
	}
	if compareTemplateTrees(a, read(link("../README.md")), newEnv()) != nil {
		t.Error("same link reported as a difference")
	}
	if compareTemplateTrees(a, b, newEnv()) == nil {
		t.Error("retargeted link was hidden")
	}
	file := read(func(dir string) {
		if err := os.WriteFile(filepath.Join(dir, "run.json"), []byte("symlink to ../README.md"), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	if compareTemplateTrees(a, file, newEnv()) == nil {
		t.Error("a file in place of a link was hidden")
	}
}
