package native

import (
	"slices"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// risk_paths glob matching. Node compiles each pattern with picomatch 4.0.7 and
// the options { dot: true, windows: false } (matchers in the Workkeel 2.x
// module workkeel-risk). Workkeel 3 matches only this grammar natively:
//
//	pattern      = segment *( "/" segment )
//	segment      = "**" / 1*( literal / "*" / "?" / alternatives )
//	alternatives = "{" alternative 1*( "," alternative ) "}"
//	alternative  = 1*( literal / "*" / "?" )   ; no "/", no "**", no ".."
//	literal      = any character except * ? { } , [ ] ( ) ! + | " \ /
//	               and control characters
//
// "**" is a whole segment; "*" and "?" never cross "/". Every other glob
// feature picomatch has (character classes, extglobs, negation, ranges,
// nested braces, escapes, quotes, regex groups) is an explicit error, never a
// silent different tier. The policy must still pass validRiskPattern.
//
// The translation below is ported from picomatch 4.0.7 (lib/parse.js and
// lib/scan.js), Copyright (c) 2017-present, Jon Schlinkert, MIT License; the
// notice is in THIRD_PARTY_NOTICES.md.
//
// A supported pattern is translated exactly as picomatch translates it: the
// makeRe fast paths, the parser's fast path and its tokenizer, restricted to
// the tokens the grammar allows. The resulting JavaScript regular expression
// source is then run by a small backtracking matcher over UTF-16 code units,
// as JavaScript runs it. The Go tests compare both the source and the matches
// with picomatch itself.

// riskRule is one entry of matchers in the Workkeel 2.x module workkeel-risk.
type riskRule struct {
	tier    string
	pattern []uint16
	re      *jsRegexp
	tree    string // the base of a "base/**" pattern, else ""
}

// test is the picomatch matcher: an empty input never matches, the pattern
// itself always does, anything else must match the regular expression.
func (r *riskRule) test(input string) bool {
	units := jsv.UTF16(input)
	if len(units) == 0 {
		return false
	}
	if slices.Equal(units, r.pattern) {
		return true
	}
	return r.re.match(units)
}

// riskRules is matchers in the Workkeel 2.x module workkeel-risk. Any pattern
// outside the supported grammar stops the operation before it writes anything.
func riskRules(policy jsv.Value) ([]*riskRule, error) {
	paths := jsv.Obj(jsv.Get(policy, "risk_paths"))
	if paths == nil {
		return nil, nil
	}
	var rules []*riskRule
	for _, tier := range paths.Keys() {
		items, _ := jsv.Arr(paths.Get(tier))
		for _, item := range items {
			rule, err := compileRiskRule(tier, item)
			if err != nil {
				return nil, err
			}
			rules = append(rules, rule)
		}
	}
	return rules, nil
}

// assertSupportedRiskPaths is the check init --policy and policy update make
// after Node's policy validation (assertPolicy) and before the project
// mutation lock or any file is written (WOR-12 9a-F1): every risk_paths
// pattern must be in the grammar above, or the command fails with the
// unsupportedRiskPattern error and nothing changes. Node 2.x accepts these
// patterns; Workkeel 3 refuses to store a policy it would refuse to apply.
func assertSupportedRiskPaths(policy jsv.Value) error {
	_, err := riskRules(policy)
	return err
}

// unsupportedRiskPattern is the stable error for a risk_paths pattern outside
// the supported grammar.
func unsupportedRiskPattern(tier string, pattern jsv.Value, reason string) error {
	return newError("Unsupported risk_paths pattern %s in the %s tier: %s. Workkeel 3 matches only ** (a whole path segment), *, ? and {a,b} alternatives; rewrite the pattern with policy update", jsv.Compact(pattern), tier, reason)
}

func compileRiskRule(tier string, value jsv.Value) (*riskRule, error) {
	pattern, ok := value.(string)
	if !ok || !validRiskPattern(value) {
		return nil, unsupportedRiskPattern(tier, value, "not a valid repository-relative pattern")
	}
	units := jsv.UTF16(pattern)
	if reason := riskGlobSyntax(units); reason != "" {
		return nil, unsupportedRiskPattern(tier, value, reason)
	}
	source, err := picomatchSource(units)
	if err != nil {
		return nil, unsupportedRiskPattern(tier, value, err.Error())
	}
	re, err := compileJSRegexp(source)
	if err != nil {
		return nil, unsupportedRiskPattern(tier, value, err.Error())
	}
	rule := &riskRule{tier: tier, pattern: units, re: re}
	if base, glob := picomatchScan(units); glob == "**" && base != "" {
		rule.tree = base
	}
	return rule, nil
}

// riskGlobSyntax returns why a pattern is outside the supported grammar, or "".
func riskGlobSyntax(p []uint16) string {
	for _, segment := range splitUnits(p, '/') {
		if unitsEqual(segment, "**") {
			continue
		}
		inBrace, alternatives, length := false, 0, 0
		for i, c := range segment {
			switch {
			case c < 0x20 || c == 0x7f:
				return "control characters are not supported"
			case c == '[' || c == ']':
				return "character classes [...] are not supported"
			case c == '(' || c == ')':
				return "groups and extglobs (...) are not supported"
			case c == '!':
				return "negation ! is not supported"
			case c == '+':
				return "+ is not supported"
			case c == '|':
				return "| is not supported"
			case c == '"':
				return "quotes are not supported"
			case c == '\\':
				return "escapes \\ are not supported"
			case c == '{':
				if inBrace {
					return "nested braces are not supported"
				}
				inBrace, alternatives, length = true, 1, 0
				continue
			case c == '}':
				if !inBrace {
					return "} without { is not supported"
				}
				if length == 0 {
					return "empty brace alternatives are not supported"
				}
				if alternatives < 2 {
					return "braces need at least two comma-separated alternatives"
				}
				inBrace = false
				continue
			case c == ',':
				if !inBrace {
					return "a comma outside braces is not supported"
				}
				if length == 0 {
					return "empty brace alternatives are not supported"
				}
				alternatives, length = alternatives+1, 0
				continue
			case c == '.' && inBrace && i > 0 && segment[i-1] == '.':
				return "brace ranges {a..b} are not supported"
			case c == '*' && i+1 < len(segment) && segment[i+1] == '*':
				return "** must be a whole path segment"
			}
			length++
		}
		if inBrace {
			return "an unclosed { or a / inside braces is not supported"
		}
	}
	return ""
}

func splitUnits(p []uint16, sep uint16) [][]uint16 {
	var parts [][]uint16
	start := 0
	for i, c := range p {
		if c == sep {
			parts = append(parts, p[start:i])
			start = i + 1
		}
	}
	return append(parts, p[start:])
}

// unitsEqual reports whether the code units p spell the ASCII string s.
func unitsEqual(p []uint16, s string) bool {
	if len(p) != len(s) {
		return false
	}
	for i, c := range p {
		if c != uint16(s[i]) {
			return false
		}
	}
	return true
}

// The POSIX constants of picomatch/lib/constants.js and the globstar of
// picomatch/lib/parse.js with { dot: true }.
const (
	pmDotLiteral  = `\.`
	pmSlash       = `\/`
	pmOneChar     = `(?=.)`
	pmQmark       = `[^/]`
	pmStar        = `[^/]*?`
	pmNoDots      = `(?!(?:^|\/)\.{1,2}(?:\/|$))`
	pmNoDotSlash  = `(?!\.{0,1}(?:\/|$))`
	pmNoDotsSlash = `(?!\.{1,2}(?:\/|$))`
	pmGlobstar    = `(?:(?:(?!(?:^|\/)\.{1,2}(?:\/|$)).)*?)`
)

var pmReplacements = map[string]string{"***": "*", "**/**": "**", "**/**/**": "**"}

func u16(s string) []uint16 { return jsv.UTF16(s) }

func cat(parts ...[]uint16) []uint16 {
	var out []uint16
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func hasPrefixUnits(p []uint16, prefix string) bool {
	return len(p) >= len(prefix) && unitsEqual(p[:len(prefix)], prefix)
}

// picomatchSource is picomatch.makeRe(pattern, { dot: true, windows: false }).source
// for a pattern of the supported grammar.
func picomatchSource(p []uint16) ([]uint16, error) {
	var out []uint16
	if len(p) > 0 && (p[0] == '.' || p[0] == '*') {
		out = pmFastpaths(p)
	}
	if out == nil {
		var err error
		if out, err = pmParse(p); err != nil {
			return nil, err
		}
	}
	return cat(u16("^(?:"), out, u16(")$")), nil
}

func pmReplace(p []uint16) []uint16 {
	for from, to := range pmReplacements {
		if unitsEqual(p, from) {
			return u16(to)
		}
	}
	return p
}

// pmFastpaths is parse.fastpaths in picomatch/lib/parse.js; nil is undefined.
func pmFastpaths(input []uint16) []uint16 {
	input = pmReplace(input)
	if hasPrefixUnits(input, "./") {
		input = input[2:]
	}
	var create func(str []uint16) []uint16
	create = func(str []uint16) []uint16 {
		cases := []struct{ glob, source string }{
			{"*", pmNoDots + pmOneChar + pmStar},
			{".*", pmDotLiteral + pmOneChar + pmStar},
			{"*.*", pmNoDots + pmStar + pmDotLiteral + pmOneChar + pmStar},
			{"*/*", pmNoDots + pmStar + pmSlash + pmOneChar + pmNoDotsSlash + pmStar},
			{"**", pmNoDots + pmGlobstar},
			{"**/*", `(?:` + pmNoDots + pmGlobstar + pmSlash + `)?` + pmNoDotsSlash + pmOneChar + pmStar},
			{"**/*.*", `(?:` + pmNoDots + pmGlobstar + pmSlash + `)?` + pmNoDotsSlash + pmStar + pmDotLiteral + pmOneChar + pmStar},
			{"**/.*", `(?:` + pmNoDots + pmGlobstar + pmSlash + `)?` + pmDotLiteral + pmOneChar + pmStar},
		}
		for _, c := range cases {
			if unitsEqual(str, c.glob) {
				return u16(c.source)
			}
		}
		// /^(.*?)\.(\w+)$/: the shortest head before a dot and a word-only tail.
		for i, c := range str {
			if c != '.' || i == len(str)-1 || !allWord(str[i+1:]) {
				continue
			}
			source := create(str[:i])
			if source == nil {
				return nil
			}
			return cat(source, u16(pmDotLiteral), str[i+1:])
		}
		return nil
	}
	source := create(input)
	if source == nil {
		return nil
	}
	return cat(source, u16(pmSlash+"?"))
}

func isWord(c uint16) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}

func allWord(p []uint16) bool {
	for _, c := range p {
		if !isWord(c) {
			return false
		}
	}
	return len(p) > 0
}

// pmToken is a token of picomatch/lib/parse.js. hasOutput is output != null.
type pmToken struct {
	typ       string
	value     []uint16
	output    []uint16
	hasOutput bool
	comma     bool
	prev      *pmToken
}

// pmParse is parse in picomatch/lib/parse.js for the supported grammar; it
// returns state.output.
func pmParse(input []uint16) ([]uint16, error) {
	input = pmReplace(input)
	if hasPrefixUnits(input, "./") {
		input = input[2:]
	}
	// The parser's fast path: no slash, brace, bracket, paren or quote, and no
	// leading * or !.
	fast := len(input) > 0 && input[0] != '*' && input[0] != '!'
	for _, c := range input {
		if strings.ContainsRune(`/()[]{}"`, rune(c)) {
			fast = false
		}
	}
	if fast {
		var out []uint16
		for i := 0; i < len(input); {
			c := input[i]
			if isWord(c) {
				out = append(out, c)
				i++
				continue
			}
			// REGEX_SPECIAL_CHARS_BACKREF: a run of one non-word unit.
			j := i
			for j < len(input) && input[j] == c {
				j++
			}
			run := input[i:j]
			switch c {
			case '?':
				out = append(out, u16(strings.Repeat(pmQmark, len(run)))...)
			case '.':
				out = append(out, u16(strings.Repeat(pmDotLiteral, len(run)))...)
			case '*':
				out = append(out, u16(pmStar)...)
			case '\\':
				return nil, errUnexpectedGlob
			default:
				out = append(out, '\\')
				out = append(out, run...)
			}
			i = j
		}
		return cat(u16("^(?:"), out, u16(")$")), nil
	}

	bos := &pmToken{typ: "bos", hasOutput: true}
	prev := bos
	var out []uint16
	var braces []*pmToken
	index := -1
	n := len(input)
	eos := func() bool { return index == n-1 }
	peek := func(k int) (uint16, bool) {
		if index+k < n {
			return input[index+k], true
		}
		return 0, false
	}
	appendTok := func(t *pmToken) {
		if t.hasOutput {
			out = append(out, t.output...)
		} else {
			out = append(out, t.value...)
		}
	}
	push := func(t *pmToken) {
		if prev.typ == "globstar" {
			isBrace := len(braces) > 0 && (t.typ == "comma" || t.typ == "brace")
			if t.typ != "slash" && !isBrace {
				out = out[:len(out)-len(prev.output)]
				prev.typ, prev.value, prev.output, prev.hasOutput = "star", u16("*"), u16(pmStar), true
				out = append(out, prev.output...)
			}
		}
		if len(t.value) > 0 || len(t.output) > 0 {
			appendTok(t)
		}
		if prev.typ == "text" && t.typ == "text" {
			if !prev.hasOutput || len(prev.output) == 0 {
				prev.output = slices.Clone(prev.value)
			}
			prev.output = append(prev.output, t.value...)
			prev.hasOutput = true
			prev.value = append(prev.value, t.value...)
			return
		}
		t.prev = prev
		prev = t
	}
	tok := func(typ, value, output string) *pmToken {
		return &pmToken{typ: typ, value: u16(value), output: u16(output), hasOutput: true}
	}

	for !eos() {
		index++
		value := input[index]
		switch value {
		case 0, '\\', '"', '(', ')', '[', ']', '|', '!', '+':
			return nil, errUnexpectedGlob
		case '{':
			open := tok("brace", "{", "(")
			braces = append(braces, open)
			push(open)
			continue
		case '}':
			if len(braces) == 0 || !braces[len(braces)-1].comma {
				return nil, errUnexpectedGlob
			}
			push(tok("brace", "}", ")"))
			braces = braces[:len(braces)-1]
			continue
		case ',':
			if len(braces) == 0 {
				return nil, errUnexpectedGlob
			}
			braces[len(braces)-1].comma = true
			push(tok("comma", ",", "|"))
			continue
		case '/':
			if prev.typ == "dot" && index == 1 {
				return nil, errUnexpectedGlob
			}
			push(tok("slash", "/", pmSlash))
			continue
		case '.':
			if len(braces) > 0 && prev.typ == "dot" {
				return nil, errUnexpectedGlob
			}
			if len(braces) == 0 && prev.typ != "bos" && prev.typ != "slash" {
				push(tok("text", ".", pmDotLiteral))
				continue
			}
			push(tok("dot", ".", pmDotLiteral))
			continue
		case '?':
			push(tok("qmark", "?", pmQmark))
			continue
		case '@':
			if next, ok := peek(1); ok && next == '(' {
				return nil, errUnexpectedGlob
			}
			push(&pmToken{typ: "text", value: u16("@")})
			continue
		}
		if value != '*' {
			text := []uint16{value}
			if value == '$' || value == '^' {
				text = []uint16{'\\', value}
			}
			// REGEX_NON_SPECIAL_CHARS: /^[^@![\].,$*+?^{}()|\\/]+/
			for index+1 < n && !strings.ContainsRune(`@![].,$*+?^{}()|\/`, rune(input[index+1])) {
				index++
				text = append(text, input[index])
			}
			push(&pmToken{typ: "text", value: text})
			continue
		}

		// Stars.
		if prev.typ == "globstar" {
			return nil, errUnexpectedGlob
		}
		if prev.typ == "star" {
			prior := prev.prev
			before := prior.prev
			isStart := prior.typ == "slash" || prior.typ == "bos"
			afterStar := before != nil && (before.typ == "star" || before.typ == "globstar")
			isBrace := len(braces) > 0 && (prior.typ == "comma" || prior.typ == "brace")
			if !isStart && !isBrace {
				push(&pmToken{typ: "star", value: u16("*"), hasOutput: true})
				continue
			}
			rest := input[index+1:]
			// Strip consecutive "/**".
			for hasPrefixUnits(rest, "/**") {
				if index+4 < n && input[index+4] != '/' {
					break
				}
				rest = rest[3:]
				index += 3
			}
			isEnd := eos()
			if prior.typ == "bos" && eos() {
				prev.typ, prev.output = "globstar", u16(pmGlobstar)
				prev.value = append(prev.value, '*')
				out = slices.Clone(prev.output)
				continue
			}
			if prior.typ == "slash" && prior.prev.typ != "bos" && !afterStar && isEnd {
				out = out[:len(out)-(len(prior.output)+len(prev.output))]
				prior.output = cat(u16("(?:"), prior.output)
				prev.typ, prev.output = "globstar", u16(pmGlobstar+"|$)")
				prev.value = append(prev.value, '*')
				out = append(out, cat(prior.output, prev.output)...)
				continue
			}
			if prior.typ == "slash" && prior.prev.typ != "bos" && len(rest) > 0 && rest[0] == '/' {
				end := ""
				if len(rest) > 1 {
					end = "|$"
				}
				out = out[:len(out)-(len(prior.output)+len(prev.output))]
				prior.output = cat(u16("(?:"), prior.output)
				prev.typ, prev.output = "globstar", u16(pmGlobstar+pmSlash+"|"+pmSlash+end+")")
				prev.value = append(prev.value, '*')
				out = append(out, cat(prior.output, prev.output)...)
				index++
				push(tok("slash", "/", ""))
				continue
			}
			if prior.typ == "bos" && len(rest) > 0 && rest[0] == '/' {
				prev.typ, prev.output = "globstar", u16("(?:^|"+pmSlash+"|"+pmGlobstar+pmSlash+")")
				prev.value = append(prev.value, '*')
				out = slices.Clone(prev.output)
				index++
				push(tok("slash", "/", ""))
				continue
			}
			out = out[:len(out)-len(prev.output)]
			prev.typ, prev.output = "globstar", u16(pmGlobstar)
			prev.value = append(prev.value, '*')
			out = append(out, prev.output...)
			continue
		}
		star := tok("star", "*", pmStar)
		if index == 0 || prev.typ == "slash" || prev.typ == "dot" {
			guard := pmNoDotsSlash
			if prev.typ == "dot" {
				guard = pmNoDotSlash
			}
			out = append(out, u16(guard)...)
			prev.output = append(prev.output, u16(guard)...)
			if next, ok := peek(1); !ok || next != '*' {
				out = append(out, u16(pmOneChar)...)
				prev.output = append(prev.output, u16(pmOneChar)...)
			}
		}
		push(star)
	}
	if len(braces) > 0 {
		return nil, errUnexpectedGlob
	}
	if prev.typ == "star" {
		push(tok("maybe_slash", "", pmSlash+"?"))
	}
	return out, nil
}

var errUnexpectedGlob = plain("the pattern could not be translated")

// picomatchScan returns the base and glob of picomatch.scan(pattern) (no
// options) for a pattern of the supported grammar.
func picomatchScan(p []uint16) (base, glob string) {
	length := len(p) - 1
	index, lastIndex := -1, 0
	isGlob := false
	// code is a UTF-16 unit, or -1 for the NaN of charCodeAt past the end.
	var code int
	advance := func() int {
		index++
		if index < len(p) {
			return int(p[index])
		}
		return -1
	}
	eos := func() bool { return index >= length }
scan:
	for index < length {
		code = advance()
		switch code {
		case '{':
			depth := 1
			for !eos() {
				code = advance()
				if code == '{' {
					depth++
					continue
				}
				if code == '.' {
					if code = advance(); code == '.' {
						isGlob = true
						break
					}
				}
				if code == ',' {
					isGlob = true
					break
				}
				if code == '}' {
					if depth--; depth == 0 {
						break
					}
				}
			}
			break scan
		case '/':
			lastIndex = index + 1
		case '*', '?':
			isGlob = true
			break scan
		}
	}
	str := p
	b, g := str, []uint16(nil)
	switch {
	case isGlob && lastIndex > 0:
		b, g = str[:lastIndex], str[lastIndex:]
	case isGlob:
		b, g = nil, str
	}
	if len(b) > 0 && !slices.Equal(b, str) && b[len(b)-1] == '/' {
		b = b[:len(b)-1]
	}
	return jsv.FromUTF16(b), jsv.FromUTF16(g)
}
