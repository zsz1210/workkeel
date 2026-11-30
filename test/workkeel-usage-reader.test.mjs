// The read-only host usage reader task metrics use after the usage command left
// in Workkeel 3.0.0. Bindings are written here the way Workkeel 2.1.0 wrote them.
import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import path from 'node:path';
import os from 'node:os';
import crypto from 'node:crypto';
import {execFileSync} from 'node:child_process';
import {initializeTaskProject} from '../src/workkeel-project.mjs';
import {previewTaskIntake, applyTaskIntake} from '../src/workkeel-intake.mjs';
import {readNativeTask, mutateNativeTask} from '../src/workkeel-tasks.mjs';
import {executionDigest} from '../src/workkeel-execution-policy.mjs';
import {readHostMeasurements, nativeUsageScope} from '../src/workkeel-usage-reader.mjs';
import {readTaskMeasurements} from '../src/workkeel-measurements.mjs';

const actor = {agent_id: 'builder', principal_id: 'owner'};
const ROOT = '.ai-org/host-usage';

async function treeSnapshot(root) {
  const out = [];
  for (const name of (await fs.readdir(root, {recursive: true})).sort()) {
    const file = path.join(root, name), s = await fs.lstat(file);
    out.push([name, s.mtimeMs, s.isFile() ? await fs.readFile(file, 'utf8') : null]);
  }
  return out;
}

const DISPATCH_POLICY = {schema_version: 'workkeel.dispatch-policy/v1', models: [{alias: 'm1', provider: 'local', model: 'm1', reasoning: 'high', data_classes: ['public']}],
  default_alias: 'm1', conservative_alias: 'm1', parallelism: 1};

async function fixture(t, {dispatch = false} = {}) {
  const root = await fs.realpath(await fs.mkdtemp(path.join(os.tmpdir(), 'workkeel-usage-reader-')));
  t.after(() => fs.rm(root, {recursive: true, force: true}));
  const git = (...args) => execFileSync('git', ['-C', root, ...args], {encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe']}).trim();
  git('init', '-q'); git('config', 'user.name', 'Fixture'); git('config', 'user.email', 'fixture@example.invalid');
  await initializeTaskProject(root, {schema_version: 'workkeel.task-policy/v1', principals: ['owner'], agents: [actor, {agent_id: 'reviewer', principal_id: 'owner'}],
    approvers: ['owner'], review_separation: 'distinct-agent'});
  await fs.mkdir(root + '/docs'); await fs.mkdir(root + '/src'); await fs.writeFile(root + '/docs/approval.md', 'Approved synthetic host usage fixture.');
  if (dispatch) await fs.writeFile(root + '/docs/dispatch-policy.json', JSON.stringify(DISPATCH_POLICY));
  git('add', '.'); git('commit', '-qm', 'Fixture');
  const tasks = {};
  for (const [id, write] of [['WK-host', 'src'], ['WK-other', 'docs']]) {
    const brief = {schema_version: 'workkeel.task-brief/v1', id, goal: 'Synthetic host usage', actor, acceptance: ['Bound usage'],
      environment: {cwd: '.', read_paths: ['.'], write_paths: [write], tools: [], resources: [], network: {mode: 'none', hosts: []}, external_actions: [],
        data: {classification: 'public', model_access: 'none', policy_refs: ['docs/approval.md', ...(dispatch ? ['docs/dispatch-policy.json'] : [])]}},
      authorization: {approved_by: 'owner', approval_ref: 'docs/approval.md', operations: ['read', 'write'], expires_at: null}};
    const preview = await previewTaskIntake(root, brief); await applyTaskIntake(root, brief, preview.fingerprint);
    await mutateNativeTask(root, id, 'claim', {operation_id: 'claim', expected_version: 1, actor, base_revision: git('rev-parse', 'HEAD')});
    tasks[id] = await readNativeTask(root, id);
  }
  await fs.mkdir(path.join(root, ROOT)); await fs.writeFile(path.join(root, ROOT, '.gitignore'), '*\n');
  return {root, tasks};
}

/** A Workkeel 2.1.0 host-report binding for the task's claim. */
function binding(task, id, fields = {}) {
  const claim = task.history.at(-1), at = offset => new Date(Date.parse(claim.at) + offset).toISOString();
  return {schema_version: 'workkeel.host-usage/v1', binding_id: id, task_id: task.id, contract_sha256: task.contract_sha256, actor,
    claim_id: task.claim.id, claim_at: claim.at, task_version: task.version, task_hash: claim.hash, created_at: at(1),
    source: {kind: 'host-report', thread_id: 'thread-' + id, turn_id: 'run'}, capture_turn_from_start: false, sample_kind: 'fixture', status: 'active',
    usage: {input_tokens: 7, cached_input_tokens: null, cache_write_input_tokens: null, output_tokens: 3, reasoning_output_tokens: null, total_tokens: null},
    assigned_responses: 1, unassigned_responses: 0, responses: [], reports: [{id: 'report-1', digest: 'a'.repeat(64)}],
    last_cumulative: null, last_ordinal: null, checkpoint: null, tool: 'node', provider: 'local', model: 'm1', reasoning: 'high',
    observed_at: at(10), collected_at: at(11), turn_started_at: null, turn_ended_at: null, turn_terminal: null, turn_duration_ms: null,
    execution_duration_ms: 5, execution_intervals: [{started_at: at(2), completed_at: at(7)}], error_code: null, model_mixed: false,
    reasoning_mixed: false, collection_closed: false, activity_reports: [], activity_kind: null, source_status: 'reporter-observed', ...fields};
}
async function writeBinding(root, b, {projection = true} = {}) {
  const dir = path.join(root, ROOT, b.binding_id); await fs.mkdir(dir, {recursive: true});
  await fs.writeFile(path.join(dir, 'binding.json'), JSON.stringify({value: b, sha256: executionDigest(b)}));
  if (!projection) return;
  const p = {binding_sha256: executionDigest(b), measurement: {task_id: b.task_id, run_id: b.binding_id}};
  await fs.writeFile(path.join(dir, 'measurement.json'), JSON.stringify({value: p, sha256: executionDigest(p)}));
}

test('task metrics project a 2.x host binding without writing the host usage store', async t => {
  const f = await fixture(t), b = binding(f.tasks['WK-host'], 'binding');
  await writeBinding(f.root, b);
  const before = await treeSnapshot(f.root + '/.ai-org');
  const index = await readHostMeasurements(f.root);
  assert.deepEqual(index.errors, []); assert.equal(index.index_reads, 1);
  const [run] = index.byTask.get('WK-host');
  assert.equal(run.schema_version, 'workkeel.host-measurements/v1'); assert.equal(run.mutation_status, 'no-write');
  assert.equal(run.run_id, 'binding'); assert.equal(run.dispatch_execution_id, null); assert.equal(run.runner_state, 'running');
  assert.deepEqual(run.operations.map(op => [op.operation_id, op.usage, op.adapter_elapsed_ms, op.selection_match]),
    [['binding', {...b.usage, cost_usd: null}, 5, 'unknown']]);
  assert.deepEqual(run.usage_scope, nativeUsageScope(b));
  const metrics = await readTaskMeasurements(f.root, 'WK-host');
  assert.equal(metrics.coverage, 'bound-host-operations-only');
  assert.equal(metrics.usage.input_tokens.known_subtotal, 7); assert.equal(metrics.timing.known_adapter_work_ms, 5);
  assert.equal((await readTaskMeasurements(f.root, 'WK-other')).coverage, 'unobserved');
  // No projection rewrite, writer lock or .gitignore change.
  assert.deepEqual(await treeSnapshot(f.root + '/.ai-org'), before);
});

test('malformed or partial host data gives the 2.1 error codes and task metrics stop only for the affected task', async t => {
  const f = await fixture(t), host = f.tasks['WK-host'], other = f.tasks['WK-other'];
  await writeBinding(f.root, binding(host, 'binding'));
  const codes = async () => (await readHostMeasurements(f.root)).errors;
  // Another task's broken binding is that task's error only.
  await writeBinding(f.root, binding(other, 'other', {task_hash: '0'.repeat(64)}));
  assert.deepEqual(await codes(), [{run_id: 'other', task_id: 'WK-other', code: 'host-task-binding-changed'}]);
  assert.equal((await readTaskMeasurements(f.root, 'WK-host')).runs.length, 1);
  await assert.rejects(readTaskMeasurements(f.root, 'WK-other'), /Native host measurement journal unavailable/);
  // A stale projection or a recorded collector error names the task.
  await writeBinding(f.root, binding(other, 'other', {observed_at: other.history.at(-1).at}), {projection: false});
  assert.deepEqual(await codes(), [{run_id: 'other', task_id: 'WK-other', code: 'host-projection-changed'}]);
  await writeBinding(f.root, binding(other, 'other', {error_code: 'host-source-symlink'}));
  assert.deepEqual(await codes(), [{run_id: 'other', task_id: 'WK-other', code: 'host-source-symlink'}]);
  // A binding that does not load names no task, so every task's metrics stop.
  const file = path.join(f.root, ROOT, 'other', 'binding.json'), envelope = JSON.parse(await fs.readFile(file, 'utf8'));
  envelope.sha256 = '0'.repeat(64); await fs.writeFile(file, JSON.stringify(envelope));
  assert.deepEqual(await codes(), [{run_id: 'other', task_id: null, code: 'host-record-integrity'}]);
  await assert.rejects(readTaskMeasurements(f.root, 'WK-host'), /Native host measurement journal unavailable/);
  await fs.writeFile(file, '{"value":'); assert.deepEqual(await codes(), [{run_id: 'other', task_id: null, code: 'host-measurement-unavailable'}]);
  await fs.rm(path.join(f.root, ROOT, 'other'), {recursive: true});
  // The store must keep its ignore policy and hold only binding directories.
  await fs.writeFile(path.join(f.root, ROOT, '.gitignore'), 'other\n');
  assert.deepEqual(await readHostMeasurements(f.root), {byTask: new Map(), errors: [{run_id: null, task_id: null, code: 'host-inventory-unavailable'}], index_reads: 0});
  await fs.writeFile(path.join(f.root, ROOT, '.gitignore'), '*\n'); await fs.writeFile(path.join(f.root, ROOT, 'stray'), 'x');
  assert.equal((await codes())[0].code, 'host-inventory-unavailable');
  await fs.rm(path.join(f.root, ROOT, 'stray'));
  // A binding directory reached through a symlink is not read.
  await fs.rename(path.join(f.root, ROOT, 'binding'), path.join(f.root, 'moved')); await fs.symlink(path.join(f.root, 'moved'), path.join(f.root, ROOT, 'binding'));
  assert.equal((await codes())[0].code, 'host-inventory-unavailable');
});

test('no host usage store means no runs and no error', async t => {
  const f = await fixture(t); await fs.rm(path.join(f.root, ROOT), {recursive: true});
  assert.deepEqual(await readHostMeasurements(f.root), {byTask: new Map(), errors: [], index_reads: 0});
  assert.equal((await readTaskMeasurements(f.root, 'WK-host')).coverage, 'unobserved');
  await assert.rejects(fs.access(path.join(f.root, ROOT)));
});

/** A Workkeel 2.1.0 dispatch ticket for the task's claim, layered or not. */
async function writeTicket(root, task, {layered = false} = {}) {
  const claim = task.history.at(-1), operation_id = 'op-dispatch', execution_id = layered ? '11111111-1111-4111-8111-111111111111' : '22222222-2222-4222-8222-222222222222';
  const policyText = await fs.readFile(path.join(root, 'docs/dispatch-policy.json'), 'utf8');
  const capabilities = {host: 'local-host', models: [{provider: 'local', model: 'm1', reasoning: ['high']}]};
  const selected = {...DISPATCH_POLICY.models[0], selection_reason: 'default', classifier: null, policy_sha256: executionDigest(DISPATCH_POLICY)};
  const ticket = {schema_version: 'workkeel.dispatch-ticket/v1', execution_id, display_label: null, operation_id, request_sha256: 'a'.repeat(64),
    task_id: task.id, task_version: task.version, task_hash: claim.hash, contract_sha256: task.contract_sha256, actor, claim_id: task.claim.id,
    created_at: new Date(Date.parse(claim.at) + 1).toISOString(), cwd: '.', node: {id: 'n1', activity_kind: 'implementation', depends_on: [], read_paths: ['src'], write_paths: ['src']},
    route: {}, selected, requested_host: 'local-host', host_binding_id: null, policy_ref: 'docs/dispatch-policy.json',
    policy_file_sha256: crypto.createHash('sha256').update(policyText).digest('hex'), policy_parallelism: 1, status: 'prepared',
    usage: {input_tokens: null, output_tokens: null, execution_duration_ms: null}, authority: 'task-claim-only',
    ...(layered ? {model_policy: {id: 'leftover-policy', version: 1}, model_snapshot: {selected: {model: 'm1', reasoning: 'high', service: null}},
      capabilities, capability_sha256: executionDigest(capabilities)} : {})};
  const dir = path.join(root, '.ai-org/dispatch'); await fs.mkdir(dir, {recursive: true});
  await fs.writeFile(path.join(dir, `${execution_id}-${executionDigest({task_id: task.id, operation_id})}.json`), JSON.stringify({value: ticket, sha256: executionDigest(ticket)}));
  return {execution_id, display_label: null, model: 'm1', reasoning: 'high', selection_reason: 'default', activity_kind: 'implementation', created_at: ticket.created_at,
    ...(layered ? {model_snapshot: ticket.model_snapshot} : {})};
}

test('a non-layered 2.x dispatch ticket still binds; a layered one reads as unavailable, like any failed ticket check', async t => {
  const f = await fixture(t, {dispatch: true}), task = f.tasks['WK-host'];
  await writeBinding(f.root, binding(task, 'binding', {dispatch: await writeTicket(f.root, task)}));
  const index = await readHostMeasurements(f.root);
  assert.deepEqual(index.errors, []);
  const [run] = index.byTask.get('WK-host');
  assert.equal(run.dispatch_execution_id, '22222222-2222-4222-8222-222222222222');
  assert.equal(run.operations[0].selection_match, 'match');
  assert.equal((await readTaskMeasurements(f.root, 'WK-host')).coverage, 'bound-host-operations-only');
  // The layered ticket differs only in its layered selection fields.
  await fs.rm(path.join(f.root, ROOT, 'binding'), {recursive: true}); await fs.rm(path.join(f.root, '.ai-org/dispatch'), {recursive: true});
  await writeBinding(f.root, binding(task, 'binding', {dispatch: await writeTicket(f.root, task, {layered: true})}));
  const before = await treeSnapshot(f.root + '/.ai-org');
  assert.deepEqual(await readHostMeasurements(f.root), {byTask: new Map(), errors: [{run_id: 'binding', task_id: 'WK-host', code: 'host-measurement-unavailable'}], index_reads: 1});
  await assert.rejects(readTaskMeasurements(f.root, 'WK-host'), /Native host measurement journal unavailable/);
  assert.equal((await readTaskMeasurements(f.root, 'WK-other')).coverage, 'unobserved');
  assert.deepEqual(await treeSnapshot(f.root + '/.ai-org'), before);
});
