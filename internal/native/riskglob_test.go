package native

import (
	"encoding/json"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// riskGlobTable is the readable part of the picomatch cross-check: each
// pattern with paths it must and must not match. TestRiskGlobMatchesPicomatch
// also asks picomatch 4.0.7 itself for every entry, so a wrong expectation
// here fails too.
var riskGlobTable = []struct {
	pattern  string
	match    []string
	nomatch  []string
	treeBase string
}{
	{"deploy/**", []string{"deploy", "deploy/a", "deploy/.env", "deploy/a/b/.c"}, []string{"deployx", "x/deploy", "deploy/..", "deploy/."}, "deploy"},
	{"**/.env", []string{".env", "a/.env", "a/b/.env"}, []string{".envx", "a/x.env", "./.env"}, ""},
	{"src/**/*.go", []string{"src/a.go", "src/x/y/.b.go", "src/x/a.go"}, []string{"src/a.go/x", "lib/a.go", "src/a.gox"}, ""},
	{"**", []string{"a", ".a", "a/b", "a/.b/c"}, []string{".", "..", "a/..", "./a"}, ""},
	{"*", []string{"a", ".a", "a/"}, []string{"a/b", ".", "..", "\n"}, ""},
	{"*.md", []string{"a.md", ".md", ".x.md"}, []string{"a/b.md", "a.mdx"}, ""},
	{"?", []string{"a", ".", "\n"}, []string{"ab", "/", ""}, ""},
	{"a?c", []string{"abc", "a.c"}, []string{"a/c", "ac", "abbc"}, ""},
	{"{src,lib}/**", []string{"src", "lib/a", "src/.x"}, []string{"bin/a", "srclib"}, ""},
	{"*.{js,ts}", []string{"a.js", ".ts", "b.c.ts"}, []string{"a.jsx", "a/b.js", "a.js/"}, ""},
	{"{*,x}", []string{".", "a", "\n", ".."}, []string{"a/b"}, ""},
	{"config/*.{yml,yaml}", []string{"config/a.yml", "config/.b.yaml"}, []string{"config/a/b.yml", "config/a.yml/"}, ""},
	{"a/**/b", []string{"a/b", "a/x/b", "a/x/y/b", "a/.x/b"}, []string{"ab", "a/b/c", "a/../b"}, ""},
	{"a/**/**/b", []string{"a/b", "a/x/b"}, []string{"a/bx"}, ""},
	{"x/*/**", []string{"x/a/", "x/a/b", "x/.a/b"}, []string{"x", "x/a", "x/..", "x/a/.."}, ""},
	{"docs/**", []string{"docs", "docs/a.md"}, []string{"docsa"}, "docs"},
	{"a.b/c d/**", []string{"a.b/c d", "a.b/c d/e"}, []string{"a.b/c"}, "a.b/c d"},
	{"$money^/**", []string{"$money^/x"}, []string{"money/x"}, "$money^"},
	{"@scope/pkg/**", []string{"@scope/pkg/a"}, []string{"scope/pkg/a"}, "@scope/pkg"},
	{"é/*", []string{"é/a", "é/😀"}, []string{"e/a"}, ""},
	{"?/x", []string{"a/x", "é/x"}, []string{"😀/x", "ab/x"}, ""},
	{"??/x", []string{"😀/x", "ab/x"}, []string{"a/x"}, ""},
}

// riskGlobCorpus builds patterns of the supported grammar and, for each, paths
// that should and should not match, deterministically.
func riskGlobCorpus() ([]string, [][]string) {
	atoms := []string{"a", "b.c", ".a", "*", "?", "**", "*.md", "{a,b}", "{*,x}", "{.a*,b}", "x?y", ".*", "a*b",
		"é", "😀?", "$x", "@s", "-", "*.{js,ts}", "{a.,.b}", "a.*", "*.*", ".x*", "{?,ab}c", "*z"}
	rng := rand.New(rand.NewSource(20261130))
	seen := map[string]bool{}
	var patterns []string
	add := func(p string) {
		if !seen[p] && validRiskPattern(p) && riskGlobSyntax(jsv.UTF16(p)) == "" {
			seen[p] = true
			patterns = append(patterns, p)
		}
	}
	for _, row := range riskGlobTable {
		add(row.pattern)
	}
	for _, a := range atoms {
		add(a)
		for _, b := range atoms {
			add(a + "/" + b)
		}
	}
	for i := 0; i < 1500; i++ {
		n := 1 + rng.Intn(4)
		parts := make([]string, n)
		for j := range parts {
			parts[j] = atoms[rng.Intn(len(atoms))]
		}
		add(strings.Join(parts, "/"))
	}
	// Random strings over the grammar's special characters; those the
	// grammar accepts join the corpus, so its edges are compared too.
	alphabet := []string{"a", "b", ".", "*", "?", "{", "}", ",", "/", "é", "$", "@", "-", "**"}
	for i := 0; i < 20000; i++ {
		var b strings.Builder
		for k := 1 + rng.Intn(9); k > 0; k-- {
			b.WriteString(alphabet[rng.Intn(len(alphabet))])
		}
		add(b.String())
	}
	words := []string{"a", "b", "b.c", ".a", "x", "ab", "axb", ".", "..", "é", "😀", "😀x", "$x", "@s", "-", "a\nb", "\r",
		"{a,b}", "*", ".git", ".env", "docs", "README.md", "q.md", "z", "xzy", "a.js", ".ts", "a.", ".b", "abc", "c", "x.md"}
	paths := make([][]string, len(patterns))
	for i, p := range patterns {
		set := map[string]bool{p: true, "": true, p + "/": true, "a/" + p: true, p + "/a": true}
		for _, row := range riskGlobTable {
			if row.pattern == p {
				for _, s := range append(append([]string{}, row.match...), row.nomatch...) {
					set[s] = true
				}
			}
		}
		for k := 0; k < 24; k++ {
			set[instantiate(p, rng, words)] = true
		}
		for k := 0; k < 12; k++ {
			n := 1 + rng.Intn(3)
			parts := make([]string, n)
			for j := range parts {
				parts[j] = words[rng.Intn(len(words))]
			}
			set[strings.Join(parts, "/")] = true
		}
		for s := range set {
			paths[i] = append(paths[i], s)
		}
		slices.Sort(paths[i])
	}
	return patterns, paths
}

// instantiate replaces the wildcards of p with random text, so many of the
// results match.
func instantiate(p string, rng *rand.Rand, words []string) string {
	var b strings.Builder
	segments := strings.Split(p, "/")
	for i, segment := range segments {
		if i > 0 {
			b.WriteString("/")
		}
		if segment == "**" {
			for k := rng.Intn(3); k > 0; k-- {
				b.WriteString(words[rng.Intn(len(words))])
				if k > 1 {
					b.WriteString("/")
				}
			}
			continue
		}
		units := []rune(segment)
		for j := 0; j < len(units); j++ {
			switch c := units[j]; c {
			case '*':
				b.WriteString([]string{"", "q", ".", "..", "😀", "é.x"}[rng.Intn(6)])
			case '?':
				b.WriteString([]string{"k", ".", "😀", "/"}[rng.Intn(4)])
			case '{':
				end := j
				for units[end] != '}' {
					end++
				}
				alts := strings.Split(string(units[j+1:end]), ",")
				b.WriteString(instantiate(alts[rng.Intn(len(alts))], rng, words))
				j = end
			default:
				b.WriteRune(c)
			}
		}
	}
	return b.String()
}

// TestRiskGlobMatchesPicomatch compares, for every pattern of the corpus, the
// regular expression source, the scan base and glob, and every match with
// picomatch 4.0.7 under the options that the Workkeel 2.x module workkeel-risk
// uses.
func TestRiskGlobMatchesPicomatch(t *testing.T) {
	patterns, paths := riskGlobCorpus()
	type result struct {
		Source  []uint16 `json:"source"`
		Base    string   `json:"base"`
		Glob    string   `json:"glob"`
		Matches []bool   `json:"matches"`
	}
	out := node(t, `const { createRequire } = await import("node:module");
const picomatch = createRequire(src + "/workkeel-risk.mjs")("picomatch");
const OPTIONS = { dot: true, windows: false };
process.stdout.write(JSON.stringify(input.patterns.map((pattern, i) => {
  const test = picomatch(pattern, OPTIONS), { base, glob } = picomatch.scan(pattern);
  const source = picomatch.makeRe(pattern, OPTIONS).source;
  return { source: Array.from({ length: source.length }, (_, k) => source.charCodeAt(k)), base, glob, matches: input.paths[i].map(p => test(p)) };
})));`, map[string]any{"patterns": patterns, "paths": paths})
	var want []result
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	if len(want) != len(patterns) || len(patterns) < 1000 {
		t.Fatalf("corpus: %d patterns, %d answers", len(patterns), len(want))
	}
	checks := 0
	for i, pattern := range patterns {
		units := jsv.UTF16(pattern)
		source, err := picomatchSource(units)
		if err != nil {
			t.Errorf("%q: %v", pattern, err)
			continue
		}
		if !slices.Equal(source, want[i].Source) {
			t.Errorf("%q: source\n got %s\nwant %s", pattern, jsv.FromUTF16(source), jsv.FromUTF16(want[i].Source))
			continue
		}
		if base, glob := picomatchScan(units); base != want[i].Base || glob != want[i].Glob {
			t.Errorf("%q: scan got (%q, %q), want (%q, %q)", pattern, base, glob, want[i].Base, want[i].Glob)
		}
		rule, err := compileRiskRule("high", pattern)
		if err != nil {
			t.Errorf("%q: %v", pattern, err)
			continue
		}
		for j, p := range paths[i] {
			checks++
			if got := rule.test(p); got != want[i].Matches[j] {
				t.Errorf("%q vs %q: got %v, picomatch %v", pattern, p, got, want[i].Matches[j])
			}
		}
	}
	t.Logf("%d patterns, %d path checks agree with picomatch", len(patterns), checks)
}

func TestRiskGlobTable(t *testing.T) {
	for _, row := range riskGlobTable {
		rule, err := compileRiskRule("high", row.pattern)
		if err != nil {
			t.Fatalf("%q: %v", row.pattern, err)
		}
		for _, p := range row.match {
			if !rule.test(p) {
				t.Errorf("%q should match %q", row.pattern, p)
			}
		}
		for _, p := range row.nomatch {
			if rule.test(p) {
				t.Errorf("%q should not match %q", row.pattern, p)
			}
		}
		if rule.tree != row.treeBase {
			t.Errorf("%q: tree %q, want %q", row.pattern, rule.tree, row.treeBase)
		}
	}
}

// TestRiskTiersMatchNode compares contractRiskFloor (with rootRisk and its tree
// rule) and candidateRisk (with fileRisk and administrative records) with the
// Workkeel 2.x module workkeel-risk over policies of the supported grammar.
func TestRiskTiersMatchNode(t *testing.T) {
	policies := []map[string][]string{
		{},
		{"high": {"deploy/**"}},
		{"critical": {"deploy/**", "**/.env"}, "high": {"src/**/*.go", "{infra,ops}/**"}, "low": {"docs/**", "*.md"}},
		{"standard": {"docs/**"}, "low": {"src/gen/**"}},
		{"high": {"*"}, "critical": {"**"}},
		{"high": {"a/*/**", "x/**/y", "{a,b}/c/**", ".ai-org/**"}},
		{"low": {"**/*.md"}, "high": {"README.md", "?"}},
	}
	roots := []string{".", "deploy", "deploy/x", "deployx", "docs", "docs/a.md", "src", "src/a.go", "src/x/a.go", "infra", "ops/x",
		"a", "a/b", "a/b/c", "x/y", "x/q/y", "b/c", "b/c/d", "README.md", "q", ".env", "x/.env", "src/gen", "src/gen/a", ".ai-org", ""}
	files := [][]string{{}, {"deploy/a"}, {"docs/a.md", "src/a.go"}, {"README.md"}, {"x/.env", "a/b/c"}, {"q", "notes.md"},
		{"src/gen/a.go", "lib/x"}, {"b/c/d", "a/b/c", "x/q/y"}}
	administrative := [][]string{{}, {".ai-org/tasks/x.json"}, {".ai-org"}}
	type input struct {
		Policy         map[string][]string `json:"policy"`
		Roots          []string            `json:"roots"`
		Sensitive      bool                `json:"sensitive"`
		Files          []string            `json:"files"`
		Administrative []string            `json:"administrative"`
	}
	var cases []input
	for _, policy := range policies {
		for i, root := range roots {
			cases = append(cases, input{Policy: policy, Roots: []string{root}, Sensitive: i%5 == 0})
		}
		cases = append(cases, input{Policy: policy, Roots: roots}, input{Policy: policy, Roots: []string{}})
		for _, f := range files {
			for _, a := range administrative {
				cases = append(cases, input{Policy: policy, Files: f, Administrative: a})
			}
		}
	}
	type result struct {
		Floor string   `json:"floor"`
		Tier  string   `json:"tier"`
		Paths []string `json:"paths"`
	}
	out := node(t, `const { contractRiskFloor, candidateRisk } = await import(src + "/workkeel-risk.mjs");
process.stdout.write(JSON.stringify(input.map(c => {
  const policy = { risk_paths: c.policy };
  const floor = contractRiskFloor(policy, { environment: { write_paths: c.roots ?? [], data: { classification: c.sensitive ? "sensitive" : "internal" } } });
  const { tier, paths } = candidateRisk(policy, c.files ?? [], c.administrative ?? []);
  return { floor, tier, paths };
})));`, cases)
	var want []result
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		paths := jsv.NewObject()
		for tier, patterns := range c.Policy {
			list := []jsv.Value{}
			for _, p := range patterns {
				list = append(list, p)
			}
			paths.Set(tier, list)
		}
		policy := jsv.O("risk_paths", paths)
		rootValues := []jsv.Value{}
		for _, r := range c.Roots {
			rootValues = append(rootValues, r)
		}
		classification := "internal"
		if c.Sensitive {
			classification = "sensitive"
		}
		contract := jsv.O("environment", jsv.O("write_paths", rootValues, "data", jsv.O("classification", classification)))
		floor, err := contractRiskFloor(policy, contract)
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		rules, err := riskRules(policy)
		if err != nil {
			t.Fatal(err)
		}
		tier, got := candidateRisk(rules, c.Files, c.Administrative)
		gotPaths := []string{}
		for _, p := range got {
			gotPaths = append(gotPaths, p.(string))
		}
		if floor != want[i].Floor || tier != want[i].Tier || !slices.Equal(gotPaths, want[i].Paths) {
			t.Errorf("case %d %+v: got floor %v tier %v paths %v, Node %+v", i, c, floor, tier, gotPaths, want[i])
		}
	}
	t.Logf("%d risk cases agree with Node", len(cases))
}

// TestUnsupportedRiskPatterns shows that each glob feature outside the
// grammar is an explicit error naming the tier and pattern, never a hand-off
// to Node. Node accepts all but the last three, which validRiskPattern already
// rejects when the policy is loaded (contract-risk-paths.txtar shows Node
// accepting the others).
func TestUnsupportedRiskPatterns(t *testing.T) {
	cases := map[string]string{
		"src/[ab]/**":    "character classes",
		"src/[!a]*":      "character classes",
		"src/@(a|b)/**":  "groups and extglobs",
		"src/+(a)":       "+ is not supported",
		"src/!(a)":       "negation",
		"src/*(a)":       "groups and extglobs",
		"src/?(a)":       "groups and extglobs",
		"file{1..3}.txt": "brace ranges",
		"{a,{b,c}}/**":   "nested braces",
		"{a}/**":         "at least two",
		"{a,}/**":        "empty brace alternatives",
		"{a/b,c}":        "unclosed { or a / inside braces",
		"a{b":            "unclosed {",
		"a}b":            "} without {",
		"a,b":            "comma outside braces",
		"src**":          "** must be a whole path segment",
		"***":            "** must be a whole path segment",
		"{**,a}":         "** must be a whole path segment",
		"a|b":            "| is not supported",
		`"quoted"/**`:    "quotes",
		"(a)/**":         "groups and extglobs",
		"src/a\\b":       "not a valid repository-relative pattern",
		"!negated/**":    "not a valid repository-relative pattern",
		"./src/**":       "not a valid repository-relative pattern",
	}
	for pattern, reason := range cases {
		policy := jsv.O("risk_paths", jsv.O("low", jsv.A("docs/**"), "critical", jsv.A(pattern)))
		_, err := riskRules(policy)
		if err == nil {
			t.Errorf("%q: accepted", pattern)
			continue
		}
		msg := err.Error()
		if !strings.Contains(msg, jsv.Compact(pattern)) || !strings.Contains(msg, "the critical tier") || !strings.Contains(msg, reason) {
			t.Errorf("%q: %s", pattern, msg)
		}
		if isStop(err) {
			t.Errorf("%q: a stop instead of the unsupported pattern error", pattern)
		}
	}
	want := `Unsupported risk_paths pattern "src/[ab]/**" in the critical tier: character classes [...] are not supported. Workkeel 3 matches only ** (a whole path segment), *, ? and {a,b} alternatives; rewrite the pattern with policy update`
	if _, err := riskRules(jsv.O("risk_paths", jsv.O("critical", jsv.A("src/[ab]/**")))); err == nil || err.Error() != want {
		t.Errorf("message: %v", err)
	}
}

// TestLockMember reads the policy of a lock the full parser stops on,
// the way JSON.parse would: any depth elsewhere, the last repeated key,
// escaped key names and brackets inside strings.
func TestLockMember(t *testing.T) {
	deep := strings.Repeat("[", 20000) + strings.Repeat("]", 20000)
	cases := []struct{ data, want string }{
		{`{"cli":{"extension":` + deep + `},"policy":{"a":1}}`, `{"a":1}`},
		{` { "policy" : [1,2] , "x" : "}\"]" } `, `[1,2]`},
		{`{"policy":1,"policy":{"b":"{"}}`, `{"b":"{"}`},
		{`{"policy":true}`, `true`},
		{`{"other":{"policy":1}}`, ``},
		{`[{"policy":1}]`, ``},
		{`{"policy":1`, ``},
		{`{"policy":"x",}`, ``},
	}
	for _, c := range cases {
		if got := lockMember([]byte(c.data), "policy"); string(got) != c.want {
			t.Errorf("%.60q: got %q, want %q", c.data, got, c.want)
		}
	}
}
