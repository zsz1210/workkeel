# Architecture

## Core and optional parts

Use repository files to store task contracts, evidence and policy, and the CLI
to record claims, handoffs, review and acceptance. These make up the core.
Your existing coding tool executes the work and enforces its permissions.
You need no server or model call for core task coordination.

![Workkeel core: repository files and CLI, beside your coding tool. Dashed optional boxes: weekly report and native dispatch.](../assets/workkeel-core-optional.svg)

The dashed boxes show optional additions. Workkeel 3.0.0 removes native dispatch. For a weekly read-only view
with no model/API spend, use the
[weekly report](../operations/team-adoption-and-risk.md#review-scores-optional) through
`workkeel stats --report --cutoff <ISO-time> --timezone <IANA-zone>`.

## Workkeel execution and authority boundaries

Native Workkeel coordinates approved tasks in the repository. A
`workkeel.lock` pins the CLI and explicit Agent/Principal approval policy. Each
`.ai-org/work-items/` record keeps an immutable contract, current claim, exact
candidate, evidence digests, review, closeout and failed-attempt history.

Framework development uses native Workkeel in a
[separate private workspace](../operations/framework-development.md). Contributors
follow this source checkout's [AGENTS.md](../../AGENTS.md) and the private
workspace's generated `WORKKEEL.md`. Actual maintainer task state and evidence
must remain outside the public checkout, including Git-ignored files.
Use the [native quickstart](../getting-started/workkeel.md) for new projects and
the [daily-work guide](../operations/workkeel-daily-work.md) for task operations.

The host coding agent executes the work and enforces actual tool, filesystem,
network and data controls. Optional project Skills supply specific procedures;
they are not authority or a mandatory generic model-capability catalog. Model
transport is separate. Native coordination uses the existing coding agent.
Workkeel 2.0.0 removed the opt-in workflow runner.

A Skill cannot grant authority. Workkeel 3.0.0 removes goals, opt-in autonomy,
the Workkeel Loop and the Codex host runtime, which continued approved work
from inside Workkeel; see
[ADR-0085](../adr/0085-native-workspace-bounded-autonomy-and-skill-learning.md),
which 3.0.0 supersedes.

| Boundary | Authoritative source | Enforcement |
| --- | --- | --- |
| Task approval and acceptance | Immutable task contract; canonical task operations | Claim, scope, dependency, evidence and distinct-review guards |
| Model selection | Approved node/rule/default policy; runtime catalog | Connection pinning, reported-model continuity and refusal of silent rerouting |
| Files, tools and networking | Actual qualified coding host | The coding host's own permission controls; Workkeel launches no host process |
| Project context | Native instructions and selected Skill sources | Bounded selection, full reading and separate output review; prompts are not a sandbox |

Recovery state is local and excluded from Git. It can include task outputs; retain
it securely. A completed runtime operation is not a task review. A digest detects
changed records, not malicious host behavior or authenticated human intent.
