# npm release operations

Disabled. This guide covered the npm release of the Workkeel 2.x Node.js CLI
(`@zsz1210/workkeel`). Workkeel 3.0 has no Node code and is not published to
npm; `.github/workflows/publish-npm.yml` is kept only as a disabled stub. The
full 2.x procedure, with its workflow, `scripts/*.mjs` helpers and Node checks,
is in Git history and in the 2.x source, such as the `v2.1.0` tag.

For Workkeel 3.0, see [release packaging](release-packaging.md); for the planned
deprecation of the 2.x npm package, see [npm 2.x deprecation](npm-2x-deprecation.md).
These rules still apply to any package release: publishing is a separate,
explicitly authorized maintainer decision; merging, tests or a green workflow
never publish by themselves; no write token replaces a verified trust
relationship; and the [public source/private-state decision](../adr/0083-public-source-private-state.md)
requires an outgoing-history audit before public publication.
