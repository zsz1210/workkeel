# Release packaging for Workkeel 3

Workkeel 3.0.0 is the Go `workkeel` command. The tag `v3.0.0` and its GitHub
Release were published on 2026-12-03. The Release has no attached archives or
binaries. No Homebrew tap and no npm version for 3.0 exist.

This page describes the packaging drafts in this repository and what a
maintainer would still have to decide and do before publishing packages. Nothing
here runs on its own: no workflow builds or publishes these packages, and none
of them has been used for 3.0.0.

Install by building the command from a reviewed source checkout with the Go
version that `go.mod` names: `go build -o workkeel ./cmd/workkeel`.

## What is drafted

| File | Purpose | State |
| --- | --- | --- |
| `.goreleaser.yml` | Builds `workkeel` for macOS, Linux and Windows on amd64 and arm64, packs `.tar.gz` archives (`.zip` for Windows) with `LICENSE`, `README.md`, `CHANGELOG.md` and `THIRD_PARTY_NOTICES.md`, and writes `checksums.txt` (SHA-256) | Draft. `release.disable` is `true`, so it creates no GitHub Release and uploads nothing. It has no Homebrew, package-manager, registry or announcement section. No workflow runs it. |
| `packaging/homebrew/workkeel.rb` | Homebrew formula that builds `workkeel` from the `v3.0.0` source archive with Go | Draft. It is in no tap. Its `sha256` is still a placeholder of zeros, so an install fails until a maintainer sets the real digest. Do not install from it. |
| [npm 2.x deprecation](npm-2x-deprecation.md) | The message and steps to deprecate the Workkeel 2.x npm package | Draft text only. No npm command has run. |

Workkeel 3.0 is not published to npm. The npm release workflow
`.github/workflows/publish-npm.yml` belongs to the 2.x Node.js CLI; it stays
disabled (`workflow_dispatch` only and `if: false`). The
[npm release operations](npm-release.md) guide is historical.

## Version

The version that `workkeel version` prints is the constant `Version` in
`internal/cli` (`3.0.0`). It must equal `TemplateVersion` in `internal/native`,
the version that `workkeel init` and `workkeel upgrade` write into
`workkeel.lock`; `go test ./...` checks that, and that `CHANGELOG.md` lists the
same version first. The GoReleaser build does not override the version with
linker flags, so a release tag must be `v` followed by that version, for example
`v3.0.0`.

## Try the build locally

With GoReleaser v2.8 or newer installed (the configuration uses `archives.ids`
and `formats`), a snapshot build writes archives and checksums to
`dist/` (ignored by Git) and publishes nothing:

```sh
goreleaser check
goreleaser release --snapshot --clean
```

`goreleaser check` validates the configuration. The snapshot build needs no tag
and no token. The same configuration with a tag still publishes nothing while
`release.disable` is `true`.

## Before publishing packages

The `v3.0.0` tag and GitHub Release already exist. Publishing archives or a
formula is a separate maintainer decision; none of these steps is part of
ordinary development. At least:

1. Run the full local checks on the exact tagged commit (`go vet ./...`,
   `go test ./...`, `go test -race ./...`, the linter and the `repocheck`
   publication and source-checkout checks).
2. Decide how archives are published: either change `release` in
   `.goreleaser.yml` and add a reviewed workflow, or build locally and attach
   the archives to the existing GitHub Release by hand. Any workflow must stay
   unable to publish without an explicit maintainer action.
3. Verify the archives against `checksums.txt` and run each binary's
   `workkeel version`.
4. Decide where the Homebrew formula lives (a tap repository or
   homebrew-core), set its `sha256` to the digest of the `v3.0.0` source
   archive, and run `brew audit --strict` and `brew test`.
5. The [npm 2.x deprecation](npm-2x-deprecation.md) notice does not wait for
   packages. Before publishing it, decide which verified install path it names:
   building from the `v3.0.0` source, or a package from steps 2 to 4.
6. Update the READMEs, the [quick start](../getting-started/workkeel.md) and
   [testing](../getting-started/testing.md) where they say there is no prebuilt
   binary or Homebrew formula.
