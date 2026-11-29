# Bounded loop trial infrastructure

L1 is the weekly read-only `stats --report` command described in
[team adoption and risk](team-adoption-and-risk.md). It writes nothing, calls no
model, emits one report and stops. L1 has a two-hour wall-clock cap including
waits; individual file reads do not consume operations. It does not consume an L2
approval. Keep actual reports, approvals and evidence in a private workspace.

L2 delivery remains exclusively the existing native `goal` lifecycle: claim,
implementation, checks, actual independent review and authorized acceptance.
This batch provides guard infrastructure, not an L2 runner, automatic proposal approval or a second delivery path.

## Trusted host integration

The embedding host may call `startLoopRun(target, approval, options)` from
`src/workkeel-loop-run.mjs` after explicit user approval of one concrete proposal
and its sealed baseline. `approval` has exactly these fields:

```json
{
  "id": "synthetic-trial",
  "goal_id": "synthetic-goal",
  "proposal_sha256": "<64 lowercase hex characters>",
  "baseline_sha256": "<64 lowercase hex characters>",
  "cost_path": { "path": "qualified-host-identity", "billing": "subscription" }
}
```

`options.authorizeUser` is trusted host code that verifies the real user action;
a JSON actor label cannot substitute for it. `options.costPath` is the trusted
host's independently qualified actual billing path, exactly matching the approved
path. Billing must be `local` or `subscription`, verified as non-API-billed.
Unknown/API paths or missing proof refuse startup before creating a ledger.
A subscription label alone is not cost proof. The stock goal adapter therefore
has no default qualification: its trusted embedding must provide `costPath`
after checking the actual authentication/billing route. A finite monetary limit
is a separate capability and is not evidence of zero API spend.

State is private at `.ai-org/loop/run.json`, with an integrity envelope and
atomic writes under a shared lock. The ledger starts its absolute two-hour
clock at approval admission; waits, pauses and restarts consume time. It grants
60 real native, host and check operations, including failed/retried attempts.
Dispatch and task admission gates do not add charges. Nested async work inherits the ledger and cannot
reset it by choosing a different target. The trial permits one project and one
goal; it refuses new autonomous admission and additional derived goals.
Trusted custom host adapters use the goal context’s `mutateNativeTask` for native
operations and `countLoopOperation` for internal command, check and comparison
operations, just as the stock goal adapter does. Each real native, host or check operation counts once; orchestration
steps do not add another charge. The safety stop and abort signal close admission
immediately. Cancellation after a stop or exhausted budget remains possible and
is recorded in ledger attempts as `stop-bookkeeping`, outside the 60-operation
allowance. Unknown confirmation remains visible without extending the deadline.
Stop bookkeeping grants no execution allowance.

Use `requestLoopStop` for a user stop. `withLoopRun`, used by native goal steps,
checks the ledger before dispatch and closes admission before cancellation.
Deadline expiry, exhausted allowance, invalid authority or uncertain results
also retain a stop. `readLoopRun` exposes operation/time remaining and the stop's
requested, confirmed and unknown fields. A host must cooperate with cancellation;
unknown effects remain unknown, block further dispatch and require reconciliation.

Only a verified user action through trusted `clearLoopStop(target, {authorizeUser})`
can clear a confirmed stop. Clearing changes neither the old deadline nor the
operation count, does not restart the terminal run, and never authorizes another
L2. The one-L2 seal survives restart. After normal completion or a confirmed stop
is cleared, ordinary task, dispatch, goal and admission operations resume without
being charged to the terminal run. The guard applies only while a run is running
or stopping, or its stop request remains uncleared. Keep the ledger: only
`startLoopRun` uses it to refuse another L2.

## Sealed comparison records removed

Workkeel 3.0.0 removes the loop comparison validators (`validateLoopBaseline`
and `validateLoopComparison`). Use Workkeel 2.1.0 to validate an existing
`workkeel.loop-baseline/v1` or `workkeel.loop-comparison/v1` record. Workkeel
does not read, change or delete those records. The run guard above still bounds
comparison work: wrap it in `withLoopRun`, charge operations with
`countLoopOperation`, then call `finishLoopRun` after recording the outcome.
Only the user decides retention or rollback.
