// Writes internal/native/testdata/icu_zone_ids.txt: every time zone ID the
// running Node's ICU accepts in Intl.DateTimeFormat, one per line in its
// ICU spelling, sorted. ICU lists its IDs (IANA names, links and its own
// legacy IDs such as "IST" or "SystemV/AST4") only inside its data file, so
// this reads the ICU data library Node uses and keeps every string in it that
// Intl accepts: all ASCII and UTF-16 runs of ID characters and each of their
// suffixes (ICU stores strings with shared suffixes), plus the zoneinfo
// directory and Intl.supportedValuesOf("timeZone"). ICU matches IDs ignoring
// ASCII case, so one spelling per lower-case form is kept. UTC offsets such as
// "+09:00" are not IDs and are left out. Run it with the Node version the CLI
// supports, pointing at the ICU data that Node loads, and review the diff:
//   node internal/native/testdata/genzoneids.mjs /path/to/libicudata.dylib [/usr/share/zoneinfo] \
//     > internal/native/testdata/icu_zone_ids.txt
import fs from "node:fs";
import path from "node:path";

const [data, zoneinfo = "/usr/share/zoneinfo"] = process.argv.slice(2);
if (!data) throw Error("usage: genzoneids.mjs <icu data file> [zoneinfo dir]");
const bytes = fs.readFileSync(data);
const candidates = new Set(), spelled = new Set(), zoneinfoNames = new Set();
const addSuffixes = text => { for (let i = 0; i < text.length - 1; i++) candidates.add(text.slice(i)); };
const idChar = c => c >= 0x30 && c <= 0x39 || c >= 0x41 && c <= 0x5a || c >= 0x61 && c <= 0x7a || c === 0x2f || c === 0x5f || c === 0x2b || c === 0x2d;
// ASCII runs.
for (let i = 0; i < bytes.length;) {
  if (!idChar(bytes[i])) { i++; continue; }
  let j = i; while (j < bytes.length && idChar(bytes[j])) j++;
  if (j - i >= 2) addSuffixes(bytes.toString("latin1", i, j));
  i = j;
}
// UTF-16LE runs, at both byte alignments.
for (const start of [0, 1]) {
  for (let i = start; i + 1 < bytes.length;) {
    if (!(idChar(bytes[i]) && bytes[i + 1] === 0)) { i += 2; continue; }
    let j = i, text = "";
    while (j + 1 < bytes.length && idChar(bytes[j]) && bytes[j + 1] === 0) { text += String.fromCharCode(bytes[j]); j += 2; }
    if (text.length >= 2) { addSuffixes(text); spelled.add(text); }
    i = j;
  }
}
const walk = dir => {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const file = path.join(dir, entry.name);
    if (entry.isDirectory()) walk(file); else { const name = path.relative(zoneinfo, file); candidates.add(name); spelled.add(name); zoneinfoNames.add(name); }
  }
};
if (fs.existsSync(zoneinfo)) walk(zoneinfo);
for (const z of Intl.supportedValuesOf("timeZone")) candidates.add(z);
const accepted = tz => {
  if (/^[+-]/.test(tz)) return false;
  try { new Intl.DateTimeFormat("en", { timeZone: tz }); return true; } catch { return false; }
};
// Prefer the spelling Intl.supportedValuesOf uses, then a zoneinfo file name,
// then a whole UTF-16 string of the ICU data, then the first in code unit
// order. Lookups in Intl ignore ASCII case, but TZ needs the exact spelling
// (see icuLocalZones in genzones.mjs).
const ids = new Map(), fixed = new Set();
for (const z of Intl.supportedValuesOf("timeZone")) { ids.set(z.toLowerCase(), z); fixed.add(z.toLowerCase()); }
const rank = z => zoneinfoNames.has(z) ? 2 : spelled.has(z) ? 1 : 0;
for (const z of [...candidates].sort()) {
  const key = z.toLowerCase();
  if (fixed.has(key) || ids.has(key) && rank(ids.get(key)) >= rank(z) || !accepted(z)) continue;
  ids.set(key, z);
}
process.stdout.write([...ids.values()].sort().join("\n") + "\n");
