import assert from "node:assert/strict";
import fs from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { execFileSync, spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import test from "node:test";
import { initializeTaskProject, defaultPolicy } from "../src/workkeel-project.mjs";
import { cliCompatibility, drainCompatibilityWarnings } from "../src/workkeel-compat.mjs";
import { diagnoseTaskProject, mutateNativeTask, readNativeTask } from "../src/workkeel-tasks.mjs";
import { runCreateFromFlags } from "../src/workkeel-cli-flags.mjs";
import { TEMPLATE_VERSION } from "../src/workkeel-version.mjs";
import { formatJson, sha256 } from "../src/files.mjs";

const repository = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const sourceCli = path.join(repository, "bin", "workkeel.mjs");

async function fixture(t, lockVersion = "0.2.0") {
  const root = await fs.mkdtemp(path.join(os.tmpdir(), "workkeel-compat-"));
  t.after(() => fs.rm(root, { force: true, recursive: true }));
  execFileSync("git", ["-C", root, "init", "-q"]);
  await initializeTaskProject(root, defaultPolicy());
  const lock = JSON.parse(await fs.readFile(path.join(root, "workkeel.lock"), "utf8"));
  lock.cli.version = lockVersion;
  await fs.writeFile(path.join(root, "workkeel.lock"), JSON.stringify(lock, null, 2) + "\n");
  for (const args of [["add", "."], ["-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "init"]])
    execFileSync("git", ["-C", root, ...args]);
  return root;
}
// A copy of this source tree that reports another version, standing in for a released CLI.
async function cliAt(t, version) {
  const copy = await fs.mkdtemp(path.join(os.tmpdir(), `workkeel-cli-${version}-`));
  t.after(() => fs.rm(copy, { force: true, recursive: true }));
  for (const dir of ["bin", "src"]) await fs.cp(path.join(repository, dir), path.join(copy, dir), { recursive: true });
  await fs.symlink(path.join(repository, "node_modules"), path.join(copy, "node_modules"));
  const file = path.join(copy, "src", "workkeel-version.mjs");
  await fs.writeFile(file, (await fs.readFile(file, "utf8")).replace(/TEMPLATE_VERSION = "[^"]+"/, `TEMPLATE_VERSION = "${version}"`));
  return path.join(copy, "bin", "workkeel.mjs");
}
const launch = (root, cli, ...args) => spawnSync(process.execPath, [path.join(root, "workkeelw.mjs"), ...args],
  { cwd: root, encoding: "utf8", env: { ...process.env, WORKKEEL_CLI_PATH: cli } });
const warnings = output => output.stderr.split("\n").filter(Boolean).map(line => JSON.parse(line)).filter(entry => entry.schema_version === "workkeel.warning/v1");
const lockOf = async root => JSON.parse(await fs.readFile(path.join(root, "workkeel.lock"), "utf8"));
const taskFiles = async root => fs.readdir(path.join(root, ".ai-org", "work-items")).catch(() => []);

test("launcher finds a verified global package on PATH and skips unrelated commands", { skip: process.platform === "win32" }, async t => {
  const root = await fixture(t, TEMPLATE_VERSION), bin = path.join(root, "global-bin"), other = path.join(root, "other-bin");
  const global = path.join(root, "global-package"), entry = path.join(global, "bin", "workkeel.mjs");
  for (const directory of [bin, other, path.dirname(entry)]) await fs.mkdir(directory, { recursive: true });
  await fs.writeFile(path.join(global, "package.json"), JSON.stringify({ name: "@zsz1210/workkeel" }));
  await fs.symlink(path.join(repository, "node_modules"), path.join(global, "node_modules"));
  await fs.writeFile(entry, `if (process.argv[2] === "version") console.log(${JSON.stringify(TEMPLATE_VERSION)}); else console.log(JSON.stringify({global:true,args:process.argv.slice(2)}));\n`);
  await fs.writeFile(path.join(other, "workkeel"), 'throw Error("Unrelated PATH command must not run");\n');
  await fs.symlink(entry, path.join(bin, "workkeel"));
  const env = { ...process.env, PATH: `${other}${path.delimiter}${bin}`, WORKKEEL_CLI_PATH: "", WORKKEEL_ALLOW_PACKAGE_FETCH: "" };
  const run = () => spawnSync(process.execPath, [path.join(root, "workkeelw.mjs"), "probe"], { cwd: root, encoding: "utf8", env });
  const result = run();
  assert.equal(result.status, 0, result.stderr);
  assert.deepEqual(JSON.parse(result.stdout), { global: true, args: ["probe"] });
  await fs.writeFile(path.join(global, "package.json"), JSON.stringify({ name: "unrelated-package" }));
  assert.equal(run().status, 1, "a matching filename in another package is refused");
});

test("launcher explains all missing-CLI fixes without fetching or rewriting itself", async t => {
  const root = await fixture(t, TEMPLATE_VERSION), bin = path.join(root, "empty-bin");
  await fs.mkdir(bin);
  const launcher = path.join(root, "workkeelw.mjs"), before = await fs.readFile(launcher);
  const result = spawnSync(process.execPath, [launcher, "version"], { cwd: root, encoding: "utf8",
    env: { ...process.env, PATH: bin, WORKKEEL_CLI_PATH: "", WORKKEEL_ALLOW_PACKAGE_FETCH: "" } });
  assert.equal(result.status, 1);
  assert.equal(result.stderr.trim().split("\n").length, 1);
  for (const text of ["npm i -D @zsz1210/workkeel", "npm i -g @zsz1210/workkeel", "WORKKEEL_CLI_PATH", "WORKKEEL_ALLOW_PACKAGE_FETCH=1", "No download was attempted"])
    assert.ok(result.stderr.includes(text), text);
  assert.deepEqual(await fs.readFile(launcher), before);
});

test("compatibility needs the pinned major version and a CLI not older than the pin", () => {
  assert.equal(cliCompatibility("0.2.0", "0.2.3").status, "compatible");
  assert.equal(cliCompatibility("0.2.0", "0.3.1").status, "compatible");
  assert.equal(cliCompatibility("0.2.0-beta.0", "0.2.0").status, "compatible");
  assert.equal(cliCompatibility("1.0.0", "1.0.3").status, "compatible");
  assert.equal(cliCompatibility("1.0.0", "1.1.0").status, "compatible");
  const major = cliCompatibility("0.2.0", "1.0.0");
  assert.equal(major.status, "major-mismatch"); assert.match(major.next_action, /workkeel upgrade/);
  assert.equal(cliCompatibility("0.2.3", "0.2.0").status, "cli-older");
  assert.equal(cliCompatibility("1.0.0", "0.9.0").status, "cli-older");
  assert.equal(cliCompatibility("latest", "0.2.0").status, "invalid");
});

test("lock 0.2.0 runs on CLI 0.2.3 through the launcher override", async t => {
  const root = await fixture(t), cli = await cliAt(t, "0.2.3");
  const doctor = launch(root, cli, "doctor");
  assert.equal(doctor.status, 0, doctor.stderr); assert.equal(JSON.parse(doctor.stdout).valid, true);
  assert.deepEqual(warnings(doctor), []);
  const created = launch(root, cli, "task", "new", "--goal", "Compatible CLI writes", "--acceptance", "A task exists", "--actor", "builder");
  assert.equal(created.status, 0, created.stderr); assert.equal((await taskFiles(root)).length, 1);
});

for (const pin of ["0.2.0", "0.2.0-beta.0"]) test(`source CLI upgrades pin ${pin} after warning on reads and blocking mutations`, async t => {
  const root = await fixture(t, pin), cli = sourceCli;
  const doctor = launch(root, cli, "doctor");
  assert.equal(doctor.status, 0, doctor.stderr); assert.equal(JSON.parse(doctor.stdout).valid, true);
  const [warning] = warnings(doctor);
  assert.equal(warning.code, "cli-major-mismatch"); assert.equal(warning.lock_version, pin);
  assert.equal(warning.cli_version, TEMPLATE_VERSION); assert.match(warning.next_action, /workkeel upgrade/);
  const blocked = launch(root, cli, "task", "new", "--goal", "Blocked write", "--acceptance", "Nothing is written", "--actor", "builder");
  assert.equal(blocked.status, 1); assert.ok(blocked.stderr.includes(`cannot change a project pinned to ${pin}.`));
  assert.match(blocked.stderr, /workkeel upgrade/);
  assert.deepEqual(await taskFiles(root), []);

  const upgraded = launch(root, cli, "upgrade", "--actor", "builder");
  assert.equal(upgraded.status, 0, upgraded.stderr); assert.deepEqual(warnings(upgraded), []);
  const result = JSON.parse(upgraded.stdout);
  assert.deepEqual([result.from, result.to, result.updated], [pin, TEMPLATE_VERSION, ["workkeel.lock"]]);
  assert.equal(result.records_converted, false);
  assert.equal((await lockOf(root)).cli.version, TEMPLATE_VERSION);
  const after = launch(root, cli, "doctor");
  assert.equal(after.status, 0, after.stderr); assert.equal(JSON.parse(after.stdout).valid, true); assert.deepEqual(warnings(after), []);
  assert.equal(launch(root, cli, "task", "new", "--goal", "Now allowed", "--acceptance", "A task exists", "--actor", "builder").status, 0);
  assert.equal(JSON.parse(launch(root, cli, "upgrade", "--actor", "builder").stdout).mutation_status, "already-applied");
});

test("commands removed in 2.0.0 stop with a replacement before reading the project", async t => {
  const root = await fixture(t), missing = path.join(root, "missing-project");
  for (const args of [["monitor", root], ["workspace", "serve", missing], ["workflow", "run", root, "--request", "run.json"], ["headroom", "view", root, "--request", "view.json"]]) {
    const run = spawnSync(process.execPath, [sourceCli, ...args], { encoding: "utf8" });
    assert.equal(run.status, 1, args.join(" ")); assert.equal(run.stdout, "");
    const lines = run.stderr.trim().split("\n").map(line => JSON.parse(line));
    assert.equal(lines.length, 1, run.stderr);
    assert.equal(lines[0].code, "command-removed"); assert.equal(lines[0].mutation_status, "no-write");
    assert.match(lines[0].message, new RegExp(`workkeel ${args[0]}\` command was removed in Workkeel 2\\.0\\.0`));
    assert.ok(lines[0].next_action.length > 0);
  }
});

test("commands removed in 3.0.0 point to 2.1.0 and leave existing records untouched", async t => {
  const root = await fixture(t), missing = path.join(root, "missing-project");
  const records = path.join(root, ".ai-org", "learning");
  await fs.mkdir(path.join(records, "native"), { recursive: true });
  await fs.mkdir(path.join(records, "skill-lifecycle"), { recursive: true });
  await fs.writeFile(path.join(records, "native", "one.json"), '{"leftover":true}\n');
  await fs.writeFile(path.join(records, "skill-lifecycle", "one.json"), '{"leftover":true}\n');
  const snapshot = async () => Promise.all(["native/one.json", "skill-lifecycle/one.json"].map(file => fs.readFile(path.join(records, file), "utf8")));
  const before = await snapshot();
  for (const args of [["learning", "list", root], ["learning", "capture", root, "--request", "learning.json"], ["skill-lifecycle", "list", root],
    ["skill-lifecycle", "activate", missing, "--request", "request.json"]]) {
    const run = spawnSync(process.execPath, [sourceCli, ...args], { encoding: "utf8" });
    assert.equal(run.status, 1, args.join(" ")); assert.equal(run.stdout, "");
    const lines = run.stderr.trim().split("\n").map(line => JSON.parse(line));
    assert.equal(lines.length, 1, run.stderr);
    assert.deepEqual(Object.keys(lines[0]), ["schema_version", "code", "message", "mutation_status", "next_action"]);
    assert.equal(lines[0].schema_version, "workkeel.operation-error/v1");
    assert.equal(lines[0].code, "command-removed"); assert.equal(lines[0].mutation_status, "no-write");
    assert.equal(lines[0].message, `The \`workkeel ${args[0]}\` command was removed in Workkeel 3.0.0.`);
    assert.match(lines[0].next_action, /Workkeel 2\.1\.0/);
  }
  assert.deepEqual(await snapshot(), before);
  await assert.rejects(fs.access(missing));
});

test("the launcher rejects a pin that is not an exact version before any download", async t => {
  const root = await fixture(t, "latest");
  const bin = path.join(root, ".fake-bin"), marker = path.join(root, "npm-called");
  await fs.mkdir(bin);
  await fs.writeFile(path.join(bin, "npm"), `#!/bin/sh\ntouch ${JSON.stringify(marker)}\n`, { mode: 0o755 });
  const env = /** @type {NodeJS.ProcessEnv} */ ({ ...process.env, PATH: `${bin}${path.delimiter}${process.env.PATH}`, WORKKEEL_ALLOW_PACKAGE_FETCH: "1" });
  delete env.WORKKEEL_CLI_PATH;
  const output = spawnSync(process.execPath, [path.join(root, "workkeelw.mjs"), "status"], { cwd: root, env, encoding: "utf8" });
  assert.equal(output.status, 1); assert.match(output.stderr, /must pin an exact Workkeel version/);
  await assert.rejects(fs.access(marker));
});

test("upgrade rewrites a stale launcher, needs an approver and never downgrades", async t => {
  const root = await fixture(t, TEMPLATE_VERSION), cli = await cliAt(t, "2.1.1");
  await fs.writeFile(path.join(root, "workkeelw.mjs"), (await fs.readFile(path.join(root, "workkeelw.mjs"), "utf8")) + "// stale\n");
  const result = JSON.parse(launch(root, cli, "upgrade", "--actor", "builder").stdout);
  assert.deepEqual(result.updated, ["workkeelw.mjs", "workkeel.lock"]);
  assert.doesNotMatch(await fs.readFile(path.join(root, "workkeelw.mjs"), "utf8"), /stale|2\.1\.1/);
  // The source CLI (2.1.0) is older than the 2.1.1 pin.
  const lock = await fs.readFile(path.join(root, "workkeel.lock"));
  const older = spawnSync(process.execPath, [sourceCli, "upgrade", root, "--actor", "builder"], { encoding: "utf8" });
  assert.equal(older.status, 1); assert.match(older.stderr, /never downgrades/);
  assert.deepEqual(await fs.readFile(path.join(root, "workkeel.lock")), lock);
  const unknown = launch(root, cli, "upgrade", "--actor", "nobody");
  assert.equal(unknown.status, 1); assert.match(unknown.stderr, /not registered/);
});

test("unknown lock fields only warn and upgrade keeps them, including one named digest", async t => {
  const root = await fixture(t, TEMPLATE_VERSION);
  const lock = await lockOf(root);
  await fs.writeFile(path.join(root, "workkeel.lock"), JSON.stringify({ ...lock, future_setting: { kept: true }, digest: "future-data" }, null, 2) + "\n");
  drainCompatibilityWarnings();
  assert.equal((await diagnoseTaskProject(root)).valid, true);
  assert.deepEqual(drainCompatibilityWarnings(), [{ code: "unknown-fields-ignored", context: "workkeel.lock", fields: ["future_setting", "digest"] }]);
  const doctor = spawnSync(process.execPath, [sourceCli, "doctor", root], { encoding: "utf8" });
  assert.equal(doctor.status, 0); assert.deepEqual(warnings(doctor).map(w => w.fields), [["future_setting", "digest"]]);
  const upgraded = launch(root, await cliAt(t, "2.1.1"), "upgrade", "--actor", "builder");
  assert.equal(upgraded.status, 0, upgraded.stderr);
  const after = await lockOf(root);
  assert.equal(after.cli.version, "2.1.1"); assert.equal(after.digest, "future-data"); assert.deepEqual(after.future_setting, { kept: true });
});

test("unknown request fields warn and are neither stored, validated nor hashed", async t => {
  const root = await fixture(t, TEMPLATE_VERSION);
  const flags = { "--goal": "Unknown fields", "--acceptance": ["Only a warning"], "--id": "WK-one", "--actor": "builder" };
  const inject = value => ({ beforeMutation: request => Object.assign(request, { summary: value, note: { nested: value } }) });
  drainCompatibilityWarnings();
  await runCreateFromFlags(root, flags, inject("private create text"));
  assert.deepEqual(drainCompatibilityWarnings().filter(w => w.context === "request").map(w => w.fields), [["summary", "note"]]);
  // A different unknown value still replays the same operation instead of conflicting.
  assert.equal((await runCreateFromFlags(root, flags, inject("other text"))).replayed, true);

  const item = await readNativeTask(root, "WK-one");
  const claim = value => ({ operation_id: "claim-one", expected_version: item.version, actor: { agent_id: "builder", principal_id: "owner" },
    base_revision: execFileSync("git", ["-C", root, "rev-parse", "HEAD"], { encoding: "utf8" }).trim(), summary: value, future_hint: { any: value } });
  const claimed = await mutateNativeTask(root, "WK-one", "claim", claim("private claim text"));
  assert.equal(claimed.state, "build"); assert.equal(claimed.replayed, false);
  assert.equal((await mutateNativeTask(root, "WK-one", "claim", claim("changed text"))).replayed, true);
  const stored = await fs.readFile(path.join(root, ".ai-org", "work-items", "WK-one.json"), "utf8");
  assert.doesNotMatch(stored, /private|changed text|other text|future_hint|nested/);
  assert.ok(JSON.parse(stored).history.every(event => !Object.hasOwn(event, "summary")));
});

test("filtered requests keep the input key order, so hashes match records written before this version", async t => {
  const root = await fixture(t, TEMPLATE_VERSION);
  await runCreateFromFlags(root, { "--goal": "Key order", "--acceptance": ["Replays"], "--id": "WK-one", "--actor": "builder" });
  const item = await readNativeTask(root, "WK-one");
  // Known fields in a non-canonical order, as an earlier CLI accepted and hashed them.
  const request = { expected_version: item.version, base_revision: execFileSync("git", ["-C", root, "rev-parse", "HEAD"], { encoding: "utf8" }).trim(),
    actor: { agent_id: "builder", principal_id: "owner" }, operation_id: "claim-ordered" };
  await mutateNativeTask(root, "WK-one", "claim", request);
  const event = (await readNativeTask(root, "WK-one")).history.at(-1);
  assert.equal(event.request_sha256, sha256(formatJson({ action: "claim", request })));
  assert.equal((await mutateNativeTask(root, "WK-one", "claim", { ...request, future_hint: "ignored" })).replayed, true);
});

test("goal and autonomy, their services included, are removed in 3.0.0 and return at once without reading the project", async t => {
  const root = await fixture(t), missing = path.join(root, "missing-project");
  const files = [[".ai-org/goals/leftover/state.json", '{"leftover":true}\n'], [".ai-org/autonomy/state.json", '{"leftover":true}\n'],
    [".ai-org/loop/run.json", '{"leftover":true}\n']];
  for (const [file, text] of files) { await fs.mkdir(path.dirname(path.join(root, file)), { recursive: true }); await fs.writeFile(path.join(root, file), text); }
  const listing = async () => (await fs.readdir(path.join(root, ".ai-org"), { recursive: true })).sort();
  const before = await listing();
  for (const args of [["goal", "serve", root, "--id", "leftover"], ["goal", "tick", root, "--id", "leftover"], ["goal", "list", root],
    ["goal", "show", missing, "--id", "leftover"], ["goal", "create", root, "--request", "goal.json"], ["autonomy", "serve", root],
    ["autonomy", "tick", root], ["autonomy", "show", root], ["autonomy", "policy", missing, "--request", "policy.json"]]) {
    // A service that started would keep running; the timeout would end it with a signal.
    const run = spawnSync(process.execPath, [sourceCli, ...args], { encoding: "utf8", timeout: 10000 });
    assert.equal(run.signal, null, args.join(" ")); assert.equal(run.status, 1, args.join(" ")); assert.equal(run.stdout, "");
    const [line, ...rest] = run.stderr.trim().split("\n").map(text => JSON.parse(text));
    assert.deepEqual(rest, []);
    assert.equal(line.code, "command-removed"); assert.equal(line.mutation_status, "no-write");
    assert.equal(line.message, `The \`workkeel ${args[0]}\` command was removed in Workkeel 3.0.0.`);
    assert.match(line.next_action, /Workkeel 2\.1\.0/); assert.doesNotMatch(line.next_action, /workkeel-tools/);
  }
  assert.deepEqual(await listing(), before);
  for (const [file, text] of files) assert.equal(await fs.readFile(path.join(root, file), "utf8"), text);
  await assert.rejects(fs.access(missing));
});
