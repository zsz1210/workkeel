---
name: workkeel-work
description: Coordinate an approved native Workkeel task through claim, exact-candidate handoff, independent review and acceptance. Use for authorized native task lifecycle work; not status-only questions, implementation by a dispatched executor, legacy tasks or initialization.
---
# Native Workkeel delivery

Read the project's WORKKEEL.md and the approved native task contract. This Skill
does not grant authority or launch models. Dependencies: Git and the `workkeel`
command (Workkeel 3, the Go CLI; it also runs projects pinned to 2.x). Projects
still on the Workkeel 2.x Node.js CLI may use their workkeelw.mjs launcher. If an entrypoint or approval is missing,
report it; do not install packages or substitute the retired workflow.

For read-only status requests, read status or task summary and stop. A dispatched
executor reports its changes to the coordinator and never repeats lifecycle writes.

For authorized direct coordination:
1. Read the current task version and authority. Claim with the current Git base.
2. Implement only the approved scope. Preserve immutable task contracts and evidence.
3. Commit the candidate, run the applicable checks on that exact revision, and record
   checks actually completed, applied Skills and unresolved limitations.
4. Before handoff, compare every approved criterion and supporting design requirement
   with exact candidate evidence. Record failed, partial and uncovered requirements;
   repair within authorized scope and repeat the affected checks. Green tests do not
   establish semantic completeness. For UI, inspect executable required states,
   hierarchy and interactions, and retain visual review/repair evidence. The pinned CLI
   provides `task evidence-check . --id TASK --request completion-evidence.json`:
   a read-only check of exact criteria, candidate, artifact digests, repeated visual
   reviews and unresolved findings. It does not judge usability or accept work.
   See the framework's published completion evidence guide for the report format;
   do not assume framework source scripts or documentation exist in consumer projects.
5. Handoff once with the returned claim ID, candidate and complete scope evidence.
6. A different registered Agent performs and records its own whole-scope review,
   including required UI states and visuals where applicable. Never adopt
   that identity or infer review from tests. A failed review retains its evidence.
7. Only the authorized approver accepts a passing candidate. Merge and publication
   need their own authority. Run native Doctor after lifecycle changes.

Stages are intake -> build -> test -> release_gate -> done. Use explicit rework or
cancel operations; do not manually edit canonical records. Read the shipped native
daily-work and getting-started guides for request fields rather than guessing flags.
Stop at the authorized boundary and report exact candidate, evidence and next step.

Provenance: original instructions for Workkeel's native CLI.
