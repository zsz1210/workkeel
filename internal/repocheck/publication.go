// Package repocheck holds the repository checks that guard what this
// repository publishes and the documentation it ships: the public-file
// allowlist and content scan (working tree, Git index and outgoing history),
// the source-checkout scan for local private state, documentation links,
// and the repository policy (version, documentation language, repository
// Skills, JSON files, README figures). They replace the former Node scripts
// scripts/check-publication.mjs, scripts/check-source-checkout.mjs,
// scripts/check-doc-links.mjs and scripts/check-repo.mjs.
package repocheck

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ManifestPath is the public-file allowlist, relative to the repository root.
const ManifestPath = "public-files.json"

// jsSpace is the set of characters JavaScript's \s matches, for use inside a
// character class; Go's \s matches only ASCII whitespace.
const jsSpace = `\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

// jsDot is JavaScript's "." without the s flag: any character except a line
// terminator.
const jsDot = `[^\n\r\x{2028}\x{2029}]`

// localSetupFiles are the files Workkeel's init writes into a project root.
// They are local setup, never published at the repository root; the rule
// matches whole root paths only, so test fixtures with the same base name in
// a subdirectory stay publishable.
var localSetupFiles = map[string]bool{"WORKKEEL.md": true, "workkeelw.mjs": true}

var (
	forbiddenRoots = regexp.MustCompile(`^(?:\.ai-org|\.codex|\.workkeel-private|node_modules|output|coverage|private|backups)(?:/|$)|^(?:TEMPLE\.md|temple\.lock|templew\.mjs|workkeel\.lock)$|^docs/(?:validation|planning|pilots|research|policies)(?:/|$)`)
	forbiddenNames = regexp.MustCompile(`(?i)(?:^|/)(?:\.env(?:\.` + jsDot + `*)?|\.npmrc|id_rsa|id_ed25519|credentials(?:\.` + jsDot + `*)?|[^/]*\.jsonl|[^/]*\.log|[^/]*\.bundle|[^/]*\.tgz|[^/]*\.zip)$`)
	unsafePathChar = regexp.MustCompile(`[\\\x00-\x1f\x7f*?\[\]{}:]`)
	fullHash       = regexp.MustCompile(`^[a-f0-9]{40}$`)
	objectID       = regexp.MustCompile(`^(?:[a-f0-9]{40}|[a-f0-9]{64})$`)
	allowedEmail   = regexp.MustCompile(`(?i)@users\.noreply\.github\.com$|^noreply@github\.com$|\.invalid$`)
	stageEntry     = regexp.MustCompile(`^(\d+) ([a-f0-9]+) (\d+)\t([\s\S]+)$`)
	treeEntry      = regexp.MustCompile(`^(\d+) (\w+) ([a-f0-9]+)\t([\s\S]+)$`)
)

// contentRule is one private-content pattern: a label and a test over the
// file's text.
type contentRule struct {
	label string
	match func(text string) bool
}

// privateContent lists the content patterns in report order.
var privateContent = []contentRule{
	{"private-key", regexp.MustCompile(`-----BEGIN (?:RSA |EC |OPENSSH |DSA )?PRIVATE KEY-----`).MatchString},
	{"github-token", regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{50,})\b`).MatchString},
	{"provider-token", regexp.MustCompile(`\bsk-(?:proj-|svcacct-)?[A-Za-z0-9_-]{40,}\b`).MatchString},
	{"npm-token", regexp.MustCompile(`\bnpm_[A-Za-z0-9]{30,}\b`).MatchString},
	{"personal-home", hasPersonalHome},
	{"private-network-host", hasPrivateNetworkHost},
}

// placeholderUsers are the home-directory names that documentation may show.
var placeholderUsers = []string{"example", "user", "alice", "bob", "fixture", "tester", "runner"}

// isWordByte reports whether b is an ASCII word character, as \b sees it.
func isWordByte(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// homeSegmentStop matches a character that ends a home-directory segment: a
// slash, JavaScript whitespace or a quote.
var homeSegmentStop = regexp.MustCompile(`[/` + jsSpace + `"'` + "`" + `]`)

// hasPersonalHome is the former expression
// /\/(?:Users|home)\/(?!example(?:\/|\b)|user...|runner(?:\/|\b))[^/\s"'`]+\//
// written without a lookahead: "/Users/" or "/home/", then a segment that is
// not a placeholder name, then a slash.
func hasPersonalHome(text string) bool {
	for _, prefix := range []string{"/Users/", "/home/"} {
		for start := 0; ; {
			i := strings.Index(text[start:], prefix)
			if i < 0 {
				break
			}
			rest := text[start+i+len(prefix):]
			start += i + 1
			if placeholderHome(rest) {
				continue
			}
			end := homeSegmentStop.FindStringIndex(rest)
			if end != nil && end[0] > 0 && rest[end[0]] == '/' {
				return true
			}
		}
	}
	return false
}

// placeholderHome reports whether rest starts with a placeholder user name
// followed by a slash or a word boundary.
func placeholderHome(rest string) bool {
	for _, name := range placeholderUsers {
		if strings.HasPrefix(rest, name) && (len(rest) == len(name) || rest[len(name)] == '/' || !isWordByte(rest[len(name)])) {
			return true
		}
	}
	return false
}

// hasPrivateNetworkHost is the former expression
// /\b192\.168\.(?!0\.0\b)\d{1,3}\.\d{1,3}\b/ written without a lookahead.
func hasPrivateNetworkHost(text string) bool {
	const prefix = "192.168."
	boundaryAt := func(s string, i int) bool { return i >= len(s) || !isWordByte(s[i]) }
	digits := func(s string) int {
		n := 0
		for n < len(s) && s[n] >= '0' && s[n] <= '9' {
			n++
		}
		return n
	}
	for start := 0; ; {
		i := strings.Index(text[start:], prefix)
		if i < 0 {
			return false
		}
		at := start + i
		start = at + 1
		if at > 0 && isWordByte(text[at-1]) {
			continue
		}
		rest := text[at+len(prefix):]
		if strings.HasPrefix(rest, "0.0") && boundaryAt(rest, 3) {
			continue
		}
		for first := 1; first <= min(3, digits(rest)); first++ {
			if first >= len(rest) || rest[first] != '.' {
				continue
			}
			tail := rest[first+1:]
			for second := 1; second <= min(3, digits(tail)); second++ {
				if boundaryAt(tail, second) {
					return true
				}
			}
		}
	}
}

// HistoricalTrailerCommits are the 38 commits of 2026-10-18 to 2026-10-20
// (7bcf9701..29d755e2, all on main) that predate the commit-trailer rule and
// keep their Co-Authored-By trailer. The list is frozen: it exempts those
// exact commits from that one rule and nothing else. Callers get a copy.
func HistoricalTrailerCommits() []string { return slices.Clone(historicalTrailerCommits) }

var historicalTrailerCommits = []string{
	"7bcf970101d4043ecab661887c555321b4eb1921", "d0153b7d703d8c38cc549961c8de3bfbcb03c95f",
	"79ef6b00ab4679ae6d1a1f4f556c409cb8830052", "a3222bb1e8fa60df41b4dfa54b0542aaed737888",
	"95739cecf80687accd92e74fdf2f73db628c43a3", "404f832cfe451a216602f83525f210094ec11148",
	"8359fdcfc7c75ef01b9eb4ea34e44a003e458026", "a41e00c589f7f4bb3554162c9fe0a2659d3a6078",
	"28492446441a1f70117a12ece062688b939f3865", "a29a8d42d42fc417600879c75e38ae274b6a0c0d",
	"c1255855db0bc1e6914a067da5d0794392740ed0", "2d8d38a8812c829e7f8f4ff26f21e1cae0da2703",
	"bd0865ebe74736f17c1d8532ec9d8c9f461c068f", "369f8ac76c2b5746bbf000efd9ca096a823d113a",
	"a96562322f3c468c33b9b508fe9251a45e1d2624", "acf6dff5be4ec8e8c13bf2f1651a5652ea9ca956",
	"7ee4e1ced0fd8a84a36fc604dcf33f52f7f00d26", "733d096fdbd3f99e2610750b24f9d18915228f08",
	"7dd1689c6f0acc9abeb08f17275d0cf2a5d2af80", "db27a8f39bc82c735f49b360f7e0b514b4c60d99",
	"fefe2ea69ef588b902c8e8865aab0131967d15cd", "2ca732775bd3140b4ffdac7121a6a70ec4cfd9b5",
	"7ea10212ae0fe94eb0b7af223b9b67d2f2785327", "140e25a551090d54641bdc85c2cde149f5bb41b6",
	"7b0ef3ba97b4a498e19905e099dd624451c57def", "83359cf6ced246eed9012ce0ab359f2311202c14",
	"6f45a5a2b4ac96fecda08c2d37c463e615ebabda", "54583def0219f4bfc8b3627f324c6b5d351fbe7a",
	"a5c3436cf4363ebb8492836bd96c6e99693588fc", "5119e78c8fa7e0745311b5fc60156503b56a5ebf",
	"97fdb1b6e9ee49d6ad89b726fe8e43aa77fd95b7", "d3e42501f417ab51e3eb49aebe43809110d48bed",
	"04fe076ed2a7d45a604be32640ea6dec1fee05df", "e81e58a3e9860efe78ee59fad4734e10383a6a5a",
	"7b5287dd20ef73ab425cdaa1c9ce5e74460ffa2b", "70e14691a5712662c7f8fd7d86028a942b289a2b",
	"dc7c5a55d855ab5ab1dafa89e05549f1adb617da", "29d755e24dd45d51736947e843505f2e6e438b01",
}

// forbiddenTrailers are the commit-message trailers no new commit may carry,
// in report order. The messages are matched after every JavaScript line
// terminator became "\n", so ^ starts a line where the former JavaScript
// multiline expressions started one.
var forbiddenTrailers = []struct {
	name       string
	expression *regexp.Regexp
}{
	{"Co-Authored-By", regexp.MustCompile(`(?im)^[ \t]*co-authored-by[ \t]*:`)},
	{"Generated with", regexp.MustCompile(`(?im)^[` + strings.Replace(jsSpace, `\n`, "", 1) + `]*(?:[^\w` + jsSpace + `]+[` + strings.Replace(jsSpace, `\n`, "", 1) + `]*)?generated with\b`)},
}

// lineTerminators turns JavaScript's other line terminators into "\n".
var lineTerminators = strings.NewReplacer("\r", "\n", "\u2028", "\n", "\u2029", "\n")

// Failure is one finding of the publication or source-checkout check. Path
// findings carry Path; history findings carry Commit and either Field (the
// identity that is not allowed) or Trailer. Secret values are never included.
type Failure struct {
	Path    string `json:"path,omitempty"`
	Commit  string `json:"commit,omitempty"`
	Field   string `json:"field,omitempty"`
	Trailer string `json:"trailer,omitempty"`
	Rule    string `json:"rule"`
}

// CommitTrailerFailures returns the history failures for one commit message;
// only the frozen historical commits keep their Co-Authored-By trailer.
func CommitTrailerFailures(commit, message string) []Failure {
	exempt := slices.Contains(historicalTrailerCommits, commit)
	normalized := lineTerminators.Replace(message)
	var failures []Failure
	for _, trailer := range forbiddenTrailers {
		if trailer.expression.MatchString(normalized) && (trailer.name != "Co-Authored-By" || !exempt) {
			failures = append(failures, Failure{Commit: commit, Trailer: trailer.name, Rule: "commit-trailer"})
		}
	}
	return failures
}

// readManifest parses public-files.json into its top-level members.
func readManifest(root string) (map[string]json.RawMessage, error) {
	data, err := os.ReadFile(filepath.Join(root, ManifestPath))
	if err != nil {
		return nil, err
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(data, &document); err != nil || document == nil {
		return nil, errors.New("invalid public-file manifest")
	}
	return document, nil
}

// privatePath reports whether a repository path is local setup state or under
// a forbidden root or name.
func privatePath(file string) bool {
	return localSetupFiles[file] || forbiddenRoots.MatchString(file) || forbiddenNames.MatchString(file)
}

// ReadAllowlist reads and validates public-files.json under root and returns
// its file set. The manifest must have schema workkeel.public-files/v1 and
// 1 to 10000 unique relative paths without empty, "." or ".." segments,
// backslashes, control characters or glob characters; no path may be private
// (see privatePath); the manifest must list itself; and its
// history_only_files and historical_identities must be valid.
func ReadAllowlist(root string) (map[string]bool, error) {
	allowed, _, err := readAllowlists(root)
	return allowed, err
}

// readAllowlists reads and validates public-files.json under root (see
// ReadAllowlist) and returns its file set and its history_only_files set.
func readAllowlists(root string) (map[string]bool, map[string]bool, error) {
	document, err := readManifest(root)
	if err != nil {
		return nil, nil, err
	}
	var schema string
	var files []json.RawMessage
	if json.Unmarshal(document["schema_version"], &schema) != nil || schema != "workkeel.public-files/v1" ||
		json.Unmarshal(document["files"], &files) != nil || files == nil || len(files) == 0 || len(files) > 10000 {
		return nil, nil, errors.New("invalid public-file manifest")
	}
	result := map[string]bool{}
	for _, raw := range files {
		var file string
		if json.Unmarshal(raw, &file) != nil || !validManifestPath(file) || result[file] || privatePath(file) {
			return nil, nil, errors.New("invalid or private path in public-file manifest")
		}
		result[file] = true
	}
	if !result[ManifestPath] {
		return nil, nil, errors.New("manifest must declare itself")
	}
	historyOnly, err := historyOnlyFiles(document, result)
	if err != nil {
		return nil, nil, err
	}
	if _, err := identityExceptions(document); err != nil {
		return nil, nil, err
	}
	return result, historyOnly, nil
}

// historyOnlyFiles returns the history_only_files paths: files that older
// commits contain but the current source no longer has. A missing member
// means none. Each entry must be a unique plain relative path that is not
// private and not also in files; at most 10000.
func historyOnlyFiles(document map[string]json.RawMessage, files map[string]bool) (map[string]bool, error) {
	result := map[string]bool{}
	raw, present := document["history_only_files"]
	if !present {
		return result, nil
	}
	var entries []json.RawMessage
	if json.Unmarshal(raw, &entries) != nil || entries == nil || len(entries) > 10000 {
		return nil, errors.New("invalid history-only files in public-file manifest")
	}
	for _, entry := range entries {
		var file string
		if json.Unmarshal(entry, &file) != nil || !validManifestPath(file) || result[file] || files[file] || privatePath(file) {
			return nil, errors.New("invalid, private or current path in history-only files of public-file manifest")
		}
		result[file] = true
	}
	return result, nil
}

// validManifestPath reports whether file is a plain relative path.
func validManifestPath(file string) bool {
	if file == "" || strings.HasPrefix(file, "/") || unsafePathChar.MatchString(file) {
		return false
	}
	for _, part := range strings.Split(file, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// identityExceptions returns the commits whose author and committer identity
// the history check does not inspect: at most 16 unique full lowercase
// commit hashes. A missing member means none; any other value is an error.
func identityExceptions(document map[string]json.RawMessage) (map[string]bool, error) {
	result := map[string]bool{}
	raw, present := document["historical_identities"]
	if !present {
		return result, nil
	}
	invalid := errors.New("invalid historical-identity exceptions; use at most 16 unique full lowercase commit hashes")
	var entries []json.RawMessage
	if json.Unmarshal(raw, &entries) != nil || entries == nil || len(entries) > 16 {
		return nil, invalid
	}
	for _, entry := range entries {
		var hash string
		if json.Unmarshal(entry, &hash) != nil || !fullHash.MatchString(hash) || result[hash] {
			return nil, invalid
		}
		result[hash] = true
	}
	return result, nil
}

// historyExceptions returns the historical_files keys (path NUL blob NUL
// mode): at most two exact blobs of the root setup files that older commits
// may contain. A missing or null member means none.
func historyExceptions(document map[string]json.RawMessage) (map[string]bool, error) {
	result := map[string]bool{}
	raw, present := document["historical_files"]
	if !present || string(bytes.TrimSpace(raw)) == "null" {
		return result, nil
	}
	invalid := errors.New("invalid historical-file exceptions")
	var entries []json.RawMessage
	if json.Unmarshal(raw, &entries) != nil || entries == nil || len(entries) > 2 {
		return nil, invalid
	}
	paths := map[string]bool{}
	for _, item := range entries {
		var entry struct {
			Path *string `json:"path"`
			Blob *string `json:"blob"`
			Mode *string `json:"mode"`
		}
		if json.Unmarshal(item, &entry) != nil || entry.Path == nil || entry.Blob == nil || entry.Mode == nil ||
			!localSetupFiles[*entry.Path] || paths[*entry.Path] || *entry.Mode != "100644" || !objectID.MatchString(*entry.Blob) {
			return nil, errors.New("invalid historical-file exception")
		}
		paths[*entry.Path] = true
		result[*entry.Path+"\x00"+*entry.Blob+"\x00"+*entry.Mode] = true
	}
	return result, nil
}

// InspectPublicFile checks one file's path, Git mode and bytes: it must be
// allowlisted and not private, a regular file (100644 or 100755), at most
// 2 MiB, free of NUL bytes and of every private-content pattern.
func InspectPublicFile(file string, data []byte, allowed map[string]bool, mode string) []Failure {
	var rules []string
	if !allowed[file] {
		rules = append(rules, "not-allowlisted")
	}
	if privatePath(file) {
		rules = append(rules, "private-path")
	}
	if mode != "100644" && mode != "100755" {
		rules = append(rules, "non-regular-git-entry")
	}
	if len(data) > 2*1024*1024 {
		rules = append(rules, "file-size-limit")
	}
	if bytes.IndexByte(data, 0) >= 0 {
		rules = append(rules, "binary-content-not-approved")
	}
	text := string(data)
	for _, rule := range privateContent {
		if rule.match(text) {
			rules = append(rules, rule.label)
		}
	}
	failures := make([]Failure, 0, len(rules))
	for _, rule := range rules {
		failures = append(failures, Failure{Path: file, Rule: rule})
	}
	return failures
}

// PublicationReport is the result of CheckPublication; it has the shape the
// former Node script printed.
type PublicationReport struct {
	SchemaVersion string    `json:"schema_version"`
	Mode          string    `json:"mode"`
	Commits       int       `json:"commits"`
	Files         int       `json:"files"`
	Bytes         int       `json:"bytes"`
	Passed        bool      `json:"passed"`
	Failures      []Failure `json:"failures"`
	Limitations   []string  `json:"limitations"`
}

// gitRun runs git -C root with args and returns its standard output.
func gitRun(root string, args ...string) (string, error) {
	command := exec.Command("git", append([]string{"-C", root}, args...)...)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	out, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

// splitNonEmpty splits s on sep and drops empty parts.
func splitNonEmpty(s, sep string) []string {
	var parts []string
	for _, part := range strings.Split(s, sep) {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return parts
}

// blobReader reads blobs through one `git cat-file --batch` process.
type blobReader struct {
	command *exec.Cmd
	stdin   io.WriteCloser
	stdout  *bufio.Reader
}

// newBlobReader starts `git cat-file --batch` in root.
func newBlobReader(root string) (*blobReader, error) {
	command := exec.Command("git", "-C", root, "cat-file", "--batch")
	stdin, err := command.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := command.Start(); err != nil {
		return nil, err
	}
	return &blobReader{command: command, stdin: stdin, stdout: bufio.NewReader(stdout)}, nil
}

// read returns the content of the blob oid.
func (r *blobReader) read(oid string) ([]byte, error) {
	if _, err := io.WriteString(r.stdin, oid+"\n"); err != nil {
		return nil, err
	}
	header, err := r.stdout.ReadString('\n')
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(header)
	if len(fields) != 3 || fields[1] != "blob" {
		return nil, fmt.Errorf("git cat-file: unexpected object %q", strings.TrimSpace(header))
	}
	size, err := strconv.Atoi(fields[2])
	if err != nil {
		return nil, err
	}
	data := make([]byte, size+1)
	if _, err := io.ReadFull(r.stdout, data); err != nil {
		return nil, err
	}
	return data[:size], nil
}

// close stops the cat-file process.
func (r *blobReader) close() {
	_ = r.stdin.Close()
	_ = r.command.Wait()
}

// CheckPublication runs the publication check in root. Mode "working"
// inspects every tracked and untracked, not ignored file of the working tree;
// "staged" inspects the Git index; "history" inspects every commit reachable
// from revisions (full object IDs; none means HEAD, the commit under test, and
// not other local branches or tags): author and committer identities,
// commit-message trailers and every distinct tree entry. A historical_files exception lifts only the allowlist and
// private-path rules, and a history_only_files path lifts only the allowlist
// rule; both apply only in history mode and only in commits that are not
// tips. An error means the check could not run.
func CheckPublication(root, mode string, revisions []string) (*PublicationReport, error) {
	allowed, historyOnly, err := readAllowlists(root)
	if err != nil {
		return nil, err
	}
	document, err := readManifest(root)
	if err != nil {
		return nil, err
	}
	historicalFiles, err := historyExceptions(document)
	if err != nil {
		return nil, err
	}
	report := &PublicationReport{SchemaVersion: "workkeel.publication-check/v1", Mode: mode, Failures: []Failure{},
		Limitations: []string{"An allowlist and pattern check do not establish that arbitrary content is safe. Review newly allowlisted files before publishing.", "Local hooks can be bypassed; use the reviewed publication procedure and repository CI as additional controls."}}
	inspect := func(file string, data []byte, gitMode string, exception historyException) {
		report.Files++
		report.Bytes += len(data)
		for _, failure := range InspectPublicFile(file, data, allowed, gitMode) {
			lifted := exception == historicalBlob && (failure.Rule == "not-allowlisted" || failure.Rule == "private-path") ||
				exception == historyOnlyPath && failure.Rule == "not-allowlisted"
			if !lifted {
				report.Failures = append(report.Failures, failure)
			}
		}
	}
	switch mode {
	case "working":
		err = checkWorking(root, report, inspect)
	case "staged":
		err = checkStaged(root, report, inspect)
	case "history":
		err = checkHistory(root, revisions, document, historicalFiles, historyOnly, report, inspect)
	default:
		err = errors.New("unknown publication check mode")
	}
	if err != nil {
		return nil, err
	}
	report.Passed = len(report.Failures) == 0
	return report, nil
}

// historyException is the history-mode exception that applies to one tree
// entry of a commit that is not a tip.
type historyException int

const (
	// noException: every rule applies.
	noException historyException = iota
	// historicalBlob: the entry is a historical_files blob; the allowlist and
	// private-path rules are lifted.
	historicalBlob
	// historyOnlyPath: the path is in history_only_files; only the allowlist
	// rule is lifted.
	historyOnlyPath
)

// inspector is the per-file callback CheckPublication passes to each mode.
type inspector func(file string, data []byte, gitMode string, exception historyException)

// checkWorking inspects the working-tree files Git would see.
func checkWorking(root string, report *PublicationReport, inspect inspector) error {
	out, err := gitRun(root, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, file := range splitNonEmpty(out, "\x00") {
		if seen[file] {
			continue
		}
		seen[file] = true
		resolved := filepath.Join(root, filepath.FromSlash(file))
		info, err := os.Lstat(resolved)
		if err != nil {
			report.Failures = append(report.Failures, Failure{Path: file, Rule: "missing-working-file"})
			continue
		}
		if !info.Mode().IsRegular() {
			report.Failures = append(report.Failures, Failure{Path: file, Rule: "non-regular-working-entry"})
			continue
		}
		data, err := os.ReadFile(resolved)
		if err != nil {
			return err
		}
		gitMode := "100644"
		if info.Mode().Perm()&0o111 != 0 {
			gitMode = "100755"
		}
		inspect(file, data, gitMode, noException)
	}
	return nil
}

// checkStaged inspects every entry of the Git index.
func checkStaged(root string, report *PublicationReport, inspect inspector) error {
	out, err := gitRun(root, "ls-files", "--stage", "-z")
	if err != nil {
		return err
	}
	blobs, err := newBlobReader(root)
	if err != nil {
		return err
	}
	defer blobs.close()
	for _, entry := range splitNonEmpty(out, "\x00") {
		match := stageEntry.FindStringSubmatch(entry)
		if match == nil {
			return errors.New("malformed Git index")
		}
		gitMode, oid, stage, file := match[1], match[2], match[3], match[4]
		if stage != "0" {
			report.Failures = append(report.Failures, Failure{Path: file, Rule: "unmerged-index"})
			continue
		}
		if gitMode != "100644" && gitMode != "100755" {
			inspect(file, nil, gitMode, noException)
			continue
		}
		data, err := blobs.read(oid)
		if err != nil {
			return err
		}
		inspect(file, data, gitMode, noException)
	}
	return nil
}

// checkHistory inspects the commits reachable from revisions.
func checkHistory(root string, revisions []string, document map[string]json.RawMessage, historicalFiles, historyOnly map[string]bool, report *PublicationReport, inspect inspector) error {
	for _, revision := range revisions {
		if !objectID.MatchString(revision) {
			return errors.New("history revisions must be full Git object IDs")
		}
	}
	starts := revisions
	if len(starts) == 0 {
		starts = []string{"HEAD"}
	}
	out, err := gitRun(root, append([]string{"rev-list", "--no-walk"}, starts...)...)
	if err != nil {
		return err
	}
	tipList := splitNonEmpty(strings.TrimSpace(out), "\n")
	tips := map[string]bool{}
	for _, tip := range tipList {
		tips[tip] = true
	}
	out, err = gitRun(root, append([]string{"rev-list"}, tipList...)...)
	if err != nil {
		return err
	}
	reachable := splitNonEmpty(strings.TrimSpace(out), "\n")
	report.Commits = len(reachable)
	if report.Commits == 0 {
		return errors.New("no committed history to verify")
	}
	identities, err := identityExceptions(document)
	if err != nil {
		return err
	}
	logArgs := func(format string) []string {
		return append(append([]string{"log", "--no-show-signature", "--format=" + format}, tipList...), "--")
	}
	out, err = gitRun(root, logArgs("%H%x00%ae%x00%ce")...)
	if err != nil {
		return err
	}
	for _, line := range splitNonEmpty(strings.TrimSpace(out), "\n") {
		parts := strings.Split(line, "\x00")
		commit := parts[0]
		if identities[commit] {
			continue
		}
		for i, field := range []string{"author", "committer"} {
			email := ""
			if i+1 < len(parts) {
				email = parts[i+1]
			}
			if !allowedEmail.MatchString(email) {
				report.Failures = append(report.Failures, Failure{Commit: commit, Field: field, Rule: "commit-identity"})
			}
		}
	}
	out, err = gitRun(root, logArgs("%H%x00%B%x1e")...)
	if err != nil {
		return err
	}
	for _, record := range strings.Split(out, "\x1e") {
		separator := strings.IndexByte(record, 0)
		if separator < 0 {
			continue
		}
		report.Failures = append(report.Failures, CommitTrailerFailures(strings.TrimSpace(record[:separator]), record[separator+1:])...)
	}
	blobs, err := newBlobReader(root)
	if err != nil {
		return err
	}
	defer blobs.close()
	seen := map[string]bool{}
	for _, commit := range reachable {
		out, err := gitRun(root, "ls-tree", "-r", "-z", commit)
		if err != nil {
			return err
		}
		for _, entry := range splitNonEmpty(out, "\x00") {
			match := treeEntry.FindStringSubmatch(entry)
			if match == nil {
				return errors.New("malformed Git tree")
			}
			gitMode, kind, oid, file := match[1], match[2], match[3], match[4]
			key := file + "\x00" + oid + "\x00" + gitMode
			exception := noException
			if !tips[commit] && historicalFiles[key] {
				exception = historicalBlob
			} else if !tips[commit] && historyOnly[file] {
				exception = historyOnlyPath
			}
			seenKey := key + "\x00" + strconv.Itoa(int(exception))
			if seen[seenKey] {
				continue
			}
			seen[seenKey] = true
			if kind != "blob" || gitMode != "100644" && gitMode != "100755" {
				inspect(file, nil, gitMode, noException)
				continue
			}
			data, err := blobs.read(oid)
			if err != nil {
				return err
			}
			inspect(file, data, gitMode, exception)
		}
	}
	return nil
}
