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
	cases := map[string]string{
		iso(now.Add(time.Hour)):                  "<now-env:CUTOFF>",
		iso(now.Add(time.Hour - 7*24*time.Hour)): "<now-env:CUTOFF-7d>",
		iso(now):                                 "<run-time>",
		stored:                                   "<time@t:item.json#0>",
		"2026-01-01T00:00:00Z":                   "2026-01-01T00:00:00Z", // in the script
		"2026-01-02T00:00:00.000Z":               "2026-01-02T00:00:00.000Z",
		iso(now.Add(-time.Hour)):                 iso(now.Add(-time.Hour)), // before the script
	}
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

// longForm is t in the en-US long form Intl.DateTimeFormat writes, with the
// zone name given.
func longForm(t time.Time, loc *time.Location, name string) string {
	t = t.In(loc)
	ampm := "a.m."
	if t.Hour() >= 12 {
		ampm = "p.m."
	}
	return t.Format("Monday, January 2, 2006 at 3:04:05") + " " + ampm + " " + name
}

func TestLocalFormKeepsZone(t *testing.T) {
	load := func(name string) *time.Location {
		loc, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		return loc
	}
	tokyo, york := load("Asia/Tokyo"), load("America/New_York")
	winter := time.Date(2030, 12, 1, 10, 0, 0, 0, time.UTC)
	summer := time.Date(2030, 7, 1, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		zone  string
		value time.Time
		in    string
		want  string
	}{
		{"UTC", winter, longForm(winter, time.UTC, "UTC"), "<now-env:CUTOFF local@UTC> UTC"},
		{"Asia/Tokyo", winter, longForm(winter, tokyo, "GMT+9"), "<now-env:CUTOFF local@Asia/Tokyo> GMT+9"},
		{"Asia/Tokyo", winter, longForm(winter.Add(-7*day), tokyo, "GMT+9"), "<now-env:CUTOFF-7d local@Asia/Tokyo> GMT+9"},
		// Summer time: the abbreviation follows the season.
		{"America/New_York", winter, longForm(winter, york, "EST"), "<now-env:CUTOFF local@America/New_York> <zone-abbr>"},
		{"America/New_York", summer, longForm(summer, york, "EDT"), "<now-env:CUTOFF local@America/New_York> <zone-abbr>"},
		// Wrong: another zone's reading, or the right reading with another name.
		{"Asia/Tokyo", winter, longForm(winter, time.UTC, "UTC"), longForm(winter, time.UTC, "UTC")},
		{"Asia/Tokyo", winter, longForm(winter, tokyo, "UTC"), "<now-env:CUTOFF local@Asia/Tokyo> UTC"},
		{"America/New_York", winter, longForm(winter, york, "EDT"), "<now-env:CUTOFF local@America/New_York> EDT"},
		// No zone ID: the offset is kept.
		{"", winter, longForm(winter, tokyo, "GMT+9"), "<now-env:CUTOFF local+09:00> GMT+9"},
		{"+09:00", winter, longForm(winter, time.FixedZone("", -5*3600), "GMT-5"), "<now-env:CUTOFF local-05:00> GMT-5"},
	}
	for _, c := range cases {
		st := &goldenState{started: time.Now(), nowEnv: map[string]time.Time{"CUTOFF": c.value}}
		l := newLayer(st, nil)
		l.zone = c.zone
		if got := string(l.runTimes([]byte(c.in))); got != c.want {
			t.Errorf("%s %s: got %s, want %s", c.zone, c.in, got, c.want)
		}
	}
}

func TestTimezoneArg(t *testing.T) {
	for in, want := range map[string]string{
		"stats . --report --timezone Asia/Tokyo --json": "Asia/Tokyo",
		"stats --timezone=UTC":                          "UTC",
		"stats --timezone UTC --timezone Europe/London": "Europe/London",
		"stats --json":                                  "",
	} {
		if got := timezoneArg(strings.Fields(in)); got != want {
			t.Errorf("%s: got %q, want %q", in, got, want)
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
