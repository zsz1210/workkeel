package repocheck

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zsz1210/workkeel/internal/cli"
	"github.com/zsz1210/workkeel/internal/native"
)

// TestRepositoryDocumentation runs the documentation checks over the real
// repository tree: links and heading anchors, the repository policy
// (version, module path, documentation language, repository Skills, JSON
// files) and the README and docs figures.
func TestRepositoryDocumentation(t *testing.T) {
	root := repositoryRoot(t)
	t.Run("links", func(t *testing.T) {
		failures, err := FindBrokenLinks(root)
		if err != nil {
			t.Fatal(err)
		}
		if len(failures) > 0 {
			t.Fatalf("Documentation link checks failed:\n- %s", strings.Join(failures, "\n- "))
		}
	})
	t.Run("policy", func(t *testing.T) {
		if failures := CheckRepository(root, cli.Version, native.TemplateVersion); len(failures) > 0 {
			t.Fatalf("Repository checks failed:\n- %s", strings.Join(failures, "\n- "))
		}
	})
	t.Run("visuals", func(t *testing.T) {
		if failures := CheckVisuals(root); len(failures) > 0 {
			t.Fatalf("Documentation figure checks failed:\n- %s", strings.Join(failures, "\n- "))
		}
	})
}

// policyFixture writes a minimal repository that passes CheckRepository.
func policyFixture(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	writeFiles(t, directory, map[string]string{
		"go.mod":                                "module github.com/zsz1210/workkeel\n\ngo 1.26.0\n",
		"CHANGELOG.md":                          "# Changelog\n\n## Unreleased changes\n\n- Synthetic.\n\n## 9.9.9\n\n- Synthetic.\n\n## 9.9.8\n",
		".agents/skills/workkeel-work/SKILL.md": "---\nname: workkeel-work\ndescription: Synthetic Skill.\n---\n",
		"README.ja.md":                          "日本語の説明\n",
		"docs/guide.md":                         "English with an exact label `開始`.\n",
		"public-files.json":                     `{"schema_version":"workkeel.public-files/v1","files":["public-files.json"]}`,
	})
	return directory
}

// containsFailure reports whether a failure message contains text.
func containsFailure(failures []string, text string) bool {
	return slices.ContainsFunc(failures, func(failure string) bool { return strings.Contains(failure, text) })
}

func TestRepositoryPolicyVersions(t *testing.T) {
	if cli.Version != native.TemplateVersion {
		t.Fatalf("internal/cli Version %s, internal/native TemplateVersion %s", cli.Version, native.TemplateVersion)
	}
	directory := policyFixture(t)
	if failures := CheckRepository(directory, "9.9.9", "9.9.9"); len(failures) > 0 {
		t.Fatalf("clean fixture: %q", failures)
	}
	if failures := CheckRepository(directory, "9.9.8", "9.9.8"); !containsFailure(failures, "CHANGELOG.md must list the current framework version 9.9.8 first") {
		t.Fatalf("older version passed: %q", failures)
	}
	if failures := CheckRepository(directory, "9.9.9", "9.9.8"); !containsFailure(failures, "internal/cli Version 9.9.9 and internal/native TemplateVersion 9.9.8 differ") {
		t.Fatalf("version mismatch passed: %q", failures)
	}
	writeFiles(t, directory, map[string]string{"go.mod": "module example.invalid/other\n"})
	if failures := CheckRepository(directory, "9.9.9", "9.9.9"); !containsFailure(failures, "go.mod must declare module github.com/zsz1210/workkeel") {
		t.Fatalf("module path passed: %q", failures)
	}
}

func TestRepositoryPolicySkills(t *testing.T) {
	directory := policyFixture(t)
	writeFiles(t, directory, map[string]string{".agents/skills/extra/SKILL.md": "---\nname: extra\n"})
	if failures := CheckRepository(directory, "9.9.9", "9.9.9"); !containsFailure(failures, "repository Skills differ from the expected set: extra, workkeel-work") {
		t.Fatalf("extra Skill passed: %q", failures)
	}
	if err := os.RemoveAll(filepath.Join(directory, ".agents/skills/extra")); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, directory, map[string]string{".agents/skills/workkeel-work/SKILL.md": "name: other\n"})
	failures := CheckRepository(directory, "9.9.9", "9.9.9")
	for _, message := range []string{"workkeel-work frontmatter is missing", "workkeel-work frontmatter name is invalid", "workkeel-work frontmatter description is missing"} {
		if !containsFailure(failures, message) {
			t.Errorf("missing %q in %q", message, failures)
		}
	}
	if err := os.Remove(filepath.Join(directory, ".agents/skills/workkeel-work/SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if failures := CheckRepository(directory, "9.9.9", "9.9.9"); !containsFailure(failures, "missing repository Skill: workkeel-work") {
		t.Fatalf("missing SKILL.md passed: %q", failures)
	}
}

func TestDocumentationLanguagePolicy(t *testing.T) {
	cases := []struct {
		path, content string
		issue         bool
	}{
		{"README.md", "快速", false},
		{"README.zh-TW.md", "快速", false},
		{"README.ja.md", "あ", false},
		{"docs/README.ja.md", "あ", true},
		{"docs/guide.md", "Plain English", false},
		{"docs/guide.md", "Label `開始` kept", false},
		{"docs/guide.md", "Prose 資料", true},
		{"docs/guide.md", "Katakana カ", true},
		{"docs/guide.md", "Compatibility 豈", true},
		{"docs/guide.md", "Hangul 가 is not in the range", false},
		{"docs/guide.md", "Span across lines `a\n資`", true},
		{"notes.txt", "資料", false},
	}
	for _, c := range cases {
		issue := DocumentationLanguageIssue(c.path, c.content)
		if (issue != "") != c.issue {
			t.Errorf("%s %q: issue %q", c.path, c.content, issue)
		}
		if issue != "" && issue != c.path+" contains CJK text; non-localized documentation must use English" {
			t.Errorf("message %q", issue)
		}
	}
}

// TestPrivateEvidenceStaysOutOfPolicyButNotOutOfSourceCheckout is the former
// ci-scope check: the repository policy passes with failed private evidence
// in .workkeel-private (CJK prose, an empty JSON file), the source-checkout
// check still rejects that directory (also through an aliased path), and the
// policy still rejects CJK prose and invalid JSON in public files. The
// evidence is never changed.
func TestPrivateEvidenceStaysOutOfPolicyButNotOutOfSourceCheckout(t *testing.T) {
	isolateGit(t)
	directory := policyFixture(t)
	writeFiles(t, directory, map[string]string{
		".workkeel-private/review.md":          "Synthetic observed label: 交付需要恢復\n",
		".workkeel-private/failed-stdout.json": "",
	})
	if failures := CheckRepository(directory, "9.9.9", "9.9.9"); len(failures) > 0 {
		t.Fatalf("private evidence failed the policy: %q", failures)
	}
	privateRejected := func(root string) {
		t.Helper()
		report, err := CheckSourceCheckout(root)
		if err != nil {
			t.Fatal(err)
		}
		if report.Passed || !slices.ContainsFunc(report.Failures, func(f Failure) bool {
			return f.Rule == "private-state-in-public-checkout" && strings.HasPrefix(f.Path, ".workkeel-private")
		}) {
			t.Fatalf("private evidence passed the source-checkout check: %+v", report)
		}
	}
	privateRejected(directory)
	alias := filepath.Join(t.TempDir(), "source-alias")
	if err := os.Symlink(directory, alias); err != nil {
		t.Fatal(err)
	}
	aliasRoot, err := FindRoot(filepath.Join(alias, "docs"))
	if err != nil {
		t.Fatal(err)
	}
	privateRejected(aliasRoot)

	writeFiles(t, directory, map[string]string{"docs/nonlocalized-probe.md": "Synthetic public prose: 資料\n"})
	if failures := CheckRepository(directory, "9.9.9", "9.9.9"); !containsFailure(failures, "docs/nonlocalized-probe.md") {
		t.Fatalf("CJK prose passed: %q", failures)
	}
	if err := os.Remove(filepath.Join(directory, "docs/nonlocalized-probe.md")); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, directory, map[string]string{"invalid-source.json": ""})
	if failures := CheckRepository(directory, "9.9.9", "9.9.9"); !containsFailure(failures, "invalid JSON: invalid-source.json") {
		t.Fatalf("invalid JSON passed: %q", failures)
	}
	data, err := os.ReadFile(filepath.Join(directory, ".workkeel-private/failed-stdout.json"))
	if err != nil || len(data) != 0 {
		t.Fatalf("the original failed evidence changed: %v %q", err, data)
	}
}

// TestPolicySkipsGitIgnoredFiles checks that in a Git work tree the policy
// reads only the files Git sees.
func TestPolicySkipsGitIgnoredFiles(t *testing.T) {
	isolateGit(t)
	directory := policyFixture(t)
	writeFiles(t, directory, map[string]string{"local/notes.md": "資料\n", "local/broken.json": "{", ".gitignore": "local/\n"})
	if failures := CheckRepository(directory, "9.9.9", "9.9.9"); len(failures) != 2 {
		t.Fatalf("without Git every file is read: %q", failures)
	}
	f := gitFixture{t: t, dir: directory}
	f.git("init", "-q")
	if failures := CheckRepository(directory, "9.9.9", "9.9.9"); len(failures) > 0 {
		t.Fatalf("ignored files were read: %q", failures)
	}
}

// visualsFixture writes documentation figures that pass CheckVisuals.
func visualsFixture(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	picture := "<picture>\n  <source media=\"(max-width: 640px)\" srcset=\"docs/assets/workkeel-workflow-mobile.svg\">\n  <img src=\"docs/assets/workkeel-workflow.svg\" alt=\"Workflow\">\n</picture>\n"
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><title id="title">T</title><desc id="desc">D</desc><use href="#a"/></svg>`
	files := map[string]string{
		"README.md": picture, "README.zh-TW.md": picture, "README.ja.md": picture,
		"docs/concepts/architecture.md": "![Core and optional parts](../assets/workkeel-core-optional.svg)\n",
		"docs/assets/workkeel-flow.html": `<meta http-equiv="Content-Security-Policy" content="connect-src 'none'">` +
			`<div data-state="intake"></div><div data-state="build"></div><div data-state="test"></div><div data-state="release_gate"></div><div data-state="done"></div>` +
			`<option value="native"><option value="rework"><option value="cancelled">` +
			`<div data-node="claim"></div><div data-node="work"></div><div data-node="handoff"></div>` +
			`<script>const c=['task new','task claim','task handoff','task review','task rework','task close','task cancel'];</script>` +
			"<span data-zh=\"開始\"></span><style>@media (prefers-reduced-motion: reduce){}</style><p aria-live=\"polite\"></p>",
	}
	for _, name := range Diagrams {
		files["docs/assets/"+name] = svg
	}
	writeFiles(t, directory, files)
	return directory
}

func TestVisualsChecks(t *testing.T) {
	directory := visualsFixture(t)
	if failures := CheckVisuals(directory); len(failures) > 0 {
		t.Fatalf("clean fixture: %q", failures)
	}
	for _, c := range []struct{ file, content, failure string }{
		{"README.ja.md", "<img src=\"docs/assets/workkeel-workflow.svg\" alt=\"x\">", "README.ja.md must display the workflow"},
		{"README.md", "<picture><img src=\"docs/assets/workkeel-workflow.svg\" alt=\"x\"></picture>", "README.md: narrow-screen workflow"},
		{"README.md", "<picture><source srcset=\"docs/assets/workkeel-workflow-mobile.svg\"><img src=\"docs/assets/workkeel-workflow.svg\" alt=\"\"></picture>", "README.md: the workflow image needs alt text"},
		{"docs/assets/workkeel-workflow-mobile.svg", `<svg><title id="title">T</title><desc id="desc">D</desc></svg>`, "unusable docs/assets/workkeel-workflow-mobile.svg"},
		{"docs/concepts/architecture.md", "No figure\n", "docs/concepts/architecture.md must show"},
		{"docs/assets/workkeel-core-optional.svg", `<svg viewBox="0 0 1 1"><title id="title">T</title><desc id="desc">D</desc><image href="https://example.invalid/x.png"/></svg>`, "workkeel-core-optional.svg: script, foreignObject or external reference"},
		{"docs/assets/workkeel-architecture.svg", `<svg viewBox="0 0 1 1"><desc id="desc">D</desc><script>x</script></svg>`, `workkeel-architecture.svg: missing <title id="title">`},
	} {
		directory := visualsFixture(t)
		writeFiles(t, directory, map[string]string{c.file: c.content})
		if failures := CheckVisuals(directory); !containsFailure(failures, c.failure) {
			t.Errorf("%s: want %q in %q", c.file, c.failure, failures)
		}
	}
	html, err := os.ReadFile(filepath.Join(directory, "docs/assets/workkeel-flow.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ old, new, failure string }{
		{"connect-src 'none'", "connect-src *", "connect-src 'none'"},
		{"<script>", "<script>fetch ('x');", "must not use the network"},
		{`data-state="release_gate"`, "", "missing state release_gate"},
		{`<option value="rework">`, "", "missing scenario rework"},
		{"'task cancel'", "", "missing command task cancel"},
		{`data-node="handoff"`, "", "missing node handoff"},
		{"<p ", "<p data-x=\"checkpoint\" ", "removed graph runner"},
		{"data-zh=\"開始\"", `data-zh="start"`, "Chinese data-zh labels"},
		{"prefers-reduced-motion", "", "prefers-reduced-motion"},
		{`aria-live="polite"`, "", "aria-live"},
	} {
		if failures := checkFlowExplorer(strings.Replace(string(html), c.old, c.new, 1)); !containsFailure(failures, c.failure) {
			t.Errorf("%s: want %q in %q", c.old, c.failure, failures)
		}
	}
}
