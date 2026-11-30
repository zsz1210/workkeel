// The Workkeel Loop left the core in Workkeel 3.0.0. A 2.x ledger at
// .ai-org/loop/run.json, in any shape, stops every task write that charged it
// before any write; without it the writes are unchanged.
import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import path from 'node:path';
import {execFileSync} from 'node:child_process';
import {createTaskFixture} from './fixtures/workkeel-task-fixture.mjs';
import {createNativeTask, mutateNativeTask, readNativeTask, assertTaskExecutionContext, LOOP_LEDGER_STOP} from '../src/workkeel-tasks.mjs';

const actor = {agent_id: 'builder', principal_id: 'owner'}, reviewer = {agent_id: 'reviewer', principal_id: 'owner'};
const ledger = '.ai-org/loop/run.json';
// Ledgers Workkeel 2.1.0's readLoopRun accepts: an ended run and a running one.
const ENDED = '{"value":{"schema_version":"workkeel.loop-run/v1","id":"synthetic-trial","goal_id":"synthetic-goal","proposal_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","baseline_sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","cost_path":{"path":"synthetic-local-host","billing":"local"},"started_at":"2026-01-01T00:00:00.000Z","deadline":"2026-01-01T02:00:00.000Z","operations":1,"attempts":[{"number":1,"operation":"native-task-claim","at":"2026-01-01T00:00:01.000Z"}],"status":"completed","stop":{"requested":false,"confirmed":false,"unknown":[],"reason":null},"user_clearances":0,"completion_reason":"success"},"sha256":"7de21a5d5d34e4fe9d31e42975383d4bac1e783bdf9e2ba574784081bcabd740"}';
const RUNNING = '{"value":{"schema_version":"workkeel.loop-run/v1","id":"synthetic-trial","goal_id":"synthetic-goal","proposal_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","baseline_sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","cost_path":{"path":"synthetic-local-host","billing":"local"},"started_at":"2026-01-01T00:00:00.000Z","deadline":"2026-01-01T02:00:00.000Z","operations":1,"attempts":[{"number":1,"operation":"native-task-claim","at":"2026-01-01T00:00:01.000Z"}],"status":"running","stop":{"requested":false,"confirmed":false,"unknown":[],"reason":null},"user_clearances":0},"sha256":"8a2702c61658e8779e4c9ac741ef43637f15c4ef088b5892ecd7d0f0dc18fd46"}';

async function setup(t) {
  const root = await fs.realpath(await createTaskFixture({extended: true}));
  t.after(async () => { await fs.chmod(path.join(root, '.ai-org/loop'), 0o755).catch(() => {}); await fs.rm(root, {recursive: true, force: true}); });
  return root;
}
// Every file outside .git, with its bytes, and every directory and symlink.
async function tree(root) {
  const out = {};
  for (const entry of await fs.readdir(root, {recursive: true, withFileTypes: true})) {
    const file = path.relative(root, path.join(entry.parentPath, entry.name));
    if (file === '.git' || file.startsWith('.git/')) continue;
    if (entry.isSymbolicLink()) out[file] = 'link:' + await fs.readlink(path.join(root, file));
    else if (entry.isDirectory()) out[file] = 'dir';
    else out[file] = await fs.readFile(path.join(root, file), 'latin1').catch(error => 'unreadable:' + error.code);
  }
  return out;
}
const draft = id => ({id, goal: 'Ledger case', scope: {include: ['Ledger case'], exclude: []}, acceptance: {criteria: ['Fixture only']},
  environment: {write_paths: ['docs']}});

// Each write the 2.x core charged to the ledger, as a request against the extended fixture.
async function writes(root) {
  const head = execFileSync('git', ['-C', root, 'rev-parse', 'HEAD'], {encoding: 'utf8'}).trim();
  const working = await readNativeTask(root, 'WK-working'), review = await readNativeTask(root, 'WK-review');
  return {
    create: () => createNativeTask(root, draft('WK-ledger'), {operation_id: 'create', expected_version: 0, actor}),
    // 2.x charged the ledger before it checked the task ID.
    createInvalidId: () => createNativeTask(root, draft('../bad'), {operation_id: 'create', expected_version: 0, actor}),
    replayedCreate: () => createNativeTask(root, draft('WK-ledger'), {operation_id: 'create', expected_version: 0, actor}),
    claim: () => mutateNativeTask(root, 'WK-unobserved', 'claim', {operation_id: 'claim', expected_version: 1, actor, base_revision: head}),
    release: () => mutateNativeTask(root, 'WK-working', 'release', {operation_id: 'release', expected_version: 2, actor, claim_id: working.claim.id, summary: 'Stop here'}),
    handoff: () => mutateNativeTask(root, 'WK-working', 'handoff', {operation_id: 'handoff', expected_version: 2, actor, claim_id: working.claim.id, revision: head, summary: 'Done', evidence: ['docs/approval.md'], unresolved: []}),
    review: () => mutateNativeTask(root, 'WK-review', 'review', {operation_id: 'review', expected_version: 3, actor: reviewer, revision: review.delivery.revision, judgment: 'fail', summary: 'Needs work', evidence: ['docs/approval.md']}),
    replayedClaim: () => mutateNativeTask(root, 'WK-working', 'claim', {operation_id: 'claim', expected_version: 1, actor, base_revision: working.base_revision}),
    cancel: () => mutateNativeTask(root, 'WK-unobserved', 'cancel', {operation_id: 'cancel', expected_version: 1, actor, summary: 'Not needed', evidence: []})
  };
}

const shapes = {
  'a valid ended 2.x run': async root => { await fs.mkdir(path.join(root, '.ai-org/loop')); await fs.writeFile(path.join(root, ledger), ENDED); },
  'a valid running 2.x run': async root => { await fs.mkdir(path.join(root, '.ai-org/loop')); await fs.writeFile(path.join(root, ledger), RUNNING); },
  'malformed JSON': async root => { await fs.mkdir(path.join(root, '.ai-org/loop')); await fs.writeFile(path.join(root, ledger), '{not json'); },
  'an empty file': async root => { await fs.mkdir(path.join(root, '.ai-org/loop')); await fs.writeFile(path.join(root, ledger), ''); },
  'a symlink to a file': async root => { await fs.mkdir(path.join(root, '.ai-org/loop')); await fs.writeFile(path.join(root, 'docs/target.json'), '{}'); await fs.symlink('../../docs/target.json', path.join(root, ledger)); },
  'a dangling symlink': async root => { await fs.mkdir(path.join(root, '.ai-org/loop')); await fs.symlink('missing.json', path.join(root, ledger)); },
  'a directory': async root => { await fs.mkdir(path.join(root, ledger), {recursive: true}); },
  '.ai-org/loop as a file': async root => { await fs.writeFile(path.join(root, '.ai-org/loop'), 'x'); },
  '.ai-org/loop as a symlink': async root => { await fs.mkdir(path.join(root, 'docs/loop')); await fs.symlink('../docs/loop', path.join(root, '.ai-org/loop')); }
};

for (const [shape, make] of Object.entries(shapes)) test(`${shape} at the ledger path stops every task write before it writes`, async t => {
  const root = await setup(t);
  await make(root);
  const before = await tree(root), ops = await writes(root);
  for (const [name, run] of Object.entries(ops)) {
    await assert.rejects(run(), {message: LOOP_LEDGER_STOP}, name);
    assert.deepEqual(await tree(root), before, name);
  }
  const working = await readNativeTask(root, 'WK-working');
  await assert.rejects(assertTaskExecutionContext(root, 'WK-working', {actor, claim_id: working.claim.id}), {message: LOOP_LEDGER_STOP});
});

test('an unreadable loop directory counts as a ledger', {skip: process.getuid?.() === 0}, async t => {
  const root = await setup(t);
  const ops = await writes(root), record = () => fs.readFile(path.join(root, '.ai-org/work-items/WK-unobserved.json'), 'utf8');
  await fs.mkdir(path.join(root, '.ai-org/loop')); await fs.chmod(path.join(root, '.ai-org/loop'), 0o000);
  const before = await record();
  await assert.rejects(ops.claim(), {message: LOOP_LEDGER_STOP});
  assert.equal(await record(), before);
});

test('an unreadable ledger file counts as a ledger', {skip: process.getuid?.() === 0}, async t => {
  const root = await setup(t);
  await fs.mkdir(path.join(root, '.ai-org/loop')); await fs.writeFile(path.join(root, ledger), '{}', {mode: 0o000});
  await assert.rejects((await writes(root)).cancel(), {message: LOOP_LEDGER_STOP});
});

test('without a ledger the writes go through, also with an empty loop directory', async t => {
  const root = await setup(t);
  await fs.mkdir(path.join(root, '.ai-org/loop'));
  await fs.writeFile(path.join(root, '.ai-org/loop/run.json.tmp'), 'not the ledger');
  const ops = await writes(root);
  await assert.rejects(ops.createInvalidId(), /Invalid task ID/);
  assert.equal((await ops.create()).mutation_status, 'applied');
  assert.equal((await ops.replayedCreate()).replayed, true);
  assert.equal((await ops.review()).state, 'test');
  assert.equal((await ops.replayedClaim()).replayed, true);
  assert.equal((await ops.release()).state, 'intake');
  assert.equal((await ops.claim()).state, 'build');
  const working = await readNativeTask(root, 'WK-unobserved');
  assert.equal((await assertTaskExecutionContext(root, 'WK-unobserved', {actor, claim_id: working.claim.id})).id, 'WK-unobserved');
});
