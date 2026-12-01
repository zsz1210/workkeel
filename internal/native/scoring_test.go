package native

import (
	"encoding/json"
	"testing"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// TestValidateReviewScoreKeysMatchNode covers keys() in the Workkeel 2.x module
// workkeel-scoring: the first key outside the allowed list is an unknown field
// unless it is "", which is falsy there.
func TestValidateReviewScoreKeysMatchNode(t *testing.T) {
	const ext = `"external_score":{"rubric":"code","scores":{"requirements":5,"correctness":4,"tests":4,"maintainability":5}}`
	cases := []struct {
		json string
		want string // "" when the score is valid, else the error message
	}{
		{`{"":1,` + ext + `}`, ""},
		{`{` + ext + `,"":null}`, ""},
		{`{"model":"m","":"x",` + ext + `}`, ""},
		{`{"":1,"bogus":1,` + ext + `}`, ""},
		{`{"bogus":1,"":1,` + ext + `}`, "unknown field bogus"},
		{`{"bogus":1,` + ext + `}`, "unknown field bogus"},
		{`{"0":1,"":1,` + ext + `}`, "unknown field 0"},
		{`{"":1,"0":1,` + ext + `}`, "unknown field 0"},
		{`{"":1}`, "missing field external_score"},
		{`{"":1,"bogus":1}`, "missing field external_score"},
		{`{"external_score":{"":1,"rubric":"code","scores":{"requirements":5,"correctness":4,"tests":4,"maintainability":5}}}`, ""},
		{`{"external_score":{"":1,"scores":{}}}`, "missing field rubric"},
		{`{"external_score":{"rubric":"code","scores":{"":1,"requirements":5,"correctness":4,"tests":4,"maintainability":5}}}`, ""},
		{`{"external_score":{"rubric":"code","scores":{"":1,"requirements":5}}}`, "missing field correctness"},
		{`{"findings":[{"":1,"level":"P2","note":"n"}],` + ext + `}`, ""},
		{`{"findings":[{"level":"P2","x":1}],` + ext + `}`, "unknown field x"},
	}
	inputs := make([]string, len(cases))
	for i, c := range cases {
		inputs[i] = c.json
	}
	out := node(t, `const { validateReviewScore } = await import(src + "/workkeel-scoring.mjs");
process.stdout.write(JSON.stringify(input.map(s => { try { return { ok: JSON.stringify(validateReviewScore(JSON.parse(s))) }; } catch (e) { return { error: e.message }; } })));`, inputs)
	var want []struct {
		Ok    *string `json:"ok"`
		Error *string `json:"error"`
	}
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		v, err := jsv.Parse(c.json)
		if err != nil {
			t.Fatalf("parse %s: %v", c.json, err)
		}
		got, verr := validateReviewScore(v)
		switch {
		case want[i].Error != nil:
			if verr == nil || errorMessage(verr) != *want[i].Error {
				t.Errorf("%s: Go %v, Node error %q", c.json, verr, *want[i].Error)
			}
		case verr != nil:
			t.Errorf("%s: Go error %q, Node accepted it", c.json, errorMessage(verr))
		case jsv.Compact(got) != *want[i].Ok:
			t.Errorf("%s: Go %s, Node %s", c.json, jsv.Compact(got), *want[i].Ok)
		}
		gotMsg := ""
		if verr != nil {
			gotMsg = errorMessage(verr)
		}
		if gotMsg != c.want {
			t.Errorf("%s: Go error %q, want %q", c.json, gotMsg, c.want)
		}
	}
}
