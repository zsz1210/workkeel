package native

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Unit tests for the batch 5b read-only commands: task assess, task
// evidence-check, runtime plan and skills audit. The contract scripts compare
// whole commands with Node; these compare the helpers.

func TestGatewayHrefMatchesNode(t *testing.T) {
	urls := []string{"http://localhost:4000", "http://localhost:4000/", "http://localhost:0080/v1", "https://api.example.com:443/v1/",
		"https://api.example.com:0443", "http://127.0.0.1:80/a/./b/../c", "http://localhost/a/..", "http://localhost/a/.",
		"http://localhost/..", "http://localhost/./", "http://localhost/a//b/", "http://localhost/a/b/..//", "https://h.example:65535/x~y_z-1.2",
		"http://localhost:00000", "https://h.example/a/../../b", "https://h.example/.../x"}
	out := node(t, `process.stdout.write(JSON.stringify(input.map(value => new URL(value).href)));`, urls)
	var want []string
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	for i, u := range urls {
		got, err := gatewayHref(u)
		if err != nil {
			t.Fatalf("gatewayHref(%q): %v", u, err)
		}
		if got != want[i] {
			t.Errorf("gatewayHref(%q) = %q, Node %q", u, got, want[i])
		}
	}
	for _, u := range []string{"http://localhost:99999", "http://Localhost", "http://localhost/a%2e"} {
		if _, err := gatewayHref(u); !isNeedNode(err) {
			t.Errorf("gatewayHref(%q) must go to Node, got %v", u, err)
		}
	}
}

func TestCodexModelConnectionParamsMatchesNode(t *testing.T) {
	inputs := []string{
		`{"kind":"native"}`,
		`{"kind":"native","api_key":"x"}`,
		`{"kind":"codex-subscription","model":"gpt-5","effort":"high"}`,
		`{"kind":"codex-subscription","model":"-gpt","effort":"high"}`,
		`{"kind":"codex-subscription","model":"gpt","effort":"none"}`,
		`{"kind":"codex-subscription","model":"gpt","effort":"low","extra":1}`,
		`{"kind":"gateway","provider":"litellm","base_url":"http://localhost:4000/v1/","model":"m","selection":"fixed","credential_env":"K"}`,
		`{"base_url":"https://h.example","kind":"gateway","provider":"openai-compatible","model":" m ","selection":"fixed","credential_env":"_A1"}`,
		`{"kind":"gateway","provider":"other","base_url":"http://localhost","model":"m","selection":"fixed","credential_env":"K"}`,
		`{"kind":"gateway","provider":"litellm","base_url":"http://localhost","model":" ","selection":"fixed","credential_env":"K"}`,
		`{"kind":"gateway","provider":"litellm","base_url":"http://localhost","model":"m","selection":"auto","credential_env":"K"}`,
		`{"kind":"gateway","provider":"litellm","base_url":"http://localhost","model":"m","selection":"fixed","credential_env":"k"}`,
		`{"kind":"gateway","provider":"litellm","base_url":"http://remote.example","model":"m","selection":"fixed","credential_env":"K"}`,
		`{"kind":"gateway","provider":"litellm","base_url":"http://localhost","model":"m","selection":"fixed"}`,
	}
	// Node parses each JSON text itself, keeping its key order.
	out := node(t, `const { codexModelConnectionParams } = await import(src + "/workkeel-runtime.mjs");
process.stdout.write(JSON.stringify(input.map(text => { try { return { ok: codexModelConnectionParams(JSON.parse(text)) }; } catch (e) { return { error: e.message }; } })));`, inputs)
	want, err := jsv.Parse(string(out))
	if err != nil {
		t.Fatal(err)
	}
	wantList, _ := jsv.Arr(want)
	for i, s := range inputs {
		doc, err := jsv.Parse(s)
		if err != nil {
			t.Fatal(err)
		}
		params, err := codexModelConnectionParams(doc)
		var got *jsv.Object
		if err != nil {
			got = jsv.O("error", errorMessage(err))
		} else {
			got = jsv.O("ok", params)
		}
		if jsv.Compact(got) != jsv.Compact(wantList[i]) {
			t.Errorf("codexModelConnectionParams(%s) = %s, Node %s", s, jsv.Compact(got), jsv.Compact(wantList[i]))
		}
	}
}

func TestAssessInputMatchesAjv(t *testing.T) {
	pin := `{"path":"a","sha256":"` + string(make64('a')) + `"}`
	env := `{"tests":[` + pin + `],"oracles":[` + pin + `],"inputs":[` + pin + `],"runtime":[{"name":"n","version":"1"}],"tools":[{"name":"t","version":"1"}],"packages":[],"command":"c","configuration":[]}`
	inputs := []string{
		`{}`, `[]`, `null`, `1`, `{"schema_version":"workkeel.review-assessment-input/v1"}`, `{"schema_version":"x"}`,
		`{"schema_version":"workkeel.review-assessment-input/v1","extra":1}`,
		`{"schema_version":"workkeel.review-assessment-input/v1","blockers":["a","b"]}`,
		`{"schema_version":"workkeel.review-assessment-input/v1","blockers":["a","a"]}`,
		`{"schema_version":"workkeel.review-assessment-input/v1","blockers":[" "]}`,
		`{"schema_version":"workkeel.review-assessment-input/v1","blockers":["\u00a0"]}`,
		`{"schema_version":"workkeel.review-assessment-input/v1","blockers":["\ufeff"]}`,
		`{"schema_version":"workkeel.review-assessment-input/v1","blockers":["\u180e"]}`,
		`{"schema_version":"workkeel.review-assessment-input/v1","blockers":["\ud800"]}`,
		`{"schema_version":"workkeel.review-assessment-input/v1","blockers":[1]}`,
		`{"schema_version":"workkeel.review-assessment-input/v1","candidate_revision":"` + string(make64('a'))[:40] + `"}`,
		`{"schema_version":"workkeel.review-assessment-input/v1","candidate_revision":"` + string(make64('A'))[:40] + `"}`,
		`{"schema_version":"workkeel.review-assessment-input/v1","candidate_revision":"` + string(make64('a'))[:41] + `"}`,
		`{"schema_version":"workkeel.review-assessment-input/v1","current":` + env + `}`,
		`{"schema_version":"workkeel.review-assessment-input/v1","current":{"tests":[]}}`,
		`{"schema_version":"workkeel.review-assessment-input/v1","measurements":[{"id":"m","dimensions":{},"coverage":[],"status":"pass","provenance":{}}]}`,
		`{"schema_version":"workkeel.review-assessment-input/v1","measurements":[` + measurementJSON(env, "0") + `]}`,
		`{"schema_version":"workkeel.review-assessment-input/v1","measurements":[` + measurementJSON(env, "null") + `]}`,
		`{"schema_version":"workkeel.review-assessment-input/v1","measurements":[` + measurementJSON(env, "1.5") + `]}`,
		`{"schema_version":"workkeel.review-assessment-input/v1","measurements":[` + measurementJSON(env, "1e400") + `]}`,
		`{"schema_version":"workkeel.review-assessment-input/v1","measurements":[` + measurementJSON(env, "-0") + `]}`,
		`{"schema_version":"workkeel.review-assessment-input/v1","measurements":[` + measurementJSON(env, `"0"`) + `]}`,
	}
	out := node(t, `const { Ajv } = await import(src + "/../node_modules/ajv/dist/ajv.js");
const text = { type: 'string', minLength: 1, maxLength: 2000, pattern: '\\S' };
const digest = { type: 'string', pattern: '^[a-f0-9]{64}$' };
const revision = { type: 'string', pattern: '^(?:[a-f0-9]{40}|[a-f0-9]{64})$' };
const object = properties => ({ type: 'object', properties, required: Object.keys(properties), additionalProperties: false });
const list = (items, minItems = 0) => ({ type: 'array', items, minItems, maxItems: 64, uniqueItems: true });
const pin = object({ path: text, sha256: digest });
const versions = list(object({ name: text, version: text }));
const environment = { tests: list(pin, 1), oracles: list(pin, 1), inputs: list(pin, 1),
  runtime: { ...versions, minItems: 1 }, tools: { ...versions, minItems: 1 }, packages: versions, command: text, configuration: list(pin) };
const measurement = object({ id: text, dimensions: object({ candidate_revision: revision, contract_sha256: digest, policy_sha256: digest,
    dependency_snapshot_sha256: digest, ...environment }),
  coverage: list(object({ criterion: text, extent: { enum: ['complete', 'partial'] } }), 1),
  status: { enum: ['pass', 'fail', 'incomplete', 'unknown'] },
  provenance: object({ kind: { enum: ['captured', 'asserted', 'unknown'] }, source: text,
    actor: object({ agent_id: text, principal_id: text }), files: list(pin), completed: { type: 'boolean' }, exit_code: { type: ['integer', 'null'] } }) });
const schema = { type: 'object', additionalProperties: false, properties: {
  schema_version: { const: 'workkeel.review-assessment-input/v1' }, candidate_revision: revision,
  impact_ref: text, current: object(environment), measurements: list(measurement), blockers: list(text) } };
const validate = new Ajv({ strict: true, allErrors: true }).compile(schema);
process.stdout.write(JSON.stringify(input.map(t => validate(JSON.parse(t)))));`, inputs)
	var want []bool
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	for i, s := range inputs {
		doc, err := jsv.Parse(s)
		if err != nil {
			t.Fatal(err)
		}
		if got := validAssessInput(doc); got != want[i] {
			t.Errorf("validAssessInput(%s) = %v, Ajv %v", s, got, want[i])
		}
	}
}

func make64(c byte) []byte {
	b := make([]byte, 64)
	for i := range b {
		b[i] = c
	}
	return b
}

func measurementJSON(env, exitCode string) string {
	digest := `"` + string(make64('b')) + `"`
	var dims map[string]any
	_ = json.Unmarshal([]byte(env), &dims)
	dims["candidate_revision"] = string(make64('c'))[:40]
	for _, k := range []string{"contract_sha256", "policy_sha256", "dependency_snapshot_sha256"} {
		dims[k] = string(make64('d'))
	}
	d, _ := json.Marshal(dims)
	return `{"id":"m","dimensions":` + string(d) + `,"coverage":[{"criterion":"c","extent":"complete"}],"status":"pass",` +
		`"provenance":{"kind":"captured","source":"s","actor":{"agent_id":"a","principal_id":"p"},"files":[{"path":"f","sha256":` + digest + `}],"completed":true,"exit_code":` + exitCode + `}}`
}

func TestVersionUnknownMatchesNode(t *testing.T) {
	inputs := []string{"unknown", "UNKNOWN", " Latest ", "*", "unresolved", "un\u212Anown", "unKnown", "unreſolved", "1.0", "latest\n", "\u00a0*\u00a0", "", "unknownx"}
	out := node(t, `process.stdout.write(JSON.stringify(input.map(v => /^(?:unknown|latest|\*|unresolved)$/i.test(v.trim()))));`, inputs)
	var want []bool
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	for i, v := range inputs {
		if got := contains(unknownVersion, asciiLower(jsv.Trim(v))); got != want[i] {
			t.Errorf("version %q unknown = %v, Node %v", v, got, want[i])
		}
	}
}

func TestSameDimension(t *testing.T) {
	parse := func(s string) jsv.Value {
		v, err := jsv.Parse(s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	cases := []struct {
		a, b     string
		same     bool
		needNode bool
	}{
		{`[{"name":"a","version":"1"},{"name":"b","version":"1"}]`, `[{"name":"b","version":"1"},{"name":"a","version":"1"}]`, true, false},
		{`[{"name":"a","version":"1"}]`, `[{"name":"a","version":"2"}]`, false, false},
		{`[{"name":"a","version":"1"}]`, `[{"version":"1","name":"a"}]`, false, false},
		{`[{"name":"a","version":"1"},{"name":"b","version":"1"}]`, `[{"name":"a","version":"1"}]`, false, false},
		{`[{"name":"é","version":"1"},{"name":"e","version":"1"}]`, `[{"name":"é","version":"1"},{"name":"e","version":"1"}]`, true, false},
		{`[{"name":"é","version":"1"},{"name":"e","version":"1"}]`, `[{"name":"e","version":"1"},{"name":"é","version":"1"}]`, false, true},
		{`[{"name":"a-b","version":"1"},{"name":"ab","version":"1"}]`, `[{"name":"ab","version":"1"},{"name":"a-b","version":"1"}]`, false, true},
		{`[{"name":"A","version":"1"},{"name":"a","version":"1"}]`, `[{"name":"a","version":"1"},{"name":"A","version":"1"}]`, false, true},
		{`"npm test"`, `"npm test"`, true, false},
		{`"npm test"`, `"npm run"`, false, false},
	}
	for _, c := range cases {
		same, err := sameDimension(parse(c.a), parse(c.b))
		if c.needNode {
			if !isNeedNode(err) {
				t.Errorf("sameDimension(%s, %s) must go to Node, got %v %v", c.a, c.b, same, err)
			}
			continue
		}
		if err != nil || same != c.same {
			t.Errorf("sameDimension(%s, %s) = %v %v, want %v", c.a, c.b, same, err, c.same)
		}
	}
}

func TestWriterRecordShape(t *testing.T) {
	actor := func() *jsv.Object { return jsv.O("agent_id", "builder", "principal_id", "owner") }
	refs := func() []jsv.Value { return []jsv.Value{jsv.O("path", "e", "source", "candidate")} }
	delivery := func() *jsv.Object {
		return jsv.O("revision", "abc", "summary", "s", "implementer", actor(), "claim_id", "claim-1", "evidence", refs(), "unresolved", jsv.A("u"))
	}
	review := func() *jsv.Object {
		return jsv.O("actor", jsv.O("agent_id", "reviewer", "principal_id", "owner"), "revision", "abc", "judgment", "fail", "summary", "s", "evidence", refs())
	}
	base := func() *jsv.Object {
		return jsv.O("contract", jsv.O("environment", jsv.O("cwd", "."), "authorization", jsv.O("approved_by", "owner")),
			"authority_pins", []jsv.Value{jsv.O("path", "a.md", "sha256", "x")}, "claim", nil, "base_revision", "abc", "dependency_pins", nil,
			"attempts", []jsv.Value{
				jsv.O("kind", "rejected", "base_revision", "abc", "delivery", delivery(), "review", review(), "summary", "s", "rework_mode", "source"),
				jsv.O("kind", "released", "claim", jsv.O("id", "claim-0", "actor", actor(), "at", "2026-01-01T00:00:00.000Z"), "base_revision", "abc",
					"pre_claim", jsv.O("base_revision", "a", "head_revision", "b", "commits", []jsv.Value{jsv.O("revision", "b", "subject", "s")}), "summary", "s")},
			"delivery", delivery(), "review", nil, "closeout", nil, "state", "test")
	}
	if err := writerRecordShape(base()); err != nil {
		t.Fatalf("a well-formed record: %v", err)
	}
	for name, edit := range map[string]func(*jsv.Object){
		"null environment": func(o *jsv.Object) { jsv.Obj(o.Get("contract")).Set("environment", nil) },
		"pin without path": func(o *jsv.Object) { o.Set("authority_pins", []jsv.Value{jsv.O("sha256", "x")}) },
		"pins not a list":  func(o *jsv.Object) { o.Set("authority_pins", "a.md") },
		"numeric base":     func(o *jsv.Object) { o.Set("base_revision", 1.0) },
		"attempts missing": func(o *jsv.Object) { o.Delete("attempts") },
		"attempts object":  func(o *jsv.Object) { o.Set("attempts", jsv.NewObject()) },
		"null attempt":     func(o *jsv.Object) { o.Set("attempts", []jsv.Value{nil}) },
		"unknown attempt kind": func(o *jsv.Object) {
			o.Set("attempts", []jsv.Value{jsv.O("kind", "other", "base_revision", nil, "summary", "s")})
		},
		"rejected null delivery": func(o *jsv.Object) { jsv.Obj(mustArr(o.Get("attempts"))[0]).Set("delivery", nil) },
		"released bad claim":     func(o *jsv.Object) { jsv.Obj(mustArr(o.Get("attempts"))[1]).Set("claim", jsv.O("id", "c")) },
		"bad pre-claim":          func(o *jsv.Object) { o.Set("pre_claim", jsv.O("base_revision", "a")) },
		"null evidence":          func(o *jsv.Object) { jsv.Obj(o.Get("delivery")).Set("evidence", []jsv.Value{nil}) },
		"evidence object":        func(o *jsv.Object) { jsv.Obj(o.Get("delivery")).Set("evidence", jsv.NewObject()) },
		"evidence bad source":    func(o *jsv.Object) { jsv.Obj(o.Get("delivery")).Set("evidence", []jsv.Value{jsv.O("path", "e")}) },
		"null implementer":       func(o *jsv.Object) { jsv.Obj(o.Get("delivery")).Set("implementer", nil) },
		"string delivery":        func(o *jsv.Object) { o.Set("delivery", "x") },
		"unresolved string":      func(o *jsv.Object) { jsv.Obj(o.Get("delivery")).Set("unresolved", "open") },
		"unresolved number":      func(o *jsv.Object) { jsv.Obj(o.Get("delivery")).Set("unresolved", jsv.A(1.0)) },
		"revision missing":       func(o *jsv.Object) { jsv.Obj(o.Get("delivery")).Delete("revision") },
		"review bad judgment": func(o *jsv.Object) {
			o.Set("review", jsv.O("actor", actor(), "revision", "abc", "judgment", "maybe", "summary", "s", "evidence", refs()))
		},
		"closeout no actor":      func(o *jsv.Object) { o.Set("closeout", jsv.O("summary", "s", "evidence", refs())) },
		"claim missing key":      func(o *jsv.Object) { o.Delete("claim") },
		"claim without actor":    func(o *jsv.Object) { o.Set("claim", jsv.O("id", "c", "at", "t")) },
		"dependency pins string": func(o *jsv.Object) { o.Set("dependency_pins", "x") },
		"released with a delivery": func(o *jsv.Object) {
			jsv.Obj(mustArr(o.Get("attempts"))[1]).Set("delivery", jsv.O("evidence", jsv.A(nil)))
		},
		"rejected with an extra key": func(o *jsv.Object) { jsv.Obj(mustArr(o.Get("attempts"))[0]).Set("claim", nil) },
		"risk without a tier":        func(o *jsv.Object) { jsv.Obj(o.Get("delivery")).Set("risk", jsv.O("escalated_from", "low")) },
		"risk of an unknown tier":    func(o *jsv.Object) { jsv.Obj(o.Get("delivery")).Set("risk", jsv.O("tier", "severe")) },
	} {
		item := base()
		edit(item)
		if err := writerRecordShape(item); !isNeedNode(err) {
			t.Errorf("%s: want a hand-off, got %v", name, err)
		}
	}
}

func TestCompletionEvidenceRejectsLoneSurrogates(t *testing.T) {
	dir := t.TempDir()
	root, err := realpath(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "a.md"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256Hex([]byte("a"))
	read := []jsv.Value{"docs"}
	ok, _, err := completionEvidence(root, "t", read, jsv.O("path", "docs/a.md", "sha256", sum))
	if err != nil || !ok {
		t.Fatalf("plain evidence: %v %v", ok, err)
	}
	for _, ref := range []jsv.Value{
		jsv.O("path", "docs/\xed\xa0\x80.md", "sha256", sum), jsv.O("path", "docs/a.md", "sha256", jsv.A(sum)),
		jsv.O("path", "docs\\a.md", "sha256", sum), jsv.O("path", "other/a.md", "sha256", sum), nil, "docs/a.md",
		jsv.O("path", "docs/a.md", "sha256", sum, "kind", "screenshot"),
	} {
		if ok, _, err := completionEvidence(root, "t", read, ref); ok || err != nil {
			t.Errorf("evidence %s: got %v %v, want a caught failure", jsv.Compact(ref), ok, err)
		}
	}
}

func TestAuditReadableLoneSurrogate(t *testing.T) {
	dir := t.TempDir()
	if ok, err := auditReadable(dir, "skills/\xed\xa0\x80/SKILL.md", false); ok || err != nil {
		t.Errorf("a lone surrogate path must not read: %v %v", ok, err)
	}
}

// TestGitMaxBufferCountsDecodedText is the review 1 regression: with the
// default encoding, execFile counts Buffer.byteLength of the decoded text
// against maxBuffer, so each invalid byte counts as the 3-byte U+FFFD; with
// encoding "buffer" it counts the bytes. 349525 invalid bytes decode to
// 1048575 bytes, one more exceeds 1 MiB.
func TestGitMaxBufferCountsDecodedText(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\nhead -c \"$1\" /dev/zero | tr '\\000' '\\377'\n[ \"$2\" = err ] && head -c \"$1\" /dev/zero | tr '\\000' '\\377' >&2\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	env := []string{"PATH=" + dir + ":/usr/bin:/bin"}
	const limit = 1024 * 1024
	for _, c := range []struct {
		n        string
		stream   string
		raw      bool
		needNode bool
	}{
		{"349525", "", false, false}, {"349526", "", false, true}, {"349526", "err", false, true},
		{"1048576", "", true, false}, {"1048577", "", true, true}, {"349526", "err", true, false},
	} {
		_, err := runGitOutput([]string{c.n, c.stream}, env, limit, c.raw)
		if isNeedNode(err) != c.needNode {
			t.Errorf("%s bytes (stream %q, raw %v): err %v, want hand-off %v", c.n, c.stream, c.raw, err, c.needNode)
		}
	}
	if got := outputLength([]byte{0xff, 'a', 0xe2, 0x82}, false); got != 7 {
		t.Errorf("outputLength of invalid UTF-8 = %d, want 7", got)
	}
}
