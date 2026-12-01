// Writes internal/native/icu_zones.go: for every time zone ID in
// icu_zone_ids.txt (all IDs Node's ICU accepts; see genzoneids.mjs), ICU's UTC
// offsets from 2020 through 2050 and the zone name that
// Intl.DateTimeFormat("en-CA", {dateStyle: "full", timeStyle: "long"}) prints,
// the format of the stats report's cutoff_local. Run it with the Node version
// the CLI supports and review the diff:
//   node internal/native/testdata/genzones.mjs | gofmt > internal/native/icu_zones.go
import fs from "node:fs";
import { spawnSync } from "node:child_process";

const FIRST_YEAR = 2020, LAST_YEAR = 2050;
const ids = fs.readFileSync(new URL("icu_zone_ids.txt", import.meta.url), "utf8").split("\n").filter(Boolean);
// The spans start a week before the first year and end a week after the
// last, so local times written on the first and last days of the covered
// years can be resolved (they look up offsets a day around them).
const START = Date.UTC(FIRST_YEAR - 1, 11, 25) / 1000, END = Date.UTC(LAST_YEAR + 1, 0, 8) / 1000;
const gmt = o => { if (!o) return "GMT"; const s = o < 0 ? "-" : "+", a = Math.abs(o), h = Math.floor(a / 60), m = a % 60; return "GMT" + s + h + (m ? ":" + String(m).padStart(2, "0") : ""); };
const keys = new Set();
const entries = [];
for (const z of ids) {
  const key = z.toLowerCase();
  if (keys.has(key)) throw Error("duplicate " + z);
  keys.add(key);
  const offsetFormat = new Intl.DateTimeFormat("en-US", { timeZone: z, timeZoneName: "longOffset" });
  const fullFormat = new Intl.DateTimeFormat("en-CA", { timeZone: z, dateStyle: "full", timeStyle: "long" });
  // state(s) is the offset in minutes and the printed name at Unix second s.
  const state = s => {
    const p = offsetFormat.formatToParts(new Date(s * 1000)).find(x => x.type === "timeZoneName").value;
    let offset = 0;
    if (p !== "GMT") {
      const m = p.match(/^GMT([+-])(\d\d):(\d\d)$/); if (!m) throw Error(z + " " + p);
      offset = (m[1] === "-" ? -1 : 1) * (+m[2] * 60 + +m[3]);
    }
    const name = fullFormat.format(new Date(s * 1000)).split(" ").at(-1);
    return { offset, name, key: offset + "=" + name };
  };
  const spans = [[START, state(START)]];
  for (let s = START; s < END; s += 86400) {
    const next = Math.min(s + 86400, END - 1);
    if (state(next).key === spans.at(-1)[1].key) continue;
    let lo = s, hi = next; // state(lo) is the current span's; find the first second with a new state
    while (hi - lo > 1) { const mid = Math.floor((lo + hi) / 2); if (state(mid).key === spans.at(-1)[1].key) lo = mid; else hi = mid; }
    spans.push([hi, state(hi)]);
  }
  const text = spans.map(([from, { offset, name }], i) => {
    if (name !== gmt(offset) && !/^[^;@=\s]+$/.test(name)) throw Error("unexpected name " + JSON.stringify(name) + " in " + z);
    return (i === 0 ? "" : from + "@") + offset + (name === gmt(offset) ? "" : "=" + name);
  }).join(";");
  entries.push([key, text]);
}
// The IDs whose local time V8's Date.parse resolves with exactly these ICU
// offsets when TZ names them. V8 uses ICU's zone for an exact ID and the C
// library's rules otherwise (another letter case, "JST", a POSIX rule), so
// each ID is checked in a child process with that TZ: Date.parse of noon on
// every day of the covered years and of wall times around every change of
// offset must equal localToUTC below (dates.go's algorithm on the spans).
const offsetAt = (spans, sec) => { let o = spans[0][1].offset; for (const [from, st] of spans.slice(1)) { if (sec < from) break; o = st.offset; } return o; };
const localToUTC = (spans, local) => {
  const at = t => offsetAt(spans, Math.floor(t / 1000)) * 60000;
  const before = at(local - 86400000), after = at(local + 86400000);
  const found = [before, after].map(o => local - o).filter(t => at(t) === local - t);
  return found.length ? Math.min(...found) : local - before;
};
const pad = (n, w = 2) => String(n).padStart(w, "0");
const wall = ms => { const d = new Date(ms); return `${pad(d.getUTCFullYear(), 4)}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}T${pad(d.getUTCHours())}:${pad(d.getUTCMinutes())}:${pad(d.getUTCSeconds())}`; };
const spansOf = new Map();
for (const [key, text] of entries) spansOf.set(key, text.split(";").map((part, i) => {
  const [from, rest] = i === 0 ? [START, part] : part.split("@");
  return [Number(from), { offset: Number(rest.split("=")[0]) }];
}));
const firstDay = Date.UTC(FIRST_YEAR, 0, 1), lastDay = Date.UTC(LAST_YEAR, 11, 31);
const localIDs = ids.filter(z => {
  const spans = spansOf.get(z.toLowerCase());
  const walls = [];
  for (let d = firstDay; d <= lastDay; d += 86400000) walls.push(d + 43200000, d);
  walls.push(lastDay + 86399000);
  for (const [from, st] of spans.slice(1)) {
    const prev = offsetAt(spans, from - 1);
    for (const o of [prev, st.offset]) for (const delta of [-90, -60, -30, -1, 0, 1, 30, 60, 90]) {
      const w = from * 1000 + o * 60000 + delta * 60000;
      if (w >= firstDay && w < lastDay + 86400000) walls.push(w);
    }
  }
  const strings = walls.map(wall);
  const r = spawnSync(process.execPath, ["-e", "const s=require('fs').readFileSync(0,'utf8').split('\\n');process.stdout.write(JSON.stringify(s.map(x=>Date.parse(x))))"],
    { env: { ...process.env, TZ: z }, input: strings.join("\n"), encoding: "utf8", maxBuffer: 1 << 26 });
  if (r.status !== 0) throw Error("child failed for " + z + ": " + r.stderr);
  const got = JSON.parse(r.stdout);
  return walls.every((w, i) => got[i] === localToUTC(spans, w));
});
const texts = [...new Set(entries.map(([, text]) => text))].sort();
const index = new Map(texts.map((t, i) => [t, i]));
let go = `// Code generated from Node ${process.versions.node} (ICU ${process.versions.icu}, tz ${process.versions.tz}). DO NOT EDIT.
// Regenerate with internal/native/testdata/genzones.mjs.

package native

// icuFirstYear and icuLastYear bound the UTC years the table covers.
const (
	icuFirstYear = ${FIRST_YEAR}
	icuLastYear  = ${LAST_YEAR}
)

// icuZoneSpans holds ICU's UTC offsets and zone names over the covered years
// and the week around them. Each entry is "offset[=name];from@offset[=name];...":
// the offset in minutes at the start (December 25 before the first year),
// then each change as the Unix second it
// takes effect and the new offset. "=name" is the name ICU prints for that
// span when it is not the localized GMT format (GMT, GMT+9, GMT-3:30).
var icuZoneSpans = [...]string{
`;
for (const t of texts) go += `\t${JSON.stringify(t)},\n`;
go += `}

// icuZones maps each time zone ID ICU accepts, in ASCII lower case (ICU
// matches IDs ignoring ASCII case), to its entry in icuZoneSpans.
var icuZones = map[string]uint16{
`;
for (const [key, text] of entries.sort((a, b) => a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0)) go += `\t${JSON.stringify(key)}: ${index.get(text)},\n`;
go += `}

// icuLocalZones lists, in their exact spelling, the IDs for which V8's
// Date.parse reads a local time with these offsets (and dates.go's
// resolution) when TZ names them, checked on every day of the covered years
// and around every change of offset.
var icuLocalZones = map[string]bool{
`;
for (const z of localIDs) go += `\t${JSON.stringify(z)}: true,\n`;
go += "}\n";
process.stdout.write(go);
