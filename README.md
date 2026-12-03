# Workkeel

A framework for coordinating coding-agent tasks through repository files.

Keep approved scope, handoffs and review evidence beside your code, tied to Git commits.
Use your existing coding tool; the core needs only repository files and a CLI.

English · [繁體中文](README.zh-TW.md) · [日本語](README.ja.md)

[![CI](https://github.com/zsz1210/workkeel/actions/workflows/ci.yml/badge.svg)](https://github.com/zsz1210/workkeel/actions/workflows/ci.yml)

Workkeel 3.0.0 (Go) · released 2026-12-03, tag [v3.0.0](https://github.com/zsz1210/workkeel/releases/tag/v3.0.0) · [MIT](LICENSE)

The [compatibility guarantees](docs/concepts/compatibility.md) list what is stable, best effort or experimental.

## Why Workkeel

- **Resume across tools:** keep task scope, decisions and partial results when a conversation ends or you switch coding tools.
- **Review the exact change:** a different Agent checks the delivered commit before an approver accepts it.
- **Match review to risk:** agree on a risk tier before starting; policy and changed files can raise it. Limit the number of reworks.
- **Keep the core small:** run task coordination without a server, model call or global model setting.

## Why not

Workkeel is not a sandbox or an agent runtime, and it does not deploy your work.
Your coding tool enforces permissions and executes changes. Compared with a tracker,
Workkeel binds task authority and evidence to commits; compared with an agent framework,
it leaves the coding loop to your tool.

## How a task flows

<picture>
  <source media="(max-width: 640px)" srcset="docs/assets/workkeel-workflow-mobile.svg">
  <img src="docs/assets/workkeel-workflow.svg" alt="Agree scope and risk, build with your coding tool, review the exact commit with a different Agent, accept, then done. A failed review stays in test until the approver runs task rework to return it to intake under the same contract; low allows 2 reworks, others 3, then stop and ask a person.">
</picture>

1. Agree scope, permissions, acceptance criteria and risk tier.
2. Claim the task and build with your coding tool.
3. Hand off a commit for another Agent to review.

If you committed work before you claimed the task, see
[Claim work that started before the task](docs/getting-started/workkeel.md#claim-work-that-started-before-the-task).

After a failed review, the task stays in `test` until the approver runs `task rework`.
This preserves the failed attempt and returns the task to `intake` under the same
contract. The builder claims it again and delivers a new commit. Stop and ask a
person after two reworks for `low` or three for other tiers.

After a passing review, a registered Agent whose Principal accepts the work closes
the exact candidate. That Principal must be a registered approver. For `high` and
`critical`, the Agent must belong to the task's approving Principal, after review by
a different model family and the required cross-review.

## Flow preview

This preview shows the commands of one task; [Your first task](docs/getting-started/first-task.md)
walks through it in full. Install the CLI below and run it in a Git project with a
baseline commit. The output includes selected JSON fields. The policy file from
[step 3 of the first task](docs/getting-started/first-task.md#3-register-the-identities-you)
registers `builder`, `reviewer` and `approver` under one `owner`; plain `init .`
registers only `builder` and `reviewer`. The owner approves the task and
acceptance, the two Agents do their own work, and `approver` records the owner's decision.

```text
$ workkeel init . --policy task-policy.json
{"initialized":true,"mode":"task-first"}
# Ignore .workkeel/ and commit the generated setup files before claiming work.
$ workkeel task new --goal "Clarify the guide" --acceptance "The guide names its audience" --write docs --risk low --actor builder
{"id":"WK-0001","state":"intake"}
$ workkeel task claim --id WK-0001 --actor builder
{"id":"WK-0001","state":"build"}
# builder edits the guide, checks it and commits the change.
$ workkeel task handoff --id WK-0001 --actor builder --summary "Guide updated"
{"id":"WK-0001","state":"test"}
# reviewer checks the exact delivered commit against the criterion.
$ workkeel task review --id WK-0001 --actor reviewer --judgment pass --summary "Meets the criterion"
{"id":"WK-0001","state":"release_gate"}
# owner accepts; approver records it under the approving Principal.
$ workkeel task close --id WK-0001 --actor approver --summary "Owner accepts" --rollback "Revert the guide commit"
{"id":"WK-0001","state":"done","external_release":"not-performed"}
```

`external_release` is a field of the task closeout. `not-performed` records
that this preview task shipped nothing outside the repository; it says nothing about
the Workkeel 3.0.0 release.

This `low` example needs no evidence files; other tiers add requirements below.
The CLI records the lifecycle; your Agents do the editing and review.
Commit the `.ai-org/` task records too, with your work or after closing the task.

## Quick start

Workkeel 3.0.0 is a single Go command, `workkeel`. You need Git, a coding tool
and the Go version that `go.mod` names. There is no release archive, Homebrew
formula or npm package for 3.0, so build it from a source checkout:

```sh
git clone https://github.com/zsz1210/workkeel.git
cd workkeel
go build -o workkeel ./cmd/workkeel
./workkeel version    # prints 3.0.0
```

Put the built `workkeel` binary on your `PATH`, or run `go run ./cmd/workkeel`
from the clone in place of `workkeel`.

Your repository needs a baseline commit before task work starts. In a new
repository, review the files to include, then run `git add -A && git commit -m baseline`.

Switch to your own project's Git repository and run `workkeel start .` for a
read-only setup preview. After `init`, run `workkeel start .` again for the optional
[instructions bridge](docs/extensions/workkeel-context.md#connect-native-instructions) suggestion.
The [quick start guide](docs/getting-started/workkeel.md) covers initialization,
policies, evidence and rollback. To develop Workkeel itself, follow
[Contributing](CONTRIBUTING.md).

New to Workkeel? [Your first task](docs/getting-started/first-task.md) takes two
Agents through one task in a practice repository, including a close that
Workkeel refuses and how to recover. [Evidence guarantees](docs/concepts/evidence-guarantees.md)
explains what each kind of task evidence proves.

Workkeel needs two Agent identities, one to build and one to review. With only
one coding tool, two separate sessions can handle `low` and `standard` work; see
[With only one coding tool](docs/getting-started/first-task.md#with-only-one-coding-tool).

## Risk tiers

| Tier | Typical use | Before close | Rework cap |
| --- | --- | --- | --- |
| `low` | Documentation and wording | Different Agent review; evidence files optional | 2 |
| `standard` | Ordinary features and fixes | Handoff evidence and different Agent review | 3 |
| `high` | Authentication, migrations, sensitive data | Different model family, reviewer's own report and cross-review; no open issues; approving Principal closes | 3 |
| `critical` | Deployment, CI, production configuration | Everything in `high`, plus handoff rollback plan and committed approval record | 3 |

At the cap, stop and ask a person to re-scope, approve a new task or cancel.
The [QA procedure](docs/operations/workkeel-review-assessment.md#independent-qa-and-release-gate)
defines Must fix (blocks) and Consider / Note / Dismiss (recorded), and requires
independent Codex/Claude cross-review for `high` and `critical`; the CLI checks
registered model families, but that check does not prove cross-review happened.

## Upgrade from earlier versions

Workkeel 3.0.0 runs in a project that Workkeel 2.x set up. A project pinned to
2.x in `workkeel.lock` stays compatible: commands run without a version warning,
and Workkeel leaves the pin alone. To move the pin to 3.0.0, run
`workkeel upgrade --actor <agent-id>`. Pass the ID of a registered Agent that
belongs to an approving Principal, not the Principal's own ID. The upgrade does
not convert task records.

Workkeel 3.0.0 removes the commands `learning`, `skill-lifecycle`,
`model-policy`, `retention`, `dispatch`, `usage`, `goal` and `autonomy`, along
with review recovery and the Workkeel Loop. A removed command stops with a
`command-removed` error, writes nothing and exits with status 1. Their stored
records stay on disk. If you need them, use Workkeel 2.1.0, the earlier Node.js
CLI on npm (`@zsz1210/workkeel`), which needs Node.js 24.15+.

`init` no longer writes the `workkeelw.mjs` launcher; run the `workkeel` binary
directly. `upgrade` leaves a launcher from 2.x in place and warns
`stale-launcher`, and you may delete that file. `WORKKEEL_NODE` and
`WORKKEEL_NODE_ENTRY` no longer have any effect. See the
[3.0.0 changelog](CHANGELOG.md#300).

Workkeel 2.0.0 had already removed `monitor`, `workspace`, `workflow` and
`headroom`. A project still pinned to 1.x follows the upgrade path in the
[2.0.0 changelog](CHANGELOG.md#200).

## Optional extras

- **[Task metrics](docs/operations/workkeel-usage.md):** `workkeel task metrics` reads recorded tokens and time. It also reads host usage records that a Workkeel 2.x project already wrote; Workkeel 3 collects no new ones.
- **[Weekly report](docs/operations/team-adoption-and-risk.md#review-scores-optional):** `workkeel stats --report --cutoff <ISO-time> --timezone <IANA-zone>` produces a weekly read-only report with zero model/API spend. Repeat `--project` to cover several projects. It does not read 0.1.0-beta.1 projects; use Workkeel 2.x for those.

Find these and other optional parts in the [documentation index](docs/README.md).

## Limits

- Recovery from every interruption and fresh-machine installation are not fully qualified.
- Principals and Agents are attributed names, not authenticated accounts. Workkeel cannot prove two Principals are two people or which model ran.
- Local locks do not coordinate multiple machines. Native host usage data exists only where a Workkeel 2.x project recorded it.
- Evidence checks bind files to commits and digests; they do not check that a report is true. Some evidence is recorded only by path; see [Evidence guarantees](docs/concepts/evidence-guarantees.md).

## Docs and contributing

[Documentation](docs/README.md) · [First task](docs/getting-started/first-task.md) · [Evidence guarantees](docs/concepts/evidence-guarantees.md) · [Architecture](docs/concepts/architecture.md) · [Testing](docs/getting-started/testing.md) · [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md) · [MIT](LICENSE) · [Third-party notices](THIRD_PARTY_NOTICES.md)
