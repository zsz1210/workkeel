package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func newEnv() *slotEnv { return &slotEnv{values: map[string]string{}} }

func TestTemplateOfMarksDifferingWords(t *testing.T) {
	ids := &slotIDs{ids: map[string]int{}}
	none := []map[string][]string{nil, nil, nil}
	got, err := templateOf(ids, [][]byte{
		[]byte(`{"revision": "aaaa", "head": "aaaa", "n": 1}`),
		[]byte(`{"revision": "bbbb", "head": "bbbb", "n": 1}`),
		[]byte(`{"revision": "cccc", "head": "cccc", "n": 1}`),
	}, none)
	if err != nil {
		t.Fatal(err)
	}
	// One value in every recording: one slot number, kept text exact.
	if want := `{"revision": "<volatile-1>", "head": "<volatile-1>", "n": 1}`; string(got) != want {
		t.Fatalf("template %s, want %s", got, want)
	}
	// Recordings that differ in more than single words are refused.
	if _, err := templateOf(ids, [][]byte{[]byte(`["a"]`), []byte(`["a", "b"]`)}, none); err == nil {
		t.Fatal("a structural difference was turned into a template")
	}
	if _, err := templateOf(ids, [][]byte{[]byte(`a-b`), []byte(`a.b`)}, none); err == nil {
		t.Fatal("a different separator was turned into a template")
	}
}

// A differing word the starting files held at the same place in every
// recording is bound to that place; time slots keep the places they share.
func TestTemplateOfBindsToStartingFiles(t *testing.T) {
	ids := &slotIDs{ids: map[string]int{}}
	locs := []map[string][]string{
		{"aaaa1111": {"w:item.json#0", "w:item.json#3"}},
		{"bbbb2222": {"w:item.json#0"}},
	}
	got, err := templateOf(ids, [][]byte{
		[]byte(`{"rev": "aaaa1111", "at": "<time@t:a.json#0|t:a.json#1>", "seen": "<run-time>", "n": "x1"}`),
		[]byte(`{"rev": "bbbb2222", "at": "<time@t:a.json#1>", "seen": "<time@t:a.json#2>", "n": "x2"}`),
	}, locs)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"rev": "<volatile-1@w:item.json#0>", "at": "<time@t:a.json#1>", "seen": "<run-time>", "n": "<volatile-2>"}`
	if string(got) != want {
		t.Fatalf("template %s\nwant     %s", got, want)
	}
	// A time slot against a literal is a structural difference.
	if _, err := templateOf(ids, [][]byte{[]byte(`"<run-time>"`), []byte(`"x"`)}, locs); err == nil {
		t.Fatal("a time slot was merged with a word")
	}
}

func TestMatchTemplate(t *testing.T) {
	tmpl := []byte(`{"revision": "<volatile-1>", "head": "<volatile-1>", "id": "<volatile-2>"}`)
	env := newEnv()
	if ok, why := matchTemplate(tmpl, []byte(`{"revision": "abc", "head": "abc", "id": "x"}`), env); !ok {
		t.Fatalf("no match: %s", why)
	}
	// The same slot number must hold the same value.
	if ok, _ := matchTemplate(tmpl, []byte(`{"revision": "abc", "head": "abd", "id": "x"}`), newEnv()); ok {
		t.Fatal("one slot number matched two values")
	}
	// Values carry over to later texts of the step.
	if ok, _ := matchTemplate([]byte(`rev <volatile-1>`), []byte(`rev zzz`), env); ok {
		t.Fatal("a slot value was not kept across texts")
	}
	// Literal text and the slot boundary stay exact.
	for _, got := range []string{
		`{"revision": "abc", "head": "abc", "id": "x", "extra": 1}`,
		`{"revision": "a-c", "head": "a-c", "id": "x"}`,
		`{"revision": "", "head": "", "id": "x"}`,
		`{"Revision": "abc", "head": "abc", "id": "x"}`,
	} {
		if ok, _ := matchTemplate(tmpl, []byte(got), newEnv()); ok {
			t.Errorf("%s matched", got)
		}
	}
}

// Bound slots must hold the starting files' value; unbound ones any value of
// their kind.
func TestMatchTemplateBoundSlots(t *testing.T) {
	start := map[string]string{"w:item.json#0": "abc12345", "t:item.json#0": "2026-11-29T07:42:12.507Z", "t:item.json#1": "2026-11-29T07:42:13.000Z"}
	env := func() *slotEnv {
		return &slotEnv{values: map[string]string{}, lookup: func(loc string) (string, bool) { v, ok := start[loc]; return v, ok }}
	}
	tmpl := []byte(`{"rev": "<volatile-1@w:item.json#0>", "at": "<time@t:item.json#0|t:item.json#1>", "seen": "<run-time>"}`)
	ok := func(got string) bool { m, _ := matchTemplate(tmpl, []byte(got), env()); return m }
	if !ok(`{"rev": "abc12345", "at": "2026-11-29T07:42:13.000Z", "seen": "2026-12-01T00:00:00Z"}`) {
		t.Fatal("the stored values did not match")
	}
	for _, got := range []string{
		`{"rev": "bogus999", "at": "2026-11-29T07:42:13.000Z", "seen": "2026-12-01T00:00:00Z"}`,
		`{"rev": "abc12345", "at": "2026-11-29T07:42:14.000Z", "seen": "2026-12-01T00:00:00Z"}`,
		`{"rev": "abc12345", "at": "2026-11-29T07:42:13.000Z", "seen": "soon"}`,
	} {
		if ok(got) {
			t.Errorf("%s matched", got)
		}
	}
}

func TestCompareTemplateDiffShowsOnlyRealDifferences(t *testing.T) {
	tmpl := []byte("rev <volatile-1>\nexit 0\n")
	problems := compareTemplate("stdout", tmpl, []byte("rev 1234\nexit 1\n"), newEnv())
	if len(problems) != 1 || strings.Contains(problems[0], "1234") || !strings.Contains(problems[0], "+exit 1") {
		t.Fatalf("problems %q", problems)
	}
}

func TestRunTimes(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Millisecond)
	st := &goldenState{source: []byte("cutoff 2026-01-01T00:00:00Z"), started: now.Add(-time.Minute), nowEnv: map[string]time.Time{"CUTOFF": now.Add(time.Hour)}}
	iso := func(t time.Time) string { return t.Format("2006-01-02T15:04:05.000Z") }
	stored := iso(now.Add(-30 * time.Second))
	l := newLayer(st, nil)
	l.before = map[string]contractFile{"item.json": {mode: 0o644, data: []byte(`{"at": "` + stored + `"}`)}}
	rec := l.withBind()
	local := now.Add(time.Hour)
	ampm := "a.m."
	if local.Hour() >= 12 {
		ampm = "p.m."
	}
	cases := map[string]string{
		iso(now.Add(time.Hour)):                  "<now-env:CUTOFF>",
		iso(now.Add(time.Hour - 7*24*time.Hour)): "<now-env:CUTOFF-7d>",
		iso(now):                                 "<run-time>",
		stored:                                   "<time@t:item.json#0>",
		"2026-01-01T00:00:00Z":                   "2026-01-01T00:00:00Z", // in the script
		"2026-01-02T00:00:00.000Z":               "2026-01-02T00:00:00.000Z",
		iso(now.Add(-time.Hour)):                 iso(now.Add(-time.Hour)), // before the script
		local.Format("Monday, January 2, 2006 at 3:04:05") + " " + ampm + " UTC": "<now-env:CUTOFF local>",
	}
	// The long form in another zone, a day earlier: offset and zone name go.
	tokyo := local.Add(9*time.Hour - 24*time.Hour)
	ampm = "a.m."
	if tokyo.Hour() >= 12 {
		ampm = "p.m."
	}
	cases[tokyo.Format("Monday, January 2, 2006 at 3:04:05")+" "+ampm+" GMT+9"] = "<now-env:CUTOFF-1d local>"
	// A fixed time far from the run stays.
	cases["Monday, November 30, 2020 at 9:00:00 a.m. GMT+9"] = "Monday, November 30, 2020 at 9:00:00 a.m. GMT+9"
	for in, want := range cases {
		if got := string(rec.runTimes([]byte(in))); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
		// The replay form keeps run times as they are for the slots.
		if want == "<run-time>" || strings.HasPrefix(want, "<time@") {
			want = in
		}
		if got := string(l.runTimes([]byte(in))); got != want {
			t.Errorf("replay form %s: got %s, want %s", in, got, want)
		}
	}
}

func TestGoldenTextKeepsBytes(t *testing.T) {
	for _, in := range []string{"plain <x> & text\n", "raw \xff\xfe bytes"} {
		b, err := json.Marshal(goldenText(in))
		if err != nil {
			t.Fatal(err)
		}
		var out goldenText
		if err := json.Unmarshal(b, &out); err != nil || string(out) != in {
			t.Errorf("%q: round trip %q (%v) via %s", in, out, err, b)
		}
	}
}

func TestSinceText(t *testing.T) {
	doc := summaryDoc("build", 0, "2026-11-29T07:42:13.500Z", true, "1500", `"waiting": 1000, "implementation": 500`)
	got := string(sinceText([]byte(doc)))
	if !strings.Contains(got, `"elapsed_ms": <since:2026-11-29T07:42:12.000Z>`) ||
		!strings.Contains(got, `"waiting": 1000, "implementation": <phase-since:1795938133000>`) {
		t.Fatalf("since form: %s", got)
	}
	// A later reading of the same lifecycle has the same since form.
	later := summaryDoc("build", 0, "2026-11-29T07:42:15.000Z", true, "3000", `"waiting": 1000, "implementation": 2000`)
	if g := string(sinceText([]byte(later))); strings.Replace(g, "07:42:15.000Z", "07:42:13.500Z", 1) != got {
		t.Fatalf("later reading differs:\n%s\n%s", g, got)
	}
}

func TestISOTimesFindsEveryTime(t *testing.T) {
	in := `a 2026-01-01T00:00:00Z,2026-01-02T03:04:05.678+09:00 x2026-13-01T1 "2026-11-30T00:00:00.000Z"T 12026-01-01T00:00:00Z`
	got := string(isoTimes([]byte(in), func(m []byte) []byte { return []byte("<" + string(m[:4]) + ">") }))
	want := `a <2026>,<2026> x2026-13-01T1 "<2026>"T 1<2026>`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestContractLineConds(t *testing.T) {
	src := []byte("cd p\ncontract -native status .\n[darwin] contract -native start .\n[!darwin] ! contract x\n[unix] [!windows] contract y\n# contract z\n-- a.txt --\ncontract in a file\n")
	got, err := contractLineConds(src)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{""}
	for _, c := range []string{"darwin", "!darwin", "unix !windows"} {
		if ok, _ := platformConds(c); ok {
			want = append(want, c)
		}
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("conds %q, want %q", got, want)
	}
	if _, err := contractLineConds([]byte("[exec:git] contract x\n")); err == nil {
		t.Fatal("a non-platform condition was accepted")
	}
}
