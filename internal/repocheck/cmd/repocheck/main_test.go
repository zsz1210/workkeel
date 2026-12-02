package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fixture creates a Git repository with an allowlisted README.md, commits it
// and returns its directory and HEAD.
func fixture(t *testing.T) (string, string) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	directory := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module github.com/zsz1210/workkeel\n")
	write("public-files.json", `{"schema_version":"workkeel.public-files/v1","files":["public-files.json","README.md","go.mod"]}`)
	write("README.md", "Synthetic public source\n")
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", directory}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("config", "user.name", "Fixture")
	git("config", "user.email", "fixture@example.invalid")
	git("config", "commit.gpgsign", "false")
	git("add", ".")
	git("commit", "-qm", "Public baseline")
	return directory, git("rev-parse", "HEAD")
}

// runIn runs the command in directory and returns its exit status, standard
// output and standard error.
func runIn(directory string, args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	status := run(args, directory, &stdout, &stderr)
	return status, stdout.String(), stderr.String()
}

func TestPublicationModes(t *testing.T) {
	directory, head := fixture(t)
	for _, args := range [][]string{{"publication"}, {"publication", "--working"}, {"publication", "--staged"}, {"publication", "--history"}, {"publication", "--history", head}} {
		status, stdout, stderr := runIn(filepath.Join(directory), args...)
		var report struct {
			SchemaVersion string `json:"schema_version"`
			Passed        bool   `json:"passed"`
		}
		if status != 0 || json.Unmarshal([]byte(stdout), &report) != nil || !report.Passed || report.SchemaVersion != "workkeel.publication-check/v1" {
			t.Fatalf("%v: %d %s %s", args, status, stdout, stderr)
		}
	}
	if err := os.WriteFile(filepath.Join(directory, "unreviewed.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	status, stdout, _ := runIn(directory, "publication")
	if status != 1 || !strings.Contains(stdout, `"rule": "not-allowlisted"`) || !strings.Contains(stdout, `"passed": false`) {
		t.Fatalf("undeclared file: %d %s", status, stdout)
	}
}

func TestPublicationRefusesBadArguments(t *testing.T) {
	directory, _ := fixture(t)
	for _, args := range [][]string{{"publication", "--history", "HEAD"}, {"publication", "--history", "--all"}, {"publication", "--working", "x"}, {"publication", "--other"}} {
		status, stdout, stderr := runIn(directory, args...)
		if status != 1 || stdout != "" || !strings.HasPrefix(stderr, "Publication check failed: ") {
			t.Errorf("%v: %d %q %q", args, status, stdout, stderr)
		}
	}
	for _, args := range [][]string{nil, {"unknown"}, {"docs", "x"}} {
		if status, _, stderr := runIn(directory, args...); status != 2 || !strings.HasPrefix(stderr, "Usage: ") {
			t.Errorf("%v: %d %q", args, status, stderr)
		}
	}
	if status, _, stderr := runIn(t.TempDir(), "source-checkout"); status != 1 || !strings.Contains(stderr, "no repository root") {
		t.Errorf("outside a repository: %d %q", status, stderr)
	}
}

func TestSourceCheckoutThroughAnAlias(t *testing.T) {
	directory, _ := fixture(t)
	if status, stdout, stderr := runIn(directory, "source-checkout"); status != 0 || !strings.Contains(stdout, `"passed": true`) {
		t.Fatalf("clean: %d %s %s", status, stdout, stderr)
	}
	if err := os.MkdirAll(filepath.Join(directory, ".workkeel-private"), 0o755); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(directory, alias); err != nil {
		t.Fatal(err)
	}
	for _, from := range []string{directory, alias} {
		status, stdout, _ := runIn(from, "source-checkout")
		if status != 1 || !strings.Contains(stdout, `"path": ".workkeel-private"`) || !strings.Contains(stdout, "private-state-in-public-checkout") {
			t.Fatalf("%s: %d %s", from, status, stdout)
		}
	}
}

func TestDocsReportsFailures(t *testing.T) {
	directory, _ := fixture(t)
	status, _, stderr := runIn(directory, "docs")
	if status != 1 || !strings.HasPrefix(stderr, "Documentation checks failed:\n- ") || !strings.Contains(stderr, "CHANGELOG.md must list") {
		t.Fatalf("%d %q", status, stderr)
	}
}
