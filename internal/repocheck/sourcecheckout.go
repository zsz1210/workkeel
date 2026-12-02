package repocheck

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// privateRoots are directory and file names (compared in lower case) that
// hold local private state wherever they appear in a checkout.
var privateRoots = map[string]bool{
	".ai-org": true, ".codex": true, ".workkeel-private": true, ".workkeel-tmp": true, ".git": true,
	"node_modules": true, "output": true, "coverage": true, "private": true, "backups": true,
	"workkeel.md": true, "workkeel.lock": true, "workkeelw.mjs": true,
	"temple.md": true, "temple.lock": true, "templew.mjs": true,
}

// privateFiles matches base names of private files.
var privateFiles = regexp.MustCompile(`(?i)^(?:\.env(?:\.` + jsDot + `*)?|\.npmrc|id_rsa|id_ed25519|credentials(?:\.` + jsDot + `*)?|` + jsDot + `*\.(?:log|jsonl|bundle|tgz|zip))$`)

// SourceCheckoutReport is the result of CheckSourceCheckout; it has the shape
// the former Node script printed.
type SourceCheckoutReport struct {
	SchemaVersion string    `json:"schema_version"`
	Passed        bool      `json:"passed"`
	Failures      []Failure `json:"failures"`
	Limitations   []string  `json:"limitations"`
}

// CheckSourceCheckout walks the checkout at root by name only: it never reads
// a private file's contents and never follows a symlink. Every symlink fails,
// and every entry with a private name (or under one) fails unless the
// allowlist names it (a file) or a file under it (a directory). The root .git
// and node_modules directories are skipped. An error means the check could
// not run.
func CheckSourceCheckout(root string) (*SourceCheckoutReport, error) {
	allowed, err := ReadAllowlist(root)
	if err != nil {
		return nil, err
	}
	publicDirectories := map[string]bool{}
	for file := range allowed {
		for parent := path.Dir(file); parent != "."; parent = path.Dir(parent) {
			publicDirectories[parent] = true
		}
	}
	failures := []Failure{}
	entriesRead := 0
	var walk func(directory string, insidePrivate bool, depth int) error
	walk = func(directory string, insidePrivate bool, depth int) error {
		if depth > 64 {
			return errors.New("checkout directory depth exceeds inspection limit")
		}
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(directory)))
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			relative := name
			if directory != "" {
				relative = directory + "/" + name
			}
			// Git metadata and installed root dependencies are not publication inputs.
			if directory == "" && (name == ".git" || name == "node_modules") {
				continue
			}
			entriesRead++
			if entriesRead > 100000 {
				return errors.New("checkout entry count exceeds inspection limit")
			}
			if entry.Type()&os.ModeSymlink != 0 {
				failures = append(failures, Failure{Path: relative, Rule: "symlink-in-public-checkout"})
				continue
			}
			private := insidePrivate || privateRoots[strings.ToLower(name)] || privateFiles.MatchString(name)
			reviewed := allowed[relative]
			if entry.IsDir() {
				reviewed = publicDirectories[relative]
			}
			if private && !reviewed {
				failures = append(failures, Failure{Path: relative, Rule: "private-state-in-public-checkout"})
				continue
			}
			if entry.IsDir() {
				if err := walk(relative, private, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk("", false, 0); err != nil {
		return nil, err
	}
	sort.SliceStable(failures, func(i, j int) bool { return failures[i].Path < failures[j].Path })
	return &SourceCheckoutReport{SchemaVersion: "workkeel.source-checkout-check/v1", Passed: len(failures) == 0, Failures: failures,
		Limitations: []string{"Known private path names and symlinks outside Git metadata and root dependencies; review content and outgoing Git history separately."}}, nil
}
