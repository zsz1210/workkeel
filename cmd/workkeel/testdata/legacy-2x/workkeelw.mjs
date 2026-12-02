import { spawnSync } from "node:child_process";
import { createRequire } from "node:module";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
const root = path.dirname(fileURLToPath(import.meta.url));
const pin = JSON.parse(fs.readFileSync(path.join(root, "workkeel.lock"), "utf8")).cli;
// The exact-version pattern published by semver.org, checked before any spawn or download.
const VERSION = /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-((?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*))?(?:\+([0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*))?$/;
if (pin?.package_name !== "@zsz1210/workkeel" || typeof pin.version !== "string" || !VERSION.test(pin.version)) throw Error("workkeel.lock must pin an exact Workkeel version");
const installed = path.join(root, "node_modules", "@zsz1210", "workkeel", "bin", "workkeel.mjs");
function globalCli() {
  if (process.platform === "win32") return null;
  for (const directory of (process.env.PATH ?? "").split(path.delimiter)) {
    try {
      const real = fs.realpathSync(path.resolve(directory, "workkeel"));
      if (path.basename(real) !== "workkeel.mjs" || path.basename(path.dirname(real)) !== "bin" || !fs.statSync(real).isFile()) continue;
      const manifest = JSON.parse(fs.readFileSync(path.join(path.dirname(real), "..", "package.json"), "utf8"));
      if (manifest.name === "@zsz1210/workkeel") return real;
    } catch { /* Ignore missing entries and unrelated executables. */ }
  }
  return null;
}
const source = process.env.WORKKEEL_CLI_PATH || (fs.existsSync(installed) ? installed : globalCli());
if (source) {
  // The CLI itself checks semver compatibility with the pin on every command.
  const check = spawnSync(process.execPath, [source, "version"], { cwd: root, encoding: "utf8" });
  if (check.status !== 0 || !createRequire(path.resolve(root, source))("semver").valid(check.stdout.trim())) throw Error("Workkeel override did not report a version");
} else if (process.env.WORKKEEL_ALLOW_PACKAGE_FETCH !== "1") {
  console.error("Pinned Workkeel CLI is not installed. Run npm i -D @zsz1210/workkeel, npm i -g @zsz1210/workkeel, or set WORKKEEL_CLI_PATH to a compatible source bin/workkeel.mjs. Explicit package fetch is available with WORKKEEL_ALLOW_PACKAGE_FETCH=1. No download was attempted.");
  process.exit(1);
}
const run = source
  ? spawnSync(process.execPath, [source, ...process.argv.slice(2)], { cwd: root, stdio: "inherit" })
  : spawnSync("npm", ["exec", "--yes", "--package", pin.package_name + "@" + pin.version, "--", "workkeel", ...process.argv.slice(2)], { cwd: root, stdio: "inherit" });
process.exitCode = run.status ?? 1;
