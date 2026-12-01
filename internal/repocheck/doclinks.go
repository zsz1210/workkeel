package repocheck

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// MarkdownLine is one line of a Markdown source, classified by MarkdownLines.
// Text is the line as written (for fenced code: without quote markers and
// leading indentation); Inner is the line without its quote markers and
// leading indentation; Code marks fenced code; Fence marks a fence line.
type MarkdownLine struct {
	Text  string
	Inner string
	Code  bool
	Fence bool
}

var (
	linePrefix     = regexp.MustCompile(`^((?:[ \t]*>)*)([ \t]*)`)
	fenceClose     = regexp.MustCompile("^(`{3,}|~{3,})[" + jsSpace + "]*$")
	fenceOpen      = regexp.MustCompile("^((?:[-*+]|\\d+[.)])[ \\t]+)?(`{3,}|~{3,})(" + jsDot + "*)$")
	listItem       = regexp.MustCompile(`^((?:[-*+]|\d+[.)])[ \t]+)`)
	inlineCode     = regexp.MustCompile("`[^`\n]*`")
	localLink      = regexp.MustCompile(`!?\[[^\]]*\]\((<[^>]+>|[^)` + jsSpace + `]+)(?:[` + jsSpace + `]+["'][^"']*["'])?\)`)
	fragmentLink   = regexp.MustCompile(`!?\[[^\]]*\]\((<#[^>]*>|#[^)` + jsSpace + `]*)(?:[` + jsSpace + `]+["'][^"']*["'])?\)`)
	externalLink   = regexp.MustCompile(`(?i)^(?:[a-z][a-z0-9+.-]*:|#)`)
	htmlTag        = regexp.MustCompile(`<[^>]+>`)
	inlineLink     = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	slugDrop       = regexp.MustCompile(`[^\p{L}\p{M}\p{N}\p{Pc} -]`)
	quoteMarkers   = regexp.MustCompile(`^(?:[ \t]*>)+ ?`)
	htmlAnchor     = regexp.MustCompile(`(?i)<[a-z][^>]*[` + jsSpace + `](?:id|name)=["']([^"']+)["']`)
	atxHeading     = regexp.MustCompile(`^ {0,3}#{1,6}(?:[` + jsSpace + `]+(` + jsDot + `*?))?(?:[` + jsSpace + `]+#+)?[` + jsSpace + `]*$`)
	setextLine     = regexp.MustCompile(`^ {0,3}(?:=+|-+)[` + jsSpace + `]*$`)
	notSetextStart = regexp.MustCompile(`^ {0,3}(?:[-*+>|]|\d+[.)][` + jsSpace + `])`)
)

// jsTrim is JavaScript's String.prototype.trim.
func jsTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		return strings.ContainsRune("\t\n\v\f\r \u00a0\u1680\u2028\u2029\u202f\u205f\u3000\ufeff", r) || r >= 0x2000 && r <= 0x200a
	})
}

// MarkdownLines classifies each line of a Markdown source as prose or fenced
// code. Fences open with ``` or ~~~ and may sit inside block quotes and list
// items. A fence closes on a line with at least as many of the same character
// and nothing else, or when its container ends: a line with fewer quote
// markers, or a nonblank line indented less than a list fence.
func MarkdownLines(markdown string) []MarkdownLine {
	type openFence struct {
		marker        string
		depth, indent int
	}
	var result []MarkdownLine
	var fence *openFence
	listContent := 0
	for _, line := range strings.Split(markdown, "\n") {
		prefix := linePrefix.FindStringSubmatch(line)
		depth := strings.Count(prefix[1], ">")
		indent := len(strings.ReplaceAll(prefix[2], "\t", "    "))
		inner := line[len(prefix[0]):]
		if fence != nil && (depth < fence.depth || fence.indent != 0 && jsTrim(inner) != "" && depth == fence.depth && indent < fence.indent) {
			fence = nil
		}
		if fence != nil {
			if close := fenceClose.FindStringSubmatch(inner); close != nil && close[1][0] == fence.marker[0] && len(close[1]) >= len(fence.marker) {
				fence = nil
				result = append(result, MarkdownLine{Text: line, Inner: inner, Fence: true})
			} else {
				result = append(result, MarkdownLine{Text: inner, Inner: inner, Code: true})
			}
			continue
		}
		if open := fenceOpen.FindStringSubmatch(inner); open != nil && (open[2][0] != '`' || !strings.Contains(open[3], "`")) {
			// A fence in a list item, or indented under one, ends with that item.
			listIndent := 0
			switch {
			case open[1] != "":
				listIndent = indent + len(open[1])
			case listContent != 0 && indent >= listContent:
				listIndent = listContent
			case indent >= 4:
				listIndent = indent
			}
			fence = &openFence{marker: open[2], depth: depth, indent: listIndent}
			result = append(result, MarkdownLine{Text: line, Inner: inner, Fence: true})
			continue
		}
		// Remember the content indent of the current list item; unindented prose ends the list.
		if item := listItem.FindStringSubmatch(inner); item != nil {
			listContent = indent + len(item[1])
		} else if jsTrim(inner) != "" && indent == 0 {
			listContent = 0
		}
		result = append(result, MarkdownLine{Text: line, Inner: inner})
	}
	return result
}

// proseOnly is a Markdown source with fenced code and inline code spans removed.
func proseOnly(markdown string) string {
	lines := MarkdownLines(markdown)
	texts := make([]string, len(lines))
	for i, line := range lines {
		if !line.Code && !line.Fence {
			texts[i] = line.Text
		}
	}
	return inlineCode.ReplaceAllString(strings.Join(texts, "\n"), "")
}

// linkTarget unwraps an angle-bracket link destination.
func linkTarget(raw string) string {
	if strings.HasPrefix(raw, "<") {
		return raw[1 : len(raw)-1]
	}
	return raw
}

// ExtractLocalLinks returns the link and image destinations outside code that
// are not external (no URL scheme) and not same-file fragments.
func ExtractLocalLinks(markdown string) []string {
	var targets []string
	for _, match := range localLink.FindAllStringSubmatch(proseOnly(markdown), -1) {
		if raw := linkTarget(match[1]); !externalLink.MatchString(raw) {
			targets = append(targets, raw)
		}
	}
	return targets
}

// ExtractFragmentLinks returns same-file fragment links such as
// [Section](#section), outside code.
func ExtractFragmentLinks(markdown string) []string {
	var targets []string
	for _, match := range fragmentLink.FindAllStringSubmatch(proseOnly(markdown), -1) {
		targets = append(targets, linkTarget(match[1]))
	}
	return targets
}

// HeadingSlug is the heading anchor GitHub generates for one heading's text:
// HTML tags removed, links replaced by their text, lower case, punctuation
// dropped, spaces turned into hyphens, letters of every script kept.
func HeadingSlug(text string) string {
	text = htmlTag.ReplaceAllString(text, "")
	text = inlineLink.ReplaceAllString(text, "${1}")
	text = strings.ToLower(jsTrim(text))
	return strings.ReplaceAll(slugDrop.ReplaceAllString(text, ""), " ", "-")
}

// MarkdownAnchors returns every anchor a Markdown file defines: heading slugs
// (numbered when repeated, as GitHub does), including headings inside block
// quotes, and HTML id or name attributes.
func MarkdownAnchors(markdown string) map[string]bool {
	anchors, counts := map[string]bool{}, map[string]int{}
	classified := MarkdownLines(markdown)
	lines := make([]string, len(classified))
	for i, line := range classified {
		if !line.Code && !line.Fence {
			lines[i] = quoteMarkers.ReplaceAllString(line.Text, "")
		}
	}
	add := func(slug string) {
		count := counts[slug]
		counts[slug] = count + 1
		if count != 0 {
			slug += "-" + strconv.Itoa(count)
		}
		anchors[slug] = true
	}
	for i, line := range lines {
		if classified[i].Code || classified[i].Fence {
			continue
		}
		for _, match := range htmlAnchor.FindAllStringSubmatch(line, -1) {
			anchors[match[1]] = true
		}
		if atx := atxHeading.FindStringSubmatch(line); atx != nil {
			add(HeadingSlug(atx[1]))
			continue
		}
		// A setext heading: one line of text underlined with = or -.
		next := ""
		if i+1 < len(lines) {
			next = lines[i+1]
		}
		if setextLine.MatchString(next) && jsTrim(line) != "" && !notSetextStart.MatchString(line) && !strings.HasPrefix(line, "    ") {
			add(HeadingSlug(line))
		}
	}
	return anchors
}

// ResolveLocalLink returns the file a local link in sourceFile points to, or
// "" for a link without a path (a fragment or query only). The path is
// percent-decoded; ok is false when the decoding fails.
func ResolveLocalLink(sourceFile, target string) (resolved string, ok bool) {
	withoutFragment, _, _ := strings.Cut(target, "#")
	withoutFragment, _, _ = strings.Cut(withoutFragment, "?")
	if withoutFragment == "" {
		return "", true
	}
	decoded, err := url.PathUnescape(withoutFragment)
	if err != nil {
		return "", false
	}
	decoded = filepath.FromSlash(decoded)
	if filepath.IsAbs(decoded) {
		return filepath.Clean(decoded), true
	}
	base, err := filepath.Abs(filepath.Dir(sourceFile))
	if err != nil {
		return "", false
	}
	return filepath.Join(base, decoded), true
}

// LinkFragment returns the decoded fragment of a link and true, or false when
// it has none. An empty fragment ("#") names the top of the page and counts
// as none. A fragment that does not decode is returned as written.
func LinkFragment(target string) (string, bool) {
	index := strings.IndexByte(target, '#')
	if index < 0 || index == len(target)-1 {
		return "", false
	}
	raw := target[index+1:]
	if decoded, err := url.PathUnescape(raw); err == nil {
		return decoded, true
	}
	return raw, true
}

// walkFiles returns the regular files under root as slash-separated relative
// paths, in name order per directory. Symlinks are not followed or listed;
// the root .git and node_modules directories are skipped.
func walkFiles(root string) ([]string, error) {
	var files []string
	var visit func(relative string) error
	visit = func(relative string) error {
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(relative)))
		if err != nil {
			return err
		}
		for _, entry := range entries {
			child := entry.Name()
			if relative != "" {
				child = relative + "/" + child
			}
			switch {
			case entry.IsDir():
				if relative == "" && (entry.Name() == ".git" || entry.Name() == "node_modules") {
					continue
				}
				if err := visit(child); err != nil {
					return err
				}
			case entry.Type().IsRegular():
				files = append(files, child)
			}
		}
		return nil
	}
	if err := visit(""); err != nil {
		return nil, err
	}
	return files, nil
}

// FindBrokenLinks checks every Markdown file under root that Git does not
// ignore (see repositoryFiles): each local link must name an existing path,
// and a fragment on a link to a Markdown file (or a same-file fragment link)
// must name an anchor that file defines. It returns one "file -> target" line
// per broken link, with " (no such heading anchor)" for a missing anchor.
func FindBrokenLinks(root string) ([]string, error) {
	var candidates []string
	all, err := repositoryFiles(root)
	if err != nil {
		return nil, err
	}
	for _, file := range all {
		if strings.HasSuffix(file, ".md") {
			candidates = append(candidates, file)
		}
	}
	anchorCache := map[string]map[string]bool{}
	anchorsOf := func(file string) map[string]bool {
		if anchors, ok := anchorCache[file]; ok {
			return anchors
		}
		data, err := os.ReadFile(file)
		anchors := map[string]bool{}
		if err == nil {
			anchors = MarkdownAnchors(string(data))
		}
		anchorCache[file] = anchors
		return anchors
	}
	failures := []string{}
	for _, relativeFile := range candidates {
		sourceFile := filepath.Join(root, filepath.FromSlash(relativeFile))
		data, err := os.ReadFile(sourceFile)
		if err != nil {
			return nil, err
		}
		content := string(data)
		for _, target := range ExtractLocalLinks(content) {
			resolved, ok := ResolveLocalLink(sourceFile, target)
			if !ok {
				failures = append(failures, relativeFile+" -> "+target+" (invalid percent-encoding)")
				continue
			}
			if resolved == "" {
				continue
			}
			if _, err := os.Stat(resolved); err != nil {
				failures = append(failures, relativeFile+" -> "+target)
				continue
			}
			if fragment, ok := LinkFragment(target); ok && strings.HasSuffix(resolved, ".md") && !anchorsOf(resolved)[fragment] {
				failures = append(failures, relativeFile+" -> "+target+" (no such heading anchor)")
			}
		}
		for _, target := range ExtractFragmentLinks(content) {
			if fragment, ok := LinkFragment(target); ok && !anchorsOf(sourceFile)[fragment] {
				failures = append(failures, relativeFile+" -> "+target+" (no such heading anchor)")
			}
		}
	}
	return failures, nil
}
