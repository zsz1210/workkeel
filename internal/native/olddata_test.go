package native

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// TestTaskTimelineUnrecordedReason checks user decision D7 R4: an event of a
// reason action without a recorded summary gets the fixed text and
// reason_source "unknown"; a review without a judgment has no outcome; other
// events keep Node's values.
func TestTaskTimelineUnrecordedReason(t *testing.T) {
	event := func(action string, fields ...any) jsv.Value {
		return jsv.O(append([]any{"action", action, "at", "2026-01-01T00:00:00.000Z", "state", "intake", "revision", nil}, fields...)...)
	}
	task := jsv.O("history", jsv.A(
		event("create"),
		event("claim", "summary", "Claimed"),
		event("release"),
		event("release", "summary", " "),
		event("handoff", "summary", "Delivered"),
		event("review", "summary", "Looks fine"),
		event("review", "judgment", "fail"),
		event("close", "summary", "Accepted"),
		event("cancel"),
	))
	type row struct {
		reason, outcome jsv.Value
		source          string
	}
	want := []row{
		{nil, nil, "unknown"},
		{"Claimed", nil, "event"},
		{unrecordedReason, nil, "unknown"},
		{unrecordedReason, nil, "unknown"},
		{"Delivered", nil, "event"},
		{"Looks fine", nil, "event"},
		{unrecordedReason, "fail", "unknown"},
		{"Accepted", nil, "event"},
		{unrecordedReason, nil, "unknown"},
	}
	got := taskTimeline(task)
	if len(got) != len(want) {
		t.Fatalf("timeline has %d events, want %d", len(got), len(want))
	}
	for i, w := range want {
		e := got[i]
		if !jsv.StrictEqual(jsv.Get(e, "reason"), w.reason) || !jsv.StrictEqual(jsv.Get(e, "outcome"), w.outcome) || jsv.Get(e, "reason_source") != w.source {
			t.Errorf("event %d: got %s, want reason %v outcome %v source %s", i, jsv.Compact(e), w.reason, w.outcome, w.source)
		}
	}
}

// TestPolicyEntryRiskStop checks the Run guard of 9a-F1 for init --policy
// and policy update: a policy Node 2.x would store with an unsupported
// pattern is the unsupported error; a supported one, one Node 2.x rejected
// itself and an unreadable file are left to the command's own stop.
func TestPolicyEntryRiskStop(t *testing.T) {
	dir := t.TempDir()
	policy := func(name, high string, extra string) {
		text := `{"schema_version":"workkeel.task-policy/v1","principals":["owner"],` +
			`"agents":[{"agent_id":"builder","principal_id":"owner"},{"agent_id":"reviewer","principal_id":"owner"}],` +
			`"approvers":["owner"],"review_separation":"distinct-agent"` + extra + `,"risk_paths":{"high":["deploy/**",` + high + `]}}`
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	policy("bad.json", `"src/[ab]/**"`, "")
	policy("good.json", `"src/{a,b}/**"`, "")
	policy("invalid.json", `"src/[ab]/**"`, `,"extra":true`)
	policy("number.json", `7`, "")
	s := &session{}
	for _, c := range []struct {
		command string
		action  jsv.Value
		file    string
		refused bool
	}{
		{"init", nil, "bad.json", true},
		{"policy", "update", "bad.json", true},
		{"policy", "show", "bad.json", false},
		{"init", nil, "good.json", false},
		{"policy", "update", "good.json", false},
		{"init", nil, "invalid.json", false},
		{"policy", "update", "number.json", false},
		{"init", nil, "missing.json", false},
	} {
		line := &commandLine{command: c.command, action: c.action, target: dir, options: map[string]any{"--policy": c.file}}
		err := s.unsupportedRiskStop(line)
		if refused := err != nil; refused != c.refused {
			t.Errorf("%s %v %s: err %v, want refused %v", c.command, c.action, c.file, err, c.refused)
		}
		if err != nil && !strings.HasPrefix(err.Error(), `Unsupported risk_paths pattern "src/[ab]/**" in the high tier: character classes`) {
			t.Errorf("%s %v %s: %v", c.command, c.action, c.file, err)
		}
	}
}
