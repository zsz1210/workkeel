package repocheck

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

// isolateGit keeps the user's and the system's Git configuration (signing,
// hooks, templates) out of the fixture repositories.
func isolateGit(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// gitFixture is a temporary Git repository with a public baseline commit.
type gitFixture struct {
	t   *testing.T
	dir string
}

// git runs git in the fixture and returns its trimmed output.
func (f gitFixture) git(args ...string) string {
	f.t.Helper()
	command := exec.Command("git", append([]string{"-C", f.dir}, args...)...)
	out, err := command.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// write writes a fixture file, creating its directories.
func (f gitFixture) write(relative, content string) {
	f.t.Helper()
	target := filepath.Join(f.dir, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

// read reads a fixture file.
func (f gitFixture) read(relative string) string {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dir, filepath.FromSlash(relative)))
	if err != nil {
		f.t.Fatal(err)
	}
	return string(data)
}

// manifest returns the fixture's public-files.json as a generic object.
func (f gitFixture) manifest() map[string]any {
	f.t.Helper()
	var document map[string]any
	if err := json.Unmarshal([]byte(f.read(ManifestPath)), &document); err != nil {
		f.t.Fatal(err)
	}
	return document
}

// setManifest writes document as the fixture's public-files.json.
func (f gitFixture) setManifest(document map[string]any) {
	f.t.Helper()
	data, err := json.Marshal(document)
	if err != nil {
		f.t.Fatal(err)
	}
	f.write(ManifestPath, string(data))
}

// newGitFixture creates the repository with an allowlist naming itself and
// README.md, and commits both.
func newGitFixture(t *testing.T) gitFixture {
	t.Helper()
	isolateGit(t)
	f := gitFixture{t: t, dir: t.TempDir()}
	f.git("init", "-q")
	f.git("config", "user.name", "Fixture")
	f.git("config", "user.email", "fixture@example.invalid")
	f.git("config", "commit.gpgsign", "false")
	f.setManifest(map[string]any{"schema_version": "workkeel.public-files/v1", "files": []string{"public-files.json", "README.md"}})
	f.write("README.md", "Synthetic public source\n")
	f.git("add", "public-files.json", "README.md")
	f.git("commit", "-qm", "Public baseline")
	return f
}

// check runs CheckPublication and fails the test on an error.
func (f gitFixture) check(mode string, revisions ...string) *PublicationReport {
	f.t.Helper()
	report, err := CheckPublication(f.dir, mode, revisions)
	if err != nil {
		f.t.Fatalf("%s: %v", mode, err)
	}
	return report
}

// hasRule reports whether failures has one with rule (and path, when not "").
func hasRule(failures []Failure, path, rule string) bool {
	return slices.ContainsFunc(failures, func(f Failure) bool { return f.Rule == rule && (path == "" || f.Path == path) })
}

// repositoryRoot is the real repository root above this package.
func repositoryRoot(t *testing.T) string {
	t.Helper()
	root, err := FindRoot(".")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// copyGitignore copies the repository's .gitignore into the fixture.
func (f gitFixture) copyGitignore() {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(repositoryRoot(f.t), ".gitignore"))
	if err != nil {
		f.t.Fatal(err)
	}
	f.write(".gitignore", string(data))
}

func TestCleanContentPassesInEveryMode(t *testing.T) {
	f := newGitFixture(t)
	for _, mode := range []string{"working", "staged", "history"} {
		if report := f.check(mode); !report.Passed {
			t.Errorf("%s: %+v", mode, report.Failures)
		}
	}
}

func TestHistoryRejectsPersonalIdentityWithoutExposingIt(t *testing.T) {
	for _, field := range []string{"author", "committer"} {
		t.Run(field, func(t *testing.T) {
			f := newGitFixture(t)
			const email = "fixture@personal.example"
			if field == "author" {
				f.git("commit", "--allow-empty", "-qm", "Synthetic author", "--author", "Fixture <"+email+">")
			} else {
				f.git("-c", "user.email="+email, "commit", "--allow-empty", "-qm", "Synthetic committer", "--author", "Fixture <fixture@example.invalid>")
			}
			commit := f.git("rev-parse", "HEAD")
			report := f.check("history")
			if report.Passed || !reflect.DeepEqual(report.Failures, []Failure{{Commit: commit, Field: field, Rule: "commit-identity"}}) {
				t.Fatalf("failures %+v", report.Failures)
			}
			data, _ := json.Marshal(report)
			if strings.Contains(string(data), email) {
				t.Fatal("the report exposes the email")
			}
			document := f.manifest()
			document["historical_identities"] = []string{commit}
			f.setManifest(document)
			if report := f.check("history"); !report.Passed {
				t.Fatalf("exception ignored: %+v", report.Failures)
			}
		})
	}
}

func TestHistoryPermitsNoreplyAndInvalidDomainIdentities(t *testing.T) {
	for _, email := range []string{"fixture@users.noreply.github.com", "noreply@github.com", "fixture@example.invalid", "Fixture@Users.NoReply.GitHub.com"} {
		f := newGitFixture(t)
		f.git("-c", "user.email="+email, "commit", "--allow-empty", "-qm", "Allowed identity", "--author", "Fixture <"+email+">")
		if report := f.check("history"); !report.Passed {
			t.Errorf("%s: %+v", email, report.Failures)
		}
	}
}

func TestHistoryChecksMergeIdentitiesWhenTreesWereScanned(t *testing.T) {
	f := newGitFixture(t)
	base := f.git("rev-parse", "HEAD")
	f.git("checkout", "-qb", "side")
	f.git("commit", "--allow-empty", "-qm", "Side")
	f.git("checkout", "-qb", "target", base)
	f.git("commit", "--allow-empty", "-qm", "Main")
	f.git("-c", "user.email=fixture@personal.example", "merge", "--no-ff", "-qm", "Synthetic merge", "side")
	commit := f.git("rev-parse", "HEAD")
	want := []Failure{{Commit: commit, Field: "author", Rule: "commit-identity"}, {Commit: commit, Field: "committer", Rule: "commit-identity"}}
	if report := f.check("history"); !reflect.DeepEqual(report.Failures, want) {
		t.Fatalf("failures %+v", report.Failures)
	}
}

// With no revisions, the history check walks only what HEAD reaches: an
// undeclared path and a personal identity on another branch or behind a tag
// do not fail it. Named explicitly, as the pre-push hook names outgoing
// commits, that commit still fails, and so does the default check once HEAD
// reaches it, even after the path is removed from the latest tree.
func TestDefaultHistoryChecksOnlyWhatHeadReaches(t *testing.T) {
	f := newGitFixture(t)
	base := f.git("rev-parse", "HEAD")
	f.git("checkout", "-qb", "side")
	f.write("scripts/old.mjs", "export const old = 1;\n")
	f.git("add", "scripts/old.mjs")
	f.git("commit", "-qm", "Side", "--author", "Fixture <fixture@personal.example>")
	side := f.git("rev-parse", "HEAD")
	f.git("tag", "v0.0.1", side)
	f.git("tag", "-a", "-m", "Annotated", "v0.0.2", side)
	f.git("checkout", "-qb", "target", base)
	f.git("commit", "--allow-empty", "-qm", "Main")
	if report := f.check("history"); !report.Passed || report.Commits != 2 {
		t.Fatalf("unreachable branch and tags: commits %d, failures %+v", report.Commits, report.Failures)
	}
	explicit := f.check("history", side).Failures
	if !hasRule(explicit, "scripts/old.mjs", "not-allowlisted") || !hasRule(explicit, "", "commit-identity") {
		t.Fatalf("explicit side commit: %+v", explicit)
	}
	f.git("merge", "--no-ff", "-qm", "Merge side", "side")
	f.git("rm", "-q", "scripts/old.mjs")
	f.git("commit", "-qm", "Remove the undeclared file")
	reached := f.check("history").Failures
	if !hasRule(reached, "scripts/old.mjs", "not-allowlisted") || !hasRule(reached, "", "commit-identity") {
		t.Fatalf("history reached from HEAD: %+v", reached)
	}
}

func TestHistoryRejectsForbiddenTrailersOnNewCommits(t *testing.T) {
	f := newGitFixture(t)
	f.git("commit", "--allow-empty", "-qm", "Synthetic change", "-m", "Co-Authored-By: Fixture Model <noreply@example.invalid>")
	coauthored := f.git("rev-parse", "HEAD")
	f.git("commit", "--allow-empty", "-qm", "Synthetic change", "-m", "\U0001F916 Generated with [Fixture Tool](https://example.invalid)")
	generated := f.git("rev-parse", "HEAD")
	f.git("commit", "--allow-empty", "-qm", "Mention co-authored-by: and generated with in prose only")
	got := f.check("history").Failures
	sort.Slice(got, func(i, j int) bool { return got[i].Commit < got[j].Commit })
	want := []Failure{{Commit: coauthored, Trailer: "Co-Authored-By", Rule: "commit-trailer"}, {Commit: generated, Trailer: "Generated with", Rule: "commit-trailer"}}
	sort.Slice(want, func(i, j int) bool { return want[i].Commit < want[j].Commit })
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("failures %+v", got)
	}
}

func TestTrailerDetectionReadsWholeLines(t *testing.T) {
	commit := strings.Repeat("0", 40)
	found := func(message string) []string {
		var trailers []string
		for _, failure := range CommitTrailerFailures(commit, message) {
			trailers = append(trailers, failure.Trailer)
		}
		return trailers
	}
	cases := map[string][]string{
		"Fix\n\nco-authored-by:someone <a@b.invalid>":                                         {"Co-Authored-By"},
		"Fix\n\n  Co-Authored-By : someone":                                                   {"Co-Authored-By"},
		"Fix\n\nGenerated with Fixture Tool":                                                  {"Generated with"},
		"Fix\n\n\U0001F916 Generated with [Tool](https://example.invalid)\nCo-Authored-By: x": {"Co-Authored-By", "Generated with"},
		// JavaScript's multiline ^ also starts a line after \r, U+2028 and U+2029.
		"Fix\rCo-Authored-By: x":                   {"Co-Authored-By"},
		"Fix\u2028\u00a0Generated with x":          {"Generated with"},
		"Explain the Co-Authored-By rule":          nil,
		"Fix\n\nRegenerated with care":             nil,
		"Fix\n\nGenerated without a tool":          nil,
		"Fix\n\nThe docs, generated with a script": nil,
	}
	for message, want := range cases {
		if got := found(message); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %v, want %v", message, got, want)
		}
	}
}

func TestOnlyTheFrozenCommitsKeepACoAuthoredByTrailer(t *testing.T) {
	list := HistoricalTrailerCommits()
	unique := map[string]bool{}
	for _, hash := range list {
		unique[hash] = true
		if !fullHash.MatchString(hash) {
			t.Errorf("not a full lowercase hash: %s", hash)
		}
	}
	if len(unique) != 38 || len(list) != 38 {
		t.Fatalf("%d entries, %d unique", len(list), len(unique))
	}
	const exempt = "29d755e24dd45d51736947e843505f2e6e438b01"
	if !unique[exempt] || !unique["7bcf970101d4043ecab661887c555321b4eb1921"] {
		t.Fatal("range ends missing")
	}
	if got := CommitTrailerFailures(exempt, "Old\n\nCo-Authored-By: Model <noreply@example.invalid>"); len(got) != 0 {
		t.Fatalf("exempt commit rejected: %+v", got)
	}
	if got := CommitTrailerFailures(exempt, "Old\n\nGenerated with Tool"); !reflect.DeepEqual(got, []Failure{{Commit: exempt, Trailer: "Generated with", Rule: "commit-trailer"}}) {
		t.Fatalf("exemption too wide: %+v", got)
	}
	// The list is frozen: changing a returned copy changes nothing.
	list[0] = strings.Repeat("f", 40)
	if HistoricalTrailerCommits()[0] != "7bcf970101d4043ecab661887c555321b4eb1921" {
		t.Fatal("the frozen list changed")
	}
}

func TestFrozenTrailerCommitsAreExactlyTheRangeWhenPresent(t *testing.T) {
	root := repositoryRoot(t)
	run := func(args ...string) (string, error) {
		out, err := exec.Command("git", append([]string{"-C", root}, args...)...).Output()
		return strings.TrimSpace(string(out)), err
	}
	if _, err := run("cat-file", "-e", "29d755e24dd45d51736947e843505f2e6e438b01^{commit}"); err != nil {
		t.Skip("history range not in this checkout")
	}
	out, err := run("rev-list", "7bcf970101d4043ecab661887c555321b4eb1921^..29d755e24dd45d51736947e843505f2e6e438b01")
	if err != nil {
		t.Fatal(err)
	}
	rangeCommits := strings.Split(out, "\n")
	if !reflect.DeepEqual(slices.Sorted(slices.Values(rangeCommits)), slices.Sorted(slices.Values(HistoricalTrailerCommits()))) {
		t.Fatal("the frozen list differs from 7bcf9701..29d755e2")
	}
	dates, err := run(append([]string{"log", "--no-walk", "--format=%ad", "--date=format:%Y-%m-%d"}, rangeCommits...)...)
	if err != nil {
		t.Fatal(err)
	}
	for _, date := range strings.Split(dates, "\n") {
		if date < "2026-10-18" || date > "2026-10-20" {
			t.Fatalf("date %s outside 2026-10-18..2026-10-20", date)
		}
	}
}

func TestHistoricalIdentityExceptionsAreBounded(t *testing.T) {
	f := newGitFixture(t)
	var many []string
	for i := range 17 {
		many = append(many, fmt.Sprintf("%040x", i))
	}
	for _, entries := range []any{nil, map[string]any{}, []string{"abc"}, []string{strings.Repeat("A", 40)}, []string{strings.Repeat("a", 40), strings.Repeat("a", 40)}, many} {
		document := f.manifest()
		document["historical_identities"] = entries
		f.setManifest(document)
		if _, err := ReadAllowlist(f.dir); err == nil || !strings.Contains(err.Error(), "historical-identity") {
			t.Errorf("%v: %v", entries, err)
		}
	}
}

func TestSourceCheckoutPermitsDependenciesAndNestedTemplates(t *testing.T) {
	f := newGitFixture(t)
	if err := os.MkdirAll(filepath.Join(f.dir, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.write("docs/getting-started/workkeel.md", "Public guide")
	f.write("project-overlay/.ai-org/template.json", "{}")
	document := f.manifest()
	document["files"] = append(document["files"].([]any), "docs/getting-started/workkeel.md", "project-overlay/.ai-org/template.json")
	f.setManifest(document)
	if report, err := CheckSourceCheckout(f.dir); err != nil || !report.Passed {
		t.Fatalf("%v %+v", err, report)
	}
	f.write("project-overlay/.ai-org/private-record.json", "Synthetic unexpected task")
	report, err := CheckSourceCheckout(f.dir)
	if err != nil || !reflect.DeepEqual(report.Failures, []Failure{{Path: "project-overlay/.ai-org/private-record.json", Rule: "private-state-in-public-checkout"}}) {
		t.Fatalf("%v %+v", err, report)
	}
}

func TestSourceCheckoutRejectsIgnoredStateWithoutReadingIt(t *testing.T) {
	f := newGitFixture(t)
	f.copyGitignore()
	const content = "Synthetic private record that must not appear in a report"
	for _, name := range []string{".ai-org", "output"} {
		f.write(name+"/record.json", content)
	}
	for _, name := range []string{"WORKKEEL.md", "workkeel.lock", "workkeelw.mjs", "session.log"} {
		f.write(name, content)
	}
	if status := f.git("status", "--short", "--", ".ai-org", "output", "WORKKEEL.md", "workkeel.lock", "workkeelw.mjs", "session.log"); status != "" {
		t.Fatalf("not ignored: %s", status)
	}
	report, err := CheckSourceCheckout(f.dir)
	if err != nil || report.Passed || len(report.Failures) != 6 {
		t.Fatalf("%v %+v", err, report)
	}
	data, _ := json.Marshal(report)
	if strings.Contains(string(data), content) {
		t.Fatal("the report exposes private content")
	}
	if f.read(".ai-org/record.json") != content {
		t.Fatal("the check changed private state")
	}
}

func TestSourceCheckoutRejectsDanglingSymlinkWithoutFollowingIt(t *testing.T) {
	f := newGitFixture(t)
	if err := os.Symlink("missing-private-target", filepath.Join(f.dir, ".ai-org")); err != nil {
		t.Fatal(err)
	}
	report, err := CheckSourceCheckout(f.dir)
	if err != nil || !reflect.DeepEqual(report.Failures, []Failure{{Path: ".ai-org", Rule: "symlink-in-public-checkout"}}) {
		t.Fatalf("%v %+v", err, report)
	}
}

func TestSourceCheckoutRejectsNestedIgnoredOutput(t *testing.T) {
	f := newGitFixture(t)
	f.copyGitignore()
	f.write("docs/output/private-evidence.json", "Synthetic private evidence")
	if status := f.git("status", "--short", "--", "docs/output"); status != "" {
		t.Fatalf("not ignored: %s", status)
	}
	report, err := CheckSourceCheckout(f.dir)
	if err != nil || !reflect.DeepEqual(report.Failures, []Failure{{Path: "docs/output", Rule: "private-state-in-public-checkout"}}) {
		t.Fatalf("%v %+v", err, report)
	}
}

func TestPrivateAndUndeclaredFilesFailEvenIfForceStaged(t *testing.T) {
	f := newGitFixture(t)
	f.write(".ai-org/record.json", "{}")
	f.git("add", "-f", ".ai-org/record.json")
	if !hasRule(f.check("staged").Failures, "", "private-path") {
		t.Fatal("force-staged private path passed")
	}
	f.write("unreviewed.txt", "public-looking but unreviewed")
	if !hasRule(f.check("working").Failures, "unreviewed.txt", "not-allowlisted") {
		t.Fatal("undeclared file passed")
	}
}

func TestIgnoreRulesKeepNestedTemplatesAndExcludeLocalState(t *testing.T) {
	f := newGitFixture(t)
	f.copyGitignore()
	publicPaths := []string{"project-overlay/.ai-org/core/positions.json", "docs/getting-started/workkeel.md"}
	localPaths := []string{".ai-org/private/task.json", "WORKKEEL.md", "workkeelw.mjs", "workkeel.lock"}
	for _, file := range append(slices.Clone(publicPaths), localPaths...) {
		f.write(file, "Synthetic fixture")
	}
	visible := strings.Split(f.git("ls-files", "--others", "--exclude-standard"), "\n")
	for _, file := range publicPaths {
		if !slices.Contains(visible, file) {
			t.Errorf("ignored: %s", file)
		}
	}
	for _, file := range localPaths {
		if slices.Contains(visible, file) {
			t.Errorf("not ignored: %s", file)
		}
	}
}

func TestDeletedSecretStaysRejectedInHistory(t *testing.T) {
	f := newGitFixture(t)
	f.write("README.md", "ghp_"+strings.Repeat("A", 36))
	f.git("add", "README.md")
	f.git("commit", "-qm", "Synthetic forbidden token")
	f.write("README.md", "Clean latest view")
	f.git("add", "README.md")
	f.git("commit", "-qm", "Remove synthetic token")
	if report := f.check("working"); !report.Passed {
		t.Fatalf("%+v", report.Failures)
	}
	if !hasRule(f.check("history", f.git("rev-parse", "HEAD")).Failures, "", "github-token") {
		t.Fatal("history missed the deleted token")
	}
}

func TestStagedBytesAreCheckedApartFromWorkingBytes(t *testing.T) {
	f := newGitFixture(t)
	f.write("README.md", "npm_"+strings.Repeat("B", 36))
	f.git("add", "README.md")
	f.write("README.md", "Clean working bytes")
	if report := f.check("working"); !report.Passed {
		t.Fatalf("%+v", report.Failures)
	}
	if !hasRule(f.check("staged").Failures, "", "npm-token") {
		t.Fatal("staged token passed")
	}
}

func TestSymlinksAndGitlinksCannotSmuggleData(t *testing.T) {
	f := newGitFixture(t)
	readme := filepath.Join(f.dir, "README.md")
	if err := os.Remove(readme); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("public-files.json", readme); err != nil {
		t.Fatal(err)
	}
	f.git("add", "README.md")
	if !hasRule(f.check("working").Failures, "", "non-regular-working-entry") {
		t.Fatal("working symlink passed")
	}
	if !hasRule(f.check("staged").Failures, "", "non-regular-git-entry") {
		t.Fatal("staged symlink passed")
	}
	if !hasRule(InspectPublicFile("README.md", nil, map[string]bool{"README.md": true}, "160000"), "", "non-regular-git-entry") {
		t.Fatal("gitlink passed")
	}
}

func TestTraversalPrivatePathsAndRevisionOptionsFailClosed(t *testing.T) {
	f := newGitFixture(t)
	if _, err := CheckPublication(f.dir, "history", []string{"--all"}); err == nil || !strings.Contains(err.Error(), "full Git object IDs") {
		t.Fatalf("revision option accepted: %v", err)
	}
	for _, file := range []string{"../escape", ".ai-org/data.json", "docs/validation/result.md", "x/../README.md", "WORKKEEL.md", "workkeelw.mjs", "/abs", "a//b", "a\\b", "glob*", "secrets/.env", "dump.jsonl"} {
		f.setManifest(map[string]any{"schema_version": "workkeel.public-files/v1", "files": []string{"public-files.json", file}})
		if _, err := ReadAllowlist(f.dir); err == nil || !strings.Contains(err.Error(), "invalid or private") {
			t.Errorf("%s: %v", file, err)
		}
	}
	// The setup-file rule names root paths only: a fixture in a subdirectory may be published.
	f.setManifest(map[string]any{"schema_version": "workkeel.public-files/v1", "files": []string{"public-files.json", "cmd/workkeel/testdata/legacy-2x/WORKKEEL.md", "cmd/workkeel/testdata/legacy-2x/workkeelw.mjs"}})
	if _, err := ReadAllowlist(f.dir); err != nil {
		t.Fatalf("nested fixture rejected: %v", err)
	}
	for _, document := range []map[string]any{
		{"schema_version": "workkeel.public-files/v2", "files": []string{"public-files.json"}},
		{"schema_version": "workkeel.public-files/v1", "files": []string{}},
		{"schema_version": "workkeel.public-files/v1", "files": "public-files.json"},
	} {
		f.setManifest(document)
		if _, err := ReadAllowlist(f.dir); err == nil || err.Error() != "invalid public-file manifest" {
			t.Errorf("%v: %v", document, err)
		}
	}
	f.setManifest(map[string]any{"schema_version": "workkeel.public-files/v1", "files": []string{"README.md", "README.md"}})
	if _, err := ReadAllowlist(f.dir); err == nil {
		t.Error("duplicate path accepted")
	}
	f.setManifest(map[string]any{"schema_version": "workkeel.public-files/v1", "files": []string{"README.md"}})
	if _, err := ReadAllowlist(f.dir); err == nil || err.Error() != "manifest must declare itself" {
		t.Errorf("manifest without itself: %v", err)
	}
}

func TestBootstrapHistoryExceptionsNeverPermitSetupFilesAtTips(t *testing.T) {
	f := newGitFixture(t)
	f.write("WORKKEEL.md", "Generic bootstrap instructions")
	f.git("add", "WORKKEEL.md")
	f.git("commit", "-qm", "Generic bootstrap")
	bootstrap := f.git("rev-parse", "HEAD")
	blob := f.git("rev-parse", "HEAD:WORKKEEL.md")
	policy := f.manifest()
	policy["historical_files"] = []any{map[string]any{"path": "WORKKEEL.md", "blob": blob, "mode": "100644"}}
	f.setManifest(policy)
	f.git("rm", "-q", "WORKKEEL.md")
	f.git("add", "public-files.json")
	f.git("commit", "-qm", "Separate local initialization")
	for _, mode := range []string{"working", "staged", "history"} {
		if report := f.check(mode); !report.Passed {
			t.Fatalf("%s: %+v", mode, report.Failures)
		}
	}
	if f.check("history", bootstrap, f.git("rev-parse", "HEAD")).Passed {
		t.Fatal("a tip with the setup file passed")
	}
	f.write("WORKKEEL.md", "Generic bootstrap instructions")
	f.git("add", "WORKKEEL.md")
	for _, mode := range []string{"working", "staged"} {
		if f.check(mode).Passed {
			t.Fatalf("%s: setup file passed", mode)
		}
	}
	f.git("commit", "-qm", "Attempt to reintroduce setup file")
	if f.check("history").Passed {
		t.Fatal("reintroduced setup file passed")
	}
	f.write("WORKKEEL.md", "Different unapproved instructions")
	f.git("add", "WORKKEEL.md")
	f.git("commit", "-qm", "Unapproved historical content")
	f.git("rm", "-q", "WORKKEEL.md")
	f.git("commit", "-qm", "Remove from current tree")
	if f.check("history").Passed {
		t.Fatal("unapproved historical blob passed")
	}
	policy["historical_files"] = []any{map[string]any{"path": ".ai-org/private.json", "blob": blob, "mode": "100644"}}
	f.setManifest(policy)
	if _, err := CheckPublication(f.dir, "history", nil); err == nil || !strings.Contains(err.Error(), "invalid historical-file") {
		t.Fatalf("invalid exception accepted: %v", err)
	}
}

func TestHistoricalPathExceptionsKeepCredentialDetection(t *testing.T) {
	f := newGitFixture(t)
	f.write("WORKKEEL.md", "npm_"+strings.Repeat("D", 36))
	f.git("add", "WORKKEEL.md")
	f.git("commit", "-qm", "Synthetic bad bootstrap")
	policy := f.manifest()
	policy["historical_files"] = []any{map[string]any{"path": "WORKKEEL.md", "blob": f.git("rev-parse", "HEAD:WORKKEEL.md"), "mode": "100644"}}
	f.setManifest(policy)
	f.git("rm", "-q", "WORKKEEL.md")
	f.git("add", "public-files.json")
	f.git("commit", "-qm", "Remove synthetic bootstrap")
	if !hasRule(f.check("history").Failures, "", "npm-token") {
		t.Fatal("credential in an excepted historical blob passed")
	}
}

func TestContentChecksDoNotEchoValues(t *testing.T) {
	allowed := map[string]bool{"README.md": true}
	for _, content := range []string{"/" + "Users/maintainer/project/file", "sk-proj-" + strings.Repeat("C", 50), "-----BEGIN " + "PRIVATE KEY-----"} {
		result := InspectPublicFile("README.md", []byte(content), allowed, "100644")
		data, _ := json.Marshal(result)
		if len(result) == 0 || strings.Contains(string(data), content) {
			t.Errorf("%q: %s", content, data)
		}
	}
	if result := InspectPublicFile("README.md", []byte("/Users/example/project"), allowed, "100644"); len(result) != 0 {
		t.Fatalf("placeholder home rejected: %+v", result)
	}
}

// TestLookaheadPatternsMatchTheFormerExpressions checks the two content rules
// that RE2 cannot write with a lookahead against the former JavaScript
// expressions' answers.
func TestLookaheadPatternsMatchTheFormerExpressions(t *testing.T) {
	// The fixtures are written with placeholders so that this file passes the
	// publication content scan itself.
	expand := strings.NewReplacer("~U~", "/"+"Users/", "~H~", "/"+"home/", "~N~", "192."+"168.").Replace
	home := map[string]bool{
		"~U~maintainer/x":    true,
		"~H~dev/project":     true,
		"~U~example/project": false,
		"~U~example-x/":      false,
		"~U~examplefoo/":     true,
		"~H~runner/work":     false,
		"~H~runners/work":    true,
		"~U~bob.smith/":      false,
		"~U~dev":             false,
		"~U~dev project/":    false,
		"~U~\"dev/":          false,
		"see ~U~ and ~H~x/":  true,
		"~U~/x/":             false,
		"~U~usera/":          true,
		"~H~user_1/":         true,
	}
	for text, want := range home {
		if got := hasPersonalHome(expand(text)); got != want {
			t.Errorf("personal-home %q: got %v", text, got)
		}
	}
	network := map[string]bool{
		"~N~1.20":     true,
		"~N~0.0":      false,
		"~N~0.0/16":   false,
		"~N~0.05":     true,
		"~N~0.1":      true,
		"1~N~1.1":     false,
		"x~N~1.1":     false,
		"-~N~1.1":     true,
		"~N~1.1234":   false,
		"~N~1234.1":   false,
		"~N~10.20a":   false,
		"~N~10.20.30": true,
		"~N~":         false,
	}
	for text, want := range network {
		if got := hasPrivateNetworkHost(expand(text)); got != want {
			t.Errorf("private-network-host %q: got %v", text, got)
		}
	}
}

// TestForbiddenNamesAndRoots pins the path rules.
func TestForbiddenNamesAndRoots(t *testing.T) {
	for _, file := range []string{".env", "a/.env.local", "x/.npmrc", "id_rsa", "deep/id_ed25519", "credentials", "credentials.json", "a/b.JSONL", "run.log", "repo.bundle", "pkg.tgz", "x.ZIP", ".ai-org", ".codex/x", "node_modules/a", "output/x", "coverage", "private/x", "backups/x", "TEMPLE.md", "temple.lock", "templew.mjs", "workkeel.lock", "docs/validation", "docs/planning/x", "docs/pilots/x", "docs/research/x", "docs/policies/x", "WORKKEEL.md", "workkeelw.mjs"} {
		if !privatePath(file) {
			t.Errorf("not private: %s", file)
		}
	}
	for _, file := range []string{"docs/output.md", "outputs/x", "a/workkeel.lock", "cmd/workkeel/testdata/legacy-2x/WORKKEEL.md", "docs/validation.md", "envelope", "a/.envrc", "logs/x.go"} {
		if privatePath(file) {
			t.Errorf("private: %s", file)
		}
	}
}

// TestWorkingModeReportsMissingFiles checks the working-tree file states.
func TestWorkingModeReportsMissingFiles(t *testing.T) {
	f := newGitFixture(t)
	if err := os.Remove(filepath.Join(f.dir, "README.md")); err != nil {
		t.Fatal(err)
	}
	if !hasRule(f.check("working").Failures, "README.md", "missing-working-file") {
		t.Fatal("missing tracked file passed")
	}
	if _, err := CheckPublication(f.dir, "other", nil); err == nil {
		t.Fatal("unknown mode accepted")
	}
}

// TestReportShape checks the JSON report against the former Node shape.
func TestReportShape(t *testing.T) {
	f := newGitFixture(t)
	data, err := json.Marshal(f.check("history"))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^\{"schema_version":"workkeel.publication-check/v1","mode":"history","commits":1,"files":2,"bytes":\d+,"passed":true,"failures":\[\],"limitations":\["An allowlist`).Match(data) {
		t.Fatalf("shape %s", data)
	}
}

func TestHistoryOnlyFilesAllowDeletedPathsOnlyInOlderCommits(t *testing.T) {
	f := newGitFixture(t)
	f.write("scripts/old.mjs", "export const old = 1;\n")
	policy := f.manifest()
	policy["files"] = []string{"public-files.json", "README.md", "scripts/old.mjs"}
	f.setManifest(policy)
	f.git("add", "public-files.json", "scripts/old.mjs")
	f.git("commit", "-qm", "Old source file")
	old := f.git("rev-parse", "HEAD")
	policy["files"] = []string{"public-files.json", "README.md"}
	policy["history_only_files"] = []string{"scripts/old.mjs"}
	f.setManifest(policy)
	f.git("rm", "-q", "scripts/old.mjs")
	f.git("add", "public-files.json")
	f.git("commit", "-qm", "Remove old source file")
	head := f.git("rev-parse", "HEAD")
	for _, mode := range []string{"working", "staged", "history"} {
		if report := f.check(mode); !report.Passed {
			t.Fatalf("%s: history-only path in an older commit failed: %+v", mode, report.Failures)
		}
	}
	if report := f.check("history", head); !report.Passed {
		t.Fatalf("history from the tip: %+v", report.Failures)
	}
	// An older commit that is itself a checked tip gets no exception.
	if !hasRule(f.check("history", old, head).Failures, "scripts/old.mjs", "not-allowlisted") {
		t.Fatal("history-only path passed in a tip commit")
	}

	// A resurrected file fails in the working tree, the index and the tip.
	f.write("scripts/old.mjs", "export const old = 1;\n")
	if !hasRule(f.check("working").Failures, "scripts/old.mjs", "not-allowlisted") {
		t.Fatal("history-only path passed in the working tree")
	}
	f.git("add", "scripts/old.mjs")
	if !hasRule(f.check("staged").Failures, "scripts/old.mjs", "not-allowlisted") {
		t.Fatal("history-only path passed in the index")
	}
	f.git("commit", "-qm", "Resurrect old source file")
	if !hasRule(f.check("history").Failures, "scripts/old.mjs", "not-allowlisted") {
		t.Fatal("history-only path passed in HEAD")
	}
	f.git("rm", "-q", "scripts/old.mjs")
	f.git("commit", "-qm", "Remove it again")
	if report := f.check("history"); !report.Passed {
		t.Fatalf("history-only path in older commits only: %+v", report.Failures)
	}
}

func TestHistoryOnlyFilesKeepOtherRules(t *testing.T) {
	f := newGitFixture(t)
	f.write("docs/unlisted.md", "Never reviewed\n")
	f.write("docs/secret.md", "npm_"+strings.Repeat("E", 36))
	f.git("add", "docs/unlisted.md", "docs/secret.md")
	f.git("commit", "-qm", "Unreviewed files")
	policy := f.manifest()
	policy["history_only_files"] = []string{"docs/secret.md"}
	f.setManifest(policy)
	f.git("rm", "-q", "docs/unlisted.md", "docs/secret.md")
	f.git("add", "public-files.json")
	f.git("commit", "-qm", "Remove them")
	failures := f.check("history").Failures
	if !hasRule(failures, "docs/unlisted.md", "not-allowlisted") {
		t.Fatalf("path on neither list passed in an older commit: %+v", failures)
	}
	if !hasRule(failures, "docs/secret.md", "npm-token") || hasRule(failures, "docs/secret.md", "not-allowlisted") {
		t.Fatalf("history-only path: want only the content failure, got %+v", failures)
	}
}

func TestHistoryOnlyFilesManifestValidation(t *testing.T) {
	f := newGitFixture(t)
	for _, entries := range []any{
		"scripts/old.mjs",
		[]any{1},
		[]string{"README.md"},
		[]string{"scripts/old.mjs", "scripts/old.mjs"},
		[]string{"../outside.md"},
		[]string{".ai-org/tasks/task.json"},
		[]string{"WORKKEEL.md"},
	} {
		policy := f.manifest()
		policy["history_only_files"] = entries
		f.setManifest(policy)
		if _, err := ReadAllowlist(f.dir); err == nil || !strings.Contains(err.Error(), "history-only") {
			t.Errorf("%v: %v", entries, err)
		}
		if _, err := CheckPublication(f.dir, "history", nil); err == nil {
			t.Errorf("%v: history check ran", entries)
		}
		delete(policy, "history_only_files")
		f.setManifest(policy)
	}
	policy := f.manifest()
	policy["history_only_files"] = []string{}
	f.setManifest(policy)
	if _, err := ReadAllowlist(f.dir); err != nil {
		t.Fatalf("empty list: %v", err)
	}
}

func TestManifestFilesExistInSource(t *testing.T) {
	root := repositoryRoot(t)
	allowed, historyOnly, err := readAllowlists(root)
	if err != nil {
		t.Fatal(err)
	}
	for file := range allowed {
		if info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(file))); err != nil || !info.Mode().IsRegular() {
			t.Errorf("%s is in files but not a regular file in the source; move a deleted path to history_only_files", file)
		}
	}
	for file := range historyOnly {
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(file))); err == nil {
			t.Errorf("%s is in history_only_files but exists in the source", file)
		}
	}
}
