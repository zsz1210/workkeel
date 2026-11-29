# Review: advisory assessment and recovery

Use this read-only report to focus a native task's independent review and inspect
measurement coverage. It does not accept work, run tests, launch a model, change
policy, or certify that a lifecycle command will succeed. Existing required
suites and distinct review still apply. See [ADR-0082](../adr/0082-advisory-review-assessment.md)
and the [native task guide](../getting-started/workkeel.md).

The source-only [check evidence adapter](#original-check-evidence-moved-out-of-the-core)
that fed this assessor was removed in Workkeel 3.0.0.

## Independent QA and release gate

This review procedure supplements the [risk tiers](team-adoption-and-risk.md#what-each-tier-requires).
It specifies human/Agent judgment, not new CLI enforcement or assessor fields.
Required checks, exact-candidate review and authorized close remain mandatory;
passing QA does not authorize publication or deployment.

### Finding disposition

The lead merges duplicate findings and assigns every finding exactly one
disposition, retaining its source model(s), evidence and a one-line rationale:

| Disposition | Meaning |
| --- | --- |
| Must fix | Demonstrated defect that blocks this candidate under its risk tier |
| Consider | Valid suggestion whose benefit may not justify the cost now |
| Note | Known issue or follow-up outside the current fix scope |
| Dismiss | Unsupported, incorrect or preference-only claim, with a reason |

Dismiss nitpick padding when adversarial review finds no substantial issue;
speculative null/edge concerns without a reachable execution path; premature
abstraction without a concrete need; and "I would write it differently" without
a demonstrated problem. An empty review is valid. Scrutinize concrete security
and correctness evidence even when only one reviewer raises it.

Apply the tier before deciding what blocks:

- **Low:** only P1 defects and P2 defects affecting normal use may be **must fix**;
  at most two reworks.
- **Standard:** at most three reworks; P3 never triggers rework.
- **Low and standard:** concurrency-only edge cases go to **note** as known issues
  with a follow-up task. Escalate the tier first if the evidence shows high or
  critical risk. A tighter approved goal/autonomy repair budget still applies.
- **High and critical:** retain strict unresolved-issue, evidence, model-family
  and human-close requirements. Do not use **consider** or **note** to hide an unresolved
  defect: high review cannot pass with unresolved issues; critical handoff refuses
  them. The low/standard exceptions do not apply.

The gate passes only when the **must fix** set is empty and all existing tier and
verification requirements pass. At a rework limit, stop for an authorized
scope/budget decision; do not waive an outstanding blocker. Preserve failed-candidate
reviews.

### Reproduction for must fix

Give each **must fix** finding a reproduction:

- the exact command that shows the defect;
- the actual output of that command, or the relevant part of it.

For a documentation-only defect, give the file path, line number and quoted
text instead. The lead reruns the command, or opens the cited line, to confirm
the defect. A finding without this evidence is not demonstrated. Get the
reproduction before you assign **must fix**.

### State the premise after a second failed review

When the same task fails its second review, the next rework summary must state,
after its category label:

1. **Premise:** the assumption that the new fix depends on.
2. **Check:** how to test that assumption before the fix goes to review.

If the check disproves the premise, change the approach. Do not send the same
fix again. This is a review procedure; the CLI does not check the summary text.

### Cross-review

Cross-review is mandatory for high/critical and optional below. Give Codex and
Claude the same prompt, intent, exact candidate, relevant source/context and
rubric. Each reviews read-only in a separate thread, independently and without
seeing the other's findings before submission. Both reviewers must be distinct
from the implementer; existing Principal separation still applies.

Review **correctness** (does it meet the intent on a demonstrated path), **root
cause** (does the fix address the cause rather than mask a symptom), and
**structure** (does it fit the system without unnecessary complexity). Tag each
finding with its actual source model. The lead's agreement/disagreement map records
shared findings, Codex-only findings, Claude-only findings and explicit conflicts;
silence is not disagreement. Down-weight single-model findings: assigning one to
**must fix** requires the lead's explicit evidence-based justification under the risk tier.
Agreement is a signal, not a substitute for evidence. Retain both reviews and the
lead's dispositions with the exact candidate in the private review evidence.

The disposition, reproduction and cross-review guidance adapts pstack's
`interrogate` Skill. The premise step adapts its `principle-attack-the-premise`
guidance. Both are MIT License, Copyright (c) 2026 Lauren Tan; see the
[source and retained license](../../THIRD_PARTY_NOTICES.md#pstack-review-guidance).

## Start with the repository facts

In an initialized native project with a claimed or delivered task:

```bash
node ./workkeelw.mjs task assess . --id WK-example
```

The command emits JSON and writes nothing. A successfully produced advisory
report exits zero even when `route` is `blocked`; automation must inspect the
report. Invalid input or an unsupported project/record version is an error.
The report checks current authority, evidence bytes, accepted dependencies,
actual candidate paths/object IDs/modes and current product drift. It reuses the
existing candidate inspector, including its administrative-file rules.

All native project-root and candidate Git reads use a bounded child environment
that suppresses fsmonitor/hooks, external diff/textconv, optional index writes,
replacement objects and lazy network fetches. Caller Git environment variables
and system/global configuration are not inherited. Local or included clean/process
filters and indexed submodules fail closed before diff inspection: disabling
content conversion could otherwise change the meaning of clean product bytes.
An unresolved configuration blocks assessment; no Git setting is changed.

Without optional facts, irreversible impact remains unknown and the route is
`blocked`. This is an explicit missing fact, not evidence that the change is
dangerous. No Markdown extension or small diff establishes harmless semantics.
Missing measurement coverage is reported separately from route selection; a
focused route is not a readiness verdict.

The default candidate is the delivered revision, or current HEAD before delivery.
Before handoff it must equal HEAD. After delivery, an identical-tree HEAD does not
invalidate assessment of the original delivered revision. Explicitly selecting a
different revision cannot transfer that delivery or its acceptance evidence.

## Optional approved impact statement

Native v1 has no irreversible-impact field. For an affirmative routing suggestion,
an approving Principal can include this exact document in a task's approval or
data-policy references **before task creation**, so the normal task writer pins it:

```json
{
  "schema_version": "workkeel.review-impact/v1",
  "task_id": "WK-example",
  "approved_by": "owner",
  "irreversible_impact": "none"
}
```

Permitted impact values are `none`, `material` and `unknown`. The Principal must
match the task's approved authority and current project approvers. This is an
attributed declaration, not authenticated proof that a human participated. The
statement must match the approval-time snapshot of a task authority file, so add it
before the task is created. Existing tasks without the statement can still obtain
the conservative blocked report.

The optional request is strictly versioned:

```json
{
  "schema_version": "workkeel.review-assessment-input/v1",
  "impact_ref": "approval.json"
}
```

```bash
node ./workkeelw.mjs task assess . --id WK-example --request assessment.json
```

Request paths are repository-relative regular UTF-8 JSON files, at most 1 MiB,
with no traversal or symlink components. A new untracked request in the product
tree is still product drift. Use a request already present in the candidate or
recorded as exact task evidence; the assessor does not invent a new exemption.
For inline read-only requests, use the API below instead of creating a file.

## Complete API example: inspect incomplete evidence

Run this from the Workkeel source checkout using Node.js 24.15 or later. The target is
an existing native project, with a delivered `WK-example` task and `approval.json`
already pinned as above. Its approved criterion is `Value equals two`. The four
named evidence files must already exist in its candidate or exact task evidence.
Replace those paths and the criterion with the actual task's evidence. The example
reads files; it does not execute the declared command or create project artifacts.

```bash
node --input-type=module - /absolute/path/to/project <<'JS'
import fs from 'node:fs/promises';
import path from 'node:path';
import { createHash } from 'node:crypto';
import { assessNativeTask } from './src/workkeel-review-assessment.mjs';
const target = process.argv[2];
const pin = async ref => ({ path: ref, sha256: createHash('sha256')
  .update(await fs.readFile(path.join(target, ref))).digest('hex') });
const request = { schema_version: 'workkeel.review-assessment-input/v1',
  impact_ref: 'approval.json' };
const initial = await assessNativeTask(target, 'WK-example', request);
const current = {
  tests: [await pin('checks/test.mjs')],
  oracles: [await pin('checks/oracle.json')],
  inputs: [await pin('checks/input.json')],
  runtime: [{ name: 'node', version: process.versions.node }],
  tools: [{ name: 'node-test-runner', version: process.versions.node }],
  packages: [], command: 'node --test checks/test.mjs', configuration: []
};
request.current = current;
request.measurements = [{
  id: 'check-1',
  dimensions: { ...initial.repository_observed.dimensions, ...current },
  coverage: [{ criterion: 'Value equals two', extent: 'complete' }],
  status: 'unknown',
  provenance: {
    kind: 'unknown', source: 'unverified retained command output',
    actor: { agent_id: 'builder', principal_id: 'owner' },
    files: [await pin('capture.log')], completed: false, exit_code: null
  }
}];
console.log(JSON.stringify(await assessNativeTask(target, 'WK-example', request), null, 2));
JS
```

This example deliberately returns an ineligible measurement: reading a log and
copying current dimensions cannot establish its historical execution environment.
For a real complete capture, load measurement dimensions, status and provenance
from its original retained execution record. Otherwise retain `unknown`
provenance or omit the measurement. Never rewrite a historical measurement's
candidate to make it match the current task.

## Interpret the result

`repository_observed` contains canonical hashes, dependency snapshot and Git
observations. `declarations` contains the approved impact statement and caller
environment claims. The assessor compares declared measurement dimensions to
observed candidate/contract/policy/dependency hashes, checks referenced file bytes,
and compares the declared current test/oracle/input/runtime/tool/package/command/
configuration dimensions. Matching declarations are not independently verified
runtime facts.

Each measurement requires all dimension fields, a unique ID, exact approved
criteria, status and execution provenance. Arrays have at most 64 entries and
unique paths or names. Runtime and tools require explicit version entries;
packages and configuration may be empty only when the caller asserts none are
relevant. Current and measured versions such as `unknown`, `latest`, `*` or
`unresolved` do not qualify, including case and surrounding-whitespace variants.
Original version declarations remain visible. Coverage extent is `complete` or
`partial`; status is `pass`, `fail`, `incomplete` or `unknown`; provenance kind is
`captured`, `asserted` or `unknown`.
Capture files must retain their exact bytes, with a registered source actor,
completed execution and exit code zero for a reuse candidate. Commands are data.

`candidate-for-independent-confirmation` means a complete, matching successful
capture was declared. The reviewer must still confirm its provenance, scope,
environment completeness and relevance, then make their own judgment. The
assessor does not parse arbitrary logs into trusted verdicts. A current candidate's
failed measurement or failed independent review blocks the route and invalidates
green reuse candidates. Incomplete or stale measurements remain ineligible; they
never become a pass. Each measurement retains its declared dimensions, candidate
revision and `current` or `historical` candidate status. Criterion
`failed_measurements` contains current-candidate failures;
`historical_failed_measurements` retains older failures without labeling current
green coverage as failed. Optional `blockers` records further declared unresolved
defects. Issues the delivery itself lists as `unresolved` are reported as
`unresolved-at-delivery`, blocking only for high and critical work. The assessor
cannot detect undisclosed failures.

Routes are `blocked`, `elevated-independent-review` or `focused-independent-review`.
The current task/project separation floor is always included. Mechanical owner
acceptance remains unsupported in v1. No result authorizes execution or release.

The API bounds dependency traversal to 128 visits and depth 32, changed paths to
256, observed files to 1024, and its own Git reads to 1 MiB/10 seconds per child.
Individual evidence readers retain the existing 1 MiB bound. The shared native
candidate/project readers allow 4 MiB/10 seconds per Git child. Read inputs and
candidate diagnostics are checked again at the end; this is not a transaction or a distributed lock. A
subsequent lifecycle action must always perform its own fresh checks.

## Original check evidence (moved out of the core)

> Removed from Workkeel in 3.0.0. The source-checkout check evidence adapter
> (`capture-check`, `assess-checks` and criterion attribution) is no longer part
> of this repository. Use a Workkeel 2.1.0 source checkout to run it. The
> read-only assessor above is unchanged.

## Role preflight and interrupted review recovery

Role preflight is a JavaScript API for trusted embedding code. It adds no CLI
command, network dependency or new integration. Interrupted review recovery left
in Workkeel 3.0.0; see below. Examples use fictional names.

### Role preflight

A role contract states requirements. It cannot claim that a sandbox is enforced
or that a tool exists:

```json
{
  "schema_version": "workkeel.role-contract/v1",
  "role": "implementation",
  "product_access": "write",
  "tests": "coordinator",
  "edit_tools": ["apply_patch"],
  "model": { "provider": "example-provider", "model": "example-model", "effort": "high" },
  "usage": { "fields": ["input_tokens", "output_tokens"] }
}
```

Roles are `planning`, `implementation`, `repair`, `review` and `verification`.
Implementation and repair need write access and an editing tool; the others are
read-only and cannot require one. `tests` is `role`, `coordinator` or `none`, and
must agree with the coordinator's check ownership.

Application code registers the host that answers the probe:

```js
import { createTrustedRoleHost, runRolePreflight } from "./src/workkeel-role-preflight.mjs";

const host = createTrustedRoleHost({ id: "example-host", probe: async role => inspectExampleHost(role) });
const receipt = await runRolePreflight({ role, host,
  context: { approved_tools: ["apply_patch", "shell"], coordinator_checks: ["git", "tests"] } });
```

The probe inspects the actual host and catalogue without starting inference and
returns:

```json
{
  "host": "example-host",
  "enforcement": { "sandbox": "enforced", "product_access": "write", "network": "disabled", "test_scratch": "none" },
  "tools": ["apply_patch", "shell"],
  "models": [{ "provider": "example-provider", "model": "example-model", "efforts": ["high"] }],
  "usage": { "fields": ["input_tokens", "output_tokens"], "unknown": "null" }
}
```

Preflight fails before inference on an unregistered or serialized host, a failed
probe, unproven sandbox or network isolation, mismatched product access, a
read-only role running tests without host-private scratch, a missing or
unapproved editing tool, contradictory test ownership, an unavailable exact model
and effort, missing usage fields, unknown counters not reported as null, unknown
fields, or sparse arrays. The receipt is an observation, not authority.

`createCodexRuntime(host, { coordinatorChecks, role: { contract, host: roleHost } })`
runs the preflight before opening a Codex process and also requires the selected
connection to match the role's model and effort. Without `role`, behavior is
unchanged.

### Interrupted review recovery (moved out of the core)

> Removed from Workkeel in 3.0.0. `recoverInterruptedReview`,
> `readReviewRecovery` and `confirmReviewRecoveryStopped` left the repository with
> native dispatch and host usage. Use Workkeel 2.1.0 to recover an interrupted
> review. The full 2.1 guide is kept in the private Workkeel tools archive.

A Workkeel 2.x project can still hold a recovery chain under
`.ai-org/review-recovery/<task>/<delivery claim>/`. Workkeel 3.0.0 reads only
whether that directory holds a file other than a durable temporary file. If it
does, `task review` and `task close` stop before any write with this message:
finish the review and close with Workkeel 2.1.0, or cancel the task. Cancel and,
after a failed review, rework stay available. Without a chain, review rejects a
`review_attempt_id`, and close rejects a review that names a recovery attempt.
Workkeel does not change or delete the chain.

### Trust limitations

The checks are only as strong as the registered host code. Workkeel cannot verify
that a probe tells the truth, and a receipt describes one instant. Known usage is
recorded and unknown counters stay null; complete future token reports are not
promised.
