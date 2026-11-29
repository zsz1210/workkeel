// Writes internal/native/icu_zones.go: ICU's UTC offsets (2025-2040) and short
// zone names for Intl.DateTimeFormat("en-CA", {dateStyle: "full", timeStyle:
// "long"}), the format of the stats report's cutoff_local. Run it with the Node
// version the CLI supports and review the diff:
//   node internal/native/testdata/genzones.mjs | gofmt > internal/native/icu_zones.go
const zones = Intl.supportedValuesOf("timeZone");
const aliases = ["UTC", ...Array.from({length: 27}, (_, i) => i - 14).filter(n => n).map(n => "Etc/GMT" + (n > 0 ? "+" : "") + n),
  "Etc/UTC","Etc/GMT","GMT","Etc/Universal","Etc/Zulu","Universal","Zulu","Etc/UCT","UCT","GMT0","Etc/GMT0","Etc/GMT+0","Etc/GMT-0","GMT+0","GMT-0","Greenwich","Etc/Greenwich"];
const START = Date.UTC(2025, 0, 1) / 1000, END = Date.UTC(2041, 0, 1) / 1000;
const long = new Map(), full = new Map();
const offsetOf = (tz, s) => {
  let f = long.get(tz); if (!f) long.set(tz, f = new Intl.DateTimeFormat("en-US", { timeZone: tz, timeZoneName: "longOffset" }));
  const p = f.formatToParts(new Date(s * 1000)).find(x => x.type === "timeZoneName").value;
  if (p === "GMT") return 0; const m = p.match(/^GMT([+-])(\d\d):(\d\d)$/); if (!m) throw Error(tz + " " + p);
  return (m[1] === "-" ? -1 : 1) * (+m[2] * 60 + +m[3]);
};
const nameOf = (tz, s) => {
  let f = full.get(tz); if (!f) full.set(tz, f = new Intl.DateTimeFormat("en-CA", { timeZone: tz, dateStyle: "full", timeStyle: "long" }));
  return f.format(new Date(s * 1000)).split(" ").at(-1);
};
const gmt = o => { if (!o) return "GMT"; const s = o < 0 ? "-" : "+", a = Math.abs(o), h = Math.floor(a / 60), m = a % 60; return "GMT" + s + h + (m ? ":" + String(m).padStart(2, "0") : ""); };
const out = [];
for (const z of [...new Set([...zones, ...aliases])].sort()) {
  const spans = [[START, offsetOf(z, START)]];
  for (let s = START; s < END; s += 86400) {
    const next = Math.min(s + 86400, END - 1);
    if (offsetOf(z, next) === spans.at(-1)[1]) continue;
    let lo = s, hi = next; // offset(lo) is the current span's; find the first second with the new offset
    while (hi - lo > 1) { const mid = Math.floor((lo + hi) / 2); if (offsetOf(z, mid) === spans.at(-1)[1]) lo = mid; else hi = mid; }
    spans.push([hi, offsetOf(z, hi)]);
  }
  const names = {};
  for (const [from, o] of spans) {
    const n = nameOf(z, Math.min(from + 1800, END - 1));
    if (n !== gmt(o)) { if (names[o] && names[o] !== n) throw Error("conflict " + z); names[o] = n; }
  }
  out.push([z, spans, names]);
}
let go = `// Code generated from Node ${process.versions.node} (ICU ${process.versions.icu}, tz ${process.versions.tz}). DO NOT EDIT.
// Regenerate with internal/native/testdata/genzones.mjs.

package native

// icuZones holds, for each time zone the Go port formats natively, ICU's UTC
// offsets from 2025 through 2040 and its short zone names. spans is
// "offset;from:offset;...": the offset in minutes at the start of 2025, then
// each change as the Unix second it takes effect and the new offset. names
// maps an offset to ICU's short name; other offsets print as GMT+h[:mm].
var icuZones = map[string]struct {
	spans string
	names map[int]string
}{
`;
for (const [z, spans, names] of out) {
  const text = spans.map(([from, o], i) => i === 0 ? String(o) : from + ":" + o).join(";");
  const ns = Object.entries(names).sort((a, b) => a[0] - b[0]).map(([o, n]) => `${o}: ${JSON.stringify(n)}`).join(", ");
  go += `\t${JSON.stringify(z)}: {${JSON.stringify(text)}, ${ns ? "map[int]string{" + ns + "}" : "nil"}},\n`;
}
go += "}\n";
process.stdout.write(go);
