package jsv

import (
	"encoding/json"
	"math"
	"os/exec"
	"strings"
	"testing"
)

// node returns the stdout of a JavaScript snippet that reads JSON input on
// stdin. These tests compare with Node itself, the specification; its answers
// are stored (see nodeAnswer), so Node runs only in check and record mode.
func node(t *testing.T, script string, input any) string {
	t.Helper()
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return string(nodeAnswer(t, script, data, "", func() []byte { return runNode(t, script, data) }))
}

// runNode runs the snippet with Node.
func runNode(t *testing.T, script string, data []byte) []byte {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Fatalf("these tests compare with Node and need node on PATH: %v", err)
	}
	cmd := exec.Command("node", "--input-type=module", "-e", "import fs from 'node:fs';\nconst input = JSON.parse(fs.readFileSync(0, 'utf8'));\n"+script)
	cmd.Stdin = strings.NewReader(string(data))
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	return out
}

func TestNumberStringMatchesNode(t *testing.T) {
	values := []float64{0, 1, -1, 0.1, 0.2 + 0.1, 2.0 / 3, 13.0 / 3, 18, 4.5, 1e21, 1e20, 123456789012345680000, 1e-6, 1e-7,
		1.5e-10, 123e-20, 1e300, 5e-324, math.MaxFloat64, -0.000001, 9007199254740993, 0.000123, 1234.5678, 1e100, 2e-7}
	texts := make([]string, len(values))
	for i, v := range values {
		texts[i] = NumberString(v)
	}
	// JSON cannot carry every double exactly as text; send the bit patterns.
	bits := make([]string, len(values))
	for i, v := range values {
		bits[i] = "0x" + hex64(math.Float64bits(v))
	}
	got := node(t, `const view = new DataView(new ArrayBuffer(8));
process.stdout.write(JSON.stringify(input.map(b => { view.setBigUint64(0, BigInt(b)); return String(view.getFloat64(0)); })));`, bits)
	var want []string
	if err := json.Unmarshal([]byte(got), &want); err != nil {
		t.Fatal(err)
	}
	for i := range values {
		if texts[i] != want[i] {
			t.Errorf("NumberString(%v) = %q, Node %q", values[i], texts[i], want[i])
		}
	}
}

func hex64(u uint64) string {
	const digits = "0123456789abcdef"
	var b [16]byte
	for i := 15; i >= 0; i-- {
		b[i] = digits[u&0xF]
		u >>= 4
	}
	return string(b[:])
}

func TestParseAndStringifyMatchNode(t *testing.T) {
	texts := []string{
		`{"b":1,"a":[],"c":{},"2":"x","10":"y","1":"z","d":{"e":[1,2,{"f":null}]}}`,
		`{"dup":1,"other":2,"dup":3}`,
		`"quote \" backslash \\ slash \/ controls \b\f\n\r\t \u0001 \u001f del \u007f"`,
		`"lone \ud800 high, lone \udc00 low, pair \ud83d\ude00, raw 😀 é \u2028 \u2029 <&>"`,
		`[1.0, -0, 1e400, -1e400, 1E2, 0.5e-3, 123456789012345678901234567890]`,
		`{"4294967295":"not an index","4294967294":"index","01":"named","-1":"named"}`,
		" \t\r\n [ true , false , null ] \n",
		`{}`, `[]`, `""`, `0`,
	}
	invalid := []string{`{"a":1,}`, `[1,]`, `01`, `1.`, `.5`, `+1`, `'x'`, `{"a" 1}`, "\"tab\tinside\"", `"\x"`, `"\u12"`, `NaN`, `[1] 2`, ``, `tru`}
	var gotValid []string
	for _, text := range texts {
		v, err := Parse(text)
		if err != nil {
			t.Fatalf("Parse(%q): %v", text, err)
		}
		gotValid = append(gotValid, Stringify(v)+"\n"+Compact(v))
	}
	var gotInvalid []bool
	for _, text := range invalid {
		_, err := Parse(text)
		gotInvalid = append(gotInvalid, err != nil)
	}
	out := node(t, `const valid = input.valid.map(t => { const v = JSON.parse(t); return JSON.stringify(v, null, 2) + "\n" + JSON.stringify(v); });
const invalid = input.invalid.map(t => { try { JSON.parse(t); return false; } catch { return true; } });
process.stdout.write(JSON.stringify({ valid, invalid }));`, map[string]any{"valid": texts, "invalid": invalid})
	var want struct {
		Valid   []string `json:"valid"`
		Invalid []bool   `json:"invalid"`
	}
	if err := json.Unmarshal([]byte(out), &want); err != nil {
		t.Fatal(err)
	}
	for i := range texts {
		if gotValid[i] != want.Valid[i] {
			t.Errorf("round trip of %q:\n go:   %q\n node: %q", texts[i], gotValid[i], want.Valid[i])
		}
	}
	for i := range invalid {
		if gotInvalid[i] != want.Invalid[i] {
			t.Errorf("Parse(%q) rejected=%v, Node rejected=%v", invalid[i], gotInvalid[i], want.Invalid[i])
		}
	}
}

func TestStringHelpersMatchNode(t *testing.T) {
	inputs := []string{"  a b  ", "\u00a0\u2003x\u3000\ufeff", "\n\t", "", "😀é", "İSTANBUL ΟΔΟΣ Σ", "MiXeD"}
	type result struct {
		Trim   string `json:"trim"`
		Len    int    `json:"len"`
		Lower  string `json:"lower"`
		Ns     bool   `json:"nonspace"`
		Points int    `json:"points"`
	}
	var got []result
	for _, s := range inputs {
		got = append(got, result{Trim(s), Len(s), ToLower(s), HasNonSpace(s), CodePoints(s)})
	}
	out := node(t, `process.stdout.write(JSON.stringify(input.map(s => ({ trim: s.trim(), len: s.length, lower: s.toLowerCase(), nonspace: /\S/u.test(s), points: [...s].length }))));`, inputs)
	var want []result
	if err := json.Unmarshal([]byte(out), &want); err != nil {
		t.Fatal(err)
	}
	for i := range inputs {
		if got[i] != want[i] {
			t.Errorf("%q: go %+v, node %+v", inputs[i], got[i], want[i])
		}
	}
}

func TestParseDepth(t *testing.T) {
	arrays := func(n int) string { return strings.Repeat("[", n) + strings.Repeat("]", n) }
	objects := func(n int) string { return strings.Repeat(`{"a":`, n-1) + "{}" + strings.Repeat("}", n-1) }
	for name, c := range map[string]struct {
		text string
		want error
	}{
		"arrays at the limit":         {arrays(MaxDepth), nil},
		"arrays over the limit":       {arrays(MaxDepth + 1), ErrTooDeep},
		"objects at the limit":        {objects(MaxDepth), nil},
		"objects over the limit":      {objects(MaxDepth + 1), ErrTooDeep},
		"mixed over the limit":        {strings.Repeat(`[{"a":`, MaxDepth/2) + "[]" + strings.Repeat("}]", MaxDepth/2), ErrTooDeep},
		"siblings each at the limit":  {"[" + arrays(MaxDepth-1) + "," + arrays(MaxDepth-1) + "]", nil},
		"over the limit, then broken": {arrays(MaxDepth+1) + "x", ErrTooDeep},
		"broken before the limit":     {"[x" + arrays(MaxDepth+1) + "]", ErrSyntax},
		"unclosed over the limit":     {strings.Repeat("[", MaxDepth+1), ErrTooDeep},
	} {
		if _, err := Parse(c.text); err != c.want {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}
}

// TestParseNested checks ParseNested against JSON.parse acceptance: deep
// parts must be validated exactly (encoding/json.Valid agrees with
// JSON.parse on these ASCII inputs), shallow parts must equal Parse, and
// every part nested deeper than MaxDepth must be a *Deep.
func TestParseNested(t *testing.T) {
	deep := func(open, inner, close string, n int) string {
		return strings.Repeat(open, n) + inner + strings.Repeat(close, n)
	}
	over := MaxDepth + 5
	texts := []string{
		deep("[", "", "]", over),
		deep(`{"a":`, "{}", "}", over),
		deep(`[{"a":`, "[]", "}]", over/2),
		deep("[", `1,"x",true,null,{"k":[1,{"z":-1.5e3}]},[]`, "]", over),
		deep("[", `{"a":1,"b":[2,3]}`, "]", over),
		`{"top":"v","deep":` + deep("[", "", "]", over) + `,"after":[1,2]}`,
		deep("[", "", "]", over) + "x",
		deep("[", "", "]", over) + " ",
		deep("[", "", "]", over)[1:],
		deep("[", "1,", "]", over),
		deep("[", ",1", "]", over),
		deep("[", "", "}", over),
		deep("[", `{"a"}`, "]", over),
		deep("[", `{"a":}`, "]", over),
		deep("[", `{"a":1,}`, "]", over),
		deep("[", `{,}`, "]", over),
		deep("[", `{1:2}`, "]", over),
		deep("[", `"\x01"`, "]", over),
		deep("[", `"\u12"`, "]", over),
		deep("[", `tru`, "]", over),
		deep("[", `01`, "]", over),
		deep("[", `1.`, "]", over),
		deep("[", `-`, "]", over),
		deep("[", `[1 2]`, "]", over),
		deep("[", `{"a":1 "b":2}`, "]", over),
		deep("[", `[],[]`, "]", over),
		deep("[", ` [ ] `, "]", over),
		deep("[", `{"a":[],"b":{}}`, "]", over),
		strings.Repeat("[", over),
		`{"a":1}`, `[1,2,{"b":null}]`, `"s"`, `3`, `{"a":}`, ``,
	}
	for i, text := range texts {
		v, err := ParseNested(text)
		valid := json.Valid([]byte(text))
		if (err == nil) != valid {
			t.Errorf("text %d: ParseNested error %v, JSON valid %v", i, err, valid)
			continue
		}
		if err != nil {
			if err != ErrSyntax {
				t.Errorf("text %d: error %v, want ErrSyntax", i, err)
			}
			continue
		}
		shallow, perr := Parse(text)
		switch perr {
		case nil:
			if !DeepEqual(v, shallow) || ContainsDeep(v) {
				t.Errorf("text %d: ParseNested differs from Parse", i)
			}
		case ErrTooDeep:
			if !ContainsDeep(v) {
				t.Errorf("text %d: no Deep part for text Parse finds too deep", i)
			}
		default:
			t.Errorf("text %d: Parse error %v for valid JSON", i, perr)
		}
	}
	v, err := ParseNested(texts[5])
	if err != nil {
		t.Fatal(err)
	}
	o := Obj(v)
	if o.Get("top") != "v" || !DeepEqual(o.Get("after"), A(1.0, 2.0)) || !ContainsDeep(o.Get("deep")) {
		t.Errorf("shallow fields around a deep one: %v", Stringify(o.Get("after")))
	}
	if d, ok := Get(o, "deep").([]Value); !ok || len(d) != 1 {
		t.Errorf("deep field shape")
	}
}

// TestDeepStringMatchesNode compares Deep.String with String(JSON.parse(text))
// in Node, below Node's stack limit.
func TestDeepStringMatchesNode(t *testing.T) {
	nest := func(n int, inner string) string { return strings.Repeat("[", n) + inner + strings.Repeat("]", n) }
	texts := []string{
		nest(300, `"abc"`), nest(2000, `"a,b"`), nest(1000, `1,-0,1e21,0.5,true,false,null`),
		`[` + nest(400, `"x"`) + `,` + nest(10, ``) + `,null,"y"]`, nest(500, `{"a":[1,{"toString":2}]}`),
		nest(500, `{"x":1,"toString":null}`), nest(500, `"a",{"toString":"f"},"b"`), `{"toString":1}`, `{}`,
		nest(500, `{"b":`+nest(600, `{"toString":1}`)+`,"c":"\u0041"}`), nest(300, `"\u00e9\ud83d\ude00"`),
		nest(300, `[],[[]],[null,[null]]`), nest(300, `{"toString":1,"toString":2}`),
	}
	type result struct {
		Value string `json:"value"`
		Error string `json:"error"`
	}
	out := node(t, `const r = input.map(text => { try { return { value: String(JSON.parse(text)), error: "" }; } catch (e) { return { value: "", error: e.message }; } });
process.stdout.write(JSON.stringify(r));`, texts)
	var want []result
	if err := json.Unmarshal([]byte(out), &want); err != nil {
		t.Fatal(err)
	}
	for i, text := range texts {
		var got result
		s, err := (&Deep{Text: text}).String()
		if err == ErrNoPrimitive {
			got.Error = "Cannot convert object to primitive value"
		} else if err != nil {
			got.Error = err.Error()
		} else {
			got.Value = s
		}
		if got != want[i] {
			t.Errorf("text %d: Go %+v, Node %+v", i, got, want[i])
		}
	}
	// Past Node's stack limit Go still converts (user decision B).
	if s, err := (&Deep{Text: nest(500000, `"z"`)}).String(); err != nil || s != "z" {
		t.Errorf("500,000 levels: %q, %v", s, err)
	}
}
