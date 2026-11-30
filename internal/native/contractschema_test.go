package native

import (
	"encoding/json"
	"math/rand"
	"strconv"
	"strings"
	"testing"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// baseContract is a schema-valid task contract that uses every optional
// shape: a handoff, actors, an environment and an authorization.
const baseContract = `{"schema_version":"workkeel.task-contract/v2","id":"t-1","goal":"Write the guide",
"scope":{"include":["docs"],"exclude":[]},"actor":{"agent_id":"builder","principal_id":"owner"},"state":"build",
"dependencies":["t-0"],"acceptance":{"criteria":["The guide exists"],"evidence":["docs/guide.md"]},
"verification":{"risk_tier":"standard","separation":"distinct-agent","implementer":{"agent_id":"builder","principal_id":"owner"},
"reviewer":null,"candidate_revision":"0123456789abcdef0123456789abcdef01234567"},
"handoff":{"from_actor":{"agent_id":"builder","principal_id":null},"to_actor":null,"revision":"0123456789abcdef0123456789abcdef01234567",
"summary":"Done","evidence":["docs/guide.md"],"unresolved":[],"next_action":null},
"environment":{"cwd":".","read_paths":["."],"write_paths":["docs"],"tools":["git"],"resources":[],
"network":{"mode":"allowlist","hosts":["api.example.com"]},"external_actions":[],
"data":{"classification":"internal","model_access":"approved-connection","policy_refs":["policy.md"]}},
"authorization":{"approved_by":"owner","approval_ref":"approval.md","operations":["read","write"],"expires_at":"2030-01-01T00:00:00Z"},
"skills":["skills/a.md"],
"execution":{"runtime":{"kind":"adapter","adapter_id":"codex-app-server","required_features":[]},
"model_connection":{"kind":"gateway","provider":"litellm","base_url":"https://api.example.com/v1","model":"m","selection":"fixed","credential_env":"API_KEY"}}}`

// schemaProbeValues are the replacement values the corpus puts at each path:
// every JSON type, blank and white-space strings (JavaScript and not),
// identifier and revision edge cases, arrays with duplicates, and dates.
var schemaProbeValues = []string{
	`null`, `true`, `false`, `0`, `1.5`, `-0`, `""`, `" "`, `"\u00a0"`, `"\ufeff"`, `"\u200b"`, `"\u2028"`, `"\u180e"`, `"\u0085"`,
	`"x"`, `"A"`, `"-a"`, `".a"`, `"a b"`, `"a.b_c-D9"`, `"a\n"`, `"\ud800"`, `"é"`, `"😀"`,
	`"0123456789abcdef0123456789abcdef01234567"`, `"0123456789ABCDEF0123456789abcdef01234567"`,
	`"0123456789abcdef0123456789abcdef0123456"`, `"` + strings.Repeat("a", 64) + `"`, `"` + strings.Repeat("a", 52) + `"`,
	`[]`, `[""]`, `["x"]`, `["x","x"]`, `["x","y"]`, `["x",1]`, `[null]`, `[["x"]]`, `["read"]`, `["read","read"]`, `["read","bogus"]`,
	`{}`, `{"agent_id":"a","principal_id":null}`, `{"agent_id":"a"}`, `{"agent_id":"a","principal_id":"b","x":1}`,
	`{"kind":"native"}`, `{"kind":"native","x":1}`, `{"kind":"policy","policy_ref":"p.md"}`, `{"kind":"policy"}`,
	`{"kind":"codex-subscription","model":"gpt","effort":"high"}`, `{"kind":"codex-subscription","model":"gpt","effort":"huge"}`,
	`{"kind":"gateway","provider":"litellm","base_url":"x","model":"m","selection":"fixed","credential_env":"K"}`,
	`{"kind":"gateway","provider":"litellm","base_url":"x","model":"m","selection":"fixed","credential_env":"9K"}`,
	`{"kind":"bogus"}`, `{"kind":null}`, `{"kind":["native"]}`,
	`"2026-01-01T00:00:00Z"`, `"2026-01-01t00:00:00z"`, `"2026-01-01 00:00:00+09:00"`, `"2026-01-01T00:00:00"`,
	`"2026-02-29T00:00:00Z"`, `"2024-02-29T00:00:00Z"`, `"2026-13-01T00:00:00Z"`, `"2026-01-01T24:00:00Z"`,
	`"2026-12-31T23:59:60Z"`, `"2026-12-31T23:59:60+01:00"`, `"2026-01-01T00:00:00.123456+0530"`, `"2026-01-01T00:00:00+24:00"`,
	`"2026-01-01\u00a000:00:00Z"`, `"2026-01-01TT00:00:00Z"`, `"2026-01-01"`,
	`"intake"`, `"done"`, `"standard"`, `"distinct-principal"`, `"none"`, `"allowlist"`, `"public"`, `"host-owned"`, `"adapter"`,
	`"workkeel.task-contract/v1"`, `"workkeel.task-contract/v2"`, `"API_KEY"`, `"_"`, `"litellm"`, `"fixed"`,
}

// schemaCorpus mutates baseContract: at every path it deletes the property,
// adds an unknown one and puts each probe value, and then applies seeded
// random combinations of those single mutations.
func schemaCorpus(t *testing.T, random int) []string {
	base, err := jsv.Parse(baseContract)
	if err != nil {
		t.Fatal(err)
	}
	probes := make([]jsv.Value, len(schemaProbeValues))
	for i, text := range schemaProbeValues {
		if probes[i], err = jsv.Parse(text); err != nil {
			t.Fatalf("probe %s: %v", text, err)
		}
	}
	type mutation func(root jsv.Value) jsv.Value
	var mutations []mutation
	var paths [][]string
	var walk func(v jsv.Value, path []string)
	walk = func(v jsv.Value, path []string) {
		paths = append(paths, append([]string{}, path...))
		switch x := v.(type) {
		case *jsv.Object:
			for _, k := range x.Keys() {
				walk(x.Get(k), append(path, k))
			}
		case []jsv.Value:
			for i, item := range x {
				walk(item, append(path, strconv.Itoa(i)))
			}
		}
	}
	walk(base, nil)
	edit := func(root jsv.Value, path []string, f func(parent jsv.Value, key string) jsv.Value) jsv.Value {
		root = jsv.Clone(root)
		if len(path) == 0 {
			return f(nil, "")
		}
		parent := root
		for _, k := range path[:len(path)-1] {
			switch p := parent.(type) {
			case *jsv.Object:
				parent = p.Get(k)
			case []jsv.Value:
				i, _ := strconv.Atoi(k)
				if i >= len(p) {
					return root
				}
				parent = p[i]
			default:
				return root
			}
		}
		f(parent, path[len(path)-1])
		return root
	}
	for _, path := range paths {
		path := path
		if len(path) > 0 {
			mutations = append(mutations, func(root jsv.Value) jsv.Value {
				return edit(root, path, func(parent jsv.Value, key string) jsv.Value {
					if o, ok := parent.(*jsv.Object); ok {
						o.Delete(key)
					}
					if a, ok := parent.([]jsv.Value); ok {
						i, _ := strconv.Atoi(key)
						if i < len(a) {
							a[i] = jsv.Undefined
						}
					}
					return nil
				})
			})
		}
		for _, probe := range probes {
			probe := probe
			mutations = append(mutations, func(root jsv.Value) jsv.Value {
				if len(path) == 0 {
					return jsv.Clone(probe)
				}
				return edit(root, path, func(parent jsv.Value, key string) jsv.Value {
					switch p := parent.(type) {
					case *jsv.Object:
						p.Set(key, jsv.Clone(probe))
					case []jsv.Value:
						if i, _ := strconv.Atoi(key); i < len(p) {
							p[i] = jsv.Clone(probe)
						}
					}
					return nil
				})
			})
		}
		mutations = append(mutations, func(root jsv.Value) jsv.Value {
			return edit(root, append(append([]string{}, path...), "x"), func(parent jsv.Value, key string) jsv.Value {
				if o, ok := parent.(*jsv.Object); ok {
					o.Set("__proto__", 1)
				}
				return nil
			})
		})
	}
	seen := map[string]bool{}
	var out []string
	add := func(v jsv.Value) {
		text := jsv.Compact(dropUndefined(v))
		if !seen[text] {
			seen[text] = true
			out = append(out, text)
		}
	}
	add(base)
	for _, m := range mutations {
		add(m(base))
	}
	r := rand.New(rand.NewSource(94))
	for i := 0; i < random; i++ {
		v := base
		for n := 2 + r.Intn(4); n > 0; n-- {
			v = mutations[r.Intn(len(mutations))](v)
		}
		add(v)
	}
	return out
}

// dropUndefined removes array items set to Undefined (deleted items).
func dropUndefined(v jsv.Value) jsv.Value {
	switch x := v.(type) {
	case *jsv.Object:
		o := jsv.NewObject()
		for _, k := range x.Keys() {
			o.Set(k, dropUndefined(x.Get(k)))
		}
		return o
	case []jsv.Value:
		out := []jsv.Value{}
		for _, item := range x {
			if !jsv.IsUndefined(item) {
				out = append(out, dropUndefined(item))
			}
		}
		return out
	}
	return v
}

// TestContractSchemaVerdictMatchesAjv checks that Go accepts exactly the
// documents Node's Ajv schema accepts, over a mutation corpus of a full
// contract (every path deleted, every probe value put at every path, an
// unknown __proto__ key, and random combinations).
func TestContractSchemaVerdictMatchesAjv(t *testing.T) {
	corpus := schemaCorpus(t, 4000)
	out := node(t, `const { createRequire } = await import("node:module");
const require = createRequire(src + "/task-contract.mjs");
const { Ajv } = require("ajv");
const addFormats = require("ajv-formats").default;
const { taskContractSchema } = await import(src + "/task-contract.mjs");
const ajv = new Ajv({ allErrors: true, strict: true, ownProperties: true });
addFormats(ajv);
const validate = ajv.compile(taskContractSchema);
process.stdout.write(JSON.stringify(input.map(text => validate(JSON.parse(text)))));`, corpus)
	var want []bool
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	accepted := 0
	for i, text := range corpus {
		doc, err := jsv.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		errs := contractSchemaErrors(doc)
		if (len(errs) == 0) != want[i] {
			t.Errorf("verdict differs (Ajv valid %t, Go %q) for %s", want[i], errs, text)
		}
		if want[i] {
			accepted++
		}
	}
	if accepted < 50 || accepted == len(corpus) {
		t.Fatalf("corpus too one-sided: %d of %d accepted", accepted, len(corpus))
	}
	t.Logf("%d documents, %d accepted by both", len(corpus), accepted)
}

// TestValidateTaskContractMatchesNode compares the whole validateTaskContract
// result for schema-valid documents (the semantic errors keep Node's text)
// and the verdict for invalid ones.
func TestValidateTaskContractMatchesNode(t *testing.T) {
	corpus := schemaCorpus(t, 500)
	out := node(t, `const { validateTaskContract } = await import(src + "/task-contract.mjs");
const now = new Date("2026-06-01T00:00:00Z");
process.stdout.write(JSON.stringify(input.map(text => { try { return validateTaskContract(JSON.parse(text), { now }); } catch (e) { return { thrown: String(e) }; } })));`, corpus)
	var want []struct {
		Valid      bool     `json:"valid"`
		Complete   bool     `json:"contract_complete"`
		Errors     []string `json:"errors"`
		Incomplete []string `json:"incomplete_fields"`
		Thrown     string   `json:"thrown"`
	}
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	now := float64(1780272000000)
	for i, text := range corpus {
		doc, _ := jsv.Parse(text)
		got, err := validateTaskContract(doc, now, true)
		if err != nil {
			// Inputs Go leaves to Node (WHATWG URLs, row P11) are outside this test.
			if isNeedNode(err) {
				continue
			}
			t.Fatalf("%s: %v", text, err)
		}
		w := want[i]
		if w.Thrown != "" {
			t.Errorf("Node threw %s for %s", w.Thrown, text)
			continue
		}
		if got.valid() != w.Valid || got.complete() != w.Complete {
			t.Errorf("valid/complete Go %t/%t, Node %t/%t for %s", got.valid(), got.complete(), w.Valid, w.Complete, text)
			continue
		}
		if got.schemaValid && (strings.Join(got.errors, "\n") != strings.Join(w.Errors, "\n") || strings.Join(got.incomplete, "\n") != strings.Join(w.Incomplete, "\n")) {
			t.Errorf("messages differ for a schema-valid document %s:\nGo   %q %q\nNode %q %q", text, got.errors, got.incomplete, w.Errors, w.Incomplete)
		}
	}
}

// TestContractSchemaMessages pins the Go wording (user decision D5 = B).
func TestContractSchemaMessages(t *testing.T) {
	cases := []struct {
		edit string // JSON merged over baseContract, top level; null deletes
		want []string
	}{
		{`{"goal":" "}`, []string{"/goal must be a non-blank string"}},
		{`{"goal":7}`, []string{"/goal must be a non-blank string"}},
		{`{"id":"-x"}`, []string{`/id must be an identifier (a letter or digit, then letters, digits, ".", "_" or "-")`}},
		{`{"state":"later"}`, []string{`/state must be one of "intake", "spec", "design", "build", "test", "eval", "independent_qa", "release_gate", "done", "concluded", "blocked", "cancelled"`}},
		{`{"actor":"builder"}`, []string{"/actor must be an object or null"}},
		{`{"actor":{"agent_id":"b"}}`, []string{"/actor/principal_id is required"}},
		{`{"scope":{"include":[],"exclude":["a","b","a"],"x":1}}`, []string{"/scope/include must list at least 1 item", "/scope/exclude/2 repeats item 0", "/scope/x is not an allowed field"}},
		{`{"dependencies":"t-0"}`, []string{"/dependencies must be an array"}},
		{`{"verification":{"risk_tier":"extreme","separation":"none","implementer":null,"reviewer":null,"candidate_revision":"abc"}}`,
			[]string{`/verification/risk_tier must be one of "low", "standard", "high", "critical" or null`,
				"/verification/candidate_revision must be a full commit ID (40 or 64 lowercase hexadecimal characters) or null"}},
		{`{"authorization":{"approved_by":"owner","approval_ref":null,"operations":["read","read","fly"],"expires_at":"tomorrow"}}`,
			[]string{"/authorization/operations/1 repeats item 0", `/authorization/operations/2 must be one of "read", "write", "execute", "network", "external"`,
				"/authorization/expires_at must be an RFC 3339 date-time with a time zone or null"}},
		{`{"execution":{"runtime":{"kind":"adapter","adapter_id":"a","required_features":[]},"model_connection":{"kind":"warp"}}}`,
			[]string{`/execution/model_connection/kind must be one of "native", "gateway", "policy", "codex-subscription"`}},
		{`{"execution":{"runtime":{"kind":"adapter","adapter_id":"a","required_features":[]},"model_connection":{"provider":"x"}}}`,
			[]string{"/execution/model_connection/kind is required"}},
		{`{"execution":{"runtime":{"kind":"adapter","adapter_id":"a","required_features":[]},"model_connection":{"kind":"gateway","provider":"litellm","base_url":"u","model":"m","selection":"auto","credential_env":"key"}}}`,
			[]string{`/execution/model_connection/selection must be "fixed"`,
				`/execution/model_connection/credential_env must be an environment variable name ("A"-"Z", "0"-"9" and "_", not starting with a digit)`}},
		{`{"schema_version":"workkeel.task-contract/v1","a/b~c":1}`, []string{"/schema_version workkeel.task-contract/v1 is unsupported; this Workkeel reads workkeel.task-contract/v2", "/a~1b~0c is not an allowed field"}},
		{`{"schema_version":{"v":2}}`, []string{`/schema_version {"v":2} is unsupported; this Workkeel reads workkeel.task-contract/v2`}},
		{`{"skills":null}`, []string{"/skills must be an array"}},
		{`{"handoff":null,"environment":null,"authorization":null,"skills":[]}`, nil},
	}
	for _, c := range cases {
		doc, _ := jsv.Parse(baseContract)
		edit, err := jsv.Parse(c.edit)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range jsv.Obj(edit).Keys() {
			doc.(*jsv.Object).Set(k, jsv.Obj(edit).Get(k))
		}
		got := contractSchemaErrors(doc)
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%s:\n got %q\nwant %q", c.edit, got, c.want)
		}
	}
	for _, c := range []struct {
		doc  string
		want string
	}{
		{`[]`, "/ must be an object"},
		{`{"` + strings.Repeat("k", 100) + `":1}`, "/" + strings.Repeat("k", 80) + "… is not an allowed field"},
	} {
		doc, _ := jsv.Parse(c.doc)
		if got := contractSchemaErrors(doc); len(got) == 0 || got[len(got)-1] != c.want {
			t.Errorf("%s: got %q, want last %q", c.doc, got, c.want)
		}
	}
}
