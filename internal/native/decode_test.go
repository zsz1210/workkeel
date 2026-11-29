package native

import (
	"encoding/hex"
	"encoding/json"
	"math/rand"
	"testing"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// utf8String decodes as Node's Buffer#toString("utf8") does: one U+FFFD per
// maximal invalid subsequence. ff fe must stay two characters, or a raw file
// name could equal an approved write root.
func TestUTF8StringMatchesNode(t *testing.T) {
	cases := []string{"", "616263", "fffe2e747874", "ff", "c0af", "c2", "c241", "e282", "e28241", "e2828", "e0809f", "eda080",
		"edbfbf", "f09f98", "f09f9880", "f4908080", "f8888080", "c3a9ff", "efbbbf61", "80", "80bf", "e1bf41c2a9", "f0", "f090",
		"f09041", "ef", "c2c2a9", "e0a0", "e0a041", "f48fbfbf", "f5", "fe", "00ff00"}
	rng := rand.New(rand.NewSource(4))
	for i := 0; i < 300; i++ {
		b := make([]byte, 1+rng.Intn(12))
		for j := range b {
			// Mostly bytes around the UTF-8 boundaries.
			b[j] = []byte{0x41, 0x7f, 0x80, 0x8f, 0x90, 0x9f, 0xa0, 0xbf, 0xc0, 0xc2, 0xdf, 0xe0, 0xed, 0xef, 0xf0, 0xf4, 0xf5, 0xff}[rng.Intn(18)]
		}
		cases = append(cases, hex.EncodeToString(b))
	}
	out := node(t, `process.stdout.write(JSON.stringify(input.map(h => JSON.stringify(Buffer.from(h, "hex").toString("utf8")))));`, cases)
	var want []string
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	for i, h := range cases {
		b, _ := hex.DecodeString(h)
		if got := jsv.QuoteString(utf8String(b)); got != want[i] {
			t.Errorf("bytes %s: go %s, node %s", h, got, want[i])
		}
	}
}

// readStable retries only the changed-while-reading observation, twice.
func TestReadStableRetries(t *testing.T) {
	changed := plain("Contract input changed while reading")
	for _, c := range []struct {
		results []error
		calls   int
		want    error
	}{
		{[]error{nil}, 1, nil},
		{[]error{changed, nil}, 2, nil},
		{[]error{changed, changed, nil}, 3, nil},
		{[]error{changed, changed, changed, nil}, 3, changed},
		{[]error{plain("Contract input is not valid JSON"), nil}, 1, plain("x")},
	} {
		calls := 0
		err := readStable(func() error { calls++; return c.results[calls-1] })
		if calls != c.calls || (err == nil) != (c.want == nil) {
			t.Fatalf("results %v: %d calls, error %v", c.results, calls, err)
		}
	}
}
