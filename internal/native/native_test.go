package native

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// node runs an ES module snippet with `input` parsed from stdin and `src` the
// checkout's src/ directory URL, and returns its stdout. The Node modules are
// the specification these tests compare with.
func node(t *testing.T, script string, input any) []byte {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Fatalf("these tests compare with Node and need node on PATH: %v", err)
	}
	src, err := filepath.Abs(filepath.Join("..", "..", "src"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	prelude := "import fs from 'node:fs';\nimport { pathToFileURL } from 'node:url';\n" +
		"const src = pathToFileURL(" + jsv.QuoteString(src) + ").href;\n" +
		"const input = JSON.parse(fs.readFileSync(0, 'utf8'));\n"
	cmd := exec.Command("node", "--input-type=module", "-e", prelude+script)
	cmd.Stdin = strings.NewReader(string(data))
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	return out
}

func TestParseCommandLineMatchesNode(t *testing.T) {
	cases := [][]string{
		{"status"}, {"status", "--bogus"}, {"status", "-x"}, {"status", "-abc"}, {"status", "--id"}, {"status", "--json=1"},
		{"status", "--id", "-x"}, {"status", "--id", "--x"}, {"status", "--id", "-"}, {"status", "--id", "--"}, {"status", "--id=-x"},
		{"status", "--stale-after", "1", "--stale-after", "2"}, {"status", "a", "b"}, {"status", "--", "--json"}, {"status", "-"},
		{"status", "--no-json"}, {"task", "--id", "x", "show"}, {"status", "--project"}, {"status", "--json", "--json"},
		{"status", "--strict=false"}, {"status", "--id="}, {"--Id", "x"}, {"status", "-x=1"}, {"status", "--=x"}, {"status", "---x"},
		{"--=a=b"}, {"stats", "--project", "a", "--project", "b", "--report", "--cutoff=2026-01-01T00:00:00Z"},
		{"task", "show", ".", "--id", "a", "--id", "b"}, {"policy"}, {"--json"}, {}, {"task"}, {"stats", "--report", "--strict", "x"},
		{"status", "--évite"}, {"start", "--request", "brief.json", "dir"},
	}
	type result struct {
		Error       string          `json:"error"`
		Command     string          `json:"command"`
		Action      any             `json:"action"`
		Target      string          `json:"target"`
		TargetGiven bool            `json:"targetGiven"`
		Options     json.RawMessage `json:"options"`
		JSON        bool            `json:"json"`
	}
	out := node(t, `const { parseCommandLine } = await import(src + "/workkeel-cli-flags.mjs");
process.stdout.write(JSON.stringify(input.map(args => {
  try { return parseCommandLine(args); } catch (error) { return { error: error.message }; }
})));`, cases)
	var want []result
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	for i, args := range cases {
		var got result
		line, err := parseCommandLine(args)
		if err != nil {
			got.Error = err.Error()
		} else {
			options := jsv.NewObject()
			for _, k := range line.order {
				options.Set(k, line.options[k])
			}
			got = result{Command: line.command, Action: line.action, Target: line.target, TargetGiven: line.targetGiven,
				Options: json.RawMessage(jsv.Compact(options)), JSON: line.json}
		}
		if want[i].Error == "" {
			// Compare option sets as JSON objects; Node orders them by first use.
			var a, b map[string]any
			_ = json.Unmarshal(got.Options, &a)
			_ = json.Unmarshal(want[i].Options, &b)
			ga, _ := json.Marshal(a)
			wb, _ := json.Marshal(b)
			got.Options, want[i].Options = ga, wb
		}
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want[i])
		if string(g) != string(w) {
			t.Errorf("parseCommandLine(%q):\n go:   %s\n node: %s", args, g, w)
		}
	}
}

func TestToNumberMatchesNode(t *testing.T) {
	inputs := []string{"", " ", "1", " 2.5 ", "1e3", "-1", "+1", ".5", "5.", ".", "0x1F", "0X1f", "0b101", "0o17", "-0x1", "0x",
		"Infinity", "-Infinity", "+Infinity", "infinity", "NaN", "1_000", "1e", " 1 ", "0.000001", "abc", "1,5", "08", "1e400"}
	out := node(t, `process.stdout.write(JSON.stringify(input.map(s => { const n = Number(s); return Number.isNaN(n) ? "NaN" : String(n); })));`, inputs)
	var want []string
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	for i, s := range inputs {
		n := toNumber(s)
		got := jsString(n)
		if got != want[i] {
			t.Errorf("Number(%q) = %s, Node %s", s, got, want[i])
		}
	}
}

func TestParseDateMatchesNode(t *testing.T) {
	inputs := []string{"2026-11-29T00:00:00.000Z", "2026-11-29T00:00Z", "2026-11-29T23:59:59.999+09:00", "2024-02-29T12:00:00-05:30",
		"0001-01-01T00:00:00.000Z", "9999-12-31T23:59:59.999Z", "2026-01-01T00:00:00+23:59"}
	out := node(t, `process.stdout.write(JSON.stringify(input.map(s => [Date.parse(s), new Date(Date.parse(s)).toISOString()])));`, inputs)
	var want [][2]any
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	for i, s := range inputs {
		ms, err := parseDate(s)
		if err != nil {
			t.Fatalf("parseDate(%q): %v", s, err)
		}
		if ms != want[i][0].(float64) || toISOString(ms) != want[i][1].(string) {
			t.Errorf("parseDate(%q) = %v %s, Node %v %s", s, ms, toISOString(ms), want[i][0], want[i][1])
		}
	}
	for _, s := range []string{"2026-11-29 00:00:00Z", "2026-02-30T00:00:00Z", "2026-11-29T24:00:00Z", "2026-11-29t00:00:00z", "2026", "x"} {
		if _, err := parseDate(s); !isNeedNode(err) {
			t.Errorf("parseDate(%q) = %v, want a request for Node", s, err)
		}
	}
}

func TestDateTimeFormatMatchesAjv(t *testing.T) {
	inputs := []string{"2026-11-29T00:00:00Z", "2026-11-29t00:00:00z", "2026-11-29 00:00:00Z", "2026-11-29T00:00:00", "2026-02-29T00:00:00Z",
		"2024-02-29T00:00:00Z", "2026-11-29T23:59:60Z", "2026-11-29T08:59:60+09:00", "2026-11-29T00:00:00+0900", "2026-11-29T00:00:00+09",
		"2026-11-29T00:00:00.123456Z", "2026-13-01T00:00:00Z", "2026-11-29T00:00:00+24:00", "2026-11-29 00:00:00Z", "2026-11-29TT00:00:00Z"}
	out := node(t, `const { fullFormats } = await import(src + "/../node_modules/ajv-formats/dist/formats.js");
const validate = fullFormats["date-time"].validate;
process.stdout.write(JSON.stringify(input.map(s => validate(s))));`, inputs)
	var want []bool
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	for i, s := range inputs {
		if got := dateTimeFormat(s); got != want[i] {
			t.Errorf("date-time %q: go %v, ajv %v", s, got, want[i])
		}
	}
}

func TestSemverMatchesNode(t *testing.T) {
	inputs := []string{"2.1.0", "2.0.9", "2.2.0", "3.0.0", "1.9.9", "2.1.0-beta.1", "2.1.1-0", "v2.1.0", " 2.1.0 ", "=2.1.0", "2.1",
		"02.1.0", "2.1.0+build", "2.1.0-alpha.10", "9007199254740992.0.0", "2.1.0-01"}
	out := node(t, `const { cliCompatibility } = await import(src + "/workkeel-compat.mjs");
process.stdout.write(JSON.stringify(input.map(v => cliCompatibility(v))));`, inputs)
	var want []map[string]any
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	for i, v := range inputs {
		c := cliCompatibility(v)
		got := map[string]any{"status": c.status, "lock": c.lock, "cli": c.cli}
		if s, ok := c.nextAction.(string); ok {
			got["next_action"] = s
		}
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want[i])
		if string(g) != string(w) {
			t.Errorf("cliCompatibility(%q):\n go:   %s\n node: %s", v, g, w)
		}
	}
}

func TestFormatCutoffLocalMatchesNode(t *testing.T) {
	var zones []string
	for z := range icuZones {
		zones = append(zones, z)
	}
	sort.Strings(zones)
	// Instants across the sampled years, including both sides of common DST
	// changes and midnight and noon in several zones.
	var instants []float64
	for _, at := range []string{"2025-01-01T00:00:00.000Z", "2025-03-09T06:59:59.000Z", "2025-03-09T07:00:00.000Z", "2026-03-29T00:30:00.000Z",
		"2026-03-29T01:30:00.000Z", "2026-06-30T12:00:00.000Z", "2026-10-04T15:59:59.000Z", "2026-11-29T09:46:53.981Z", "2031-12-31T23:59:59.999Z",
		"2040-12-31T23:59:59.000Z"} {
		ms, err := parseDate(at)
		if err != nil {
			t.Fatal(err)
		}
		instants = append(instants, ms)
	}
	out := node(t, `const f = (tz, ms) => new Intl.DateTimeFormat("en-CA", { timeZone: tz, dateStyle: "full", timeStyle: "long" }).format(new Date(ms));
process.stdout.write(JSON.stringify(input.zones.map(z => input.instants.map(ms => f(z, ms)))));`, map[string]any{"zones": zones, "instants": instants})
	var want [][]string
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	mismatches := 0
	for i, z := range zones {
		for j, ms := range instants {
			got, err := formatCutoffLocal(ms, z)
			if err != nil {
				t.Fatalf("formatCutoffLocal(%s): %v", z, err)
			}
			if got != want[i][j] && mismatches < 20 {
				mismatches++
				t.Errorf("%s at %s: go %q, node %q", z, toISOString(ms), got, want[i][j])
			}
		}
	}
	if _, err := formatCutoffLocal(instants[0]-1, "UTC"); !isNeedNode(err) {
		t.Errorf("a cutoff before the sampled years must go to Node, got %v", err)
	}
	if _, err := formatCutoffLocal(instants[0], "US/Eastern"); !isNeedNode(err) {
		t.Errorf("a zone outside the table must go to Node, got %v", err)
	}
}

func TestGatewayHostMatchesNode(t *testing.T) {
	urls := []string{"http://127.1:4000", "http://127.0.0.1:4000", "https://api.example.com/v1", "http://localhost:8080",
		"http://[::1]:4000", "http://0x7f.0.0.1", "http://127.000.0.1", "http://2130706433", "https://example.com.",
		"https://a..b", "https://1.2.3.4", "http://10.0.0.1/x", "https://host.123", "https://123.example.com", "https://my-host.example"}
	out := node(t, `process.stdout.write(JSON.stringify(input.map(value => {
  try {
    const url = new URL(value);
    const loopback = ["localhost", "127.0.0.1", "[::1]"].includes(url.hostname);
    return { host: url.hostname, valid: !url.username && !url.password && !url.search && !url.hash &&
      (url.protocol === "https:" || url.protocol === "http:" && loopback) };
  } catch { return { host: null, valid: false }; }
})));`, urls)
	var want []struct {
		Host  *string `json:"host"`
		Valid bool    `json:"valid"`
	}
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	for i, u := range urls {
		host, valid, err := gatewayHost(u)
		if isNeedNode(err) {
			continue // Node answers for hosts WHATWG may rewrite.
		}
		if err != nil {
			t.Fatalf("gatewayHost(%q): %v", u, err)
		}
		if want[i].Host == nil || host != *want[i].Host || valid != want[i].Valid {
			t.Errorf("gatewayHost(%q) = %q %v, Node %v %v", u, host, valid, want[i].Host, want[i].Valid)
		}
	}
	for _, u := range []string{"http://127.1:4000", "http://0x7f.0.0.1", "http://127.000.0.1", "http://2130706433"} {
		if _, _, err := gatewayHost(u); !isNeedNode(err) {
			t.Errorf("gatewayHost(%q) must go to Node, got %v", u, err)
		}
	}
}
