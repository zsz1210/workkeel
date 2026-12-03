# Workkeel documentation

Start with [your first task](getting-started/first-task.md), then the
[quick start](getting-started/workkeel.md) reference. Workkeel keeps approved
tasks, execution and review evidence together in your repository. For framework
development, keep actual task state and evidence
in a [separate private workspace](operations/framework-development.md), outside
this public source checkout even when Git would ignore those files. Installing
Workkeel in your own project is a separate use case.

## Current Workkeel guides

| Goal | Read |
| --- | --- |
| Understand the framework and its concepts | [README](../README.md), [terminology](concepts/terminology.md), [architecture](concepts/architecture.md) |
| Check what is stable, best effort or experimental in 3.x | [Compatibility guarantees](concepts/compatibility.md) |
| Walk through one task with two Agents, including a refused close | [Your first task](getting-started/first-task.md) |
| Initialize, claim, hand off and accept a task | [Quick start](getting-started/workkeel.md), [task contract](concepts/task-contract.md) |
| Know what each kind of evidence proves and when it is checked | [Evidence guarantees](concepts/evidence-guarantees.md) |
| Choose risk tiers, review requirements and a custom policy | [Adoption and risk tiers](operations/team-adoption-and-risk.md) |
| Prepare a daily brief, preserve approved requirements and resume a handoff | [Daily work](operations/workkeel-daily-work.md) |
| Check agreed requirements and visual evidence before declaring completion | [Completion evidence](operations/workkeel-evidence.md) |
| Run independent QA and focus a review | [Review assessment](operations/workkeel-review-assessment.md) |
| Connect Codex/Claude instructions and check Skill use | [Project context](extensions/workkeel-context.md) |
| Inspect measurements and qualification limits | [Measurement definitions](operations/workkeel-usage.md#task-execution-measurements), [testing policy](getting-started/testing.md) |
| Review dependencies and licenses | [Third-party notices](../THIRD_PARTY_NOTICES.md) |
| Develop and test the framework | [Private development workspace](operations/framework-development.md), [testing](getting-started/testing.md), [contributing](../CONTRIBUTING.md) |
| Keep source and task state separate | [Publication boundary](operations/publication-boundary.md), [public source decision](adr/0083-public-source-private-state.md), [foundations](adr/0091-foundations.md) |
| Package Workkeel 3.0 archives or a Homebrew formula (unused drafts) | [Release packaging](operations/release-packaging.md) |
| Deprecate the Workkeel 2.x npm package (draft notice) | [npm 2.x deprecation](operations/npm-2x-deprecation.md) |
| Maintain the public GitHub repository | [Repository settings](operations/publication-boundary.md#public-repository-settings), [security reporting](../SECURITY.md) |

## Earlier versions

These pages describe releases before 3.0.0. They are not current guides.

| Topic | Read |
| --- | --- |
| What the 0.1.0-beta.1 prerelease contained | [Beta.1 release notes](../CHANGELOG.md#010-beta1) |
| Publishing a Workkeel 2.x npm release | [npm release operations](operations/npm-release.md) |
| A 2.x review recovery chain left in a project | [Interrupted review recovery](operations/workkeel-review-assessment.md#interrupted-review-recovery-moved-out-of-the-core) |

## Removed subsystems

Workkeel 2.0.0 removed the monitor, workspace, workflow and headroom subsystems.
Workkeel 3.0.0 removes the remaining optional subsystems: learning,
skill-lifecycle, the loop comparison validators, model policy, retention, native
dispatch, host usage collection, review recovery, goals, autonomy, the Workkeel
Loop and the Codex host runtime; see the [changelog](../CHANGELOG.md). Use
Workkeel 2.1.0 for them. Workkeel 3.0.0 never changes or deletes the records
they left in a project.

## Decision records

[Architecture decision records](adr/README.md) keep their original wording and
revision-specific claims; they do not qualify new behavior. Start with
[ADR-0091](adr/0091-foundations.md), which carries forward the principles of the
removed Temple-era records ADR-0001 to ADR-0070. Actual validation, planning,
research and pilot records remain private.
