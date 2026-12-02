package repocheck

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// writeFiles writes relative path -> content pairs under directory.
func writeFiles(t *testing.T, directory string, files map[string]string) {
	t.Helper()
	for relative, content := range files {
		target := filepath.Join(directory, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// brokenLinks runs FindBrokenLinks and returns its sorted result.
func brokenLinks(t *testing.T, directory string) []string {
	t.Helper()
	failures, err := FindBrokenLinks(directory)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(failures)
	return failures
}

func TestLinkExtractionKeepsLocalTargets(t *testing.T) {
	markdown := strings.Join([]string{"[Guide](docs/guide.md)", "[Section](#section)", "[Web](https://example.com)", "![Diagram](docs/assets/flow.svg)", "`[Code](not-a-link.md)`"}, "\n")
	if got := ExtractLocalLinks(markdown); !reflect.DeepEqual(got, []string{"docs/guide.md", "docs/assets/flow.svg"}) {
		t.Fatalf("got %q", got)
	}
	if got := ExtractLocalLinks(`[A](<my file.md> "Title") [B](mailto:x@example.invalid) [C](c.md 'T')`); !reflect.DeepEqual(got, []string{"my file.md", "c.md"}) {
		t.Fatalf("got %q", got)
	}
}

func TestLinkResolutionHandlesRelativePathsFragmentsAndEncoding(t *testing.T) {
	source := filepath.Join(string(filepath.Separator), "workspace", "docs", "guide.md")
	cases := map[string]string{
		"../README.md#start":         filepath.Join(string(filepath.Separator), "workspace", "README.md"),
		"assets/My%20Flow.svg?raw=1": filepath.Join(string(filepath.Separator), "workspace", "docs", "assets", "My Flow.svg"),
		"#local":                     "",
		"/abs/file.md":               filepath.Join(string(filepath.Separator), "abs", "file.md"),
		"a+b.md":                     filepath.Join(string(filepath.Separator), "workspace", "docs", "a+b.md"),
	}
	for target, want := range cases {
		if got, ok := ResolveLocalLink(source, target); !ok || got != want {
			t.Errorf("%s: got %q %v, want %q", target, got, ok, want)
		}
	}
	if _, ok := ResolveLocalLink(source, "bad%zz.md"); ok {
		t.Error("invalid percent-encoding resolved")
	}
}

func TestLinkChecksSkipGitIgnoredMarkdown(t *testing.T) {
	isolateGit(t)
	directory := t.TempDir()
	writeFiles(t, directory, map[string]string{".workkeel-private/notes.md": "[Missing](missing.md)\n", "README.md": "[Missing](absent.md)\n"})
	// Without Git nothing is ignored.
	if got := brokenLinks(t, directory); !reflect.DeepEqual(got, []string{".workkeel-private/notes.md -> missing.md", "README.md -> absent.md"}) {
		t.Fatalf("got %q", got)
	}
	if out, err := exec.Command("git", "init", "-q", directory).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	writeFiles(t, directory, map[string]string{".gitignore": ".workkeel-private/\n"})
	if got := brokenLinks(t, directory); !reflect.DeepEqual(got, []string{"README.md -> absent.md"}) {
		t.Fatalf("got %q", got)
	}
}

func TestHeadingSlugsFollowGitHub(t *testing.T) {
	cases := map[string]string{
		"Claim, deliver, review, accept":            "claim-deliver-review-accept",
		"0.1.0-beta.1":                              "010-beta1",
		"2. Documentation language (from ADR-0012)": "2-documentation-language-from-adr-0012",
		"Use `task new` and [links](x.md)":          "use-task-new-and-links",
		"快速開始 snake_case":                           "快速開始-snake_case",
		"  <b>Bold</b> heading  ":                   "bold-heading",
	}
	for text, want := range cases {
		if got := HeadingSlug(text); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}

func TestAnchorsCoverHeadingsRepeatsAndHTMLIDsButNotCode(t *testing.T) {
	anchors := MarkdownAnchors(strings.Join([]string{"# Title", "## Setup", "## Setup #", "Other", "-----", `<a id="custom"></a>`, "```", "# Not a heading", "```", "- item", "---"}, "\n"))
	if got := slices.Sorted(func(yield func(string) bool) {
		for anchor := range anchors {
			if !yield(anchor) {
				return
			}
		}
	}); !reflect.DeepEqual(got, []string{"custom", "other", "setup", "setup-1", "title"}) {
		t.Fatalf("got %q", got)
	}
	if got := ExtractFragmentLinks("[A](#a) [B](b.md#b) `[C](#c)` [D](<#d e>)"); !reflect.DeepEqual(got, []string{"#a", "#d e"}) {
		t.Fatalf("got %q", got)
	}
	if fragment, ok := LinkFragment("a.md#x%20y"); !ok || fragment != "x y" {
		t.Fatalf("got %q %v", fragment, ok)
	}
	if fragment, ok := LinkFragment("a.md#bad%zz"); !ok || fragment != "bad%zz" {
		t.Fatalf("undecodable fragment: got %q %v", fragment, ok)
	}
	for _, target := range []string{"a.md#", "a.md"} {
		if _, ok := LinkFragment(target); ok {
			t.Fatalf("%s has a fragment", target)
		}
	}
}

func TestLinkChecksReportMissingAnchorsAndKeepFileChecks(t *testing.T) {
	directory := t.TempDir()
	writeFiles(t, directory, map[string]string{
		"docs/guide.md":  "# Guide\n\n## Quick start\n\n[Self](#guide) [Gone](#gone)\n",
		"docs/notes.txt": "plain\n",
		"README.md": strings.Join([]string{"[Ok](docs/guide.md#quick-start)", "[Missing anchor](docs/guide.md#install)", "[Top](docs/guide.md#)",
			"[Not Markdown](docs/notes.txt#L1)", "[Missing file](docs/absent.md#x)"}, "\n"),
	})
	want := []string{"README.md -> docs/absent.md#x", "README.md -> docs/guide.md#install (no such heading anchor)", "docs/guide.md -> #gone (no such heading anchor)"}
	if got := brokenLinks(t, directory); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestFencedLinksAndHeadingsAreCode(t *testing.T) {
	markdown := strings.Join([]string{"~~~md", "[Example](#placeholder)", "# Not a heading", "~~~", "1. Step", "", "    ```md", "    [Shown](missing.md)", "    ```",
		"> ```", "> [Quoted](#quoted)", "> ```", "# Real", "[Link](#real) [File](guide.md)"}, "\n")
	if got := ExtractFragmentLinks(markdown); !reflect.DeepEqual(got, []string{"#real"}) {
		t.Fatalf("got %q", got)
	}
	if got := ExtractLocalLinks(markdown); !reflect.DeepEqual(got, []string{"guide.md"}) {
		t.Fatalf("got %q", got)
	}
	if got := MarkdownAnchors(markdown); !reflect.DeepEqual(got, map[string]bool{"real": true}) {
		t.Fatalf("got %v", got)
	}
}

func TestQuoteOrListFenceEndsWithItsContainer(t *testing.T) {
	markdown := strings.Join([]string{"> ```text", "> sample", "", "[Broken](missing.md) [Jump](#quoted-heading)", "", "> ## Quoted heading", "",
		"- Item", "  ```sh", "  workkeel status .", "Outside the list [Also](other.md)", "```", "workkeel frobnicate", "```"}, "\n")
	if got := ExtractLocalLinks(markdown); !reflect.DeepEqual(got, []string{"missing.md", "other.md"}) {
		t.Fatalf("got %q", got)
	}
	if got := ExtractFragmentLinks(markdown); !reflect.DeepEqual(got, []string{"#quoted-heading"}) {
		t.Fatalf("got %q", got)
	}
	if !MarkdownAnchors(markdown)["quoted-heading"] {
		t.Fatal("quoted heading defines no anchor")
	}
	var code []string
	for _, line := range MarkdownLines(markdown) {
		if line.Code {
			code = append(code, line.Text)
		}
	}
	if !reflect.DeepEqual(code, []string{"sample", "workkeel status .", "workkeel frobnicate"}) {
		t.Fatalf("got %q", code)
	}
}

func TestLinkChecksDoNotFollowSymlinks(t *testing.T) {
	directory := t.TempDir()
	writeFiles(t, directory, map[string]string{"outside/notes.md": "[Missing](missing.md)\n", "README.md": "# Read me\n"})
	if err := os.Symlink(filepath.Join(directory, "outside"), filepath.Join(directory, "linked")); err != nil {
		t.Fatal(err)
	}
	if got := brokenLinks(t, directory); !reflect.DeepEqual(got, []string{"outside/notes.md -> missing.md"}) {
		t.Fatalf("got %q", got)
	}
}
