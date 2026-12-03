# Workkeel

A framework for coordinating coding-agent tasks through repository files.

Keep approved scope, handoffs and review evidence beside your code, tied to Git commits.
Use your existing coding tool; the core needs only repository files and a CLI.

English · [繁體中文](README.zh-TW.md) · [日本語](README.ja.md)

[![CI](https://github.com/zsz1210/workkeel/actions/workflows/ci.yml/badge.svg)](https://github.com/zsz1210/workkeel/actions/workflows/ci.yml)

Workkeel 3.0.0 (Go) · released 2026-12-03, tag [v3.0.0](https://github.com/zsz1210/workkeel/releases/tag/v3.0.0) · Earlier release: [npm](https://www.npmjs.com/package/@zsz1210/workkeel) 2.1.0 (Node.js CLI) · [MIT](LICENSE)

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

## 30-second demo

Install the CLI below, then run the demo in a Git project with a baseline commit.
The output includes selected JSON fields. `init` registers `builder` and `reviewer`
under one `owner`. Their model families default to `claude` and `codex`; override
them with `--builder <family>` and `--reviewer <family>`.
The owner approves the task and acceptance, and the two Agents do their own work.

```text
$ workkeel init .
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
# owner accepts; builder is a registered Agent under that approving Principal.
$ workkeel task close --id WK-0001 --actor builder --summary "Owner accepts" --rollback "Revert the guide commit"
{"id":"WK-0001","state":"done","external_release":"not-performed"}
```

This `low` example needs no evidence files; other tiers add requirements below.
The CLI records the lifecycle; your Agents do the editing and review, not the CLI.
Commit the `.ai-org/` task records too, with your work or after closing the task.

## Quick start

You need Git and a coding tool. Workkeel 3.0.0 is a single Go command,
`workkeel`, released 2026-12-03 with tag `v3.0.0` and a
[GitHub Release](https://github.com/zsz1210/workkeel/releases/tag/v3.0.0).
There is no release archive, Homebrew formula or npm package for 3.0.
Build it from a source checkout with the Go version that `go.mod` names:

```sh
git clone https://github.com/zsz1210/workkeel.git
cd workkeel
go build -o workkeel ./cmd/workkeel
./workkeel version    # prints 3.0.0
```

Put the built `workkeel` binary on your `PATH`, or run `go run ./cmd/workkeel`
from the clone in place of `workkeel`. There is still no release archive
or Homebrew formula for 3.0; the packaging is drafted, see
[release packaging](docs/operations/release-packaging.md).

Workkeel 2.1.0 on npm (`@zsz1210/workkeel`) is the earlier Node.js CLI of the
2.x line and needs Node.js 24.15+. It is not the current CLI. Workkeel 3.0.0 runs
in projects that 2.x set up, see [Upgrade from 2.x](#upgrade-from-2x).

Your repository needs a baseline commit before task work starts. In a new
repository, review the files to include, then run `git add -A && git commit -m baseline`.

Switch to your own project's Git repository and run `workkeel start .` for a
read-only setup preview. After `init`, run `workkeel start .` again for the optional
[instructions bridge](docs/extensions/workkeel-context.md#connect-native-instructions) suggestion.
Follow the [quick start guide](docs/getting-started/workkeel.md)
for initialization, policies, evidence and rollback. To develop Workkeel itself,
follow [Contributing](CONTRIBUTING.md).
Workkeel 3 writes no project launcher; run `workkeel` directly. For the
`workkeelw.mjs` launcher that Workkeel 2.x wrote, see
[How the project launcher finds the CLI](docs/getting-started/workkeel.md#how-the-project-launcher-finds-the-cli).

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

## Upgrade from 2.x

Workkeel 3.0.0 works in a project that Workkeel 2.x set up. A project pinned to
2.x in `workkeel.lock` stays compatible: commands run without a version warning,
and Workkeel does not change the pin. To move the pin to 3.0.0, an approving
Principal runs `workkeel upgrade --actor <id>`; it does not convert task records.

Workkeel 3.0.0 removes the optional subsystems learning, skill-lifecycle, model
policy, retention, native dispatch, host usage collection, review recovery,
goals, autonomy and the Workkeel Loop. Their commands print a `command-removed`
error and exit with status 1; their records stay on disk, unchanged. Use
Workkeel 2.1.0 for them. Workkeel 3 does not use the `workkeelw.mjs` launcher;
you may delete it. See the [changelog](CHANGELOG.md#300).

## Upgrade from 1.x

Workkeel 2.0.0 removes four optional commands:

| Removed command | Use instead |
| --- | --- |
| `workkeel monitor` | `workkeel status` and `workkeel task show\|summary\|metrics` |
| `workkeel workspace` | `workkeel status` in each project |
| `workkeel workflow` | Your agent host, recorded with `workkeel task claim\|handoff\|review\|close` |
| `workkeel headroom` | Read the tool output directly |

A removed command prints a `command-removed` error with the replacement and exits
with status 1. It does not read or change project files. Existing records stay on
disk.

A project pinned to 1.x stops write commands under the 2.0.0 CLI. Read commands
still run with a warning. To move the pin, run `workkeel upgrade --actor <id>` with
the 2.0.0 CLI in each project. An approving Principal runs it. See the
[changelog](CHANGELOG.md#200).

## Optional extras

- **[Task metrics](docs/operations/workkeel-usage.md):** `workkeel task metrics` reads recorded tokens and time, including host usage a Workkeel 2.x project recorded.
- **[Weekly report](docs/operations/team-adoption-and-risk.md#review-scores-optional):** `workkeel stats --report --cutoff <ISO-time> --timezone <IANA-zone>` produces a weekly read-only report with zero model/API spend. Repeat `--project` to report on several projects at once. It does not read 0.1.0-beta.1 projects; use Workkeel 2.x for those.

Find these and other optional parts in the [documentation index](docs/README.md).

## Limits

- Recovery from every interruption and fresh-machine installation are not fully qualified.
- Principals and Agents are attributed names, not authenticated accounts. Workkeel cannot prove two Principals are two people or which model ran.
- Local locks do not coordinate multiple machines. Native host usage data exists only where Workkeel 2.x recorded it.

## Docs and contributing

[Documentation](docs/README.md) · [Architecture](docs/concepts/architecture.md) · [Testing](docs/getting-started/testing.md) · [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md) · [MIT](LICENSE) · [Third-party notices](THIRD_PARTY_NOTICES.md)
