# Workkeel compatibility guarantees

This page describes Workkeel 3.0.0, the Go CLI. Workkeel 3.0.0 is a major
release; the [changelog](../../CHANGELOG.md#300) lists its breaking changes
against 2.x. The guarantees below hold within the 3.x line.

## Covered by SemVer

Breaking changes to the following require a new major release:

- Every core CLI command, flag and JSON output field listed in the core part of `workkeel help`.
- Task lifecycle states.
- Risk-tier and rework-cap rules.
- File formats of `workkeel.lock`, `WORKKEEL.md`, `workkeelw.mjs` and `.ai-org/` task records. A 2.x CLI reads all 2.x records. Version 2.0.0 keeps the 1.x record formats, so `workkeel upgrade` moves a 1.x pin without converting records. Workkeel 3 writes no `workkeelw.mjs`; its `upgrade` leaves a 2.x launcher unchanged and warns `stale-launcher`, and you may delete that file.
- `workkeel stats` and `--report` output schemas.
- In 2.x, `stats --report` reads 0.1.0-beta.1 task records for statistics only. Workkeel 3.0.0 refuses `stats --report` on a 0.1.0-beta.1 project and points to Workkeel 2.x. Other commands keep the version check.
- The Node.js 24.15+ requirement of the 2.x CLI. Workkeel 3 is a Go command and does not need Node.js.

## Pins from another version

A CLI works normally when it has the same major version as the pin in
`workkeel.lock` and is not older than the pin. A Workkeel 3.x CLI also works
normally with a 2.x pin: a project that Workkeel 2.x set up runs unchanged, and
its pin stays as it is until you run `workkeel upgrade`. With any other CLI (a
pin newer than the CLI, or another major version such as 1.x), read commands run
and print a warning on stderr, and commands that write stop. To move the pin,
run `workkeel upgrade --actor <id>` with the newer CLI. An approving Principal runs
it. It never downgrades the pin or converts task records.

## Optional parts, best effort

Optional parts have best-effort compatibility. Their JSON may gain fields in minor releases.
We announce breaking changes in the CHANGELOG first. Workkeel 3.0.0 removes native
dispatch and host usage collection; `task metrics` still reads the host usage
records a 2.x project kept, without changing them, and ignores a binding that
names a 2.x dispatch ticket.

Workkeel 3.0.0 also removes goals, autonomy, the Workkeel Loop and the Codex
host runtime. `workkeel goal` and `workkeel autonomy`, `serve` included, are
removed commands. While a 2.x Workkeel Loop ledger (`.ai-org/loop/run.json`)
exists, task create and every lifecycle action stop before any write; Workkeel
does not change or delete the ledger. Workkeel 3.0.0 never deletes or rewrites
data of these removed subsystems and ignores it: `stats --report` does not read
`.ai-org/goals/`, `task metrics` does not read 2.0 workflow execution journals
under `.ai-org/execution/`, and `task summary` does not recover a missing event
reason from saved requests (such an event shows `Not recorded: this event has
no summary in the task record`).

## Experimental, no guarantee

Review helpers may change or be removed in a minor release.

## Removed in 2.0.0

Workkeel 2.0.0 removes `workkeel monitor`, `workkeel workspace`, `workkeel workflow`
and `workkeel headroom`. Each removed command exits with status 1 and prints a
`command-removed` error that names the replacement. Execution policies no longer
need the `headroom` key. Existing policy files that contain
`headroom: { "mode": "off" | "lossless" }` stay valid. A missing key means `off`,
and `lossless` has no effect.

## Never guaranteed

Workkeel does not guarantee sandboxing, permission enforcement or model behavior;
the coding tool or host handles these. Workkeel does not guarantee recovery from
every interruption.
