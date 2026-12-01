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
const START = Date.UTC(FIRST_YEAR, 0, 1) / 1000, END = Date.UTC(LAST_YEAR + 1, 0, 1) / 1000;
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
// The IDs ICU resolves as the process time zone when TZ names them exactly
// (other spellings, such as another letter case, fall back to the C
// library's rules in V8). Each is checked in a child process.
const localIDs = ids.filter(z => {
  const r = spawnSync(process.execPath, ["-e", "process.stdout.write(String(Intl.DateTimeFormat().resolvedOptions().timeZone))"],
    { env: { ...process.env, TZ: z }, encoding: "utf8" });
  if (r.status !== 0) throw Error("child failed for " + z);
  return r.stdout !== "undefined" && r.stdout !== "Etc/Unknown";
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

// icuZoneSpans holds ICU's UTC offsets and zone names over the covered years.
// Each entry is "offset[=name];from@offset[=name];...": the offset in minutes
// at the start of the first year, then each change as the Unix second it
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

// icuLocalZones lists, in their exact spelling, the IDs that ICU resolves as
// the process time zone when TZ (or the /etc/localtime link) names them.
var icuLocalZones = map[string]bool{
`;
for (const z of localIDs) go += `\t${JSON.stringify(z)}: true,\n`;
go += "}\n";
process.stdout.write(go);
