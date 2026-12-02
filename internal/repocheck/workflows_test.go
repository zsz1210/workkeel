package repocheck

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// repoRoot is the repository root, found from this package's directory.
func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := FindRoot(".")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// runPrePush runs .githooks/pre-push from the repository root with the given
// stdin lines and a fake go on PATH that records each call in a log and fails
// for a call whose arguments contain failOn (when not empty). It returns the
// hook's stderr, the recorded go calls and its exit error.
func runPrePush(t *testing.T, input, failOn string) (string, []string, error) {
	t.Helper()
	root := repoRoot(t)
	bin := t.TempDir()
	log := filepath.Join(bin, "calls.log")
	fake := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> " + log + "\n"
	if failOn != "" {
		fake += "case \"$*\" in *'" + failOn + "'*) exit 1 ;; esac\n"
	}
	fake += "exit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/sh", filepath.Join(root, ".githooks", "pre-push"), "origin", "git@example.invalid:x.git")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "PATH="+bin+":/usr/bin:/bin")
	cmd.Stdin = strings.NewReader(input)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	err := cmd.Run()
	data, readErr := os.ReadFile(log)
	var calls []string
	if readErr == nil {
		calls = strings.Split(strings.TrimSpace(string(data)), "\n")
	}
	return stderr.String(), calls, err
}

const (
	oidA = "1111111111111111111111111111111111111111"
	oidB = "2222222222222222222222222222222222222222"
	zero = "0000000000000000000000000000000000000000"
)

// The pre-push hook pushes only workkeel/* branches and, for the pushed
// commits, runs the Go source-checkout check and the publication history
// check of those commits; a failing check refuses the push.
func TestPrePushHook(t *testing.T) {
	stderr, calls, err := runPrePush(t, "refs/heads/x "+oidA+" refs/heads/main "+zero+"\n", "")
	if err == nil || !strings.Contains(stderr, "Refusing to push refs/heads/main: only workkeel/* branches may be pushed") || len(calls) != 0 {
		t.Fatalf("main: err %v stderr %q calls %q", err, stderr, calls)
	}

	_, calls, err = runPrePush(t, "refs/heads/a "+oidA+" refs/heads/workkeel/a "+zero+"\nrefs/heads/b "+oidB+" refs/heads/workkeel/b "+zero+"\n", "")
	want := []string{
		"run ./internal/repocheck/cmd/repocheck source-checkout",
		"run ./internal/repocheck/cmd/repocheck publication --history " + oidA + " " + oidB,
	}
	if err != nil || strings.Join(calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("workkeel branches: err %v calls %q, want %q", err, calls, want)
	}

	if _, _, err := runPrePush(t, "refs/heads/a "+oidA+" refs/heads/workkeel/a "+zero+"\n", "--history"); err == nil {
		t.Fatal("a failing history check did not refuse the push")
	}
	if _, _, err := runPrePush(t, "refs/heads/a "+oidA+" refs/heads/workkeel/a "+zero+"\n", "source-checkout"); err == nil {
		t.Fatal("a failing source-checkout check did not refuse the push")
	}

	// Deleting a workkeel/* branch checks nothing; a malformed ID is refused.
	if _, calls, err := runPrePush(t, "(delete) "+zero+" refs/heads/workkeel/a "+oidA+"\n", ""); err != nil || len(calls) != 0 {
		t.Fatalf("delete: err %v calls %q", err, calls)
	}
	if stderr, calls, err := runPrePush(t, "refs/heads/a HEAD refs/heads/workkeel/a "+zero+"\n", ""); err == nil || !strings.Contains(stderr, "Invalid push object ID") || len(calls) != 0 {
		t.Fatalf("bad id: err %v stderr %q calls %q", err, stderr, calls)
	}
}

// CI runs the Go checks only: pinned actions, read-only permissions, a full
// history for the publication check, and every check of the exit gate.
func TestCIWorkflowRunsTheGoChecks(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot(t), ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	ci := string(data)
	for _, use := range regexp.MustCompile(`(?m)^\s*(?:-\s*)?uses:\s*(\S+)`).FindAllStringSubmatch(ci, -1) {
		if !regexp.MustCompile(`@[0-9a-f]{40}$`).MatchString(use[1]) {
			t.Errorf("action %s is not pinned to a commit", use[1])
		}
	}
	for _, want := range []string{
		"permissions:\n  contents: read",
		"fetch-depth: 0",
		"go-version-file: go.mod",
		"go vet ./...",
		"go test -count=1 ./...",
		"go test -race -count=1 -timeout 15m ./...",
		"golangci/golangci-lint-action@",
		"version: v2.15.0",
		"go run ./internal/repocheck/cmd/repocheck source-checkout",
		"go run ./internal/repocheck/cmd/repocheck publication\n",
		"go run ./internal/repocheck/cmd/repocheck publication --history",
		"cancel-in-progress: true",
		"- 'workkeel/**'",
		"name: Verify (Go)",
	} {
		if !strings.Contains(ci, want) {
			t.Errorf("ci.yml lacks %q", want)
		}
	}
	// The source checkout is scanned again after every verification step, so
	// a test that leaves private state (an ignored .ai-org/ or output) fails
	// CI, and that scan counts in the aggregated result.
	at := strings.Index(ci, "      - id: post-verify\n")
	if at < 0 || at < strings.Index(ci, "go test -race") || at < strings.Index(ci, "id: go-lint") {
		t.Error("ci.yml does not scan the source checkout after the tests and the linter")
	} else if step := ci[at:]; !strings.Contains(step[:strings.Index(step[1:], "      - ")+1], "repocheck source-checkout") {
		t.Error("the post-verify step does not run repocheck source-checkout")
	}
	if !strings.Contains(ci, `require_success "Source checkout after verification" "$POST_VERIFY_OUTCOME"`) {
		t.Error("ci.yml does not require the post-verification scan")
	}
	for _, word := range []string{"setup-node", "npm ", "node ", "package.json", "package-lock.json"} {
		if strings.Contains(ci, word) {
			t.Errorf("ci.yml still names %q", word)
		}
	}
	m := regexp.MustCompile(`timeout-minutes:\s*(\d+)`).FindStringSubmatch(ci)
	if m == nil {
		t.Fatal("ci.yml has no timeout")
	}
	if minutes, err := strconv.Atoi(m[1]); err != nil || minutes > 20 {
		t.Errorf("ci.yml timeout %s minutes, want at most 20", m[1])
	}
}

// The npm release workflow of the 2.x Node.js CLI stays in the tree but
// cannot run: its only trigger is a manual dispatch and every job is
// if: false.
func TestPublishNpmWorkflowIsDisabled(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot(t), ".github", "workflows", "publish-npm.yml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	on := regexp.MustCompile(`(?ms)^on:\n(.*?)^\S`).FindStringSubmatch(text)
	if on == nil || strings.TrimSpace(on[1]) != "workflow_dispatch:" {
		t.Fatalf("publish-npm.yml triggers %q, want only workflow_dispatch", on)
	}
	jobs := regexp.MustCompile(`(?m)^  [a-z][a-z0-9_-]*:\n`).FindAllStringIndex(text[strings.Index(text, "\njobs:\n"):], -1)
	disabled := regexp.MustCompile(`(?m)^    if: false$`).FindAllString(text, -1)
	if len(jobs) == 0 || len(disabled) != len(jobs) {
		t.Fatalf("publish-npm.yml: %d jobs, %d with if: false", len(jobs), len(disabled))
	}
	if !strings.Contains(text, "DISABLED") {
		t.Fatal("publish-npm.yml does not say it is disabled")
	}
}

// The GoReleaser draft cannot publish: release creation is disabled, it has
// no section that uploads to a tap, registry or package index, and no
// workflow other than the disabled publish-npm.yml runs a packaging or
// publishing tool (TestPublishNpmWorkflowIsDisabled covers that one).
func TestGoReleaserDraftCannotPublish(t *testing.T) {
	root := repoRoot(t)
	data, err := os.ReadFile(filepath.Join(root, ".goreleaser.yml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !regexp.MustCompile(`(?m)^release:\n  disable: true\n`).MatchString(text) {
		t.Fatal(".goreleaser.yml: want release.disable true")
	}
	publishers := regexp.MustCompile(`(?m)^(brews|homebrew_casks|nfpms|dockers|docker_manifests|dockers_v2|kos|snapcrafts|blobs|publishers|announce|npms|uploads|scoops|winget|aurs|aur_sources|nix|chocolateys|artifactories|fury|cloudsmiths|krews|milestones|sboms|signs|docker_signs|notarize):`).FindAllString(text, -1)
	if len(publishers) != 0 {
		t.Fatalf(".goreleaser.yml has publishing sections %v", publishers)
	}
	workflows, err := filepath.Glob(filepath.Join(root, ".github", "workflows", "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, workflow := range workflows {
		if filepath.Base(workflow) == "publish-npm.yml" {
			continue
		}
		content, err := os.ReadFile(workflow)
		if err != nil {
			t.Fatal(err)
		}
		if regexp.MustCompile(`(?i)goreleaser/|goreleaser (release|build)|brew (install|tap|bump)|npm (deprecate|publish)`).Match(content) {
			t.Fatalf("%s runs a packaging or publishing tool", filepath.Base(workflow))
		}
	}
}
