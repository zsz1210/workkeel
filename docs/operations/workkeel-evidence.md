# Completion and iteration evidence

This guide collects the evidence checks that run before delivery: requirement coverage and per-repair iteration records. None of these checks grant lifecycle acceptance; native handoff, review and close remain the gates.

## Check completion evidence before delivery

Use [approved requirement fidelity](workkeel-daily-work.md#preserve-approved-requirements) when original
decisions must survive derived tasks and block native gates when omitted.

Passing tests is one evidence class. It does not establish that every agreed
requirement exists or that an interface is understandable. Compare the immutable
task criteria and approved supporting design with the executable result before
handoff. Keep omissions, failed reviews and later repairs as separate records.

The read-only coverage checker helps detect missing criteria, nonpassing
observations, unresolved findings, changed evidence and candidate drift. It reads
an initialized private project; it never initializes state, runs a model, modifies
the task or supplies independent acceptance.

Evidence must stay inside the task's approved read scope or its own artifact
directory. Candidate drift covers product files; canonical `.ai-org/` lifecycle
records and private `.workkeel-private/` evidence can advance after the source
commit. A successful report check does not establish that those records are valid.

```sh
node ./workkeelw.mjs task evidence-check /private/development --id WK-example --request .ai-org/artifacts/WK-example/completion.json
```

Use the exact strings from `task show` in `requirements[].criterion`. Do not
replace the agreed criteria with easier descriptions. The report has this shape:

```json
{
  "schema_version":"workkeel.completion-evidence/v1",
  "candidate_revision":"<full current Git revision>",
  "ui_mode":"code-first",
  "requirements":[{
    "criterion":"<exact approved criterion>",
    "status":"pass",
    "observation":"What was actually checked and observed",
    "evidence":[{"path":".ai-org/artifacts/WK-example/check.txt","sha256":"<exact bytes digest>","kind":"test"}]
  }],
  "self_reviews":[{
    "id":"hierarchy",
    "candidate_revision":"<same revision>",
    "observation":"Which executable states and information hierarchy were inspected",
    "evidence":[{"path":".ai-org/artifacts/WK-example/desktop.png","sha256":"<exact bytes digest>","kind":"screenshot"}]
  }],
  "open_findings":[]
}
```

UI modes are `code-first`, `preview-first`, `design-led` and `not-applicable`,
following the approved [UI delivery policy](../concepts/ui-design.md). UI work
requires at least two distinct recorded visual review rounds, each with exact
PNG evidence on the current candidate. Inspect actual scenarios: the main
decision, ordinary progress, missing/stale data, error/recovery, keyboard access,
themes and relevant desktop sizes. Include every supporting design requirement
in the authored assessment even when several belong to one task criterion.
The example intentionally shows one round; it is incomplete until the applicable
required reviews and all criteria are supplied. Do not use `not-applicable` to
avoid interface work that the scope requires.

`coverage_consistent: true` verifies the report's mapping and file provenance,
not the truth of its authored observations or visual quality. PNG recognition is
a file-format check, not proof that the screenshot came from the browser or shows
the promised behavior. The actual reviewer must inspect the evidence and challenge
the claim. The checker always reports `semantic_correctness: requires-review` and
`independent_acceptance: not-evaluated`; native handoff/review/close remain the gates.

If a required result is missing, mark it `unverified` or `fail`, record the finding
and continue authorized repair. Retest affected behavior and then run the full
candidate gate. Do not ask the owner to discover missing requirements after saying
everything is complete. Budget, scope and external-action boundaries still apply.

Keep real reports, screenshots and raw checks in the private workspace and backup.
Public source contains the framework checker, documentation and synthetic tests.

## Iteration evidence

Use the existing `task observe` command to add optional `delivery_progress` and
`iteration` fields to a normal attributed observation. Read the observation envelope
in [daily work](workkeel-daily-work.md). These fields preserve source revision,
actor and pinned evidence. They never grant lifecycle or artistic acceptance.
There is no new model, service or automatic game work.

### Distinct completion measures

`delivery_progress` contains `total` (1–10,000), `produced`,
`functionally_verified`, `quality_accepted`, and `quality_authority`.
Each stage has `{count, evidence_ref}`. Unknown is `count:null`; a measured zero
still needs evidence. Count distinct catalog items, never raw test assertions.
Positive quality acceptance requires the named authority and its evidence.
Known later-stage counts cannot exceed earlier-stage counts. Do not fill a
missing count from the task's state or a passing functional test.

The task-detail card shows each count, evidence revision and whether it matches
the delivered candidate. Before delivery it is explicitly labeled not delivered.
Changed or missing pinned evidence hides the old projection. Help uses the existing
popover. Attribution is not authentication of the person named as authority.

### Keep each repair comparable

`iteration` requires `id`, `issue_id`, `hypothesis`, `change`,
`conditions_sha256`, `baseline_ref`, `result_ref`, `resolution`, `failure_kind`,
and `metrics`. IDs are stable and unique per task. A replay is idempotent;
changing an existing round is rejected. Pin text/JSON reports which identify the
camera, device, viewport, build and retained media, not large media itself.

Resolution is `unresolved`, `improved` or `resolved`. Failure kind is `product`,
`environment`, `none` or `unknown`. Metrics are `ai_active_ms`, `input_tokens`,
`output_tokens`, `generated_bytes`, `retained_bytes`: nonnegative integers or null.
Only use real measured active intervals; exclude human waits and pauses. Tokens
remain null without an actual report. Generated and retained bytes describe the
declared inventory, not total machine storage.

The three-round window counts the first three `real-task` iterations in the latest
explicit `comparison_group`, not fixtures or ungrouped records. It
reports missing rounds and metric coverage separately. A grouping label alone
does not establish a controlled experiment. Use one previously approved change
per round and keep conditions fixed; stop after three observations to compare.
Do not create new game work to fill an empty measurement window.

### Source-checkout helpers (moved out of the core)

> Removed from Workkeel in 3.0.0. The source-checkout iteration gate
> (`workkeel-iteration`), media retirement (`workkeel-media-retention`), evidence
> availability inventory (`workkeel-evidence-availability`) and history recovery
> (`workkeel-history-recover`) helpers are no longer part of this repository. Use
> a Workkeel 2.1.0 source checkout to run them. The `delivery_progress` and
> `iteration` observation fields above are unchanged, and Workkeel does not read,
> change or delete existing retirement receipts or media.
