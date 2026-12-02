# Contributing

Workkeel welcomes focused bug reports, documentation fixes, tests, and code
proposals. Open an issue before a large feature or a change to task authority,
file ownership, security, public APIs, or external integrations. Use synthetic
examples. Report vulnerabilities through [SECURITY.md](SECURITY.md).

## Developing Workkeel

This repository holds framework source, public documentation, generic templates
and reproducible tests. Read [AGENTS.md](AGENTS.md) and
the [framework development guide](docs/operations/framework-development.md)
before governed work. Create real tasks only in a separate private workspace
outside the public source checkout, and back that workspace up independently.
Do not put tasks, plans, approvals, conversations, experiment results, raw test
output or review evidence in the public checkout, even under ignored paths.
The same rule covers Git history, public issues, PR attachments and release assets.

Public issues and PRs are for product-facing reports and source proposals with
synthetic reproductions. Publish reusable code, generic templates, reproducible
tests and documentation of the resulting behavior; retain the development
process and acceptance records privately, linked to the exact source revision.
See the [separation decision](docs/adr/0083-public-source-private-state.md).

## Pull requests

For a pull request:

1. Create a focused branch and state the user problem and proposed behavior.
2. Keep framework files generic. Preserve managed, project-owned, and generated
   file boundaries; add a decision record when changing a durable contract.
3. In the private workspace, add meaningful behavioral tests where needed. Use
   the Go version that `go.mod` names and follow the
   [testing guide](docs/getting-started/testing.md): `go vet ./...` and
   `go test ./...` for prose-only edits, plus `go test -race ./...` and
   golangci-lint v2.15.0 for behavioral candidates.
4. Describe the exact candidate tested, what the checks prove, and any
   unverified behavior. Have a different registered Agent review it before
   task acceptance. A passing test or PR check does not itself accept a task.
5. Promote only reviewed source commits to the clean public checkout. Never copy
   the private workspace wholesale. Install its local pre-push hook with
   `git config --local core.hooksPath .githooks`. The hook allows pushes only to
   `workkeel/*` branches. Before any public push:
   - Run `go run ./internal/repocheck/cmd/repocheck source-checkout`.
   - Review additions to `public-files.json`.
   - Run `go run ./internal/repocheck/cmd/repocheck publication` and
     `go run ./internal/repocheck/cmd/repocheck publication --history`.

   Follow the [publication boundary guide](docs/operations/publication-boundary.md).
   Publication and package release require separate maintainer authorization.

Include a concise, non-sensitive verification summary in a PR: candidate revision,
commands, results and material limits. Keep raw output and private review records
outside the public repository. The [repository settings guide](docs/operations/publication-boundary.md#public-repository-settings)
describes the public contribution and security surfaces.

The English README is the canonical public entry point. Keep
[Japanese](README.ja.md) and [Traditional Chinese](README.zh-TW.md) aligned
when changing its capabilities or commands; see
[ADR-0091](docs/adr/0091-foundations.md#2-documentation-language-from-adr-0012).
Projects pinned to an earlier CLI keep using that version; 0.2 has no migration
path from the removed legacy mode.
