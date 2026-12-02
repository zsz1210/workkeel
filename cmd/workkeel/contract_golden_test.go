package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	hexenc "encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rogpeppe/go-internal/diff"
	"github.com/rogpeppe/go-internal/testscript"
)

// Golden files for the contract command (WOR-12 9a-6a, replay only since
// 9a-6b).
//
// Each contract step compares the Go entry with its golden,
// testdata/contract/NAME.json for testdata/script/NAME.txtar. The goldens were
// recorded from the Workkeel 2.x Node CLI (2.1.0 at 776ed937, Node 24.20.0;
// see the file's "source") in WOR-12 9a-6a and are frozen: the tests no
// longer run Node (WOR-12 9a-6b), so they are not recorded again. A step whose
// golden is Go's own answer (a former hand-off to Node, or a run that follows
// from one) carries "answer": "go"; contract-negative.txtar's goldens that
// were changed by hand to show that a difference is caught carry "answer":
// "edited". testdata/contract/README.md lists both.
//
// A golden holds a step's result in "golden form", the normalization that
// makes it the same on every run:
//
//   - The script's $WORK directory (and its real path) becomes $WORK.
//   - A mutation lock name workkeel-mutation-<hash>.lock, where the hash comes
//     from a project path below $WORK, names that path instead:
//     workkeel-mutation-<lock:project>.lock.
//   - Values the step generated (generated tokens) become placeholders:
//     <timestamp>, <claim-id-N>, <history-hash-N>.
//   - Values an earlier step generated and stored differ from run to run. A
//     stored claim id or history hash that does not occur in the script file
//     becomes <stored-claim-id-N> or <stored-history-hash-N>, numbered in
//     order of first appearance in the starting files. A stored time is
//     bound to where the starting files hold it: <time@t:PATH#K> (see layer).
//   - An ongoing lifecycle keeps no measured durations: elapsed_ms becomes
//     <since:T>, where T is as_of minus the duration, the instant the
//     measurement started (the task's stored start, bound like a stored
//     time). The current phase becomes <phase-since:MS>, the same instant for
//     that phase, which is computed from earlier phases and stays an unbound
//     word.
//   - Times from this run's clock that are not tokens of the step: a now-env
//     value is <now-env:NAME> (whole days from it <now-env:NAME-7d>), any
//     other time from the script's start to two hours later that the
//     starting files do not hold <run-time> (see runTime). Times in the
//     script file stay exact.
//   - Single words that differed between the recordings are <volatile-N>,
//     bound to the starting files when they held the value.
//
// A golden step stores the exit code, stdout, stderr, the files the recorded
// run changed, added or removed compared with the starting files (unchanged
// files are taken from the starting files on replay) and the mutation locks
// before and after the run. Text that is not UTF-8 is stored as base64.

// goldenSource describes where the goldens come from: the Workkeel and Node
// versions they were recorded with.
type goldenSource struct {
	Workkeel string `json:"workkeel"`
	Node     string `json:"node"`
}

type goldenFile struct {
	Source goldenSource `json:"source"`
	Steps  []goldenStep `json:"steps"`
}

type goldenStep struct {
	Step    int    `json:"step"`
	Command string `json:"command"`
	// Answer is "go" for a golden that holds Go's own answer instead of the
	// recorded Workkeel 2.x one, and "edited" for one changed by hand in
	// contract-negative.txtar; empty for a recorded Workkeel 2.x answer.
	Answer string `json:"answer,omitempty"`
	// If holds the platform conditions of the script line, such as
	// "darwin": replay on another platform skips the step, as the script does.
	If   string `json:"if,omitempty"`
	Exit int    `json:"exit"`
	// SchemaErrors is set for -verdict steps: whether the recorded run
	// printed a schema error message.
	SchemaErrors *bool                 `json:"schema_errors,omitempty"`
	Stdout       goldenText            `json:"stdout"`
	Stderr       goldenText            `json:"stderr"`
	Files        map[string]goldenData `json:"files,omitempty"`
	Removed      []string              `json:"removed,omitempty"`
	LocksBefore  []string              `json:"locks_before,omitempty"`
	Locks        []string              `json:"locks,omitempty"`
}

// goldenText is text that is written as a JSON string when it is UTF-8 and
// as {"base64": ...} otherwise, so every byte survives.
type goldenText []byte

func (t goldenText) MarshalJSON() ([]byte, error) {
	if utf8.Valid(t) {
		return marshalNoEscape(string(t))
	}
	return marshalNoEscape(map[string]string{"base64": base64.StdEncoding.EncodeToString(t)})
}

func (t *goldenText) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*t = []byte(s)
		return nil
	}
	var obj struct {
		Base64 string `json:"base64"`
	}
	if err := json.Unmarshal(b, &obj); err != nil {
		return err
	}
	data, err := base64.StdEncoding.DecodeString(obj.Base64)
	*t = data
	return err
}

// goldenData is one file: its mode (octal fs.FileMode bits) and content.
type goldenData struct {
	Mode string     `json:"mode"`
	Data goldenText `json:"data"`
}

func marshalNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// goldenState is one script's golden file while the script runs.
type goldenState struct {
	name   string // script name, without .txtar
	path   string // golden file
	source []byte // the script file, to tell fixture values from stored ones
	work   string // the script's $WORK

	started time.Time            // when the script started
	nowEnv  map[string]time.Time // values set by now-env, by variable name

	// conds holds, for each contract line of the script whose conditions
	// hold on this platform, its conditions ("" for none), in script order.
	conds    []string
	condsErr error

	loaded bool
	golden goldenFile // replay, check: the golden file
	next   int        // replay, check: index of the next step
	steps  int        // contract steps run so far
}

type goldenKey struct{}

// setupGolden attaches a goldenState to a script. The state is finished when
// the script ends: a script that ran fewer steps than its golden holds
// fails.
func setupGolden(env *testscript.Env, scriptDir, goldenDir string) error {
	name := strings.TrimPrefix(filepath.Base(env.WorkDir), "script-")
	source, err := os.ReadFile(filepath.Join(scriptDir, name+".txtar"))
	if err != nil {
		return err
	}
	st := &goldenState{name: name, path: filepath.Join(goldenDir, name+".json"), source: source, work: env.WorkDir,
		started: time.Now(), nowEnv: map[string]time.Time{}}
	st.conds, st.condsErr = contractLineConds(source)
	env.Values[goldenKey{}] = st
	t := env.T()
	env.Defer(func() {
		if f, ok := t.(interface{ Failed() bool }); ok && f.Failed() {
			return
		}
		if s, ok := t.(interface{ Skipped() bool }); ok && s.Skipped() {
			return
		}
		if err := st.finish(); err != nil {
			if e, ok := t.(interface{ Errorf(string, ...any) }); ok {
				e.Errorf("%v", err)
			} else {
				t.Fatal(err)
			}
		}
	})
	return nil
}

func goldenStateOf(ts *testscript.TestScript) *goldenState {
	st, _ := ts.Value(goldenKey{}).(*goldenState)
	if st == nil {
		ts.Fatalf("contract: no golden state; run the scripts through TestScripts")
	}
	return st
}

func (st *goldenState) finish() error {
	st.skipOtherPlatforms()
	if st.loaded && st.next != len(st.golden.Steps) {
		return fmt.Errorf("contract: %s: the script ran %d contract steps, the golden %s holds %d",
			st.name, st.next, st.rel(), len(st.golden.Steps))
	}
	return nil
}

func (st *goldenState) rel() string { return filepath.Join("testdata", "contract", st.name+".json") }

// nextStep returns the golden step for the step about to run (replay, check).
func (st *goldenState) nextStep(ts *testscript.TestScript, command string) goldenStep {
	if !st.loaded {
		data, err := os.ReadFile(st.path)
		if err != nil {
			ts.Fatalf("contract: no golden for %s (%v)", st.name, err)
		}
		if err := json.Unmarshal(data, &st.golden); err != nil {
			ts.Fatalf("contract: %s: %v", st.rel(), err)
		}
		st.loaded = true
	}
	st.skipOtherPlatforms()
	if st.next >= len(st.golden.Steps) {
		ts.Fatalf("contract: %s holds %d steps, the script runs more", st.rel(), len(st.golden.Steps))
	}
	g := st.golden.Steps[st.next]
	st.next++
	if ok, _ := matchTemplate([]byte(g.Command), []byte(command), &slotEnv{values: map[string]string{}}); g.Step != st.next || !ok {
		ts.Fatalf("contract: step %d is %q, but %s step %d is %q", st.next, command, st.rel(), g.Step, g.Command)
	}
	return g
}

// skipOtherPlatforms passes over golden steps whose script line does not run
// on this platform.
func (st *goldenState) skipOtherPlatforms() {
	for st.loaded && st.next < len(st.golden.Steps) {
		if ok, err := platformConds(st.golden.Steps[st.next].If); err != nil || ok {
			return
		}
		st.next++
	}
}

var (
	contractLine = regexp.MustCompile(`^\s*((?:\[[^\]]*\]\s*)*)(?:!\s*)?contract(?:\s|$)`)
	condGroup    = regexp.MustCompile(`\[([^\]]*)\]`)
)

// contractLineConds lists the conditions of the script's contract lines that
// run on this platform, in order. Only platform conditions (GOOS names,
// unix, with ! for negation) are supported on contract lines.
func contractLineConds(source []byte) ([]string, error) {
	script := string(source)
	if i := strings.Index(script, "\n-- "); i >= 0 {
		script = script[:i+1]
	}
	if strings.HasPrefix(script, "-- ") {
		script = ""
	}
	var out []string
	for _, line := range strings.Split(script, "\n") {
		m := contractLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		var conds []string
		for _, c := range condGroup.FindAllStringSubmatch(m[1], -1) {
			conds = append(conds, strings.TrimSpace(c[1]))
		}
		cond := strings.Join(conds, " ")
		ok, err := platformConds(cond)
		if err != nil {
			return nil, fmt.Errorf("%q: %v", strings.TrimSpace(line), err)
		}
		if ok {
			out = append(out, cond)
		}
	}
	return out, nil
}

// platformConds evaluates space-separated platform conditions; "" holds.
func platformConds(conds string) (bool, error) {
	for _, c := range strings.Fields(conds) {
		name, neg := strings.CutPrefix(c, "!")
		var v bool
		switch name {
		case "unix":
			v = runtime.GOOS != "windows" && runtime.GOOS != "plan9"
		case "aix", "android", "darwin", "dragonfly", "freebsd", "illumos", "ios", "js", "linux", "netbsd", "openbsd", "plan9", "solaris", "wasip1", "windows":
			v = runtime.GOOS == name
		default:
			return false, fmt.Errorf("condition [%s] on a contract line: only platform conditions are supported", c)
		}
		if v == neg {
			return false, nil
		}
	}
	return true, nil
}

// goldenStepRun is what golden form needs from one contract step.
type goldenStepRun struct {
	before      map[string]contractFile
	locksBefore []string
	dir         string // the project directory (the script's current directory)
	zone        string // the step's --timezone argument, if any
}

// layer is the golden-form rewrite of one step: $WORK, lock names, stored
// values and times. It depends only on the step's starting state, so the
// golden, the Go run and the starting files share it.
//
// A time that is stored in the starting files or read from this run's clock
// is kept as it is; the golden matches it with a slot (see matchTemplate):
// <time@LOC|...>, LOC naming where the starting files hold that value
// (t:PATH#K, the K-th time in PATH), or <run-time>. Starting files are
// indexed in base form ($WORK, lock names and stored ids replaced, times as
// they are), so the index is the same on every run.
type layer struct {
	st       *goldenState
	replacer *strings.Replacer
	pairs    []string
	before   map[string]contractFile
	paths    map[string][2][]string // replay: times and long words by path
	zone     string                 // the step's --timezone argument (see localForm)
}

// longWord tells whether a word can be bound to the starting files: at least
// eight characters with a digit, such as a commit ID, a hash or a part of a
// claim id.
func longWord(w []byte) bool {
	return len(w) >= 8 && bytes.ContainsAny(w, "0123456789")
}

// pathValues lists the times (kind "t") or long words ("w") of one starting
// file in base form; replay builds it only for the files its slots name.
func (l *layer) pathValues(kind, path string) []string {
	if l.paths == nil {
		l.paths = map[string][2][]string{}
	}
	if v, ok := l.paths[path]; ok {
		if kind == "w" {
			return v[1]
		}
		return v[0]
	}
	var v [2][]string
	for raw, f := range l.before {
		if string(l.base([]byte(raw))) != path {
			continue
		}
		text := l.base(f.data)
		isoTimes(text, func(m []byte) []byte { v[0] = append(v[0], string(m)); return m })
		for _, w := range wordRun.FindAll(text, -1) {
			if longWord(w) {
				v[1] = append(v[1], string(w))
			}
		}
	}
	l.paths[path] = v
	if kind == "w" {
		return v[1]
	}
	return v[0]
}

// lookup returns the value a locator names in this step's starting files.
func (l *layer) lookup(loc string) (string, bool) {
	kind, rest, ok := strings.Cut(loc, ":")
	if !ok {
		return "", false
	}
	i := strings.LastIndex(rest, "#")
	if i < 0 {
		return "", false
	}
	k, err := strconv.Atoi(rest[i+1:])
	if err != nil {
		return "", false
	}
	list := l.pathValues(kind, rest[:i])
	if k < 0 || k >= len(list) {
		return "", false
	}
	return list[k], true
}

var lockNameHash = regexp.MustCompile(`workkeel-mutation-([0-9a-f]{20})\.lock`)

func (st *goldenState) layerFor(sr goldenStepRun) *layer {
	var pairs []string
	// Stored values: tokens in the starting files that the script file does
	// not contain, numbered by first appearance in path order.
	counts := map[string]int{}
	seen := map[string]bool{}
	for _, path := range sortedPaths(sr.before) {
		text := sr.before[path].data
		for _, kind := range tokenKinds {
			for _, m := range kind.pattern.FindAllSubmatch(text, -1) {
				for _, value := range m[1:] {
					v := string(value)
					if seen[v] || bytes.Contains(st.source, value) {
						continue
					}
					seen[v] = true
					// Stored times are not replaced: they are bound to where the
					// starting files hold them (see layer).
					if kind.numbered {
						counts[kind.name]++
						pairs = append(pairs, v, fmt.Sprintf("<stored-%s-%d>", kind.name, counts[kind.name]))
					}
				}
			}
		}
	}
	// $WORK, its real path first when that is longer.
	work := []string{st.work}
	if real, err := filepath.EvalSymlinks(st.work); err == nil && real != st.work {
		work = append(work, real)
	}
	for _, w := range work {
		pairs = append(pairs, w, "$WORK")
	}
	l := newLayer(st, pairs)
	l.before = sr.before
	l.zone = sr.zone
	return l
}

func newLayer(st *goldenState, pairs []string) *layer {
	// Longer values first, so no value is replaced inside another.
	type pair struct{ old, new string }
	ps := make([]pair, 0, len(pairs)/2)
	for i := 0; i < len(pairs); i += 2 {
		ps = append(ps, pair{pairs[i], pairs[i+1]})
	}
	sort.SliceStable(ps, func(i, j int) bool { return len(ps[i].old) > len(ps[j].old) })
	sorted := make([]string, 0, len(pairs))
	for _, p := range ps {
		sorted = append(sorted, p.old, p.new)
	}
	return &layer{st: st, replacer: strings.NewReplacer(sorted...), pairs: sorted}
}

// noteNowEnv records a value now-env set, so goldens can name it.
func (st *goldenState) noteNowEnv(name string, t time.Time) { st.nowEnv[name] = t }

var (
	// isoTime matches at the start of the text; isoTimes finds the starts.
	isoTime = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})`)
	// The en-US long form Intl.DateTimeFormat writes, such as "Tuesday,
	// December 1, 2026 at 4:06:52 a.m. UTC" or "... 3:06:52 p.m. GMT+9",
	// with the zone name that follows.
	localTime = regexp.MustCompile(`((?:Mon|Tues|Wednes|Thurs|Fri|Satur|Sun)day, (?:January|February|March|April|May|June|July|August|September|October|November|December) \d{1,2}, \d{4} at \d{1,2}:\d{2}:\d{2}[ \x{202f}\x{a0}][ap]\.m\.) (UTC|GMT(?:[+-]\d{1,2}(?::\d{2})?)?|[A-Z]{2,5})`)
)

const day = 24 * time.Hour

// runTime names an ISO time that comes from the clock of this run rather
// than from the script: a now-env value (<now-env:NAME>), a whole number of
// days before or after one (<now-env:NAME-7d>), a time the starting files
// hold (<time@LOC|...> in record form) or any other time from the start of
// the script to two hours from now (<run-time>); the replay form keeps those
// last two as they are (see layer). A time that occurs in the script file, or
// any other time, stays as it is.
func (l *layer) runTime(text []byte, t time.Time) []byte {
	st := l.st
	if bytes.Contains(st.source, text) {
		return text
	}
	names := make([]string, 0, len(st.nowEnv))
	for n := range st.nowEnv {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		d := t.Sub(st.nowEnv[n].Truncate(time.Millisecond))
		if days := wholeDays(d); d == days*day && days >= -400 && days <= 400 {
			return []byte("<now-env:" + n + dayText(days) + ">")
		}
	}
	// Any other time is kept for a slot of the golden to match.
	return text
}

// isoTimes replaces each ISO-8601 time in b by f(time text). It looks for a
// "T" after a date first, since a regular expression without a literal
// prefix is slow on the large files the contract steps compare.
func isoTimes(b []byte, f func([]byte) []byte) []byte {
	isDigit := func(c byte) bool { return '0' <= c && c <= '9' }
	var out []byte
	last := 0
	for i := 10; i < len(b); i++ {
		if b[i] != 'T' || b[i-3] != '-' || b[i-6] != '-' || !isDigit(b[i-1]) || !isDigit(b[i-10]) || i-10 < last {
			continue
		}
		m := isoTime.Find(b[i-10 : min(len(b), i+40)])
		if m == nil {
			continue
		}
		out = append(out, b[last:i-10]...)
		out = append(out, f(m)...)
		last = i - 10 + len(m)
		i = last - 1
	}
	if out == nil {
		return b
	}
	return append(out, b[last:]...)
}

func (l *layer) runTimes(b []byte) []byte {
	b = isoTimes(b, func(m []byte) []byte {
		t, err := time.Parse(time.RFC3339Nano, string(m))
		if err != nil {
			return m
		}
		return l.runTime(m, t)
	})
	if !bytes.Contains(b, []byte(".m. ")) {
		return b
	}
	return localTime.ReplaceAllFunc(b, l.localForm)
}

// localForm names a long local form (see localTime) that shows a now-env
// time, keeping its zone name and requiring the exact wall-clock reading:
//
//   - With a --timezone zone ID, <now-env:NAME local@ZONE> is the value (or a
//     whole number of days from it, <now-env:NAME-7d local@ZONE>) read in
//     that zone. The zone name stays as it is, except that in a zone with
//     summer time a name equal to the zone database's abbreviation for that
//     instant (EST, EDT) is <zone-abbr>, which the season decides.
//   - Without one, <now-env:NAME local+09:00> is the value read at that
//     offset from UTC, and the zone name stays as it is.
//
// A long local form of another time from this run's clock is
// <run-time local> followed by its zone name; any other one stays as it is.
func (l *layer) localForm(m []byte) []byte {
	st := l.st
	if bytes.Contains(st.source, m) {
		return m
	}
	sub := localTime.FindSubmatch(m)
	wall := strings.NewReplacer("\u202f", " ", "\u00a0", " ", "a.m.", "AM", "p.m.", "PM").Replace(string(sub[1]))
	name := string(sub[2])
	// The wall-clock reading, as if it were UTC.
	t, err := time.Parse("Monday, January 2, 2006 at 3:04:05 PM", wall)
	if err != nil {
		return m
	}
	loc := zoneLocation(l.zone)
	names := make([]string, 0, len(st.nowEnv))
	for n := range st.nowEnv {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		v := st.nowEnv[n].Truncate(time.Second)
		if loc != nil {
			days := wholeDays(t.Sub(wallClock(v, loc)))
			at := v.Add(days * day)
			if days < -400 || days > 400 || !wallClock(at, loc).Equal(t) {
				continue
			}
			if abbr, _ := at.In(loc).Zone(); abbr == name && summerTime(loc, at) {
				name = "<zone-abbr>"
			}
			return []byte(fmt.Sprintf("<now-env:%s%s local@%s> %s", n, dayText(days), l.zone, name))
		}
		d := t.Sub(v)
		days := wholeDays(d)
		off := d - days*day
		if off < -14*time.Hour || off > 14*time.Hour || off%(15*time.Minute) != 0 || days < -400 || days > 400 {
			continue
		}
		sign := "+"
		if off < 0 {
			sign, off = "-", -off
		}
		return []byte(fmt.Sprintf("<now-env:%s%s local%s%02d:%02d> %s", n, dayText(days), sign, off/time.Hour, off%time.Hour/time.Minute, name))
	}
	if !t.Before(st.started.Add(-time.Minute-14*time.Hour)) && !t.After(time.Now().Add(2*time.Hour+14*time.Hour)) {
		return []byte("<run-time local> " + name)
	}
	return m
}

// zoneLocation is the zone a --timezone argument names, or nil for none or
// an offset.
func zoneLocation(zone string) *time.Location {
	if zone == "" || zone[0] == '+' || zone[0] == '-' {
		return nil
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil
	}
	return loc
}

// wallClock is t's wall-clock reading in loc, as if it were UTC.
func wallClock(t time.Time, loc *time.Location) time.Time {
	y, mo, d := t.In(loc).Date()
	h, mi, s := t.In(loc).Clock()
	return time.Date(y, mo, d, h, mi, s, 0, time.UTC)
}

// wholeDays is d rounded to whole days.
func wholeDays(d time.Duration) time.Duration {
	if d < 0 {
		return -((-d + day/2).Truncate(day) / day)
	}
	return (d + day/2).Truncate(day) / day
}

func dayText(days time.Duration) string {
	switch {
	case days == 0:
		return ""
	case days < 0:
		return fmt.Sprintf("-%dd", -days)
	default:
		return fmt.Sprintf("+%dd", days)
	}
}

// summerTime tells whether loc's offset changes in the year of t.
func summerTime(loc *time.Location, t time.Time) bool {
	y := t.In(loc).Year()
	_, jan := time.Date(y, 1, 1, 0, 0, 0, 0, loc).Zone()
	_, jul := time.Date(y, 7, 1, 0, 0, 0, 0, loc).Zone()
	return jan != jul
}

// apply rewrites one text: base, then times from this run's clock.
func (l *layer) apply(b []byte) []byte { return l.runTimes(l.base(b)) }

// base rewrites lock names (they need the real hash), then $WORK and stored
// ids.
func (l *layer) base(b []byte) []byte {
	if lockNameHash.Match(b) {
		b = lockNameHash.ReplaceAllFunc(b, func(m []byte) []byte {
			if dir, ok := l.st.lockDir(string(lockNameHash.FindSubmatch(m)[1])); ok {
				return []byte("workkeel-mutation-<lock:" + dir + ">.lock")
			}
			return m
		})
	}
	return []byte(l.replacer.Replace(string(b)))
}

func (l *layer) applyAll(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = string(l.apply([]byte(n)))
	}
	sort.Strings(out)
	return out
}

// lockDir finds the directory below $WORK (at most three levels deep) whose
// path hashes to the lock hash, as the Workkeel 2.x module workkeel-lock
// computes it: sha256 of the resolved path, first 20 hex digits.
func (st *goldenState) lockDir(hash string) (string, bool) {
	roots := []string{st.work}
	if real, err := filepath.EvalSymlinks(st.work); err == nil && real != st.work {
		roots = append(roots, real)
	}
	for _, root := range roots {
		var found string
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || found != "" {
				return filepath.SkipAll
			}
			if !d.IsDir() {
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			if strings.Count(rel, string(filepath.Separator)) >= 3 || d.Name() == ".git" || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			sum := sha256.Sum256([]byte(path))
			if hexenc.EncodeToString(sum[:])[:20] == hash {
				found = filepath.ToSlash(rel)
				return filepath.SkipAll
			}
			return nil
		})
		if found != "" {
			return found, true
		}
	}
	return "", false
}

// goldenForm turns a run into golden form: the ongoing lifecycles, the
// comparison's normalization of generated tokens, then the layer.
func goldenForm(l *layer, before map[string]contractFile, run capturedRun) capturedRun {
	run = sinceRun(run)
	run = normalizeRun(run, knownText(before))
	out := capturedRun{code: run.code, stdout: l.apply(run.stdout), stderr: l.apply(run.stderr), files: map[string]contractFile{}}
	for path, f := range run.files {
		out.files[string(l.apply([]byte(path)))] = contractFile{mode: f.mode, data: l.apply(f.data)}
	}
	return out
}

// beforeForm is the golden form of the starting files: the content a run
// leaves unchanged.
func beforeForm(l *layer, before map[string]contractFile) map[string]contractFile {
	out := map[string]contractFile{}
	for path, f := range before {
		out[string(l.apply([]byte(path)))] = contractFile{mode: f.mode, data: l.apply(sinceText(f.data))}
	}
	return out
}

func sinceRun(run capturedRun) capturedRun {
	out := capturedRun{code: run.code, stdout: sinceText(run.stdout), stderr: sinceText(run.stderr), files: map[string]contractFile{}}
	for path, f := range run.files {
		out.files[path] = contractFile{mode: f.mode, data: sinceText(f.data)}
	}
	return out
}

// sinceText replaces the measured durations of each ongoing lifecycle in
// text by the instant the measurement started: elapsed_ms becomes <since:T>
// with T = as_of - duration, the task's stored start (bound to the starting
// files by the layer), and the current phase (currentPhase)
// <phase-since:MS>, the same instant in milliseconds since 1970. That one is
// computed from earlier phases, so it is not a stored time and stays an
// unbound word. Other phases stay as they are. Without a current phase only
// elapsed_ms changes.
func sinceText(text []byte) []byte {
	matches := ongoingLifecycle.FindAllSubmatchIndex(text, -1)
	if len(matches) == 0 {
		return text
	}
	phase := currentPhase(text)
	out := bytes.Clone(text)
	for i := len(matches) - 1; i >= 0; i-- {
		m := matches[i]
		asOf, err := time.Parse(time.RFC3339Nano, string(text[m[2]:m[3]]))
		if err != nil {
			continue
		}
		since := func(digits []byte) []byte {
			n, err := strconv.ParseInt(string(digits), 10, 64)
			if err != nil {
				return digits
			}
			return []byte("<since:" + asOf.Add(-time.Duration(n)*time.Millisecond).UTC().Format("2006-01-02T15:04:05.000Z") + ">")
		}
		phaseSince := func(digits []byte) []byte {
			n, err := strconv.ParseInt(string(digits), 10, 64)
			if err != nil {
				return digits
			}
			return []byte(fmt.Sprintf("<phase-since:%d>", asOf.UnixMilli()-n))
		}
		type span struct {
			start, end int
			repl       []byte
		}
		spans := []span{{m[4], m[5], since(text[m[4]:m[5]])}}
		if phase != "" {
			for _, p := range phaseEntry.FindAllSubmatchIndex(text[m[6]:m[7]], -1) {
				if string(text[m[6]+p[2]:m[6]+p[3]]) == phase {
					spans = append(spans, span{m[6] + p[4], m[6] + p[5], phaseSince(text[m[6]+p[4] : m[6]+p[5]])})
				}
			}
		}
		for k := len(spans) - 1; k >= 0; k-- {
			sp := spans[k]
			out = append(out[:sp.start:sp.start], append(sp.repl, out[sp.end:]...)...)
		}
	}
	return out
}

// goldenRun rebuilds the golden-form recorded run of a step from the golden
// and the starting files.
func goldenRun(l *layer, sr goldenStepRun, g goldenStep) (capturedRun, error) {
	run := capturedRun{code: g.Exit, stdout: g.Stdout, stderr: g.Stderr, files: beforeForm(l, sr.before)}
	for _, path := range g.Removed {
		delete(run.files, path)
	}
	for path, f := range g.Files {
		mode, err := strconv.ParseUint(f.Mode, 8, 32)
		if err != nil {
			return run, fmt.Errorf("file %s: mode %q: %v", path, f.Mode, err)
		}
		run.files[path] = contractFile{mode: fs.FileMode(mode), data: f.Data}
	}
	return run, nil
}

// replayProblems compares a Go run with the golden step, with the problem
// texts saying "golden" for the recorded run. want and
// verdict are the step's -exit and -verdict; goRun is already masked for
// -verdict.
func replayProblems(l *layer, sr goldenStepRun, g goldenStep, want int, verdict bool, goRun capturedRun, goLocks []string) []string {
	var problems []string
	golden, err := goldenRun(l, sr, g)
	if err != nil {
		return []string{"golden: " + err.Error()}
	}
	if want >= 0 && golden.code != want {
		problems = append(problems, fmt.Sprintf("exit code: golden %d, want %d", golden.code, want))
	}
	if verdict && (g.SchemaErrors == nil || !*g.SchemaErrors) {
		problems = append(problems, "-verdict: the golden holds no schema error message")
	}
	goG := goldenForm(l, sr.before, goRun)
	if golden.code != goG.code {
		problems = append(problems, fmt.Sprintf("exit code: golden %d, go %d", golden.code, goG.code))
	}
	env := l.slots()
	problems = append(problems, compareTemplate("stdout", golden.stdout, goG.stdout, env)...)
	problems = append(problems, compareTemplate("stderr", golden.stderr, goG.stderr, env)...)
	problems = append(problems, compareTemplateTrees(golden.files, goG.files, env)...)
	locksBefore := l.applyAll(sr.locksBefore)
	if !slices.Equal(locksBefore, g.LocksBefore) && len(locksBefore)+len(g.LocksBefore) > 0 {
		problems = append(problems, fmt.Sprintf("mutation locks before the run: golden %v, now %v", g.LocksBefore, locksBefore))
	}
	goL := l.applyAll(goLocks)
	problems = append(problems, compareLocks("golden", locksBefore, g.Locks)...)
	problems = append(problems, compareLocks("go", locksBefore, goL)...)
	if !slices.Equal(g.Locks, goL) && len(g.Locks)+len(goL) > 0 {
		problems = append(problems, fmt.Sprintf("mutation locks after the run: golden %v, go %v", g.Locks, goL))
	}
	return problems
}

// compareTemplateTrees compares the golden files, which may hold volatile
// slots, with the files of the Go run.
func compareTemplateTrees(golden, goFiles map[string]contractFile, env *slotEnv) []string {
	all := map[string]contractFile{}
	for p, f := range golden {
		all[p] = f
	}
	for p, f := range goFiles {
		all[p] = f
	}
	var problems []string
	for _, p := range sortedPaths(all) {
		n, inGolden := golden[p]
		g, inGo := goFiles[p]
		switch {
		case !inGo:
			problems = append(problems, "file only written by golden: "+p)
		case !inGolden:
			problems = append(problems, "file only written by go: "+p)
		default:
			if n.mode != g.mode {
				problems = append(problems, fmt.Sprintf("file mode %s: golden %v, go %v", p, n.mode, g.mode))
			}
			problems = append(problems, compareTemplate("file "+p, n.data, g.data, env)...)
		}
	}
	return problems
}

// Slots. Some values in a recorded run are not generated by the step itself
// and are not stored tokens either, yet differ from run to run, because they
// are computed from values an earlier step generated: Git commit IDs over
// committed records, hashes and fingerprints over records with times,
// durations between earlier steps. When the goldens were recorded, each
// script ran several times and the recordings were compared atom by atom: a
// word (a run of [0-9A-Za-z_]) or a time. A word that differed between
// recordings is <volatile-K>; when the starting files held its value at the
// same places in every recording (a long word, see longWord), it is
// <volatile-K@LOC|...> and must equal the value at one of those places on
// replay. A time is <time@LOC|...> with the places all recordings shared, or
// <run-time> when it is not bound. All other text is kept exactly. At most
// two places are kept; each holds the same value.
//
// On replay a <volatile-K> slot matches any word, and slots with the same K
// must hold the same value everywhere in the step, because the recordings
// held one value there. Words are maximal, so every slot is next to a
// non-word byte or the text edge and the match is unambiguous. A time slot
// matches one ISO-8601 time.

var (
	wordRun = regexp.MustCompile(`[0-9A-Za-z_]+`)
	// templateSlot is a slot in a golden: a volatile word or a time.
	templateSlot = regexp.MustCompile(`<volatile-(\d+)(?:@([^<>]*))?>|<time@([^<>]*)>|<run-time>`)
)

// slotEnv is what matching a golden needs within one step: the value each
// volatile slot number took, and the starting files' values by locator.
type slotEnv struct {
	values map[string]string
	lookup func(loc string) (string, bool)
}

func (l *layer) slots() *slotEnv { return &slotEnv{values: map[string]string{}, lookup: l.lookup} }

func isWordByte(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

// matchTemplate reports whether got is tmpl with each slot replaced by a
// value it accepts: a volatile slot by a word (equal to a starting-file value
// at one of its locators, when it has some), a time slot by an ISO-8601 time
// (likewise). A volatile slot number already in env.values must hold the same
// word; the slot values are recorded there when the whole text matches. It
// returns why it does not match when the reason is not a plain difference.
func matchTemplate(tmpl, got []byte, env *slotEnv) (bool, string) {
	slots := templateSlot.FindAllSubmatchIndex(tmpl, -1)
	if len(slots) == 0 {
		return bytes.Equal(tmpl, got), ""
	}
	bound := func(locs []byte, value string) bool {
		if len(locs) == 0 || env.lookup == nil {
			return true
		}
		for _, loc := range strings.Split(string(locs), "|") {
			if v, ok := env.lookup(loc); ok && v == value {
				return true
			}
		}
		return false
	}
	pos, last := 0, 0
	local := map[string]string{}
	for _, s := range slots {
		lit := tmpl[last:s[0]]
		if !bytes.HasPrefix(got[pos:], lit) {
			return false, ""
		}
		pos += len(lit)
		last = s[1]
		if s[2] < 0 { // a time slot
			m := isoTime.Find(got[pos:min(len(got), pos+40)])
			if m == nil {
				return false, ""
			}
			var locs []byte
			if s[6] >= 0 {
				locs = tmpl[s[6]:s[7]]
			}
			if !bound(locs, string(m)) {
				return false, fmt.Sprintf("%s is %s, not the starting files' value there", tmpl[s[0]:s[1]], m)
			}
			pos += len(m)
			continue
		}
		start := pos
		for pos < len(got) && isWordByte(got[pos]) {
			pos++
		}
		if pos == start {
			return false, ""
		}
		id, word := string(tmpl[s[2]:s[3]]), string(got[start:pos])
		var locs []byte
		if s[4] >= 0 {
			locs = tmpl[s[4]:s[5]]
		}
		if !bound(locs, word) {
			return false, fmt.Sprintf("<volatile-%s> is %q, not the starting files' value at %s", id, word, locs)
		}
		want, ok := local[id]
		if !ok {
			want, ok = env.values[id]
		}
		if ok && want != word {
			return false, fmt.Sprintf("<volatile-%s> is %q here but %q elsewhere in the step", id, word, want)
		}
		local[id] = word
	}
	if !bytes.Equal(got[pos:], tmpl[last:]) {
		return false, ""
	}
	for id, word := range local {
		env.values[id] = word
	}
	return true, ""
}

// templateView is got with each line that matches its line of tmpl (when
// both have as many lines) replaced by the tmpl line, so a diff or a
// comparison of the two shows only real differences.
func templateView(tmpl, got []byte, env *slotEnv) []byte {
	if !templateSlot.Match(tmpl) {
		return got
	}
	tl, gl := bytes.Split(tmpl, []byte("\n")), bytes.Split(got, []byte("\n"))
	if len(tl) != len(gl) {
		return got
	}
	lines := make([][]byte, len(gl))
	for i := range gl {
		lines[i] = gl[i]
		if m, _ := matchTemplate(tl[i], gl[i], &slotEnv{values: map[string]string{}, lookup: env.lookup}); m {
			lines[i] = tl[i]
		}
	}
	return bytes.Join(lines, []byte("\n"))
}

// compareTemplate is compareText for a golden text that may hold slots. In
// the diff, a Go line that matches its golden line is shown as the golden
// line, so only real differences remain.
func compareTemplate(name string, tmpl, got []byte, env *slotEnv) []string {
	ok, why := matchTemplate(tmpl, got, env)
	if ok {
		return nil
	}
	if !templateSlot.Match(tmpl) {
		return compareText(name, tmpl, got)
	}
	msg := fmt.Sprintf("%s (normalized):\n%s", name, diff.Diff("golden", tmpl, "go", templateView(tmpl, got, env)))
	if why != "" {
		msg += "\n" + why
	}
	return []string{msg}
}
