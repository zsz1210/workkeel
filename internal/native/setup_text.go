package native

// Generated from src/workkeel-project.mjs (launcherSource and the
// instructions in initializeTaskProject); the contract tests compare the
// files init and upgrade write with Node's byte for byte.

// launcherSource is launcherSource in src/workkeel-project.mjs.
const launcherSource = `import { spawnSync } from "node:child_process";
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
`

// projectInstructions is the WORKKEEL.md text initializeTaskProject writes.
const projectInstructions = `# Workkeel project instructions

Use the pinned ` + "`" + `node ./workkeelw.mjs` + "`" + `; never hand-edit records under ` + "`" + `.ai-org/` + "`" + `.
Claim before work and stay inside the task's approved paths, tools, network and data.
Match and read applicable Skills; report what was applied, checked and left unverified.
Hand off the exact committed candidate with evidence; ` + "`" + `task evidence-check` + "`" + ` helps map criteria.
A different registered Agent reviews it; an approving Principal closes it. Closing never publishes.
Commit ` + "`" + `workkeel.lock` + "`" + `, ` + "`" + `workkeelw.mjs` + "`" + ` and this file now; commit ` + "`" + `.ai-org/` + "`" + ` after task records are created.
Ignore ` + "`" + `.workkeel/` + "`" + ` (local settings). Make a baseline Git commit before starting task work.
Details: https://github.com/zsz1210/workkeel/blob/main/docs/getting-started/workkeel.md
`
