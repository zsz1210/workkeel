# Workkeel quick start

Workkeel is a repository-native task coordination framework for coding agents.
Your existing coding agent executes the work. The repository retains the approved
task, identities, boundaries, handoff and acceptance. Start with the task
lifecycle below.

This guide installs Workkeel in a project that will use it. To develop the
Workkeel framework itself, use the
[separate private development workspace](../operations/framework-development.md).
Do not run task initialization in the public framework source checkout.

## Availability and compatibility

Workkeel 3.0.0 is a Go command, `workkeel`. Its source, the tag `v3.0.0` and
the GitHub Release were published on 2026-12-03. There is no prebuilt binary,
Homebrew formula or npm package for 3.0, so build it from a source checkout with
the Go version that `go.mod` names, as in the
[README quick start](../../README.md#quick-start):
`go build -o workkeel ./cmd/workkeel`, or run `go run ./cmd/workkeel` from the
checkout. `workkeel version` prints `3.0.0`. The release archive and Homebrew
formula drafts have not been used; see
[release packaging](../operations/release-packaging.md).

New to Workkeel? Walk through [your first task](first-task.md) before reading
the reference below.

Workkeel 2.1.0 on npm (`@zsz1210/workkeel`) is the earlier Node.js CLI of the
2.x line; it needs Node.js 24.15 or newer. It is not the current CLI.
Documentation of 2.x behavior stays valid for 2.x users, and the commands that
Workkeel 3.0.0 removed still need Workkeel 2.1.0. Version 0.2 removed the
earlier Temple mode; Temple projects pinned to an older CLI keep that version,
and there is no migration path for their records.

`workkeel.lock` pins a CLI version. A CLI with the same major version that is not
older than the pin works normally. Workkeel 3.x also works normally with a pin
from 2.x: a project that Workkeel 2.x set up needs no change, and Workkeel does
not rewrite its pin. With any other CLI (a pin newer than the CLI, or another
major version such as 1.x), read commands such as `status` and `doctor` still
run and print a warning on stderr. Commands that write stop. Run
`workkeel upgrade [target] [--actor id]` with the newer CLI to move the pin to
it. An approving Principal runs it. It never downgrades the pin or converts task
records. Workkeel 2.x also rewrites `workkeelw.mjs`; Workkeel 3 leaves a
`workkeelw.mjs` from 2.x unchanged and warns `stale-launcher`, and you may
delete that file.

Unknown top-level lock keys are ignored with a warning. They are kept when
`policy update` or `upgrade` rewrites the lock. Unknown task request fields are
ignored with a warning and never stored. Task policy and execution documents stay
strict. `schema_version` decides major compatibility. The compatibility check runs
before the mutation lock is taken. An upgrade running at the same moment as another
write may therefore not stop that write.

Native projects pinned to `0.2.0-beta.0` can use the `1.0.0` source CLI for reads
with a compatibility warning. Run `workkeel upgrade` with that CLI and an
approving Principal to enable mutations; task records are not converted.

Tasks carry a low, standard, high or critical risk tier. Project policy
`risk_paths` and sensitive data set a minimum tier, and high or critical work
adds review by another model family and close by the approving Principal.
Verified or distributed identity workflows are not supported.

## Fastest path: flags only

Task work requires a baseline Git commit. In an unborn repository, review the
files, then run `git add -A && git commit -m baseline` before claiming a task.

`init` registers one Principal, `owner`, with two Agents, `builder` and
`reviewer`; the implementer and reviewer still differ. Commit the
generated files and ignore `.workkeel/`, where `local.json` may name your default
`agent_id`:

```sh
workkeel init .
echo ".workkeel/" >> .gitignore && git add -A && git commit -m "Start Workkeel"
workkeel task new --goal "Clarify the guide" --acceptance "The guide names its audience" --write docs --actor builder
workkeel task claim --id WK-0001 --actor builder
# edit, commit, and save evidence under .ai-org/artifacts/WK-0001/
workkeel task handoff --id WK-0001 --actor builder --summary "Guide updated" --evidence .ai-org/artifacts/WK-0001/check.md
workkeel task review --id WK-0001 --actor reviewer --judgment pass --summary "Meets the criterion" --evidence .ai-org/artifacts/WK-0001/review-r1.md
workkeel task close --id WK-0001 --actor builder --summary Accepted --rollback "Revert the guide commit" --evidence .ai-org/artifacts/WK-0001/review-r1.md
```

Commit the `.ai-org/` task records too, with your work or after closing the task.
Work on one task at a time per branch or worktree: a handoff includes all changes since the claim, so interleaving commits from different tasks on one branch blocks handoff; use separate branches or worktrees.

`task new` needs only a goal and acceptance criteria. Unstated fields get recorded
defaults: the repository root as read and write path, no network, native
execution, and the lowest risk tier the write paths and data allow. Critical work also
needs `--approval path` to a committed approval record. Repeat `--skill path` to
name the repository Skill files the task follows; they are recorded in the
contract's `skills` and their digests are pinned with the approval. Without
`--skill`, `skills` stays empty. Operation IDs and
expected versions are derived, and rerunning a command that already succeeded
replays it. Replay uses the exact requests this checkout saved under its Git
directory (`.git/workkeel/cli-operations/`); a fresh clone or another machine
does not have them. An identical `task new` always returns its first task, so use
different arguments or `--id` for another.

Known limitation: flag-command replay relies only on that local cache. When several
processes, or older and newer CLI versions, operate on the same task at the same
time, edge cases remain; a command that cannot confirm its original claim or
candidate stops instead of guessing. Hardening this is tracked separately. `--expect` and `--request` remain for
integrations. The default `init` policy records the `builder` Agent as model family
`claude` and the `reviewer` as `codex`; override these defaults with `--builder <family>` and `--reviewer <family>`.
To register other people or Agents, initialize with a reviewed policy file,
`init --policy task-policy.json`; `policy update` replaces the project policy
later. The same rules apply however many Principals it lists. `workkeel help advanced` lists every form, including the optional
subsystems that the lifecycle below never needs.

## Initialize an existing repository

Start with read-only guidance:

```sh
workkeel start /path/to/your/project
```

The JSON response identifies the next setup stage: Git root, `init`,
instruction bridge, or the first task. Before initialization it points to
`workkeel init .`; afterwards it points to `task new`, whose `<...>` values you
replace with the agreed goal, acceptance criteria and actor. Existing identities
are listed as choices, never selected automatically. `next_command` is an argv
array for the reviewed Workkeel CLI, run from the selected project; it is not
shell text.

Follow the returned step, then run `start` again. Initialization and instruction
application remain explicit. Broken project pins or conflicting instruction blocks
return an error without overwriting anything. This checks setup and intake inputs;
use `doctor` separately for existing task health.

An integration that already has an approved
[single brief](../operations/workkeel-daily-work.md) can preview it instead:

```sh
workkeel start /path/to/your/project --request brief.json
```

Inspect `intake_preview` and use its exact fingerprint with the returned
`intake apply` arguments. `ready: true` means a preview was produced. It does not
claim work, launch a model or accept a task. Continue through the lifecycle below;
`workkeel status .` and `workkeel task summary . --id <task-id>` show recorded progress and results.
An invalid brief returns exit code 1 with `mutation_status: no-write`; a valid
guidance step returns exit code 0 even when there is more setup to do.

Read native repository instructions and confirm identities, approval authority and
review separation with the human. Plain `init .` writes this policy; to use a
different one, save the reviewed policy as `task-policy.json`:

```json
{
  "schema_version": "workkeel.task-policy/v1",
  "principals": ["owner"],
  "agents": [
    {"agent_id": "builder", "principal_id": "owner"},
    {"agent_id": "reviewer", "principal_id": "owner"}
  ],
  "approvers": ["owner"],
  "review_separation": "distinct-agent"
}
```

Identities are attributed, not authenticated accounts. A distinct Agent is not an
independent human. Select `distinct-principal` only with genuinely separate people
registered as Principals when that separation is required.

```sh
workkeel init .    # or: init . --policy task-policy.json
workkeel doctor .
```

Init creates `workkeel.lock` and `WORKKEEL.md`, refusing existing framework
files. It writes no launcher: run the `workkeel` command at the version
`workkeel.lock` pins. It preserves native instructions. Preview and apply the additive
[AGENTS/CLAUDE bridge](../extensions/workkeel-context.md#connect-native-instructions)
so the coding agent can discover Workkeel.
Prepare the approved policy, guidance and baseline product commit before claiming
work. Follow the target project's data policy when deciding what to commit.
Workkeel framework development keeps all actual task policy and evidence in its
private workspace, outside the public source checkout and public Git history.

### How the project launcher finds the CLI

This section describes Workkeel 2.x. Workkeel 2.x init also writes a
`workkeelw.mjs` launcher; Workkeel 3 writes none and does not use one.

`node workkeelw.mjs` reads the pin in `workkeel.lock` and tries these sources in order:

1. `WORKKEEL_CLI_PATH`, pointing to a compatible source `bin/workkeel.mjs`. The
   source override must report a version.
2. The local `node_modules/@zsz1210/workkeel/bin/workkeel.mjs` installation
   (`npm i -D @zsz1210/workkeel`).
3. A global `workkeel` on `PATH` (`npm i -g @zsz1210/workkeel`). The launcher
   resolves symlinks and accepts only `bin/workkeel.mjs` in a package named
   `@zsz1210/workkeel`. This fallback is skipped on Windows.
4. An explicit fetch of the pinned package version, only when
   `WORKKEEL_ALLOW_PACKAGE_FETCH=1` is set and no installed source was found.
   The pinned version must be published. The launcher never silently fetches a
   package.

The CLI checks version compatibility with the pin. No download is attempted by
default. Existing 2.x projects retain their launcher until an explicit
`workkeel upgrade` with a 2.x CLI.

Below, `workkeel` means the installed command or the binary built from a reviewed
source checkout.

## Approve a task

For daily work, the [single-brief entry](../operations/workkeel-daily-work.md)
previews and creates this same contract without repeating its lifecycle fields.
The full form below remains available for explicit integration.

Write the human-approved work order and data policy to `docs/work-order.md`. Save
this complete example as `task-contract.json`, adjusting its real boundaries:

```json
{
  "schema_version": "workkeel.task-contract/v2",
  "id": "WK-cart-total",
  "goal": "Correct cart totals",
  "scope": {"include": ["Cart calculation"], "exclude": ["Deployment"]},
  "actor": {"agent_id": "builder", "principal_id": "owner"},
  "state": "intake", "dependencies": [],
  "acceptance": {"criteria": ["Totals round to exact cents"], "evidence": []},
  "verification": {
    "risk_tier": "standard", "separation": "distinct-agent",
    "implementer": null, "reviewer": null, "candidate_revision": null
  },
  "handoff": null,
  "environment": {
    "cwd": ".", "read_paths": ["src", "test"], "write_paths": ["src", "test"],
    "tools": ["node"], "resources": [],
    "network": {"mode": "none", "hosts": []}, "external_actions": [],
    "data": {"classification": "internal", "model_access": "none", "policy_refs": ["docs/work-order.md"]}
  },
  "authorization": {
    "approved_by": "owner", "approval_ref": "docs/work-order.md",
    "operations": ["read", "write", "execute"], "expires_at": null
  },
  "skills": [],
  "execution": {
    "runtime": {"kind": "host-owned", "adapter_id": null, "required_features": []},
    "model_connection": {"kind": "native"}
  }
}
```

Paths are repository-relative, without traversal or globs. `.` explicitly grants
an entire declared root; it is not inferred. `tools` and `resources` are actual
environment requirements. `skills` holds project-specific instructions when needed,
not a list of things a generally capable model should know.

The example permits no model access to task data. If the existing host sends that
data to a model, explicitly approve `approved-connection` and the actual host's
data/network handling before work. A native connection is not automatically local
or private. Workkeel does not grant or enforce the host's tool/network sandbox.

Put transient requests and evidence under `.ai-org/artifacts/WK-cart-total/`.
Creation request `create.json`:

```json
{
  "operation_id": "create-cart-v1", "expected_version": 0,
  "actor": {"agent_id": "builder", "principal_id": "owner"}
}
```

```sh
workkeel task create . --source task-contract.json --request .ai-org/artifacts/WK-cart-total/create.json
workkeel task show . --id WK-cart-total
```

The approved contract stays immutable. Current state, claim, delivery, review and
closure are separate fields in the canonical record. Approval is the registered
approving Principal plus the commit it was given at (`approval.approved_at_revision`).
Editing the approval, data-policy or Skill files afterwards does not invalidate an
active task, and Doctor does not recheck them; read the approved text with
`git show <approved_at_revision>:<path>` when it was committed. Changing the
contract itself still requires a newly approved task.

Everything under `.ai-org/` is administrative: task records, reports and requests
never count as product changes or drift. Do not keep runtime product inputs
there. The task record itself is coordination state, never a mutable application
configuration source.

## Claim, deliver, review, accept

Every request includes a fresh `operation_id`, the last observed
`expected_version`, and its actual `actor`. Retry an uncertain write only after
reading its operation history. Same-ID identical requests are recognizable;
changing parameters under that ID is rejected. No claim is silently stolen.

| Action | Additional request fields | Guard / result |
| --- | --- | --- |
| `claim` | `base_revision` (current commit; full or abbreviated ID), optional `pre_claim: true` | Approved Agent; accepted dependencies; no overlapping active write roots; returns `claim.id` |
| `release` | `claim_id`, `summary` | Owner returns work to intake, without acceptance |
| `handoff` | `claim_id`, `revision`, `summary`, `evidence` (paths), `unresolved` (notes) | Current commit descends from base; committed changes fit write roots; no tracked or untracked drift inside the write roots |
| `review` | `revision`, `judgment: "pass"` or `"fail"`, `summary`, `evidence` | Distinct reviewer; exact delivered candidate |
| `rework` | `summary`, optional `mode` | Approver; retain failure, same contract; every rework delivers a new commit for a fresh review |
| `close` | `revision`, `summary`, `rollback`, `evidence` | Approver; independent pass; local acceptance only |
| `cancel` | `summary`, `evidence` | Approver; preserve history, grant no further work |

Revisions may be full or abbreviated commit IDs; the record always stores the
full ID. Evidence is a list of paths, recorded without digests: a path committed
in the candidate, which Git keeps immutable, or a report under `.ai-org/`, of
which only the path is kept. [Evidence guarantees](../concepts/evidence-guarantees.md)
compares these with the digest-pinned kinds. Low
risk work may hand off without evidence; standard and higher need at least one
path. A review may put its evidence in the summary alone, except that high and
critical reviews need the reviewer's own `workkeel.review-report/v1` file.

`unresolved` lists open issues the implementer could not close. They are shown
with the delivery. For low and standard work the reviewer decides whether they
block; a high or critical review cannot pass with them, and critical work cannot
be delivered with them at all.

For a report-only correction after a failed review, an approver can record
`"mode": "evidence-only"` in the rework request. Either mode needs a new commit:
commit the corrected evidence, hand off that commit and obtain a fresh distinct
review. The rejected revision itself cannot be delivered again.

### Label the rework reason

`workkeel stats --report` sorts each rework round by its reason. To set the
reason, start the text with a category label in square brackets:

```sh
workkeel task rework --id task-id --actor approver --summary "[code-error] Fix the r1 audio crash"
```

The allowed labels are `requirements`, `code-error`, `tests`, `evidence`,
`scope`, `false-block` and `unknown`. Write the label in lowercase, with no
spaces inside the brackets. The report reads the label from one of two places:

- If the failed review has `P1` or `P2` findings in the reviewer's own
  `workkeel.review-report/v1` score, the report reads each finding note. It
  ignores the rework summary.
- If not, the report reads the rework summary.

Text without a label, or with a label that is not in the list, counts as
`unknown`. The report groups labeled reasons by category. It groups `unknown`
reasons only when their notes have the same words, after it ignores case and
punctuation. If two `unknown` rounds have the same cause in different words, the
report gives no `repeated-rework-reason` signal. A repair after a failed
mandatory check always counts as `tests`.

If the `task rework --summary` text does not start with an allowed label, the
CLI writes one `workkeel.warning/v1` line with the code
`rework-summary-unlabeled` to stderr. The warning lists the allowed labels. A
label in brackets that is not in the list also gets this warning. The command
continues. It records the summary as written and exits with the same code as
a labeled rework. The `--request` form gives no warning.

### Claim work that started before the task

Sometimes an Agent commits work before the task exists or before it claims the
task. A claim at HEAD then records the wrong base, and review does not cover the
earlier commits. To include them, claim with the last commit before the work
started and set `"pre_claim": true` (CLI: `--base <commit> --pre-claim`). The
base must be a commit ID. To get the full ID, run
`git rev-parse <first-work-commit>~1`. The base itself is not part of the task.

Workkeel accepts this claim only when all of these are true:

- The base is an ancestor of HEAD.
- Every product path that a commit in `base..HEAD` changes is inside the task's
  write roots. Workkeel checks each commit, so a change that a later commit
  reverts still counts. Paths under `.ai-org/` do not count.
- `base..HEAD` holds at most 100 commits.

If a check fails, the claim stops with the reason and the task stays at intake.
If the claim succeeds, `base_revision` is the older commit and the record gets
`pre_claim` with that base, the HEAD at claim time and the list of earlier
commits. Handoff, review and close compare from that base, so the reviewer sees
all of `base..candidate`. The risk check also starts at that base, even when an
earlier claim used a newer one. Release and rework keep `pre_claim` with the attempt.

Without `pre_claim`, `base_revision` must be the current HEAD, as before. If you
name an older commit without it, the error tells you about `--pre-claim`.

For example, after creation returns version 1, prepare `claim.json`:

```json
{
  "operation_id": "claim-cart-v1", "expected_version": 1,
  "actor": {"agent_id": "builder", "principal_id": "owner"},
  "base_revision": "<current-git-commit>"
}
```

```sh
workkeel task claim . --id WK-cart-total --request .ai-org/artifacts/WK-cart-total/claim.json
```

Implement within the approved roots, commit the product change and run the
project's checks on that exact commit. Record real results in
`.ai-org/artifacts/WK-cart-total/developer.md`; do not copy a passing assertion
without running its check. Save `handoff.json` using the returned claim ID:

```json
{
  "operation_id": "handoff-cart-v1", "expected_version": 2,
  "actor": {"agent_id": "builder", "principal_id": "owner"},
  "claim_id": "<returned-claim-id>", "revision": "<tested-git-commit>",
  "summary": "Implemented the approved fix; see measured checks",
  "evidence": [".ai-org/artifacts/WK-cart-total/developer.md"],
  "unresolved": []
}
```

```sh
workkeel task handoff . --id WK-cart-total --request .ai-org/artifacts/WK-cart-total/handoff.json
```

The distinct reviewer inspects that candidate and records their own judgment in
`review-r1.md`. Use a new file for each review round, such as `review-r1.md` and
`review-r2.md`, to preserve the contents of earlier reports.
Only after a passing review, their `review.json` may be:

```json
{
  "operation_id": "review-cart-v1", "expected_version": 3,
  "actor": {"agent_id": "reviewer", "principal_id": "owner"},
  "revision": "<same-full-tested-git-commit>", "judgment": "pass",
  "summary": "Acceptance checked against this exact candidate",
  "evidence": [".ai-org/artifacts/WK-cart-total/review-r1.md"]
}
```

```sh
workkeel task review . --id WK-cart-total --request .ai-org/artifacts/WK-cart-total/review.json
```

The registered approver then records local acceptance in `close.json`. Do not use
the reviewer's identity for work they did not perform. This single-owner example
separates Agents, not humans; approval must still come from the actual owner.

```json
{
  "operation_id": "close-cart-v1", "expected_version": 4,
  "actor": {"agent_id": "builder", "principal_id": "owner"},
  "revision": "<same-full-tested-git-commit>",
  "summary": "Owner accepts the independently reviewed scope",
  "rollback": "Revert the candidate through a new reviewed change",
  "evidence": [".ai-org/artifacts/WK-cart-total/review-r1.md"]
}
```

```sh
workkeel task close . --id WK-cart-total --request .ai-org/artifacts/WK-cart-total/close.json
workkeel status .
workkeel doctor .
```

Close compares HEAD with the reviewed commit. If HEAD has any commit after the
reviewed one that changes a path outside `.ai-org/`, inside the write roots or
not, close stops with a non-zero exit status and lists each such commit, oldest
first. Nobody reviewed those commits. The error gives two options: check out
the reviewed revision, then close again to accept only what was reviewed; or
cancel the task and start a new task for the new commits. Commits that change only `.ai-org/`, such as a committed task
record or review report, do not block close.

In a shallow clone, the reviewed commit or its history to HEAD can be missing.
A shallow boundary can also cut the history behind the reviewed commit, for
example when HEAD merges a side branch that started before it. When Workkeel
cannot show that the history between the reviewed commit and HEAD is complete,
close stops, names the missing commit or history, and asks for the full history
(`git fetch --unshallow`). The task stays in `release_gate`. Task summaries still
read done and cancelled tasks from their records, without
attention, and report `candidate_head.history_status: "unavailable"` without
later paths. Evidence committed in a reviewed commit that the clone lacks shows
the status `history-unavailable`, and `quality.evidence_current` is false.

These versions assume no intervening operations. Inspect `task show` before each
request; do not advance a stale version blindly. A failed review uses `rework`,
retaining its evidence, followed by a fresh claim/candidate/review. Acceptance
does not publish, deploy or merge a pull request.

Run the project's actual required checks and record the exact tested candidate.
The framework verifies bindings and lifecycle guards, not whether prose in an
evidence report is true. Input, policy, evidence and task records are bounded to
1 MiB each. Keep concise reports and preserve larger logs separately. Create a
successor task instead of deleting history to fit the limit.

## Optional runtime and model connection

The runtime owns tools, approvals, execution, cancellation and result reporting.
The model connection selects inference transport. Native mode needs no custom
provider or manually maintained model capability catalogue.

A fixed optional gateway uses runtime `kind: "adapter"` and
`adapter_id: "codex-app-server"`; its model connection uses `kind: "gateway"`,
`provider: "litellm"`, an HTTPS (or loopback HTTP) `base_url`, the approved `model`
alias, `selection: "fixed"`, and `credential_env: "LITELLM_API_KEY"`. Approve the
gateway hostname, network operation and data's `approved-connection`. Never store
API keys in the contract, URL or repository.

```sh
workkeel runtime plan . --id WK-cart-total
```

This produces separate `thread/start` and `thread/resume` model overrides for the
existing Codex App Server transport. It does not launch a runtime, read keys, edit
global configuration or prove live compatibility. Preserve the same connection
fingerprint on resume; no silent provider fallback. A fixed requested alias does
not prove the server disabled its own fallback/routing.

Workkeel 2.0.0 removed the workflow runner (`workkeel workflow`). Run the work
in your coding agent and record it with the task lifecycle. Live LiteLLM behavior remains unverified until a real service and explicit test
authority are supplied. Runtime completion never equals task acceptance.

## Rolling back

Do not remove the new lock to roll back a populated project. Preserve versioned
records and revert code through normal review. Locks coordinate this checkout,
not all machines; cross-machine reconciliation is a separate workflow.
