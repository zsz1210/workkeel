# Testing strategy

Workkeel separates the bounded remote repository gate from complete local
verification. This source repository uses the native task lifecycle: claim,
exact-candidate handoff, different-Agent review, and authorized Principal
acceptance. The native lifecycle and actual verification evidence live
in a [separate private development workspace](../operations/framework-development.md).
A public source checkout has no maintainer task history or raw development output.

The CLI is the Go `workkeel` command in `cmd/workkeel`. Use the Go version that
`go.mod` names. `go test ./...` runs the product tests, the contract golden files
that record the CLI's expected answers, and the documentation checks: local
Markdown link targets, the `workkeel ...` examples in fenced code blocks of
`README*.md` and `docs/**/*.md` (parsed with the CLI parser, so examples must use
the plain `workkeel` command), and the documentation language policy. The suite
is offline: it tests code, contracts and simulated providers, not paid model calls.

## Local development

Run these checks while editing and on every candidate:

```bash
go vet ./...
go test ./...
```

Run a focused package or test for the area being changed, for example:

```bash
go test ./internal/native/
go test ./internal/native/ -run TestRiskGlob
```

`go test ./cmd/workkeel/` takes about a minute. Before proposing a behavioral
change, also run the race detector and the linter (golangci-lint v2.15.0, which
must report no issues):

```bash
go test -race ./...
golangci-lint run ./...
```

Prose-only changes require `go vet ./...`, `go test ./...` and appropriate rendered
review. Changes to Agent instructions, Skills, executable examples, manifests,
schemas or behavioral contracts are not prose-only. Canonical task-state changes
in the separate private workspace also require native Doctor with the `workkeel`
command at the version that project's `workkeel.lock` pins. Do not classify a
mixed change by its smallest component.

Run the complete set once on the final behavioral candidate, not after every
intermediate edit. Further code, fixture, dependency or contract changes invalidate
that result. Later evidence/prose-only updates require their applicable checks and
an explicit link to the tested code revision; they do not turn an untested code
revision into a tested one.

The repository checks run as separate commands:

```bash
go run ./internal/repocheck/cmd/repocheck publication
go run ./internal/repocheck/cmd/repocheck publication --history
go run ./internal/repocheck/cmd/repocheck source-checkout
```

See the [publication boundary guide](../operations/publication-boundary.md) for
what they check.

## Browser evidence

PNG integrity checks for screenshot evidence are covered by the Go tests in
`internal/native/`. Workkeel 3.0.0 removes the goal runtime and its stock browser
verification, so no real-browser case runs here.

## Continuous integration

Ordinary GitHub Actions is a remote consistency check, not Workkeel's complete
test environment. CI runs only Go checks: every pull request and every push to
`main` or a `workkeel/*` branch runs the Go vet, test, race and lint checks and the
repository publication and source-checkout checks on a clean checkout, then
runs the source-checkout check again so a test cannot leave private state
behind. It uses
immutable Action revisions and read-only repository permission, and cancels an
older in-progress run when the same pull request receives a newer commit.

A green ordinary CI badge is only the remote repository gate: it does not prove
browser behavior, independent review, or release readiness.

Complete candidate evidence stays private and revision-specific:

- run the complete local checks before proposing a behavioral candidate;
- record the exact tested revision and preserve the native task's independent review and authorized acceptance gates. Tests do not accept a task or authorize publication.

## Release and live validation

Workkeel 3.0.0 was released on 2026-12-03 as source, with the tag `v3.0.0` and
a GitHub Release. The release has no prebuilt binaries. Its packaging drafts
(GoReleaser archives and a Homebrew formula, see
[release packaging](../operations/release-packaging.md)) have not run, and no
3.0 package is on Homebrew or npm. The earlier Workkeel 2.1.0 npm package is the
Node.js CLI of the 2.x line and requires Node.js 24.15 or later.

Release candidates should also verify clean-source recovery and pin every result
to the exact candidate revision.

Live provider checks, multi-machine collaboration, external tracker writes, long-duration soak tests, and destructive recovery exercises are separate authorized validation activities. They are not silently triggered by a pull request. Keep their evidence in private, access-controlled task state; public source tests do not stand in for those results.

## Adding or changing tests

Prefer the smallest layer that proves the risk:

1. Pure validation or contract tests for deterministic rules.
2. In-process integration tests for package cooperation.
3. A small number of subprocess CLI tests for command boundaries, atomic writes, and rollback.
4. Semantic real-browser tests for human-interface layout, navigation, accessibility interaction, and runtime failures that a DOM-string contract cannot prove.
5. Explicit live validation only when a fixture cannot prove the behavior.

Do not remove a safety assertion merely to shorten CI. When subprocess setup dominates runtime, keep the assertion and move shared behavior to a faster harness while retaining representative end-to-end coverage.

Test cleanup by injecting startup/runtime failures, not by searching source code for a cleanup block. Avoid locking harmless copy or timeout values in tests; preserve real authority and resource boundaries.

For timing comparisons, use the same toolchain, candidate, and command, and separate local from hosted results. Go runs test packages in parallel, so summed test durations are not wall-clock time. A reduced subprocess count is structural evidence; a single elapsed-time sample is diagnostic, not a promised speedup on every machine.
