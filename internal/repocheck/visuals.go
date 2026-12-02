package repocheck

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Diagrams are the committed explanatory SVG diagrams under docs/assets. Their
// generator (formerly scripts/generate-workkeel-diagrams.mjs) lives outside
// this repository.
var Diagrams = []string{
	"workkeel-workflow.svg", "workkeel-workflow-mobile.svg",
	"workkeel-architecture.svg", "workkeel-architecture-mobile.svg",
	"workkeel-core-optional.svg",
}

var (
	pictureElement   = regexp.MustCompile(`(?s)<picture\b[^>]*>(.*?)</picture>`)
	pictureMedia     = regexp.MustCompile(`media="\(max-width: 640px\)"`)
	imageAlt         = regexp.MustCompile(`<img\b[^>]*\balt="[^"]+"`)
	svgViewBox       = regexp.MustCompile(`<svg\b[^>]*viewBox=`)
	coreOptionalLink = regexp.MustCompile(`!\[[^\]]+\]\(\.\./assets/workkeel-core-optional\.svg\)`)
	svgActive        = regexp.MustCompile(`(?i)<script\b|<foreignObject\b|(?:href|src)[` + jsSpace + `]*=[` + jsSpace + `]*["'](?:[^#]|$)`)
	flowNetwork      = regexp.MustCompile(`\b(?:fetch|XMLHttpRequest|WebSocket|EventSource)[` + jsSpace + `]*\(|<script[^>]+src=`)
	flowRemoved      = regexp.MustCompile(`(?i)graph|Luna|\bSol\b|awaiting-approval|checkpoint|run-state`)
	flowChinese      = regexp.MustCompile(`data-zh="[^"]*[\x{4e00}-\x{9fff}]`)
)

// CheckVisuals checks the documentation figures under root and returns one
// message per failure: each README shows the workflow diagram in a <picture>
// with the narrow-screen variant for widths up to 640px and alt text; the
// workflow SVGs have a viewBox; the architecture page shows the core and
// optional parts diagram; each committed diagram has a title and a
// description and no script, foreignObject or external reference; and the
// offline flow explorer allows no network access and simulates the current
// native task lifecycle (states, scenarios, commands, nodes), not the graph
// runner removed in 2.0.0, with Chinese labels, reduced-motion support and a
// polite live region.
func CheckVisuals(root string) []string {
	failures := []string{}
	read := func(relative string) string {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relative)))
		if err != nil {
			failures = append(failures, "cannot read "+relative+": "+err.Error())
		}
		return string(data)
	}
	check := func(ok bool, message string) {
		if !ok {
			failures = append(failures, message)
		}
	}
	const desktop, mobile = "docs/assets/workkeel-workflow.svg", "docs/assets/workkeel-workflow-mobile.svg"
	for _, file := range []string{"README.md", "README.zh-TW.md", "README.ja.md"} {
		markdown := read(file)
		picture, found := "", false
		for _, match := range pictureElement.FindAllStringSubmatch(markdown, -1) {
			if strings.Contains(match[1], `src="`+desktop+`"`) {
				picture, found = match[1], true
				break
			}
		}
		if !found {
			failures = append(failures, file+" must display the workflow, not just ship an unused asset")
			continue
		}
		check(strings.Contains(picture, `srcset="`+mobile+`"`), file+": narrow-screen workflow")
		check(pictureMedia.MatchString(picture), file+`: the workflow picture needs media="(max-width: 640px)"`)
		check(imageAlt.MatchString(picture), file+": the workflow image needs alt text")
	}
	for _, asset := range []string{desktop, mobile} {
		check(svgViewBox.MatchString(read(asset)), "unusable "+asset+": no <svg viewBox>")
	}
	check(coreOptionalLink.MatchString(read("docs/concepts/architecture.md")), "docs/concepts/architecture.md must show ../assets/workkeel-core-optional.svg")
	for _, name := range Diagrams {
		svg := read("docs/assets/" + name)
		check(strings.Contains(svg, `<title id="title">`), name+`: missing <title id="title">`)
		check(strings.Contains(svg, `<desc id="desc">`), name+`: missing <desc id="desc">`)
		check(!svgActive.MatchString(svg), name+": script, foreignObject or external reference")
	}
	return append(failures, checkFlowExplorer(read("docs/assets/workkeel-flow.html"))...)
}

// checkFlowExplorer checks the offline flow explorer page.
func checkFlowExplorer(html string) []string {
	var failures []string
	check := func(ok bool, message string) {
		if !ok {
			failures = append(failures, "docs/assets/workkeel-flow.html: "+message)
		}
	}
	check(strings.Contains(html, "connect-src 'none'"), "must declare connect-src 'none'")
	check(!flowNetwork.MatchString(html), "must not use the network or external scripts")
	for _, state := range []string{"intake", "build", "test", "release_gate", "done"} {
		check(strings.Contains(html, `data-state="`+state+`"`), "missing state "+state)
	}
	for _, scenario := range []string{"native", "rework", "cancelled"} {
		check(strings.Contains(html, `<option value="`+scenario+`"`), "missing scenario "+scenario)
	}
	for _, command := range []string{"task new", "task claim", "task handoff", "task review", "task rework", "task close", "task cancel"} {
		check(strings.Contains(html, "'"+command+"'"), "missing command "+command)
	}
	for _, node := range []string{"claim", "work", "handoff"} {
		check(strings.Contains(html, `data-node="`+node+`"`), "missing node "+node)
	}
	// The graph runner was removed in 2.0.0 and must not be presented as current behavior.
	check(!flowRemoved.MatchString(html), "presents the removed graph runner")
	check(flowChinese.MatchString(html), "needs Chinese data-zh labels")
	check(strings.Contains(html, "prefers-reduced-motion"), "must honor prefers-reduced-motion")
	check(strings.Contains(html, `aria-live="polite"`), `needs an aria-live="polite" region`)
	return failures
}
