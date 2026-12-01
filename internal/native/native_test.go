package native

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// node returns the stdout of an ES module snippet with `input` parsed from
// stdin and `src` the checkout's src/ directory URL. The Node modules are the
// specification these tests compare with; their answers are stored (see
// nodeAnswer), so Node runs only in check and record mode.
func node(t *testing.T, script string, input any) []byte {
	t.Helper()
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return nodeAnswer(t, script, data, "", func() []byte { return runNode(t, script, data) })
}

// nodeIn is node for a snippet whose input and answer name the directory
// dir (a t.TempDir): stored answers name it $TEMP (see hiddenDir).
func nodeIn(t *testing.T, dir, script string, input any) []byte {
	t.Helper()
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return nodeAnswer(t, script, data, "", func() []byte { return runNode(t, script, data) }, hiddenDir{dir, "$TEMP"})
}

// runNode runs the snippet with Node.
func runNode(t *testing.T, script string, data []byte) []byte {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Fatalf("these tests compare with Node and need node on PATH: %v", err)
	}
	src, err := filepath.Abs(filepath.Join("..", "..", "src"))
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
