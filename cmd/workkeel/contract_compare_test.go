package main

import (
	"strings"
	"testing"
)

// The normalization replaces only the documented fields; any other change
// between a Node and a Go run must still be reported.
func TestNormalizeOnlyNamedFields(t *testing.T) {
	a := `{"at":"2026-01-01T00:00:00.000Z","created_at": "2026-01-01T00:00:00Z","claim":{"id":"claim-8ed7d83a-910e-4c39-88b1-706aca25e613"},` +
		`"hash":"` + strings.Repeat("a", 64) + `","record_sha256":"` + strings.Repeat("b", 64) + `","elapsed_ms": 12,` +
		`"phases": {"waiting": 3, "review": 4},"request_sha256":"` + strings.Repeat("c", 64) + `","version":1}`
	b := `{"at":"2026-11-29T07:42:12.507Z","created_at": "2026-11-29T07:42:12.507Z","claim":{"id":"claim-13e9215a-c993-445e-89ee-7921460c87bf"},` +
		`"hash":"` + strings.Repeat("d", 64) + `","record_sha256":"` + strings.Repeat("e", 64) + `","elapsed_ms": 900,` +
		`"phases": {"waiting": 800, "review": 100},"request_sha256":"` + strings.Repeat("c", 64) + `","version":1}`
	if problems := compareText("stdout", []byte(a), []byte(b)); problems != nil {
		t.Fatalf("documented fields not normalized:\n%s", strings.Join(problems, "\n"))
	}

	for name, changed := range map[string]string{
		"request hash": strings.Replace(b, strings.Repeat("c", 64), strings.Repeat("f", 64), 1),
		"version":      strings.Replace(b, `"version":1`, `"version":2`, 1),
		"phase key":    strings.Replace(b, `"review": 100`, `"rework": 100`, 1),
		"time format":  strings.Replace(b, `"2026-11-29T07:42:12.507Z","created_at"`, `"2026-11-29","created_at"`, 1),
		"key order":    strings.Replace(b, `"request_sha256":"`+strings.Repeat("c", 64)+`","version":1`, `"version":1,"request_sha256":"`+strings.Repeat("c", 64)+`"`, 1),
		"whitespace":   strings.Replace(b, `"elapsed_ms": 900`, `"elapsed_ms":900`, 1),
	} {
		if compareText("stdout", []byte(a), []byte(changed)) == nil {
			t.Errorf("%s: difference was hidden by normalization", name)
		}
	}

	// A phase name outside a "phases" object is an ordinary field.
	outside := func(n string) []byte { return []byte(strings.Replace(a, `"version":1`, `"waiting":`+n, 1)) }
	if compareText("stdout", outside("1"), outside("2")) == nil {
		t.Error("a number outside phases was normalized")
	}
}

func TestCompareTreesReportsDifferences(t *testing.T) {
	base := map[string]contractFile{
		"workkeel.lock":     {mode: 0o644, data: []byte("{}\n")},
		"workkeelw.mjs":     {mode: 0o755, data: []byte("run\n")},
		".git/workkeel/req": {mode: 0o644, data: []byte(`{"at":"2026-01-01T00:00:00Z"}`)},
	}
	clone := func() map[string]contractFile {
		c := map[string]contractFile{}
		for k, v := range base {
			c[k] = v
		}
		return c
	}
	same := clone()
	same[".git/workkeel/req"] = contractFile{mode: 0o644, data: []byte(`{"at":"2026-11-29T07:42:12.507Z"}`)}
	if problems := compareTrees(base, same); problems != nil {
		t.Fatalf("equal trees reported: %v", problems)
	}

	cases := map[string]func(map[string]contractFile){
		"extra file":   func(m map[string]contractFile) { m[".ai-org/work-items/x.json"] = contractFile{mode: 0o644} },
		"missing file": func(m map[string]contractFile) { delete(m, "workkeel.lock") },
		"mode":         func(m map[string]contractFile) { m["workkeelw.mjs"] = contractFile{mode: 0o644, data: []byte("run\n")} },
		"content":      func(m map[string]contractFile) { m["workkeel.lock"] = contractFile{mode: 0o644, data: []byte("{ }\n")} },
	}
	for name, change := range cases {
		changed := clone()
		change(changed)
		if compareTrees(base, changed) == nil {
			t.Errorf("%s: not reported", name)
		}
	}
}
