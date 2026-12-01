package native

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Input ranges of user decision D6: dates (ISO 8601 only), the time zone
// table, and gateway base URLs. Each test compares the Go helper with Node on
// a generated corpus: inside the decision the results must be equal; outside
// it Go must return an unsupported error.

// tzCase is a TZ environment variable setting: unset (inherited from the
// system's /etc/localtime) or set to value.
type tzCase struct {
	set   bool
	value string
}

func (c tzCase) String() string {
	if !c.set {
		return "<unset>"
	}
	return fmt.Sprintf("%q", c.value)
}

// nodeTZ is node with the TZ environment variable as c says. With TZ unset,
// Node uses the zone /etc/localtime names, as Go does (localZoneSpans), so
// the stored answer is the one for TZ set to that zone (UTC for its aliases):
// record mode stores the unset answer under that key, and refuses an answer
// that differs from the one for TZ set to the zone; check mode compares the
// unset answer with it, or with live Node when no answer is stored for this
// host's zone. ok is false when no answer is stored for this host's zone in
// replay mode (the caller compares with TZ set to that zone instead), or the
// host has no such zone (the caller skips the case).
func nodeTZ(t *testing.T, c tzCase, script string, input any) (out []byte, ok bool) {
	t.Helper()
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	key := "TZ " + c.String()
	if !c.set {
		zone := hostZone()
		if zone == "" {
			t.Logf("TZ unset: /etc/localtime names no zone; no Node answer to compare with")
			return nil, false
		}
		key = "TZ " + tzCase{true, zone}.String()
		if mode := os.Getenv(nodeAnswersEnv); mode != "record" && !hasNodeAnswer(t, script, data, key) {
			if mode == "check" {
				// Node is here: compare with it directly.
				t.Logf("TZ unset: no stored Node answer for this host's zone %s; comparing with live Node", zone)
				return runNodeTZ(t, c, script, data), true
			}
			return nil, false
		}
	}
	return nodeAnswer(t, script, data, key, func() []byte { return runNodeTZ(t, c, script, data) }), true
}

// hostZone is the zone /etc/localtime names, as localZoneSpans reads it,
// with the aliases of UTC as UTC.
func hostZone() string {
	target, err := os.Readlink("/etc/localtime")
	if err != nil {
		return ""
	}
	i := strings.LastIndex(target, "zoneinfo/")
	if i < 0 {
		return ""
	}
	zone := target[i+len("zoneinfo/"):]
	switch zone {
	case "Etc/UTC", "Etc/UCT", "Etc/Universal", "Etc/Zulu", "UCT", "Universal", "Zulu", "Etc/GMT", "Etc/GMT0", "Etc/GMT+0", "Etc/GMT-0", "GMT", "GMT0", "Etc/Greenwich", "Greenwich":
		return "UTC"
	}
	return zone
}

// runNodeTZ runs the snippet with Node and TZ as c says.
func runNodeTZ(t *testing.T, c tzCase, script string, data []byte) []byte {
	t.Helper()
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "TZ=") {
			env = append(env, kv)
		}
	}
	if c.set {
		env = append(env, "TZ="+c.value)
	}
	prelude := "import fs from 'node:fs';\nconst input = JSON.parse(fs.readFileSync(0, 'utf8'));\n"
	cmd := exec.Command("node", "--input-type=module", "-e", prelude+script)
	cmd.Env = env
	cmd.Stdin = strings.NewReader(string(data))
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	return out
}

// isoCorpus is a seeded set of strings in parseDate's ISO form (with values
// inside and outside the field ranges) and near misses outside it.
func isoCorpus(seed int64, n int) []string {
	r := rand.New(rand.NewSource(seed))
	pad := func(v, w int) string { return fmt.Sprintf("%0*d", w, v) }
	pick := func(xs ...string) string { return xs[r.Intn(len(xs))] }
	out := []string{
		// Fixed cases: the boundaries probed while porting.
		"2026-11-30T00:00:00.1Z", "2026-11-30T00:00:00.12Z", "2026-11-30T00:00:00.1234Z", "2026-11-30T00:00:00.123456789Z",
		"2026-11-30T00:00:00.Z", "2026-11-30T00:00Z", "2026-11-30T00Z", "2026-11-30", "2026-11", "2026", "+002026-11-30T00:00Z",
		"-000001-01-01T00:00Z", "-000000-01-01T00:00Z", "+275760-09-13T00:00:00Z", "+275760-09-13T00:00:00.001Z",
		"2026-11-30t00:00z", "2026-11-30 00:00Z", "2026-11-30T24:00Z", "2026-11-30T24:00:00.000Z", "2026-11-30T24:00:01Z",
		"2026-11-30T24:00:00.0001Z", "2026-11-30T24:00:00.0000000Z", "2026-02-29T00:00Z", "2024-02-29T00:00Z", "2026-02-30T00:00Z",
		"2026-04-31", "2026-13-01", "2026-00-01", "2026-11-00", "2026-11-32", "2026-11-30T00:60Z", "2026-11-30T00:00:60Z",
		"2026-11-30T23:59:60Z", "2026-11-30T00:00+0900", "2026-11-30T00:00+09", "2026-11-30T00:00+24:00", "2026-11-30T00:00+23:59",
		"2026-11-30T00:00+09:60", "2026-11-30T00:00:00", "2026-11-30T00:00", "2026-11-30Z", "2026-11-30+09:00", "26-11-30",
		"2026-1-30", "2026-11-3", "2026-11-30T0:00Z", "20261130", "2026-11-30T00:00:00,1Z", "2026-11-30T00:00:00Z ",
		" 2026-11-30T00:00:00Z", "2026-11-30T00:00:00ZZ", "２０２６-11-30", "2026-11-30T00:00:00−09:00", "2026-11-30T00:00:00+09:00:00",
		"+275760-09-13T00:00:00", "+275760-09-13T09:00:00", "-271821-04-20T00:00:00Z", "-271821-04-19T23:59:59.999Z",
		"-271821-04-20T00:00:00+00:01", "-271821-04-19T23:59-00:01", "-271821-04-20", "-271821-04-19", "-271821-04-20T00:00:00",
		"-271821-04-19T23:59:59", "+275760-09", "+275760", "-271821-04", "-271821", "+275761", "+275760-09-13T24:00Z",
		"+275760-09-12T24:00Z", "0000-01-01T00:00Z", "-000001-12-31T24:00Z", "2026T10:00Z", "2026-11T10:00:00.5+01:00",
		"2026-03-08T02:30", "2026-11-01T01:30", "2026-03-29T02:30", "2026-10-25T02:30", "2026-10-04T02:15", "2026-04-05T01:45",
		"2020-01-01T00:00:00", "2020-01-01T12:00:00", "2050-12-31T12:00:00", "2050-12-31T23:59:59.999", "2019-12-31T23:59:59",
		"2051-01-01T00:00", "2020-01-01T00:00:00.000+14:00", "2050-12-31T23:59:59.999-12:00",
		"Nov 30 2026", "2026/11/30", "Mon, 30 Nov 2026 00:00:00 GMT", "", "x", "2026-11-30T00:00:00.000Zx", "2026-11-30T00:00:00.000+09:00\n",
	}
	for i := 0; i < n; i++ {
		var year string
		switch r.Intn(10) {
		case 0:
			v := r.Intn(275762)
			if r.Intn(2) == 0 {
				year = "-" + pad(r.Intn(271823), 6)
			} else {
				year = "+" + pad(v, 6)
			}
		case 1:
			year = pad(r.Intn(10000), 4)
		default:
			year = pad(1990+r.Intn(70), 4)
		}
		month, day := 1+r.Intn(12), 1+r.Intn(31)
		if r.Intn(20) == 0 {
			month = r.Intn(14)
		}
		date := year
		switch r.Intn(6) {
		case 0:
		case 1:
			date += "-" + pad(month, 2)
		default:
			date += "-" + pad(month, 2) + "-" + pad(day, 2)
		}
		if r.Intn(4) == 0 {
			if r.Intn(8) == 0 {
				date += pick("Z", "z", "+09:00", "-0130")
			}
			out = append(out, date)
			continue
		}
		hour, minute, second := r.Intn(24), r.Intn(60), r.Intn(60)
		if r.Intn(15) == 0 {
			hour, minute, second = 24, 0, 0
		}
		if r.Intn(30) == 0 {
			hour, minute, second = r.Intn(26), r.Intn(62), r.Intn(62)
		}
		s := date + pick("T", "T", "T", "t", " ") + pad(hour, 2) + ":" + pad(minute, 2)
		if r.Intn(4) != 0 {
			s += ":" + pad(second, 2)
			if r.Intn(2) == 0 {
				digits := r.Intn(12)
				f := ""
				for j := 0; j < digits; j++ {
					if hour == 24 {
						f += "0"
					} else {
						f += string(rune('0' + r.Intn(10)))
					}
				}
				if hour == 24 && r.Intn(4) == 0 {
					f += "1"
				}
				s += "." + f
			}
		}
		oh, om := r.Intn(24), r.Intn(60)
		if r.Intn(20) == 0 {
			oh, om = r.Intn(26), r.Intn(62)
		}
		switch r.Intn(7) {
		case 0, 1:
		case 2:
			s += pick("Z", "z")
		case 3:
			s += pick("+", "-") + pad(oh, 2) + pad(om, 2)
		default:
			s += pick("+", "-") + pad(oh, 2) + ":" + pad(om, 2)
		}
		out = append(out, s)
	}
	return out
}

// parseDateCase runs parseDate's checks against Node's Date.parse for one
// TZ setting. supported tells whether Go knows the local time zone.
func parseDateCase(t *testing.T, c tzCase, supported bool, inputs []string) (accepted int) {
	t.Helper()
	if c.set {
		t.Setenv("TZ", c.value)
	} else {
		t.Setenv("TZ", "")
		if err := os.Unsetenv("TZ"); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := localZoneSpans(); ok != supported {
		t.Fatalf("TZ=%s: localZoneSpans ok = %v, want %v", c, ok, supported)
	}
	out, ok := nodeTZ(t, c, `process.stdout.write(JSON.stringify(input.map(s => { const v = Date.parse(s); return Number.isNaN(v) ? null : v; })));`, inputs)
	if !ok {
		if zone := hostZone(); !c.set && zone != "" {
			return unsetMatchesZone(t, zone, inputs)
		}
		return 0
	}
	var want []*float64
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	mismatches := 0
	for i, s := range inputs {
		got, err := parseDate(s)
		if err != nil {
			if !isUnsupported(err) {
				t.Fatalf("parseDate(%q): %v, want an unsupported error", s, err)
			}
			if want[i] != nil {
				// Node reads it; Go may reject it only outside the ISO form,
				// for a field out of range, or for a local time outside the
				// zone table.
				m := isoDate.FindStringSubmatch(s)
				local := m != nil && m[4] != "" && m[8] == ""
				year, _, inRange := isoFieldsInRange(s)
				localKnown := supported && year >= icuFirstYear && year <= icuLastYear
				if inRange && (!local || localKnown) && mismatches < 20 {
					mismatches++
					t.Errorf("TZ=%s parseDate(%q) rejected a valid ISO date: %v; Node %v", c, s, err, int64(*want[i]))
				}
			}
			continue
		}
		if m := isoDate.FindStringSubmatch(s); m != nil && m[4] != "" && m[8] == "" {
			if year, _, _ := isoFieldsInRange(s); !supported || year < icuFirstYear || year > icuLastYear {
				t.Errorf("TZ=%s parseDate(%q) accepted a local time it cannot resolve", c, s)
			}
		}
		accepted++
		if want[i] == nil || got != *want[i] {
			if mismatches < 20 {
				mismatches++
				node := "NaN"
				if want[i] != nil {
					node = fmt.Sprint(int64(*want[i]))
				}
				t.Errorf("TZ=%s parseDate(%q) = %d, Node %s", c, s, int64(got), node)
			}
		}
	}
	return accepted
}

// unsetMatchesZone checks, without Node, that parseDate with TZ unset reads
// every input as it does with TZ set to the host's zone, the zone Node uses
// when TZ is unset. Replay mode uses it when no Node answer is stored for the
// host's zone; the TZ-set cases and TestLocalZonesMatchNode compare zones
// with Node.
func unsetMatchesZone(t *testing.T, zone string, inputs []string) (accepted int) {
	t.Helper()
	type result struct {
		v   float64
		err string
	}
	read := func() []result {
		out := make([]result, len(inputs))
		for i, s := range inputs {
			v, err := parseDate(s)
			if err != nil {
				out[i].err = err.Error()
				continue
			}
			out[i].v = v
		}
		return out
	}
	unset := read()
	t.Setenv("TZ", zone)
	set := read()
	if err := os.Unsetenv("TZ"); err != nil {
		t.Fatal(err)
	}
	mismatches := 0
	for i, s := range inputs {
		if unset[i].err == "" {
			accepted++
		}
		if unset[i] != set[i] && mismatches < 20 {
			mismatches++
			t.Errorf("TZ unset: parseDate(%q) = %v %q; with TZ=%s %v %q", s, int64(unset[i].v), unset[i].err, zone, int64(set[i].v), set[i].err)
		}
	}
	t.Logf("TZ unset: no stored Node answer for this host's zone %s; compared with TZ=%s (check mode compares with live Node)", zone, zone)
	return accepted
}

// isoFieldsInRange reports whether the fields of an isoDate string are all in
// range, so that only the time value range can still reject it.
func isoFieldsInRange(s string) (int, int, bool) {
	m := isoDate.FindStringSubmatch(s)
	if m == nil || m[1] == "-000000" {
		return 0, 0, false
	}
	n := func(i, d int) int {
		if m[i] == "" {
			return d
		}
		v, _ := strconv.Atoi(m[i])
		return v
	}
	year, month, day := n(1, 0), n(2, 1), n(3, 1)
	hour, minute, second := n(4, 0), n(5, 0), n(6, 0)
	if month < 1 || month > 12 || day < 1 || day > daysIn(year, month) || minute > 59 || second > 59 || hour > 24 ||
		hour == 24 && (minute|second != 0 || strings.Trim(m[7], "0") != "") || n(10, 0) > 23 || n(11, 0) > 59 {
		return 0, 0, false
	}
	return year, month, true
}

func TestParseDateMatchesNode(t *testing.T) {
	inputs := isoCorpus(1, 6000)
	total := 0
	_, systemKnown := func() (string, bool) {
		t.Setenv("TZ", "")
		_ = os.Unsetenv("TZ")
		return localZoneSpans()
	}()
	cases := []struct {
		tz        tzCase
		supported bool
	}{
		{tzCase{}, systemKnown}, {tzCase{true, "UTC"}, true}, {tzCase{true, "Asia/Tokyo"}, true},
		{tzCase{true, ":Asia/Tokyo"}, true}, {tzCase{true, "America/New_York"}, true}, {tzCase{true, "US/Eastern"}, true},
		{tzCase{true, "Australia/Lord_Howe"}, true}, {tzCase{true, "Europe/London"}, true}, {tzCase{true, "America/St_Johns"}, true},
		{tzCase{true, "Poland"}, true}, {tzCase{true, "GMT"}, true},
		// V8 falls back to the C library's rules for these; Go rejects
		// every date and time without an offset.
		{tzCase{true, "UTC+9"}, false}, {tzCase{true, "JST-9"}, false}, {tzCase{true, "asia/tokyo"}, false},
		{tzCase{true, "JST"}, false}, {tzCase{true, "EST"}, true}, {tzCase{true, "SystemV/EST5EDT"}, false},
		{tzCase{true, "POLAND"}, false}, {tzCase{true, ""}, false}, {tzCase{true, "garbage"}, false},
	}
	for _, c := range cases {
		total += parseDateCase(t, c.tz, c.supported, inputs)
	}
	if total < 40000 {
		t.Errorf("only %d dates accepted; the corpus should mostly be ISO", total)
	}
	t.Logf("%d dates accepted over %d TZ settings", total, len(cases))
	t.Setenv("TZ", "UTC+9")
	if _, err := parseDate("2026-06-01T00:00:00"); !isUnsupported(err) || !strings.Contains(err.Error(), "without Z or an offset") {
		t.Errorf("TZ=UTC+9: %v, want the local time zone error", err)
	}
	if v, err := parseDate("2026-06-01T00:00:00Z"); err != nil || v != 1780272000000 {
		t.Errorf("TZ=UTC+9 with Z: %v %v", v, err)
	}
	// Strings outside the ISO form are unsupported whatever Date.parse does.
	for _, s := range []string{"2026-11-30 00:00Z", "2026-11-30Z", "Nov 30 2026", "2026/11/30", "x", "", "2026-11-30T00:00:00.000Z "} {
		if _, err := parseDate(s); !isUnsupported(err) {
			t.Errorf("parseDate(%q) = %v, want an unsupported error", s, err)
		}
	}
	_, err := parseDate("2026-11-30 00:00Z")
	if want := `Unsupported date "2026-11-30 00:00Z": Workkeel 3 reads ISO 8601 dates only, such as 2026-11-30 or 2026-11-30T09:00:00.000Z`; err.Error() != want {
		t.Errorf("message %q, want %q", err.Error(), want)
	}
}

// zoneIDs is every ID in testdata/icu_zone_ids.txt.
func zoneIDs(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "icu_zone_ids.txt"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Fields(string(data))
}

func TestTimeZoneTableHoldsEveryICUZone(t *testing.T) {
	ids := zoneIDs(t)
	if len(ids) != len(icuZones) {
		t.Fatalf("%d IDs in icu_zone_ids.txt, %d in the table", len(ids), len(icuZones))
	}
	// Node accepts every listed ID, under any ASCII case; supportedValuesOf
	// lists a subset of them.
	out := node(t, `const ok = tz => { try { new Intl.DateTimeFormat("en", { timeZone: tz }); return true; } catch { return false; } };
process.stdout.write(JSON.stringify({ ok: input.map(z => ok(z) && ok(z.toUpperCase()) && ok(z.toLowerCase())), supported: Intl.supportedValuesOf("timeZone") }));`, ids)
	var got struct {
		OK        []bool   `json:"ok"`
		Supported []string `json:"supported"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	for i, z := range ids {
		if !got.OK[i] {
			t.Errorf("Node rejects listed zone %s", z)
		}
		if _, ok := icuZone(strings.ToUpper(z)); !ok {
			t.Errorf("table lookup of %s ignoring case failed", z)
		}
	}
	for _, z := range got.Supported {
		if _, ok := icuZone(z); !ok {
			t.Errorf("supportedValuesOf zone %s is not in the table", z)
		}
	}
}

func TestTimeZoneSupportMatchesNode(t *testing.T) {
	names := []string{"UTC", "utc", "Asia/Tokyo", "ASIA/TOKYO", "asia/tokyo", "US/Eastern", "EST", "est5edt", "IST", "SystemV/AST4",
		"America/Nuuk", "America/Godthab", "Europe/Kyiv", "Etc/GMT-14", "etc/gmt+12", "GMT0", "Factory", "localtime", "posixrules",
		"posix/Asia/Tokyo", "right/UTC", "Etc/GMT+13", "Etc/GMT-15", "Etc/Unknown", "foo", " Asia/Tokyo", "Asia/Tokyo ", "Asia//Tokyo",
		"Asia/Tokyo\x00", "Europe/\u212aaliningrad", "\u0130ST", "UTC+9", "GMT+9", "+09", "+0900", "+09:00", "-05:30", "\u221209:00",
		"+9", "+24:00", "+23:59", "+23:60", "+09:00:00", "-00:00", "+00", ""}
	out := node(t, `process.stdout.write(JSON.stringify(input.map(tz => { try { new Intl.DateTimeFormat("en", { timeZone: tz }); return true; } catch { return false; } })));`, names)
	var accepted []bool
	if err := json.Unmarshal(out, &accepted); err != nil {
		t.Fatal(err)
	}
	for i, z := range names {
		unsupportedZone, invalid := timeZoneSupport(z)
		_, inTable := icuZone(z)
		switch {
		case !accepted[i]:
			if invalid == nil || invalid.Error() != "Invalid --timezone" {
				t.Errorf("%q: Node rejects it; Go %v %v", z, unsupportedZone, invalid)
			}
		case inTable:
			if unsupportedZone != nil || invalid != nil {
				t.Errorf("%q: in the table; Go %v %v", z, unsupportedZone, invalid)
			}
		default:
			if invalid != nil || !isUnsupported(unsupportedZone) || !offsetTimeZone.MatchString(z) {
				t.Errorf("%q: Node accepts it outside the table (an offset); Go %v %v", z, unsupportedZone, invalid)
			}
		}
	}
}

func TestFormatCutoffLocalMatchesNode(t *testing.T) {
	ids := zoneIDs(t)
	r := rand.New(rand.NewSource(2))
	type probe struct {
		Zone string  `json:"zone"`
		At   float64 `json:"at"`
	}
	var probes []probe
	first, last := icuTableStart, icuTableEnd-1
	for i, z := range ids {
		zone := z
		switch i % 3 {
		case 1:
			zone = strings.ToUpper(z)
		case 2:
			zone = strings.ToLower(z)
		}
		probes = append(probes, probe{zone, first}, probe{zone, last})
		for j := 0; j < 8; j++ {
			probes = append(probes, probe{zone, first + math.Floor(r.Float64()*(last-first))})
		}
		// Both sides of every change in the table.
		spans, _ := icuZone(z)
		for _, span := range strings.Split(spans, ";")[1:] {
			from, _, _ := strings.Cut(span, "@")
			var sec float64
			_, _ = fmt.Sscan(from, &sec)
			probes = append(probes, probe{zone, sec*1000 - 1}, probe{zone, sec * 1000}, probe{zone, sec*1000 + 999})
		}
	}
	out := node(t, `const cache = new Map();
const f = tz => { let x = cache.get(tz); if (!x) cache.set(tz, x = new Intl.DateTimeFormat("en-CA", { timeZone: tz, dateStyle: "full", timeStyle: "long" })); return x; };
process.stdout.write(JSON.stringify(input.map(p => f(p.zone).format(new Date(p.at)))));`, probes)
	var want []string
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	mismatches := 0
	for i, p := range probes {
		got, err := formatCutoffLocal(p.At, p.Zone)
		if err != nil {
			t.Fatalf("formatCutoffLocal(%v, %s): %v", p.At, p.Zone, err)
		}
		if got != want[i] && mismatches < 20 {
			mismatches++
			t.Errorf("%s at %s: go %q, node %q", p.Zone, toISOString(p.At), got, want[i])
		}
	}
	t.Logf("%d zones, %d probes", len(ids), len(probes))
	for _, ms := range []float64{icuTableStart - 1, icuTableEnd} {
		if err := cutoffYearSupport(ms); !isUnsupported(err) {
			t.Errorf("cutoff %s: %v, want an unsupported error", toISOString(ms), err)
		}
		if _, err := formatCutoffLocal(ms, "UTC"); !isUnsupported(err) {
			t.Errorf("formatCutoffLocal at %s: %v, want an unsupported error", toISOString(ms), err)
		}
	}
	for _, ms := range []float64{icuTableStart, icuTableEnd - 1} {
		if err := cutoffYearSupport(ms); err != nil {
			t.Errorf("cutoff %s: %v", toISOString(ms), err)
		}
	}
}

// urlCorpus is a seeded set of base URLs built from the parts the WHATWG
// parser treats differently.
func urlCorpus(seed int64, n int) []string {
	r := rand.New(rand.NewSource(seed))
	pick := func(xs ...string) string { return xs[r.Intn(len(xs))] }
	out := []string{
		"http://127.1:4000", "http://127.0.0.1:4000", "https://api.example.com/v1", "http://localhost:8080", "http://[::1]:4000",
		"http://0x7f.0.0.1", "http://127.000.0.1", "http://2130706433", "https://example.com.", "https://a..b", "https://1.2.3.4",
		"http://10.0.0.1/x", "https://host.123", "https://123.example.com", "https://my-host.example", "HTTPS://API.EXAMPLE.COM/v1",
		"https://api.example.com/tenant%2Fone/v1", "http://localhost:4000", "http://localhost:4000/", "http://localhost:0080/v1",
		"https://api.example.com:443/v1/", "https://api.example.com:0443", "http://127.0.0.1:80/a/./b/../c", "http://localhost/a/..",
		"http://localhost/a/.", "http://localhost/..", "http://localhost/./", "http://localhost/a//b/", "http://localhost/a/b/..//",
		"https://h.example:65535/x~y_z-1.2", "http://localhost:00000", "https://h.example/a/../../b", "https://h.example/.../x",
		"http://localhost:99999", "http://Localhost", "http://localhost/a%2e", "https://h/a\u00e9", "https://h/%2e/x", "https://h/a/%2E%2e/b",
		"https://h/a/.%2E", "https://h/?", "https://h/#", "https://h/?#", "https://h?", "https://h#", "https://@h", "https://:@h",
		"https://::@h", "https://a@b@h", "https://user@h", "https://:pw@h", "https:h", "https:\\\\h\\a", "https:/h", "https:///h",
		"https://h:0443/x", "https://h:443", "http://h:80/", "https://h:/", "https://H%41/x", "https://h%2fx/", "https://xn--abc/",
		"https://1.2.3.4./", "http://127.1/", "http://0x7f.1/", "http://[0:0::1]/", "http://[::ffff:127.0.0.1]/", "https://h/a b",
		"\t https://h/\n ", "https://h/a\tb", "ht\ttps://h/", "https://ex\u00e4mple.com/", "https://h/..", "https://h/%zz",
		"https://", "https:", "https://@", "https://:@/", "https://h:65536", "https://h:1a", "https://h:-1", "https://[::1", "https://[::1]x",
		"https://h/a?b", "https://h/a#b", "ftp://h/", "mailto:x@h", "h/v1", "//h/v1", "1http://h", "http+x://h", "", " ", "https://%41/",
		"https://%2e/", "https://./", "https://../", "https://a%00b/", "https://a%b/", "https://a%25b/", "http://LOCALHOST/", "http://127.0.0.1./",
		"http://[::1]./", "http://[0::1]/", "http://[::0:1]/", "http://0177.0.0.1/", "http://0x7F000001/", "http://127.0.0.0x1/",
		"http://127.0.1/", "http://localhost./", "https://h/\u007f", "https://h/a\"b<c>d^e`f{g}h|i'j", "https://h/\u0001", "https://h\\v1",
		"https://h/a/%2e%2E/../b/.", "https://h/a/b/%2e.", "http://[1:0:0:0:2:0:0:3]/", "https://h:080/", "http://h:443/", "https://h:80/",
		"https://%e4/", "https://a%ff.example/", "https://%C3%A4/", "https://a.%e4.b/",
		// Lone surrogates (WTF-8, as jsv keeps them; JSON sends U+FFFD to
		// Node, which is what new URL makes of them) and U+FFFD itself.
		"https://api.example.com/\xed\xa0\x80/v1", "https://api.example.com/a\xed\xb0\x80\xed\xa0\x80b", "https://a\xed\xa0\x80b/",
		"https://a\ufffdb/", "https://a%EF%BF%BDb/", "https://h/?\xed\xa0\x80", "https://h/#\xed\xa0\x80",
	}
	hosts := []string{"localhost", "LocalHost", "127.0.0.1", "127.1", "0x7f.0.0.1", "0177.0.0.1", "2130706433", "127.0.0.1.",
		"[::1]", "[0:0:0:0:0:0:0:1]", "[::ffff:7f00:1]", "[1::]", "[::]", "[1:2:3:4:5:6:7:8]", "[::1.2.3.4]", "[1::2::3]", "[g::]",
		"api.example.com", "API.Example.COM", "a..b", "-a-", "a_b", "a!b", "a%41b", "a%2Eb", "a%b", "a b", "a<b", "a^b", "a|b",
		"1.2.3.4.5", "1..2", "256.1", "1.256", "4294967295", "4294967296", "1.a", "a.1", "0x", "09", "xn--exmple-cua.com", "h.example."}
	for i := 0; i < n; i++ {
		s := pick("http", "https", "HTTPS", "hTtP", "ftp", "") + pick("://", "://", ":", ":/", ":\\\\", ":///", "//")
		if r.Intn(8) == 0 {
			s += pick("@", ":@", "u@", "u:p@", "::@", "a@b@")
		}
		s += hosts[r.Intn(len(hosts))]
		if r.Intn(4) == 0 {
			s += ":" + pick("", "80", "443", "0080", "4000", "65535", "65536", "x", "00000")
		}
		segments := r.Intn(4)
		for j := 0; j < segments; j++ {
			s += pick("/", "/", "\\") + pick("v1", "", ".", "..", "%2e", "%2E%2e", ".%2e", "a b", "t%2Fx", "é", "~x", "a^b", "%zz", "{x}")
		}
		switch r.Intn(10) {
		case 0:
			s += pick("?", "?x", "#", "#y", "?#")
		case 1:
			s = pick("", " ", "\t", "\x01") + s + pick("", " ", "\n", "\x00")
		}
		out = append(out, s)
	}
	return out
}

func TestGatewayURLMatchesNode(t *testing.T) {
	urls := urlCorpus(3, 4000)
	// jsv quotes a lone surrogate as a \u escape, so Node gets the same
	// UTF-16 string (encoding/json would send one U+FFFD per byte).
	quoted := make([]string, len(urls))
	for i, u := range urls {
		quoted[i] = jsv.QuoteString(u)
	}
	input := json.RawMessage("[" + strings.Join(quoted, ",") + "]")
	out := node(t, `process.stdout.write(JSON.stringify(input.map(value => {
  let url;
  try { url = new URL(value); } catch { return { failure: true }; }
  const loopback = ["localhost", "127.0.0.1", "[::1]"].includes(url.hostname);
  return { scheme: url.protocol, host: url.hostname, href: url.href, credentials: !!(url.username || url.password),
    search: !!url.search, hash: !!url.hash, valid: !url.username && !url.password && !url.search && !url.hash &&
      (url.protocol === "https:" || url.protocol === "http:" && loopback) };
})));`, input)
	var want []struct {
		Failure     bool   `json:"failure"`
		Scheme      string `json:"scheme"`
		Host        string `json:"host"`
		Href        string `json:"href"`
		Credentials bool   `json:"credentials"`
		Search      bool   `json:"search"`
		Hash        bool   `json:"hash"`
		Valid       bool   `json:"valid"`
	}
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	mismatches, valid, unsupportedHosts := 0, 0, 0
	report := func(format string, args ...any) {
		if mismatches < 30 {
			t.Errorf(format, args...)
		}
		mismatches++
	}
	for i, value := range urls {
		w := want[i]
		u, err := parseGatewayURL(value)
		host, ok, hostErr := gatewayHost(value)
		if err != nil {
			if !isUnsupported(err) || !isUnsupported(hostErr) {
				report("%q: %v / %v, want an unsupported error", value, err, hostErr)
			}
			unsupportedHosts++
			continue
		}
		httpScheme := w.Scheme == "http:" || w.Scheme == "https:"
		switch {
		case u.otherScheme:
			if !w.Failure && httpScheme {
				report("%q: Go sees another scheme, Node %s", value, w.Scheme)
			}
		case u.failure:
			if !w.Failure {
				report("%q: Go fails, Node parses %s", value, w.Href)
			}
		default:
			if w.Failure || !httpScheme {
				report("%q: Go parses %s, Node fails or another scheme", value, u.href)
				continue
			}
			if u.scheme+":" != w.Scheme || u.hostname != w.Host || u.credentials != w.Credentials || u.search != w.Search || u.hash != w.Hash {
				report("%q: Go %+v, Node %+v", value, u, w)
			}
			if !u.credentials && !u.search && !u.hash && u.href != w.Href {
				report("%q: href Go %q, Node %q", value, u.href, w.Href)
			}
		}
		if hostErr != nil || ok != w.Valid || ok && host != w.Host {
			report("gatewayHost(%q) = %q %v %v, Node %q %v", value, host, ok, hostErr, w.Host, w.Valid)
		}
		if ok {
			valid++
		}
	}
	if mismatches > 0 {
		t.Errorf("%d mismatches", mismatches)
	}
	t.Logf("%d URLs, %d valid gateway URLs, %d unsupported hosts", len(urls), valid, unsupportedHosts)
	if valid < 500 {
		t.Errorf("only %d valid URLs in the corpus", valid)
	}
	_, _, err := gatewayHost("https://ex\u00e4mple.com/v1")
	if want := `Unsupported gateway base_url host "ex` + "\u00e4" + `mple.com": Workkeel 3 reads ASCII host names only; write an internationalized name in its xn-- form`; err == nil || err.Error() != want {
		t.Errorf("message %v, want %q", err, want)
	}
}

func TestSameDimensionMatchesNode(t *testing.T) {
	r := rand.New(rand.NewSource(4))
	alphabet := []string{"a", "b", "A", "B", "1", "-", "_", ".", "/", " ", "z", "Z", "0", "@", "~", "é", "\u0001"}
	type pair struct {
		A []map[string]string `json:"a"`
		B []map[string]string `json:"b"`
	}
	var pairs []pair
	for len(pairs) < 3000 {
		n := 1 + r.Intn(5)
		seen := map[string]bool{}
		var entries []map[string]string
		for len(entries) < n {
			name := ""
			for k := 1 + r.Intn(4); k > 0; k-- {
				name += alphabet[r.Intn(len(alphabet))]
			}
			if seen[name] {
				continue
			}
			seen[name] = true
			entries = append(entries, map[string]string{"name": name, "version": fmt.Sprint(r.Intn(2))})
		}
		other := append([]map[string]string{}, entries...)
		r.Shuffle(len(other), func(i, j int) { other[i], other[j] = other[j], other[i] })
		if r.Intn(5) == 0 {
			other[0] = map[string]string{"name": other[0]["name"], "version": "9"}
		}
		pairs = append(pairs, pair{entries, other})
	}
	out := node(t, `const sorted = v => [...v].sort((a, b) => (a.path ?? a.name).localeCompare(b.path ?? b.name));
process.stdout.write(JSON.stringify(input.map(p => JSON.stringify(sorted(p.a)) === JSON.stringify(sorted(p.b)))));`, pairs)
	var want []bool
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	compared, rejected := 0, 0
	for i, p := range pairs {
		a, _ := json.Marshal(p.A)
		b, _ := json.Marshal(p.B)
		x, _ := jsv.Parse(string(a))
		y, _ := jsv.Parse(string(b))
		same, err := sameDimension("runtime", x, y)
		if err != nil {
			if !isUnsupported(err) {
				t.Fatalf("sameDimension(%s, %s): %v", a, b, err)
			}
			rejected++
			continue
		}
		compared++
		if same != want[i] {
			t.Errorf("sameDimension(%s, %s) = %v, Node %v", a, b, same, want[i])
		}
	}
	t.Logf("%d compared, %d unsupported", compared, rejected)
	if compared < 1000 || rejected < 100 {
		t.Errorf("corpus too narrow: %d compared, %d unsupported", compared, rejected)
	}
}

// TestLocalZonesMatchNode checks local time zone by zone, independently of
// the generator: for a seeded sample of the IDs in icuLocalZones, every local
// date and time parseDate reads equals Date.parse with that TZ; for every
// listed ID left out of icuLocalZones, parseDate rejects them all.
func TestLocalZonesMatchNode(t *testing.T) {
	var in, out []string
	for _, z := range zoneIDs(t) {
		if icuLocalZones[z] {
			in = append(in, z)
		} else {
			out = append(out, z)
		}
	}
	r := rand.New(rand.NewSource(5))
	r.Shuffle(len(in), func(i, j int) { in[i], in[j] = in[j], in[i] })
	in = in[:24]
	var walls []string
	for i := 0; i < 300; i++ {
		ms := icuTableStart + math.Floor(r.Float64()*(icuTableEnd-icuTableStart))
		walls = append(walls, strings.TrimSuffix(toISOString(ms), "Z"))
	}
	walls = append(walls, "2020-01-01T00:00:00", "2050-12-31T23:59:59.999", "2026-03-08T02:30", "2026-11-01T01:30", "2026-03-29T01:30", "2026-10-25T01:30")
	checked := 0
	for _, z := range append(in, out...) {
		c := tzCase{true, z}
		t.Setenv("TZ", z)
		got, _ := nodeTZ(t, c, `process.stdout.write(JSON.stringify(input.map(s => Date.parse(s))))`, walls)
		var want []*float64
		if err := json.Unmarshal(got, &want); err != nil {
			t.Fatal(err)
		}
		for i, s := range walls {
			v, err := parseDate(s)
			if !icuLocalZones[z] {
				if !isUnsupported(err) {
					t.Errorf("TZ=%s parseDate(%q) = %v %v, want unsupported", z, s, v, err)
				}
				continue
			}
			if err != nil || want[i] == nil || v != *want[i] {
				t.Errorf("TZ=%s parseDate(%q) = %v %v, Node %v", z, s, v, err, want[i])
			}
			checked++
		}
	}
	t.Logf("%d local times equal in %d zones; %d excluded zones rejected", checked, len(in), len(out))
}
