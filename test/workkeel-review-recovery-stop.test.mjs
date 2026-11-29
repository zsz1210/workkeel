// Review recovery left the core in Workkeel 3.0.0. A recovery chain a 2.x
// project recorded for the current delivery stops review and close before any
// write; cancel stays available.
import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import path from 'node:path';
import {createTaskFixture} from './fixtures/workkeel-task-fixture.mjs';
import {readNativeTask, mutateNativeTask, REVIEW_RECOVERY_STOP} from '../src/workkeel-tasks.mjs';

const actor = {agent_id: 'builder', principal_id: 'owner'}, reviewer = {agent_id: 'reviewer', principal_id: 'owner'};

async function setup(t) {
  const root = await fs.realpath(await createTaskFixture({extended: true}));
  t.after(() => fs.rm(root, {recursive: true, force: true}));
  const item = await readNativeTask(root, 'WK-review');
  const chain = path.join(root, '.ai-org/review-recovery', item.id, item.delivery.claim_id);
  const review = {operation_id: 'review', expected_version: 3, actor: reviewer, revision: item.delivery.revision, judgment: 'pass', summary: 'Synthetic review only', evidence: ['docs/approval.md']};
  const close = {operation_id: 'close', expected_version: 4, actor, revision: item.delivery.revision, summary: 'Synthetic local acceptance', rollback: 'Retain fixture only', evidence: ['docs/approval.md']};
  return {root, item, chain, review, close, record: () => fs.readFile(path.join(root, '.ai-org/work-items/WK-review.json'), 'utf8')};
}

test('a recovery chain stops review before any write and leaves the chain as it is', async t => {
  const f = await setup(t);
  await fs.mkdir(f.chain, {recursive: true}); await fs.writeFile(path.join(f.chain, 'attempt-001.json'), '{"note":"kept as is"}');
  const before = await f.record();
  await assert.rejects(mutateNativeTask(f.root, 'WK-review', 'review', f.review), {message: REVIEW_RECOVERY_STOP});
  assert.equal(await f.record(), before);
  assert.equal(await fs.readFile(path.join(f.chain, 'attempt-001.json'), 'utf8'), '{"note":"kept as is"}');
  // Any leftover chain file counts, valid or not; cancel stays available.
  await fs.writeFile(path.join(f.chain, 'stray'), 'x');
  await assert.rejects(mutateNativeTask(f.root, 'WK-review', 'review', f.review), {message: REVIEW_RECOVERY_STOP});
  const cancelled = await mutateNativeTask(f.root, 'WK-review', 'cancel', {operation_id: 'cancel', expected_version: 3, actor, summary: 'Finish with Workkeel 2.1.0', evidence: []});
  assert.equal(cancelled.state, 'cancelled');
});

test('a recovery chain added after the review stops close before any write', async t => {
  const f = await setup(t);
  await mutateNativeTask(f.root, 'WK-review', 'review', f.review);
  await fs.mkdir(f.chain, {recursive: true}); await fs.writeFile(path.join(f.chain, 'attempt-001.json'), '{}');
  const before = await f.record();
  await assert.rejects(mutateNativeTask(f.root, 'WK-review', 'close', f.close), {message: REVIEW_RECOVERY_STOP});
  assert.equal(await f.record(), before);
  await fs.rm(path.join(f.root, '.ai-org/review-recovery'), {recursive: true});
  assert.equal((await mutateNativeTask(f.root, 'WK-review', 'close', f.close)).state, 'done');
});

test('without a chain the paths are unchanged: no attempt can be named, and leftover temporary files are no chain', async t => {
  const f = await setup(t);
  await assert.rejects(mutateNativeTask(f.root, 'WK-review', 'review', {...f.review, review_attempt_id: 'attempt-one'}),
    /Review must name the current review recovery attempt, if any/);
  // A chain for another claim, or a directory with only durable temporary files, is not this delivery's chain.
  await fs.mkdir(path.join(f.root, '.ai-org/review-recovery', f.item.id, 'claim-other'), {recursive: true});
  await fs.writeFile(path.join(f.root, '.ai-org/review-recovery', f.item.id, 'claim-other', 'attempt-001.json'), '{}');
  await fs.mkdir(f.chain, {recursive: true}); await fs.writeFile(path.join(f.chain, '.workkeel-durable-abc123'), '');
  assert.equal((await mutateNativeTask(f.root, 'WK-review', 'review', f.review)).state, 'release_gate');
  // The review records no recovery attempt, and close accepts it.
  assert.equal(JSON.parse(await f.record()).review.attempt_id, undefined);
  assert.equal((await mutateNativeTask(f.root, 'WK-review', 'close', f.close)).state, 'done');
});

test('the stop comes before the Workkeel Loop ledger is charged, and an identical replay still returns its result', async t => {
  const {startLoopRun} = await import('../src/workkeel-loop-run.mjs');
  const f = await setup(t), costPath = {path: 'synthetic-local-host', billing: 'local'};
  await startLoopRun(f.root, {id: 'trial-one', goal_id: 'one', proposal_sha256: 'a'.repeat(64), baseline_sha256: 'b'.repeat(64), cost_path: costPath},
    {authorizeUser: async () => true, costPath});
  const ledger = path.join(f.root, '.ai-org/loop/run.json'), before = await fs.readFile(ledger, 'utf8');
  await fs.mkdir(f.chain, {recursive: true}); await fs.writeFile(path.join(f.chain, 'attempt-001.json'), '{}');
  await assert.rejects(mutateNativeTask(f.root, 'WK-review', 'review', f.review), {message: REVIEW_RECOVERY_STOP});
  await assert.rejects(mutateNativeTask(f.root, 'WK-review', 'close', f.close), {message: REVIEW_RECOVERY_STOP});
  assert.equal(await fs.readFile(ledger, 'utf8'), before);
  // A chain that cannot be listed stops the command before the charge too.
  if (process.getuid?.() !== 0) {
    await fs.chmod(f.chain, 0o000);
    try {
      await assert.rejects(mutateNativeTask(f.root, 'WK-review', 'review', f.review), {code: 'EACCES'});
      assert.equal(await fs.readFile(ledger, 'utf8'), before);
    } finally { await fs.chmod(f.chain, 0o755); }
  }
  // Without the chain the review is recorded; replaying it with a chain back in place returns the recorded result.
  await fs.rm(path.join(f.root, '.ai-org/review-recovery'), {recursive: true});
  await mutateNativeTask(f.root, 'WK-review', 'review', f.review);
  await fs.mkdir(f.chain, {recursive: true}); await fs.writeFile(path.join(f.chain, 'attempt-001.json'), '{}');
  assert.equal((await mutateNativeTask(f.root, 'WK-review', 'review', f.review)).replayed, true);
  // The same operation ID with other input is not a replay: the chain stops it before the charge.
  const charged = await fs.readFile(ledger, 'utf8');
  await assert.rejects(mutateNativeTask(f.root, 'WK-review', 'review', {...f.review, summary: 'Other input'}), {message: REVIEW_RECOVERY_STOP});
  await assert.rejects(mutateNativeTask(f.root, 'WK-review', 'close', {...f.close, operation_id: 'review'}), {message: REVIEW_RECOVERY_STOP});
  assert.equal(await fs.readFile(ledger, 'utf8'), charged);
  await fs.rm(path.join(f.root, '.ai-org/review-recovery'), {recursive: true});
  await assert.rejects(mutateNativeTask(f.root, 'WK-review', 'review', {...f.review, summary: 'Other input'}), /already used with different input/);
});
