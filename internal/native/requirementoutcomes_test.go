package native

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// TestCoerceStringMatchesNode compares coerceString with String(value ?? ”)
// in Node for JSON values, including objects with their own toString or
// valueOf key, alone and inside arrays.
func nest(n int, inner string) string { return strings.Repeat("[", n) + inner + strings.Repeat("]", n) }

func TestCoerceStringMatchesNode(t *testing.T) {
	texts := []string{
		`null`, `"abc"`, `""`, `0`, `-0`, `1e21`, `0.1`, `true`, `false`, `{}`, `{"a":1}`, `[]`, `[null]`, `[null,null]`,
		`["a","b"]`, `[["a"],["b",["c"]]]`, `[1,[2,[3]]]`, `[{}]`, `[{"a":1},"x"]`, `{"toString":null}`, `{"toString":"f"}`,
		`{"valueOf":null}`, `{"valueOf":null,"toString":null}`, `["a",{"toString":1}]`, `[[[{"toString":{}}]]]`,
		`[true,false,null,0]`, `[" "]`,
		nest(300, `"abc"`), nest(300, `"a",["b"],null`), `["x",` + nest(400, `{"toString":1}`) + `]`, nest(1000, `{"a":1}`),
		`[` + nest(300, ``) + `,` + nest(500, `"z"`) + `]`,
	}
	type result struct {
		Value string `json:"value"`
		Error string `json:"error"`
	}
	out := node(t, `const results = input.map(text => {
  const value = JSON.parse(text);
  try { return { value: String(value ?? "") }; } catch (error) { return { value: "", error: error.message }; }
});
process.stdout.write(JSON.stringify(results));`, texts)
	var want []result
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	for i, text := range texts {
		v, err := jsv.ParseNested(text)
		if err != nil {
			t.Fatal(err)
		}
		var got result
		s, err := coerceString(v)
		if err != nil {
			got.Error = err.Error()
		} else {
			got.Value = s
		}
		if got != want[i] {
			t.Errorf("text %d: Go %+v, Node %+v", i, got, want[i])
		}
	}
}

// TestDeepValuesNative: the two places where Node recurses into a value
// nested deeper than 256 levels are answered in Go at any depth, with no
// hand-off to Node. Past Node's stack limit Node would throw a RangeError;
// Go gives the answer below that limit (user decision B, 2026-11-30).
func TestDeepValuesNative(t *testing.T) {
	deep := nest(1100, "")
	extreme := nest(400000, "")
	parse := func(text string) jsv.Value {
		v, err := jsv.ParseNested(text)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if s, err := coerceString(parse(`["a",` + deep + `]`)); err != nil || s != "a," {
		t.Errorf("deep array in a digest: %q, %v", s, err)
	}
	if s, err := coerceString(parse(nest(400000, `"x"`))); err != nil || s != "x" {
		t.Errorf("array past Node's stack limit: %q, %v", s, err)
	}
	if _, err := coerceString(parse(`["a",` + nest(400000, `{"toString":1}`) + `]`)); err == nil ||
		err.Error() != "Cannot convert object to primitive value" {
		t.Errorf("deep toString: %v", err)
	}
	if _, err := coerceString(parse(`[{"toString":1},` + deep + `]`)); err == nil || isNeedNode(err) ||
		err.Error() != "Cannot convert object to primitive value" {
		t.Errorf("toString before a deep array: %v", err)
	}

	dir := t.TempDir()
	write := func(name, text string) {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("decision.md", "The guide must exist.\n")
	decision := sha256Hex([]byte("The guide must exist.\n"))
	write("requirements.json", `{"schema_version":"workkeel.requirements/v1","id":"doc","requirements":[{"id":"R1","criterion":"The guide exists",`+
		`"paths":["docs"],"sources":[{"path":"decision.md","sha256":"`+decision+`","quote":"The guide must exist"}],"superseded_by":null,"visual":false}]}`)
	write("docs/guide.md", "Guide")
	contract := parse(`{"environment":{"read_paths":["."],"write_paths":["docs"],"data":{"policy_refs":["requirements.json"]}},` +
		`"acceptance":{"criteria":["The guide exists"]}}`)
	item := jsv.O("id", "t-1", "contract_sha256", "c", "contract", contract)
	set, err := loadTaskRequirements(dir, jsv.Obj(contract), nil)
	if err != nil {
		t.Fatal(err)
	}
	report := func(sources string) {
		write("report.json", `{"schema_version":"workkeel.requirement-outcomes/v1","task_id":"t-1","contract_sha256":"c","candidate_revision":"r",`+
			`"requirements_sha256":"`+set.sha256+`","phase":"delivery","actor":{"agent_id":"builder","principal_id":"owner"},`+
			`"requirements":[{"id":"R1","status":"pass","observation":"Seen","sources":`+sources+`,`+
			`"evidence":[{"path":"docs/guide.md","sha256":"`+sha256Hex([]byte("Guide"))+`","kind":"observation"}]}],"open_findings":[]}`)
	}
	request := outcomeRequest{revision: "r", actor: jsv.O("agent_id", "builder", "principal_id", "owner"), judgment: jsv.Undefined,
		evidence: jsv.A("report.json")}
	report(`[{"path":"decision.md","sha256":"` + decision + `"}]`)
	if err := assertRequirementOutcomes(dir, item, request, "delivery"); err != nil {
		t.Fatalf("valid report: %v", err)
	}
	for _, sources := range []string{`[` + deep + `]`, `[` + extreme + `]`, `[` + nest(1000, "") + `]`} {
		report(sources)
		if err := assertRequirementOutcomes(dir, item, request, "delivery"); err == nil ||
			err.Error() != "Requirements: original decision sources were not identified" {
			t.Errorf("deep row sources (%d bytes): %v", len(sources), err)
		}
	}
	report(`[[]]`)
	if err := assertRequirementOutcomes(dir, item, request, "delivery"); err == nil ||
		err.Error() != "Requirements: original decision sources were not identified" {
		t.Errorf("shallow wrong sources: %v", err)
	}
}
