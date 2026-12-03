# npm 2.x deprecation notice (draft)

This page is a draft. It holds the message and the steps for deprecating the
Workkeel 2.x npm package `@zsz1210/workkeel`. Workkeel 3.0.0 was released on
2026-12-03 (tag `v3.0.0` and a GitHub Release, source only). No npm command has
run: the package is not deprecated, no dist-tag has changed and no version has
been published or removed.

Workkeel 3 is the Go `workkeel` command. It is not published to npm. Workkeel
2.1.0 on npm is the earlier Node.js CLI of the 2.x line.

## When

Only after the maintainer decides which verified install path the notice
names: building from the `v3.0.0` source, or a package published later (see
[release packaging](release-packaging.md)). The notice must not point 2.x users
at a package that does not exist.

## Message

npm shows this message when someone installs a deprecated version. Replace
`<install path>` with the verified 3.0 install path (for example the GitHub
Release page, or a Homebrew command once a formula is published) before use.

```text
Workkeel 2.x (the Node.js CLI) is no longer developed. Workkeel 3 is a Go command and is not published to npm: install it from <install path>. Workkeel 3 runs projects pinned to 2.x unchanged. Commands removed in 3.0 still need 2.1.0; see https://github.com/zsz1210/workkeel/blob/main/CHANGELOG.md
```

## Steps

These steps change the public npm registry. The package owner runs them with
the account's two-factor authentication; they are not part of any workflow.

1. Confirm the Workkeel 3.0 release and its install path, and fill in the
   message.
2. Check what is published: `npm view @zsz1210/workkeel versions dist-tags --json`.
3. Deprecate every published version below 3.0.0 with the message:

   ```sh
   npm deprecate @zsz1210/workkeel@"<3.0.0" "<message>"
   ```

   The range includes the old `0.1.0-beta.1` that the `next` dist-tag still
   names. Deprecation keeps every version installable; it only adds the
   warning.
4. Verify: `npm view @zsz1210/workkeel@2.1.0 deprecated` prints the message.
5. Record the date and the exact message in the private release record.

To undo a deprecation, the owner runs the same command with an empty message
(`""`).

## Not part of this

- No new npm version. Workkeel 3.0 is not published to npm, and
  `.github/workflows/publish-npm.yml` stays disabled.
- No `npm unpublish` and no dist-tag change. 2.x users keep 2.1.0.
