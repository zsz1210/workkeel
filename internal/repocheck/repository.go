package repocheck

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// localizedDocumentation are the documentation files that may be written in
// a language other than English. Exact paths only: a suffix such as .ja.md
// does not grant localization.
var localizedDocumentation = map[string]bool{"README.md": true, "README.ja.md": true, "README.zh-TW.md": true}

var (
	inlineCodeSpan = regexp.MustCompile("`[^`\r\n]+`")
	cjkText        = regexp.MustCompile(`[\x{3040}-\x{30ff}\x{3400}-\x{9fff}\x{f900}-\x{faff}]`)
	changelogTitle = regexp.MustCompile(`(?m)^## (\S+)$`)
	moduleLine     = regexp.MustCompile(`(?m)^module[ \t]+(\S+)[ \t]*$`)
)

// RepositorySkills are the Skills the repository itself uses under
// .agents/skills; none is shipped with the CLI.
var RepositorySkills = []string{"workkeel-work"}

// ModulePath is the Go module path; it names the repository
// github.com/zsz1210/workkeel.
const ModulePath = "github.com/zsz1210/workkeel"

// DocumentationLanguageIssue returns why a Markdown file breaks the
// documentation language policy, or "" when it does not: documentation other
// than the localized READMEs is English, so its prose (inline code spans
// excluded, to keep exact UI labels and file names) has no CJK text.
func DocumentationLanguageIssue(relativePath, content string) string {
	if !strings.HasSuffix(relativePath, ".md") || localizedDocumentation[relativePath] {
		return ""
	}
	if cjkText.MatchString(inlineCodeSpan.ReplaceAllString(content, "")) {
		return relativePath + " contains CJK text; non-localized documentation must use English"
	}
	return ""
}

// privateStatePrefixes are root directories of local state that the
// repository policy never reads.
var privateStatePrefixes = []string{".git/", "node_modules/", ".ai-org/", ".workkeel-private/", "output/", ".codex/"}

// policyFiles returns the repository files the policy reads.
func policyFiles(root string) ([]string, error) {
	all, err := repositoryFiles(root)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, file := range all {
		if !slices.ContainsFunc(privateStatePrefixes, func(prefix string) bool { return strings.HasPrefix(file, prefix) }) {
			files = append(files, file)
		}
	}
	return files, nil
}

// CheckRepository checks the repository policy under root and returns one
// message per failure: cliVersion (internal/cli Version) equals
// templateVersion (internal/native TemplateVersion) and is the first version
// CHANGELOG.md lists; go.mod declares ModulePath; every Markdown file follows
// the documentation language policy; .agents/skills holds exactly the
// RepositorySkills, each with a SKILL.md whose frontmatter has its name and a
// description; and every JSON file parses. Local state directories
// (.ai-org, .workkeel-private, output, .codex) and Git-ignored files are not
// read.
func CheckRepository(root, cliVersion, templateVersion string) []string {
	failures := []string{}
	check := func(ok bool, message string) {
		if !ok {
			failures = append(failures, message)
		}
	}
	check(cliVersion == templateVersion, "internal/cli Version "+cliVersion+" and internal/native TemplateVersion "+templateVersion+" differ")
	changelog, err := os.ReadFile(filepath.Join(root, "CHANGELOG.md"))
	first := ""
	if match := changelogTitle.FindSubmatch(changelog); err == nil && match != nil {
		first = string(match[1])
	}
	check(first == cliVersion, "CHANGELOG.md must list the current framework version "+cliVersion+" first")
	goMod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	match := moduleLine.FindSubmatch(goMod)
	check(err == nil && match != nil && string(match[1]) == ModulePath, "go.mod must declare module "+ModulePath)

	files, err := policyFiles(root)
	if err != nil {
		return append(failures, "cannot list repository files: "+err.Error())
	}
	for _, file := range files {
		if !strings.HasSuffix(file, ".md") && !strings.HasSuffix(file, ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
		if err != nil {
			failures = append(failures, "cannot read "+file+": "+err.Error())
			continue
		}
		if strings.HasSuffix(file, ".md") {
			if issue := DocumentationLanguageIssue(file, string(data)); issue != "" {
				failures = append(failures, issue)
			}
			continue
		}
		var value any
		if err := json.Unmarshal(data, &value); err != nil {
			failures = append(failures, "invalid JSON: "+file+": "+err.Error())
		}
	}
	return append(failures, checkSkills(root)...)
}

// checkSkills checks the repository Skills under .agents/skills.
func checkSkills(root string) []string {
	var failures []string
	skillRoot := filepath.Join(root, ".agents", "skills")
	entries, err := os.ReadDir(skillRoot)
	if err != nil {
		return []string{"cannot read .agents/skills: " + err.Error()}
	}
	var installed []string
	for _, entry := range entries {
		if entry.IsDir() {
			installed = append(installed, entry.Name())
		}
	}
	slices.Sort(installed)
	expected := slices.Sorted(slices.Values(RepositorySkills))
	if !slices.Equal(installed, expected) {
		failures = append(failures, "repository Skills differ from the expected set: "+strings.Join(installed, ", "))
	}
	for _, name := range RepositorySkills {
		data, err := os.ReadFile(filepath.Join(skillRoot, name, "SKILL.md"))
		if err != nil {
			failures = append(failures, "missing repository Skill: "+name)
			continue
		}
		content := string(data)
		if !strings.HasPrefix(content, "---\n") {
			failures = append(failures, name+" frontmatter is missing")
		}
		if !strings.Contains(content, "\nname: "+name+"\n") {
			failures = append(failures, name+" frontmatter name is invalid")
		}
		if !regexp.MustCompile(`\ndescription: ` + jsDot + `+\n`).MatchString(content) {
			failures = append(failures, name+" frontmatter description is missing")
		}
	}
	return failures
}
