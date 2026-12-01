package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestTemplateOfMarksDifferingWords(t *testing.T) {
	ids := &slotIDs{ids: map[string]int{}}
	got, err := templateOf(ids, [][]byte{
		[]byte(`{"revision": "aaaa", "head": "aaaa", "n": 1}`),
		[]byte(`{"revision": "bbbb", "head": "bbbb", "n": 1}`),
		[]byte(`{"revision": "cccc", "head": "cccc", "n": 1}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	// One value in every recording: one slot number, kept text exact.
	if want := `{"revision": "<volatile-1>", "head": "<volatile-1>", "n": 1}`; string(got) != want {
		t.Fatalf("template %s, want %s", got, want)
	}
	// Recordings that differ in more than single words are refused.
	if _, err := templateOf(ids, [][]byte{[]byte(`["a"]`), []byte(`["a", "b"]`)}); err == nil {
		t.Fatal("a structural difference was turned into a template")
	}
	if _, err := templateOf(ids, [][]byte{[]byte(`a-b`), []byte(`a.b`)}); err == nil {
		t.Fatal("a different separator was turned into a template")
	}
}

func TestMatchTemplate(t *testing.T) {
	tmpl := []byte(`{"revision": "<volatile-1>", "head": "<volatile-1>", "id": "<volatile-2>"}`)
	values := map[string]string{}
	if ok, why := matchTemplate(tmpl, []byte(`{"revision": "abc", "head": "abc", "id": "x"}`), values); !ok {
		t.Fatalf("no match: %s", why)
	}
	// The same slot number must hold the same value.
	if ok, _ := matchTemplate(tmpl, []byte(`{"revision": "abc", "head": "abd", "id": "x"}`), map[string]string{}); ok {
		t.Fatal("one slot number matched two values")
	}
	// Values carry over to later texts of the step.
	if ok, _ := matchTemplate([]byte(`rev <volatile-1>`), []byte(`rev zzz`), values); ok {
		t.Fatal("a slot value was not kept across texts")
	}
	// Literal text and the slot boundary stay exact.
	for _, got := range []string{
		`{"revision": "abc", "head": "abc", "id": "x", "extra": 1}`,
		`{"revision": "a-c", "head": "a-c", "id": "x"}`,
		`{"revision": "", "head": "", "id": "x"}`,
		`{"Revision": "abc", "head": "abc", "id": "x"}`,
	} {
		if ok, _ := matchTemplate(tmpl, []byte(got), map[string]string{}); ok {
			t.Errorf("%s matched", got)
		}
	}
}

func TestCompareTemplateDiffShowsOnlyRealDifferences(t *testing.T) {
	tmpl := []byte("rev <volatile-1>\nexit 0\n")
	problems := compareTemplate("stdout", tmpl, []byte("rev 1234\nexit 1\n"), map[string]string{})
	if len(problems) != 1 || strings.Contains(problems[0], "1234") || !strings.Contains(problems[0], "+exit 1") {
		t.Fatalf("problems %q", problems)
	}
}

func TestRunTimes(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Millisecond)
	st := &goldenState{source: []byte("cutoff 2026-01-01T00:00:00Z"), started: now.Add(-time.Minute), nowEnv: map[string]time.Time{"CUTOFF": now.Add(time.Hour)}}
	iso := func(t time.Time) string { return t.Format("2006-01-02T15:04:05.000Z") }
	local := now.Add(time.Hour)
	ampm := "a.m."
	if local.Hour() >= 12 {
		ampm = "p.m."
	}
	cases := map[string]string{
		iso(now.Add(time.Hour)):                  "<now-env:CUTOFF>",
		iso(now.Add(time.Hour - 7*24*time.Hour)): "<now-env:CUTOFF-7d>",
		iso(now):                                 "<run-time>",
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
		if got := string(st.runTimes([]byte(in))); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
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
		!strings.Contains(got, `"waiting": 1000, "implementation": <since:2026-11-29T07:42:13.000Z>`) {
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
