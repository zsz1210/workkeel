# Changelog

This is the public product history, including the retained Temple compatibility
line. Historical release entries describe their own versions, not current-main
qualification. Actual development tasks and validation records stay private;
repository migration does not republish old tags, archives or npm versions.

## 3.0.0

Released 2026-12-03 with tag `v3.0.0` and a
[GitHub Release](https://github.com/zsz1210/workkeel/releases/tag/v3.0.0).
Workkeel 3.0.0 is the Go `workkeel` command. There is no Homebrew formula
in a tap and no npm package for 3.x. Build it from a source checkout
(`go build -o workkeel ./cmd/workkeel`). The release packaging is
drafted; see [release packaging](docs/operations/release-packaging.md).

### Breaking changes

- The CLI version is 3.0.0: `workkeel version` and `--version` print `3.0.0`,
  `workkeel init` pins new projects to `3.0.0` in `workkeel.lock`, and
  `workkeel upgrade` moves a pin to `3.0.0`. Messages that name the running
  CLI (the compatibility warnings and the `cannot change a project pinned
  to` error) say `3.0.0`.
- `workkeel runtime plan` no longer prints the `transport_implementation`
  field. It named `src/codex-app-server-provider.mjs`, the Node module that left
  the repository with the rest of the Node source. Every other field is
  unchanged, and a runtime with `adapter_id` `codex-app-server` is still
  accepted.
- Removed native learning (`workkeel learning`) and the versioned Skill
  lifecycle (`workkeel skill-lifecycle`). Both commands now stop with the
  `command-removed` error (`mutation_status: no-write`, exit code 1) before
  they read project state, and point to Workkeel 2.1.0. Existing
  `.ai-org/learning/` records stay in place; Workkeel does not read, change or
  delete them. Retention inventory and archive skip the whole
  `.ai-org/learning/` subtree, in any letter case, without opening it.
- `workkeel context prepare` no longer accepts `learning_query` and no longer
  adds learning material or a learning review instruction to the packet.
- The Codex host keeps versioned project Skills under
  `.agents/skills/workkeel-local/` disabled, because no version can be active
  without the Skill lifecycle.
- Removed the loop comparison validators (`src/workkeel-loop-comparison.mjs`).
  The loop run guard stays.
- Removed the model-policy command (`workkeel model-policy show|draft|approve|preview`).
  It now stops with the same `command-removed` error before it reads project
  state, and points to Workkeel 2.1.0. Existing `.ai-org/model-policies/`
  records (approved versions and drafts) stay in place; Workkeel never changes
  or deletes them. Removed the model rules editor module
  (`src/workkeel-model-rules-ui.mjs`), which no page served since 2.0.0.
- Model policy and its routing are no longer part of the core. The core keeps
  only the shape checks for the `model_policy` pin, model `routing` entries and
  runtime routing tuples (`src/workkeel-model-pin.mjs`); execution policies
  validate exactly as before. Dispatch, usage and goal runtime still read an
  approved model policy through their pinned bridge until those subsystems
  leave the core.
- Removed the retention command (`workkeel retention inventory|preview|archive|verify|usage`).
  It now stops with the same `command-removed` error before it reads project
  state, and points to Workkeel 2.1.0. Existing `.ai-org/retention/` archives
  stay in place; Workkeel never changes or deletes them.
- Removed the source-checkout delivery and evidence helpers: `scripts/workkeel-delivery`,
  `-delivery-preflight`, `-delivery-request`, `-check-evidence`,
  `-execution-capture`, `-evidence-availability`, `-iteration`,
  `-history-recover` and `-media-retention`, with the command supervisor they
  used (`src/workkeel-command-supervisor.mjs`, `src/workkeel-command-worker.mjs`).
  They were never npm package exports. Use a Workkeel 2.1.0 source checkout to
  run them. Existing ignored `.ai-org/execution-capture/` ledgers stay in place.
- Removed the Claude supplied-source review protocol module
  (`src/workkeel-claude-review.mjs`), which no command used.
- Removed native dispatch (`workkeel dispatch prepare|plan|bind|show`) and host
  usage collection (`workkeel usage bind|report|activity|collect|close`). Both
  commands now stop with the same `command-removed` error before they read
  project state, and point to Workkeel 2.1.0. Also removed: the dispatch
  classifier, the source-checkout helpers `scripts/prepare-workkeel-dispatch.mjs`,
  `scripts/collect-workkeel-host-usage.mjs` and
  `scripts/workkeel-background-collector.mjs`, and the optional Bot-layer
  reference guide. Existing `.ai-org/dispatch/` and `.ai-org/host-usage/`
  records stay in place; Workkeel never changes or deletes them.
- `workkeel task metrics` still reads existing `.ai-org/host-usage/` records,
  read-only, with the same checks and the same output as Workkeel 2.1.0, except
  that a binding with a 2.x dispatch ticket is ignored (see below). The Go
  entry reads them itself.
- Removed interrupted review recovery (`recoverInterruptedReview`,
  `readReviewRecovery`, `confirmReviewRecoveryStopped`). If a Workkeel 2.x
  recovery chain exists under `.ai-org/review-recovery/` for a task's current
  delivery, `task review` and `task close` now stop before any write and tell
  you to finish with Workkeel 2.1.0 or cancel the task. Before 3.0, a completed
  recovery attempt could be reviewed and closed. Cancel, and rework after a
  failed review, stay available. Without a chain, review and close behave as
  before. Workkeel never changes or deletes the chain.
- Removed goals (`workkeel goal list|show|tick|serve|create|pause|resume|cancel|recover|extend-admission|dispose-proposal`)
  and autonomy (`workkeel autonomy show|policy|pause|resume|event|tick|serve`),
  with the improvement cycle, the Workkeel Loop run guard, the Codex host
  runtime and its JSON-RPC client, role preflight, model policy and model
  routing. Both commands, the resident `serve` services and `tick` included, now
  stop with the same `command-removed` error before they read project state,
  start no process and point to Workkeel 2.1.0. `workkeel help advanced` no
  longer lists optional subsystems. The model-pin shape checks
  (`src/workkeel-model-pin.mjs`) stay in the core. Existing `.ai-org/goals/`,
  `.ai-org/autonomy/`, `.ai-org/loop/` and `.ai-org/model-policies/` records stay
  in place; Workkeel never changes or deletes them.
- A Workkeel Loop ledger from Workkeel 2.x (`.ai-org/loop/run.json`) now stops
  task create and every lifecycle action (claim, release, handoff, review,
  rework, close and cancel, replays included) before any write, whatever the
  file holds; a symlink, directory or unreadable entry at that path counts too.
  Before 3.0, an active run charged each action to the ledger or refused it
  once the run had stopped, and an ended run let the actions through.
  Use Workkeel 2.1.0 for such a project. Without the file, or with an empty
  `.ai-org/loop/` directory, the actions behave as before. The Go entry now
  stops natively instead of handing the project to Node.
- Policy `risk_paths` patterns now follow a documented grammar: `**` as a whole
  path segment, `*`, `?` and `{a,b}` alternatives, with the same tiers as
  Workkeel 2.x for those patterns (picomatch 4 with dotfiles matched). Any other
  glob syntax, such as character classes (`[ab]`), extglobs (`@(a|b)`,
  `!(a)`, `+(a)`), `|` or `(...)` groups, ranges (`{1..3}`), nested braces or
  `**` inside a segment, is an error: task creation, intake and every
  lifecycle action except cancel stop before any write, also when the
  command would otherwise stop on another input, with a message that
  names the tier and the pattern, and `workkeel doctor` reports it for each
  active task. Before 3.0, picomatch matched these patterns. `init --policy`
  and `policy update` refuse a policy with such a pattern with the same error,
  after their own policy checks and before they write anything (the project
  mutation lock, `workkeel.lock` or `WORKKEEL.md`); 2.x
  stored it. This holds with `PATH` unset or empty too. See the risk_paths
  section of
  docs/operations/team-adoption-and-risk.md.
- `workkeel task metrics` ignores a `.ai-org/host-usage/` binding that names a
  2.x dispatch ticket: it adds no run and no error for any task, and the
  binding and its ticket under `.ai-org/dispatch/` stay in place, unread past
  the binding's own checks. 2.x validated the ticket and reported the run with
  its dispatch fields (`execution_id`, the requested model and reasoning,
  `selection_match`), or, for a ticket with a layered model selection
  (`model_policy` set), which cannot be re-resolved since model routing left
  the core, failed the task's metrics as unavailable. Bindings without a
  ticket read as before.
- `workkeel task metrics` ignores 2.0 workflow execution journals under
  `.ai-org/execution/<run-id>/`; it neither reads nor changes them. 2.x added
  the runs of the task to the metrics and failed on a journal it could not
  read. An entry there whose name is not a run ID is still the error
  `Unexpected execution entry; task measurements are incomplete`.
- `workkeel stats --report` ignores `.ai-org/goals/`, the 2.x goal operation
  history, as the removed `goal` command says; it neither reads nor changes
  it. 2.x added goal operations to the report (check history, failed checks,
  token records and rework coverage) and reported a goal it could not read as
  a source error.
- `workkeel stats --report` refuses a 0.1.0-beta.1 project (a
  `workkeel.lock` with `schema_version` `workkeel.project/v1`), also as one
  of several `--project` sources, before it reads any task:
  `Unsupported 0.1.0-beta.1 project "<path>": Workkeel 3 does not read
  workkeel.project/v1 task records; run stats --report for this project with
  Workkeel 2.x` (exit code 1, nothing written). 2.x read those records for
  statistics with its 0.1.0-beta.1 reader (source format
  `legacy-0.1.0-beta.1`). Other commands on such a project are unchanged.
- `workkeel task summary` no longer recovers a missing event reason from
  saved request files. A release, handoff, review, rework, close or cancel
  event that recorded no summary (older or integration-form records) now has
  the reason `Not recorded: this event has no summary in the task record`,
  `reason_source` `unknown`, and, for a review that recorded no judgment, the
  outcome `null`. 2.x looked for the matching request under
  `.ai-org/artifacts/<task-id>/` and showed its summary and judgment
  (`reason_source` `request`), or `null`. Events that recorded a summary are
  unchanged, and the rest of the summary is the same.
- A task contract or intake brief that fails the JSON schema is now rejected
  with Workkeel's own wording instead of Ajv's. The same inputs are rejected,
  with the same exit code (1), and nothing is written. Each problem names the
  JSON Pointer of the value in the task contract, for example
  `Incomplete brief: /environment/cwd is required; /goal must be a non-blank
  string` or `Incomplete task contract: /scope/extra is not an allowed field`.
  Problems are separated by `; `, in schema order. A wrong `schema_version`
  keeps its existing message. This affects `task new`, `task create`,
  `intake preview`, `intake apply` and the `start --request` guide. The Go
  entry decides these itself. As in 2.x,
  the flag form of `task new` saves its retry request under
  `.git/workkeel/cli-operations/` before any check, so that request stays
  after such an error; no project file is written.
- Dates are read as ISO 8601 only. Workkeel 3 reads a date
  (`YYYY`, `YYYY-MM`, `YYYY-MM-DD`, or an expanded year `±YYYYYY`), optionally
  followed by `T` and `HH:MM`, `HH:MM:SS` or `HH:MM:SS.fraction` and then `Z`,
  `±HH:MM`, `±HHMM` or nothing, with the same value as 2.x: a date alone is
  UTC, `24:00` is the end of the day, a lower-case `t` or `z` is accepted, and
  a fraction of any length is read to milliseconds as 2.x did. A date and time
  without an offset is local time; Workkeel 3 reads it only for a written
  year from 2020 through 2050 and when the local time zone is set by an ID
  that 2.x resolved with ICU (`TZ=Asia/Tokyo`, or `/etc/localtime` linked to
  such a zone), and stops with an error otherwise (for example `TZ=UTC+9`,
  `TZ=asia/tokyo` or `TZ=JST`, which 2.x resolved through the C library). Any other date is an error, `Unsupported
  date "<value>": Workkeel 3 reads ISO 8601 dates only, such as 2026-11-30 or
  2026-11-30T09:00:00.000Z`, also where 2.x read it through `Date.parse` (for
  example `2026-06-01 00:00:00Z` with a space, or `2026-02-30`, which 2.x
  rolled over to March 2) or treated it as invalid without an error. This
  applies to `stats --report --cutoff` (which still needs `Z` or `±HH:MM`),
  the `observed_at` of `task observe` and of stored observations read by
  `task summary`, a contract's `expires_at` (task creation, intake, `task
  summary`, `doctor`, `runtime plan`), and stored record times (`status
  --stale-after`, `task summary`, `task metrics`, `stats`). The error comes
  before any write. Workkeel itself writes every time in this form.
- `stats --report --timezone` accepts every time zone ID that 2.x accepted
  (the IANA names, their links and ICU's own IDs such as `IST`, in any ASCII
  letter case) and prints `cutoff_local` exactly as 2.x did, for cutoffs from
  2020 through 2050 (UTC). A UTC offset as the time zone (`+09:00`) and a
  cutoff outside those years are errors (`Unsupported --timezone ...`,
  `Unsupported --cutoff ...`); 2.x accepted both. An unknown name is still
  `Invalid --timezone`.
- Known limitation of 3.0: a gateway `base_url` whose host has a non-ASCII
  character, which 2.x converted with IDNA (UTS #46), is an error
  (`Unsupported gateway base_url host ...`) wherever the contract is checked,
  before anything is written; write the host in its `xn--` form (for example
  `xn--exmple-cua.com` for `exämple.com`). Every other base URL is read and
  normalized as 2.x did.
- `task assess` reads dimension entries (tests, oracles, inputs,
  configuration, runtime, tools, packages) only when every path or name is
  printable ASCII and no two in one list are equal ignoring letter case and
  punctuation (for example `a-b` and `ab`, or `A.js` and `a.js`). Otherwise it
  stops before reading anything with `Unsupported review assessment dimension
  <name>: ...`. 2.x accepted such names and ordered the lists with locale
  collation.
- The flag forms of `task new` and of the lifecycle operations (`task claim`,
  `release`, `handoff`, `review`, `rework`, `close`, `cancel`) check the
  stored contracts they will read (the task, its dependencies, for claim
  every task, and for close of a task without a review its earlier records
  in Git history) for these dates and gateway URLs before they save their
  retry request under `.git/workkeel/`, so such an error leaves nothing
  behind.
- Workkeel is now the Go `workkeel` command only. The Node implementation is
  gone from the repository: `src/`, `bin/workkeel.mjs`, the Node tests
  (`test/`), the Node scripts (`scripts/*.mjs`), `package.json`,
  `package-lock.json` and `tsconfig.json`. There is no npm package for 3.0;
  build the command from a source checkout with Go (`go build -o workkeel
  ./cmd/workkeel`); the 3.0 release packaging is drafted but not published (see
  below). Workkeel 2.1.0 on npm stays the Node CLI for 2.x. The repository checks are Go programs
  (`go test ./...` runs the documentation checks; `go run
  ./internal/repocheck/cmd/repocheck publication|source-checkout` runs the
  publication allowlist and the source-checkout boundary), CI runs Go only,
  and the pre-push hook runs the Go checks. The npm release workflow is kept
  but disabled until the 3.0 release packaging. The npm package publication
  audit and the manual Node generators of the time zone table and the docs
  diagrams moved to the private tools archive.
- `workkeel init` no longer writes the `workkeelw.mjs` launcher, which ran
  the Node CLI: it writes `workkeel.lock` and `WORKKEEL.md`, and lists only
  those two to commit. `WORKKEEL.md` now tells agents to run the `workkeel`
  command at the version `workkeel.lock` pins. `workkeel upgrade` no longer
  writes or rewrites a launcher: one that Workkeel 2.x wrote is left
  unchanged and reported on stderr with a `workkeel.warning/v1` warning
  (`"code":"stale-launcher"`, `"path":"workkeelw.mjs"`); `updated` never lists
  it. `workkeel start` no longer needs the launcher in an initialized
  project. A `workkeelw.mjs` left without a `workkeel.lock` still stops
  `init` and is reported by `start`, as an earlier setup to inspect.
- The Go `workkeel` entry no longer hands any input to the Node
  implementation: it no longer starts `bin/workkeel.mjs`, and
  `WORKKEEL_NODE` and `WORKKEEL_NODE_ENTRY` are no longer read. The inputs it
  used to hand over are answered by the Go entry itself, before any project
  file is written. Where the answer differs from 2.x:
  - A task record, host usage record or `workkeel.lock` shaped in a way no
    Workkeel writer produces (a field of another type, fields that do not fit
    the task's state, a time or evidence path that is not a string, a
    contract without its environment or authorization object, evidence that
    is not a list, a lock `cli` that is not an object): the command stops
    with exit code 1 and an `Unsupported task record: ...` (or `Unsupported
    host usage ...`, `Unsupported workkeel.lock: ...`) error. 2.x failed with
    a JavaScript TypeError message or, for some commands (`task cancel`, a
    release with a null attempt), went on. A flag-form lifecycle write now
    stops before it saves its retry request.
  - JSON nested deeper than 256 levels, in any file Workkeel reads: the
    command stops with `Unsupported JSON: nested deeper than 256 levels`. 2.x
    read such files up to its stack limit and failed with `Maximum call stack
    size exceeded` beyond it; a host usage measurement that deep made the
    binding unavailable instead of stopping `task metrics`.
  - `PATH` unset or empty: a command that runs Git stops with `PATH is unset
    or empty, so git cannot be found; set PATH`. 2.x found Git in libuv's
    default directories. An unsupported `risk_paths` pattern is still refused
    first, so the earlier known limitation for an unset `PATH` is gone. A
    `PATH` or other environment value that is not UTF-8 is now used as its
    raw bytes, as other programs use it; 2.x decoded it first, so it could
    look Git up in other directories.
  - A saved CLI request under `.git/workkeel/cli-operations/` that cannot be
    read, is not a JSON object, has a file name Workkeel does not write, or
    lacks its request or target object: the command stops and names the
    request to remove.
  - Git that times out or cannot start: the command stops with its own
    error (a timeout names the Git command). Git output past a command's limit still fails with `stdout
    maxBuffer length exceeded`, as in 2.x.
  - `HOME` unset for `init`: it stops with `HOME is not set; set it to the
    home directory`; 2.x asked the password database. A target
    that cannot be accessed, or a directory that cannot be created, stops the
    command with the file system error.
  - A gateway model connection whose `credential_env` or `base_url` is not a
    string, a review rubric named like a built-in JavaScript object property
    (such as `constructor`), a task draft whose text or environment fields
    have other types, a `task assess` path with a lone UTF-16 surrogate, and
    `git diff --raw` output Git does not write: each stops the command with
    its own error. `task assess` reports an impact statement that is not JSON
    as `Impact statement <path> is not valid JSON` instead of V8's
    `JSON.parse` message.
  - A working directory that cannot be read (on Linux, after it was
    removed) stops the command with `Cannot read the current working
    directory: ...`. On macOS the Go entry keeps the path it started in and
    runs as usual, where 2.x failed with `ENOENT: ... uv_cwd`.
  - A task command with an unknown action is answered as 2.x answered it:
    it reads the request or the task and fails with `Unknown task
    operation`.

### Changes

- A project pinned to Workkeel 2.x stays compatible under Workkeel 3.x. With a
  2.x pin in `workkeel.lock` (for example `2.1.0` or `2.0.0`), Workkeel 3.0.0
  prints no `cli-major-mismatch` warning, runs commands that write as it does
  for a 3.x pin, and leaves the pin unchanged; only `workkeel upgrade` moves it
  to `3.0.0`, without converting records. Without this rule, the major version
  change would have blocked every write in existing 2.x projects until upgrade.
  Other pins are checked as before: a pin newer than the CLI (such as `3.9.0`
  or `4.0.0`) warns `cli-cli-older` and stops writes, and a pin of another
  major version (such as `1.x` or `0.x`) warns `cli-major-mismatch` and stops
  writes until `workkeel upgrade`. `workkeel help advanced` says so: "A CLI
  with the pinned major version (or 3.x with a 2.x pin) and not older than the
  pin is compatible."
- Release packaging drafts, none of which publishes anything: a GoReleaser
  configuration (`.goreleaser.yml`) for macOS, Linux and Windows archives on
  amd64 and arm64 with SHA-256 checksums, with GitHub Release creation
  disabled; a Homebrew formula draft (`packaging/homebrew/workkeel.rb`) that is
  in no tap and carries a placeholder checksum; and a draft notice for
  deprecating the 2.x npm package ([npm 2.x
  deprecation](docs/operations/npm-2x-deprecation.md)). No workflow runs them,
  and `.github/workflows/publish-npm.yml` stays disabled. GoReleaser's `dist/`
  output is ignored by Git.
- Documentation describes Workkeel 3.0.0 as the current CLI: the READMEs and
  the quick start build the Go command from source, name npm 2.1.0 as the
  earlier Node.js CLI of the 2.x line, and explain the 2.x pin rule above; the
  compatibility guarantees page describes 3.0; the npm release guide is marked
  historical.
- `public-files.json` lists only files that exist in the current source. The
  706 reviewed paths that earlier commits contain but the source no longer has
  (mostly the 2.x Node.js CLI) moved to a new `history_only_files` list. The
  publication check allows those paths only in older commits of a history
  check; in the working tree, the index or a checked tip commit they fail as
  not allowlisted. See [public source
  boundary](docs/operations/publication-boundary.md).
- `repocheck publication --history` without commit IDs reads only the history
  that HEAD reaches. It used to read every local branch and tag as well, so a
  checkout that held other branches or the old `v1.x`/`v2.x` tags failed on
  commits that were not being checked. With full commit IDs, as the pre-push
  hook passes them, it reads what those commits reach, as before.
- An evidence pin whose path differs from the stored file name only in letter
  case is rejected as "Evidence must be a literal file" on every file system.
  On a case-sensitive one (Linux, case-sensitive APFS) it used to fail with
  ENOENT, while a default macOS volume gave the literal-file error.
- CI runs `go test -race` with a 15-minute timeout. Under the race detector
  `cmd/workkeel` takes about nine minutes on a GitHub runner, so the default
  10-minute test timeout cancelled the scripts still running.
- The Go entry now reads every time zone, ISO 8601 date and gateway base URL
  that it accepts itself, with the same output as the Node implementation:
  `stats --report` for every time zone ID and for cutoffs from 2020 through
  2050, `--cutoff`, `observed_at`, `expires_at` and record times in every ISO
  8601 form listed under the breaking changes, and gateway base URLs that
  WHATWG URL parsing normalizes (scheme and host letter case, IPv4 short and
  hexadecimal forms, IPv6 hosts, default ports, `.` and `..` segments,
  percent-encoding of the path, an empty query or fragment). It no longer
  hands these to Node.
- The Go entry now answers `stats --report`, `task metrics` and `task
  summary` itself when the project holds old 2.x data (goal operations,
  workflow execution journals, dispatch-bound host usage, events without a
  recorded summary) or is a 0.1.0-beta.1 project, as listed under the breaking
  changes, and no longer hands these to Node. For a project without such data
  the output is the same as the Node implementation's.
- Execution policies no longer need the `headroom` key. Old policy files that
  contain `headroom: { "mode": "off" | "lossless" }` stay valid. A missing key
  means `off`. `lossless` has no effect, and the Codex runtime no longer
  rejects it or tells you to use Headroom. Goal runs no longer add the key.
  This resolves the 2.0.0 known issue about the required `headroom` key.
- Documentation: the offline explorer `docs/assets/workkeel-flow.html` no
  longer shows the removed graph runner. It now steps through the native task
  lifecycle: claim, handoff, review, rework, acceptance and cancellation. This
  resolves the 2.0.0 known issue about the explorer.
- The Go entry now answers `intake preview`, `instructions preview`,
  `instructions apply` and `context prepare` itself, with the same output,
  errors, exit codes and files as the Node implementation. `instructions apply`
  writes under the project mutation lock, as before.
- The Go entry now also answers `task assess`, `task evidence-check`,
  `runtime plan` and `skills audit` itself, and the error for a `policy`
  action other than `show` or `update`, with the same output, errors and exit
  codes as the Node implementation. These commands write nothing.
- The Go entry now also runs the remaining task writes itself: `task observe`,
  `task release`, the `--request` form of every lifecycle operation, `task
  create --source` (with or without `--request`), `task claim --pre-claim`
  and `intake apply`, with the same output, errors, exit codes and files as
  the Node implementation. Every write runs under the project mutation lock,
  as before.
- The Go entry now matches policy `risk_paths` globs itself, for the task
  risk floor (`task new`, `task create`, intake and the checks of every
  lifecycle action and of `workkeel doctor`) and for the escalation at
  handoff, with the same tiers, output, errors, exit codes and files as the
  Node implementation. Before, a policy with any `risk_paths` pattern sent these
  commands to Node.
- The Go entry now checks the requirement outcome reports of tasks with
  decision sources (`policy_refs`) itself at `task handoff`, `task review` and
  `task close`, including the evidence pins and the full PNG check of visual
  evidence, with the same output, errors, exit codes and files as the Node
  implementation; these commands no longer hand such tasks to Node. One known
  exception: when a report's `requirements[].sources` or an evidence pin's
  `sha256` nests arrays past Node's own stack limit (about 7,700 and 2,800
  levels in Node 24), Node fails with `RangeError: Maximum call stack size
  exceeded`, while the Go entry reports the mismatch it gives at smaller
  depths. Both exit 1 and write nothing.
- The Go entry now answers `task summary` for a task with observation records
  (`.ai-org/observations/<id>`) itself: the latest observation, the
  pre-delivery review totals, delivery progress and the iteration window, with
  the same output, errors and exit codes as the Node implementation. Before,
  every observed task's summary went to Node.
- The Go entry no longer treats a write as a saved CLI request just because the
  project path contains `/workkeel/cli-operations/`. Such a project could hand
  a command to Node after Go had already changed a project file.
- The Go entry now answers `workkeel help advanced`, every removed command
  and the errors for an unknown command, an unknown action and arguments that
  do not parse itself, byte for byte as the Node implementation does.
- A path from JSON with a lone surrogate is looked up, named in errors and
  passed to Git with U+FFFD in its place, as in the Node implementation. A
  task write checks every task record it reads (the task itself, its
  dependencies and, for `task claim` and a task created without `--id`, every
  record in the task store) for fields no Workkeel writer produces before
  anything is checked or written (see the breaking change on the Node
  hand-off for the answer).

## 2.1.0

Released 2026-11-27. This release has no breaking changes.

### Changes

- CLI: I added a repeatable `--skill path` option to `task new`. It records
  repository Skill files in the `skills` field of the contract. It pins their
  digests when it creates the task. Without the option, `task new` works as
  before.
- Documentation: I updated the compatibility document to the 2.0 guarantees.
  A breaking change to a covered part requires version 3.0.
- Documentation: I added a "Pins from another version" section to the
  compatibility document. It tells you which commands run when your CLI and
  the pin in `workkeel.lock` differ. It also tells you how to move the pin with
  `workkeel upgrade`.
- Documentation: the READMEs show the npm installation first. The source clone
  comes second.
- Documentation: I moved the launcher lookup details from the READMEs to the
  getting-started guide.
- Documentation: the QA gate requires a reproduction for each must-fix
  finding. After a second failed review, it requires a stated premise and a
  check.
- Documentation: the `stats --report` examples use `<ISO-time>` and
  `<IANA-zone>` placeholders instead of a fixed cutoff date.

### Development

- `npm run verify` runs `npm run typecheck` after `npm run check` and before
  the test suite.
- `tsconfig.json` turns on `checkJs`. The typecheck covers all files in
  `bin/`, `src/`, `scripts/` and `test/`.
- `tsconfig.json` turns on four options from the `strict` family:
  `alwaysStrict`, `strictFunctionTypes`, `strictBindCallApply` and
  `noImplicitThis`. `strict` itself stays off.
- I added JSDoc types and casts where the typecheck needed them. These are
  typing changes only. Runtime behavior is unchanged.
- `tsconfig.json` is a source-only file. The npm package does not include it.
- I added two devDependencies: `typescript` 7.0.2 and `@types/node` 24.19.4.
- I fixed an intermittent failure in the improvement cycle test. The test
  fixture gives each synthetic runtime operation a 10 s wall-time slice. The
  old slice was 1.25 s. Under parallel test load, the pre-dispatch work could
  take longer than 1.25 s. The step then returned `aborted` and the test
  failed. Runtime behavior is unchanged.

## 2.0.0

Released 2026-11-22. This release has breaking changes.

### Breaking changes

- Workkeel removes four optional subsystems and their commands:

  | Removed command | Use instead |
  | --- | --- |
  | `workkeel monitor` | `workkeel status` and `workkeel task show\|summary\|metrics` |
  | `workkeel workspace` | `workkeel status` in each project |
  | `workkeel workflow` | Your agent host, recorded with `workkeel task claim\|handoff\|review\|close` |
  | `workkeel headroom` | Read the tool output directly |

- A removed command prints one `workkeel.operation-error/v1` line to stderr,
  with `code: "command-removed"`, `mutation_status: "no-write"` and the
  replacement in `next_action`. It exits with status 1. It does not read or
  change project files.
- `workkeel help advanced` no longer lists the removed commands.
- Workkeel removes `npm run test:browser`. It tested only the monitor and the
  workspace pages.
- The package has no optional dependencies now. Workkeel drops `@langchain/core`,
  `@langchain/langgraph`, `@langchain/langgraph-checkpoint` and `zod`.
- The removed source includes the local observer and its Tailscale access, the
  desktop workspace server and pages, the workflow runner with its checkpoints
  and confirmed continuation, and the Headroom adapter and its Python worker.
  The release also deletes `docs/operations/workkeel-observer.md`,
  `workkeel-workspace.md` and `workkeel-workflows.md`,
  `docs/concepts/tool-identity.md`, and ADR-0071, ADR-0073, ADR-0074 and
  ADR-0080. Git history keeps them.

### Changes

- `docs/operations/workkeel-usage.md` is new. It keeps the `task metrics`,
  `usage bind|collect|report|close` and capture-helper guidance from the
  removed observer guide.
- The import-boundary check, the test groups, the package path list and the
  documentation command check no longer list the removed modules and commands.
- Core tests use a new task fixture that does not run a workflow.
- For a policy-backed contract, `runtime plan` now points to the task lifecycle
  instead of `workflow plan`.

### Compatibility and known issues

- Existing records stay on disk. Workkeel does not delete or migrate
  `.ai-org/execution/` workflow journals or workspace state directories.
  `task metrics` still reads workflow journals recorded before 2.0.0.
- The headroom subsystem is removed, but `execution-policy` and `goal-runtime`
  keep the `headroom` key for compatibility. Execution policies must still
  contain `headroom: { "mode": "off" | "lossless" }`. Workkeel no longer
  compresses tool output.
- `scripts/workkeel-background-collector.mjs` has no entry point, because its
  only launcher, `scripts/serve-workkeel-observer.mjs`, is gone. Run `workkeel usage collect`
  for each binding instead.
- `src/workkeel-model-rules-ui.mjs` stays in the model-policy subsystem, but no
  page serves it without the workspace. Use
  `workkeel model-policy draft|approve|preview`.
- The offline explorer `docs/assets/workkeel-flow.html` still shows the removed
  graph runner scenarios. A later change will update it.
- No test now covers how `task metrics` reads workflow journals recorded before
  2.0.0. The removed tests created those journals with the workflow runner.
  A later change will add static journal fixtures.

## 1.1.1

Released 2026-11-22.

- The getting-started guide describes the `[category]` label at the start of a
  rework summary or a `P1`/`P2` finding note. `workkeel stats --report` uses
  this label to sort rework reasons. Text without a known label counts as `unknown`.
- `task rework --summary` writes a `rework-summary-unlabeled` warning to stderr
  when the summary does not start with an allowed label. The warning lists the
  allowed labels. The command still records the summary as written and exits
  with the same code.
- `stats --report` reads 0.1.0-beta.1 task records that have
  `attempts[].rework_mode` or `delivery.evidence_rework`. Unpublished source
  that still reported 0.1.0-beta.1 wrote these two fields. Other unknown fields
  still make the record a source error.
- `npm run verify` has new source checks. Core code must not import modules of
  optional subsystems; the check lists the 28 current imports, each with a
  reason. README and docs command examples must pass the CLI parser and its
  value checks, without running. Required flags need a nonempty value, and
  `--request`, `--source` and `--policy` need a repository-relative path.
  Local links to Markdown headings must point to a heading that exists.
- `check-publication --history` rejects commits with a `Co-Authored-By` or
  `Generated with` trailer. Only the 38 commits from 2026-10-18 to 2026-10-20
  can keep their `Co-Authored-By` trailer.
- The goals test waits less time in its idle checks, so it finishes inside the
  suite time limit.

## 1.1.0

Released 2026-10-27.

- `task claim` accepts an older base for work committed before the claim. Set
  `pre_claim: true` in the request, or use `--base <commit> --pre-claim`. The
  base must be an ancestor of HEAD, and every product path that a commit in
  `base..HEAD` changes must be inside the task's write roots. Paths under
  `.ai-org/` do not count. The task record lists these commits in `pre_claim`.
  Handoff, review, close and the risk check compare from the older base.
  Without `pre_claim`, a claim still needs the current HEAD as its base.
- `stats --report` accepts several project roots with repeated `--project` or a
  `--projects-file` list. One cutoff, time zone and period apply to all sources.
  The new `workkeel.stats-multi-report/v1` output keeps each source's counts,
  coverage, errors and fingerprint, and merges the readable sources.
- `stats --report` reads 0.1.0-beta.1 task records for statistics only. It does
  not write, migrate or upgrade them. Other commands still refuse the old pin.
  It checks every level of a record against the 0.1.0-beta.1 format. Records it
  cannot read go to `coverage.errors`, never to zero.
- `stats --report` skips backup copies in project paths and task stores: names
  `backup` or `backups`, and names that end with `.bak`, `.backup` (with an
  optional label) or `~`. A `<task-id>.json` file is always read as a task.
- A failed source sets `stop_reason` to `source-error`. The new `--strict` flag
  exits 3 on source errors, the wall-clock limit or any `coverage.errors` entry.
  Without `--strict`, exit codes do not change.

## 1.0.2

Released 2026-10-25.

- New project launchers also find a global Workkeel CLI on `PATH`, after the
  explicit override and local installation, and explain all installation choices
  when none is found. Fetching remains opt-in; existing launchers are preserved.
- `start` and `doctor` identify repositories with no commits and give the baseline
  commit command. Candidate operations report the same actionable error instead
  of a raw Git HEAD failure.
- Close diagnostics identify unreviewed commits even when a revert also restores
  the task record to before review. Historical records provide diagnostics only;
  close remains blocked. Candidate drift errors distinguish tracked changes since
  the candidate from untracked files and list up to ten paths.
- Corrected stable npm installation and dist-tag guidance (`latest` is the stable
  release, `next` is still `0.1.0-beta.1`), non-interactive shell usage, close
  actors and initial commit hints. Main help now lists `task rework` and `task cancel`.
- Updated zod to `4.6.7` and fast-uri to `3.1.9` to address dependency advisories.
- Public history checks validate author and committer identities on every commit,
  including merges, without printing email addresses. A bounded hash-only
  manifest allowlist covers eight historical GitHub web merges.
- npm registry checks close discarded final 404 response bodies; cancellation
  failures do not mask the absent-version result or publication decision.
- Explain close failures when later commits touch a delivered task's write roots,
  report candidate HEAD and changed historical evidence in task summaries, and
  add opt-in stale-task reporting with round-specific review evidence guidance.
- `task close` stops with a non-zero exit status when HEAD has commits after the
  reviewed candidate that change paths outside `.ai-org/`, inside the write roots
  or not. The error lists each commit and gives two options:
  check out the reviewed revision and close again, or cancel the task and start
  a new task for the new commits.
- Task summaries and the monitor read done and cancelled tasks in shallow clones
  that lack the candidate commit or its history, including a shallow boundary
  behind the candidate reached through a merged side history. They report the
  candidate history as unavailable instead of listing the shallow root as later
  changes, and evidence committed in a missing candidate as `history-unavailable`
  without attention and without counting it as current. Close in such a clone
  stops with a `git fetch --unshallow` hint, also when the candidate commit is
  missing, until the full history is fetched.

## Known issues in 1.0.1

In 1.0.1, `task close` can accept commits made after review, including out-of-scope
commits. Fixed in 1.0.2. On 1.0.1, close only at the reviewed revision, or upgrade.

## 1.0.1

- Prepared the first npm release of the 1.0 line. A stable GitHub Release publishes it
  to the `latest` dist-tag; `publishConfig.tag` stays `next` as the manual default.
- Updated all three README version lines and added an npm installation option.
- Completed the 1.0.0 changelog with the review-recovery and CLI retry fixes.

## 1.0.0

Source release; tagged v1.0.0, not published to npm.

- Documented 1.0 compatibility guarantees (docs/concepts/compatibility.md).
- Added `init --builder <family>` and `--reviewer <family>` overrides for the
  default Claude builder and Codex reviewer.
- Goal service `close()` now drains in-flight work; CLI and workspace shutdown
  hooks await it.
- Goal-state reads retry when they race an atomic file replacement.
- CLI errors include an actionable `next_action`; initializing outside a Git
  repository explains how to run `git init` or select the repository root.
- Redesigned the three READMEs and task flow diagram, clarified the CLI capability
  boundary, and added guidance on the instructions bridge, committing `.ai-org/`,
  and using one task per branch or worktree.
- Added copy-pasteable `stats --report` examples and fixed Loop L1 diagram text
  overflow.
- Marked the LangGraph workflow runner EXPERIMENTAL and outside the
  [1.0 compatibility guarantees](docs/concepts/compatibility.md); it may change or
  be removed in a minor release.
- Review recovery holds the host writer lock during preparation, preventing a
  binding read before `binding.json` exists (`be2b3388`).
- Retried handoffs and claims that never landed rebuild their derived revision
  from the current HEAD. `task new` refuses a cancelled or done task with the same
  text, and lifecycle error guidance handles reordered flags (`ade4ee59`).

## 0.2.0-beta.0

Unpublished source since 0.1.0-beta.1. Requires Node.js 24.15+.
Breaking: removes Temple compatibility; existing Temple projects must keep their
pinned CLI or archive their old records. No record migration is available.

### Added

- Flags-only task creation and lifecycle commands, short task contracts,
  `policy show|update`, and `workkeel upgrade`; request files remain available
  for integrations.
- High and critical risk tiers, path- and data-derived minimum risk, and handoff
  escalation. These tiers require another model family's exact-candidate review
  and closure by the approving Principal; critical work also requires a rollback
  plan and the committed approval record.
- QA procedures require Must fix / Consider / Note / Dismiss finding dispositions
  and independent Codex/Claude cross-review for high/critical work (optional below).
  The CLI model-family check alone does not establish cross-review.
- Optional review scores and read-only task statistics, including weekly reports
  with risk, rework, reviewer scores and missing-data coverage.
- Opt-in source-only Codex and structured Claude review helpers; bounded goal-run
  controls and sealed comparison-record validation through trusted hosts.
- Optional desktop project/repository navigation, model controls and execution
  details; bounded goals and opt-in improvement discovery; versioned project
  Skill learning and verified evidence archives. Access these extensions through
  `help advanced`; the CLI task lifecycle remains the core.

### Changed

- Plain `init` creates one owner with Claude-family builder and Codex-family
  reviewer defaults. Custom policies remain explicit. Setup guidance, generated
  instructions and the three README editions now focus on the core lifecycle.
- Approval and evidence now use Git revisions and evidence paths instead of
  digest pins. Execution still checks the approval-time authority snapshot;
  every rework delivers a new commit. High and critical reviews cannot pass with
  unresolved issues, and critical deliveries cannot contain them.
- Enforced rework caps: low 2; standard/high/critical 3. Tighter goal budgets still
  apply; at the cap, work stops for a human decision.
- Autonomy delegates all delivery to native goals; retires `autonomy enqueue`,
  `autonomy cancel`, `autonomy resume-job` and marker-only `autonomy discover`.
- Project locks and task contracts use v2 schemas. CLI compatibility follows
  semver; incompatible versions warn on reads and block mutations. Upgrade
  refreshes the pin and launcher without converting tasks or downgrading.
  Unknown lock keys and lifecycle request fields produce warnings; upgrade
  preserves unknown lock keys.
- Optional subsystems and their tests are separate from core help and tests.
  The workspace observatory and browser tests are optional.
- Model routing respects approved model, reasoning and service settings;
  dispatch and workflow retain policy snapshots and block unsupported fixed settings.

### Removed

- The `temple` executable, legacy/migration commands and history views, project
  overlay and bundled packs and Skills. Projects maintain their own Skills.

### Fixed

- Retried lifecycle commands validate their claim, target and candidate;
  ambiguous abbreviated revisions fail, and handoffs expose unresolved issues.
- Recovery and dispatch preserve scope, capacity reservations, evidence and
  configured Skill disables; command results and cancellation require confirmation.
- Optional workspace views preserve navigation, edits and pending controls while
  showing recorded activity, usage, dependencies and waiting states. Goal delivery
  and improvement recovery retain authority, stop limits and acceptance boundaries;
  loop guards preserve accounting and weekly reports retain review history.

### Security

- Hardened module import boundaries, recovery-journal validation and execution
  preflight snapshots; closed risk-tier approval bypasses.

Known limitations: concurrent or mixed-version flag commands may stop on replay
conflicts, and the compatibility check can race with a concurrent upgrade.
Publication and deployment remain pending.

## 0.1.0-beta.1

> Published Beta.1: the npm package `@zsz1210/workkeel@0.1.0-beta.1` on the
> `next` channel is an earlier line. It retains the Temple compatibility mode
> removed from 0.2 source and has neither the flag commands nor the high and
> critical risk tiers. Use it only to evaluate that earlier release.

Workkeel Beta.1 experimental prerelease for internal and early adopter evaluation.
Published on npm's `next` channel on 2026-10-06 (Japan time;
2026-10-05 UTC), with a GitHub release in the previous repository.
This Beta does not claim production readiness or complete fresh-machine and
interruption/rejected-delivery recovery qualification.

- Includes the task-first coordination, scoped approval, exact-candidate handoff,
  distinct-Agent review, Learning, usage attribution and read-only observer from
  the Alpha.34 development source, plus the reviewed public-main improvements.
- Preserves open observer document content when a source is removed, marks it as
  a previously read version, and revalidates after restoration. Filtered inventory
  entries are checked through the existing allowed document endpoint.
- Adds real-browser regression coverage for source removal/restoration and
  filtered Skill inventories without replacing retained reader content.
- Aligns observer documentation with same-tab session access and the indexed
  2,000-task API; the compatibility snapshot keeps its 200-task bound.
- Allows bundled pack compatibility ranges and migration baselines to recognize Beta versions, ordered
  after Alpha and before the corresponding stable release, with regression coverage.
- Real provider usage remains unknown when the execution host supplies no
  attributable measurements. Human waiting is not inferred as active execution.

## 0.1.0-alpha.34

Historical development candidate for the renamed `@zsz1210/workkeel` package;
Alpha.34 was not published separately. Its changes are included in Beta.1 above.
Historical Alpha.33 is the separately published Temple package.

- Added native Learning capture, scoped validation, explicit task use and transitive
  source-impact queries. Deterministic multilingual aliases require no model call;
  stale or contradicted sources block recommendations. Proposal eligibility never
  creates or enables a Skill automatically.
- Added the read-only Liquid Glass observer, bounded usage charts and history,
  task execution attribution, native host usage reporting, explicit dispatch
  selection and persistent disclosure/focus state during background updates.
- Corrected completed-task attention caused by historical stopped attempts,
  tool-only operations counted as extra models, and requested reasoning presented
  as reported reasoning. Unknown measurements remain unknown.
- Collapsed evidence and analytics filters by default; model grouping is the default.

- Renamed development-source branding and package metadata to Workkeel
  (`@zsz1210/workkeel`), retaining exact legacy package pins, commands and schemas.
  No Workkeel npm release is implied by this rename.
- Added opt-in task-first initialization and role-free lifecycle records, scoped
  approval, dependencies, exact-candidate handoff, distinct review and rework.
  Explicit quiescent Solo migration preserves legacy records and explanatory files.
- Separated runtime and model connection declarations. Fixed gateway configuration
  currently produces read-only plans; live LiteLLM and automatic launch are unverified.
- Added optional compact reading of saved test logs and JSON, with failure details,
  limitations and digest-bound original readback.
- Added an opt-in, pinned Headroom tool-output adapter with exact snapshots,
  complete model-text savings checks and verified JSON-value preservation by
  default when enabled. Potentially lossy views require a separate opt-in.
  The adapter remains off by default and does not intercept Codex conversations.
- Added actionable team-entry guidance, separate actor/task readiness, contributor
  proposals and mechanical measurement reports that do not rerun tests.
- Hardened completion and recovery with physical product-byte checks, portable
  diagnostics and revision-bound evidence across permitted delivery records.
- Pinned the release packing toolchain and moved exact archive comparison before
  full release verification.
- Synchronized public documentation with Alpha.33 publication and distinguished
  released commands from development-source capabilities.

## 0.1.0-alpha.33

Published as a GitHub prerelease and on npm's `next` channel on 2026-09-16.

- Added contributor readiness and fingerprinted Solo/team policy changes, ordinary attribution without Temple login, and stable-ID resolution for actual claimants and reviewers. Duplicate display names are supported; existing project-owned policy and history are preserved.
- Added conservative measurement reuse, immutable attempts and non-Node trusted-local command checks on supported POSIX hosts. Confined execution retains explicit limits; Windows is not yet an available command adapter. Reuse never grants independent acceptance.
- Added exact-byte evidence archives, semantic record reconciliation with interruption recovery, and actionable delivery states distinguishing running work, completed review, missing conditions and organizational acceptance.
- Corrected task risk defaults and actual Developer/reviewer provenance. No hosting permissions, external publication authority, membership expiry or historical evidence is silently rewritten.
- Reduced redundant test setup and decorative snapshot checks while retaining semantic and boundary coverage. Batched Git blob reads in continuity validation and reused eligible Doctor schema compiler setup within one call; validation results are not cached across calls.
- Synchronized the Console refresh test with actual watcher readiness and bounded stream cleanup while retaining assertions for both subsequent project changes. This fixes a reproduced test-startup race, not a claim that every historical timeout has the same cause.
- Prepared exact-package initialization and Alpha.32 upgrade qualification. Existing project-owned actor policies are preserved; adopting ordinary attribution in a legacy installation remains an explicit preview/apply decision. Original package-qualification evidence is retained privately; current compatibility instructions are in the usage guide.
- Retains Alpha trial limits: local fixtures and measured improvements do not establish universal cost savings, production readiness, or mature multi-machine collaboration.

## 0.1.0-alpha.32

- Corrected clean-host release qualification: synthetic runtime scratch stays within its owned temporary hierarchy, and offline package onboarding uses the exact source dependency lock instead of assuming cached registry metadata.
- Increased the existing publication job reserve to 30 minutes after a complete hosted verification took more than 12 minutes; all verification, archive equality and Release-only publication gates remain required.
- Supersedes Alpha.31's failed GitHub publication attempt, which stopped before npm upload. The prior tag and failures are retained in the private archive; this successor retains the Solo trial scope and limits described below.

## 0.1.0-alpha.31

- Added opt-in autonomous delivery across existing workflow profiles, compact task context and guarded completion/rework operations while retaining scope, ownership, independent verification and release authority.
- Added reusable evaluation scenarios and failure-preserving continuation, including a bounded Solo qualification runner with explicit filesystem admission checks and a Solo adoption guide. The runner's enforced write boundary is not a universal policy automatically installed in every agent runtime.
- Added explicit Learning review coverage and validated source references without automatic per-task retrospectives; improved review readability and excluded Lessons and Practices whose latest revalidation is contradicted.
- Hardened experiment accounting, incomplete test observations, process cleanup and exact managed-file ownership. Retained interrupted observations remain failures or incomplete evidence rather than successful replacement runs.
- Shortened the operating contract and clarified repository-native onboarding, procedure routing, evidence reuse and the single-maintainer PR integration policy.
- Qualified this Alpha as a versioned Solo trial baseline. Existing bounded scenarios do not establish universal cost or speed improvements, uninterrupted execution, production readiness, or mature multi-human and multi-repository collaboration.

## 0.1.0-alpha.30

- Added staged Context Capsules and explainable advisory execution routing that keep context selection, model guidance, Position authority, and actual execution as separate decisions. Temple still does not launch Providers or switch models automatically.
- Added deterministic evaluation controls and retained matched comparisons for routing, context acquisition, and representative multi-repository work. Results remain bounded and mixed; this release makes no universal Token, latency, cost, or productivity claim.
- Expanded repository federation, portfolio views, and multi-repository coordination evidence while keeping each repository authoritative for its own lifecycle and retaining real multi-machine and enterprise qualification as future work.
- Hardened the AI-assisted Core Path, cold recovery, lifecycle evidence, exact-revision checks, and branch/provenance boundaries through clean-room rehearsals and Independent QA.
- Added project-owned Evidence Profiles and a value-redacted publication audit, then normalized current self-host evidence while preserving historical proof and an explicit binary-review boundary.
- Published a narrow public Alpha with an exact GitHub prerelease and npm `next` package boundary; production deployment, npm `latest`, and broad performance claims remain outside this release.
- Updated the optional Archify adapter to upstream `v2.16.0` and disclosed a deterministic downstream `fast-uri` `3.1.7` security override while preserving clean-source, license, per-file digest, and no-automatic-execution guarantees.

## 0.1.0-alpha.29

- Added adaptive first-run repository integration onboarding: AI-assisted initialization inspects existing policy, asks only about consequential gaps, records a project-owned vendor-neutral routing summary, and never imposes GitHub Flow or mutates hosting settings.
- Added an installed-Chrome Management Console regression gate covering semantic navigation, live-state labels, keyboard traversal, reduced motion, console failures, horizontal overflow, clipping, and collisions across four viewports. It runs as local release evidence, and the pinned development dependency does not download or package a browser.
- Changed Codex task-title suggestions to put a bounded short outcome before Position and Agent Identity, added an explicit idempotent registry refresh command, and kept Work Item and thread IDs—not mutable titles—as canonical identity.
- Reworked the English, Japanese, and Traditional Chinese README files as human-facing entry points, added restrained engineering diagrams for desktop and narrow screens, explained Temple-specific Skills and terminology, and kept deeper architecture in focused documentation.
- Added the deterministic matched-model advisory and its honest calibration boundary: it compares qualified evidence but cannot launch work, switch a model, spend Credits, or authorize a release.
- Added explicit Off, on-demand, and managed-local Usage observation modes. The opt-in macOS service is clone-local, reversible, preserves post-start coverage gaps, exposes only read-only private viewers, and removes local runtime paths from those private responses while retaining loopback diagnostics.
- Raised the minimum runtime to Node.js 24, moved complete and browser verification to exact-revision local evidence, and reduced ordinary GitHub Actions to one five-minute Node.js 24 repository gate. The package keeps an enforced runtime and public-documentation allowlist, immutable Action revisions, and the OSS contribution, governance, security, ownership, and intake files.
- Prepared the first public-Alpha candidate as a GitHub Release-first distribution while retaining explicit gates for private moderation, independent new-user adoption, GitHub protections, repository visibility, the immutable tag, the Release itself, and any later npm publication.

## 0.1.0-alpha.28

- Added collaboration v2 with immutable Human Principal lifecycle, duplicate-safe display names, append-preserving sponsorship, evidence-qualified Position memberships, scoped Human Authority Grants, temporary Bootstrap Owner retirement, configurable governance recovery, and explicit v1 migration.
- Added clone-local actor binding under the Git common directory with Solo self-assertion, external and step-up evidence classes, mode-`0600` storage, and no credential or repository retention.
- Reworked Team into Responsibilities, People & Agents, and Authority without a Human Principal hierarchy; added governance and qualification projection while redacting Principal, sponsorship, grant, trustee, and local-binding detail from private viewers.
- Split collaboration validation into automated, simulated Collaborative, Real Collaborative, representative-pilot, and High-Assurance gates. Disposable-clone simulation cannot satisfy the retained real multi-human gate.
- Preserved one default Assignment per Position, unlimited evidence-qualified membership pools, Developer/Independent-QA separation, Git-visible cross-clone conflict handling, and the Human-approved Skill promotion boundary.

## 0.1.0-alpha.27

- Added project-owned repository federation state, a read-only federated portfolio contract, and Draft 2020-12 schemas with explicit project and generated ownership.
- Added upgrade-safe exclusive creation that preserves existing federation registries byte for byte, plus Phase 4 capability flags for backup retention, redacted audit export, usage qualification, provider attachment outcomes, repository federation, and read-only portfolios.
- Added shared CLI surfaces for digest-bound backup-set retention, bounded audit export, federation validation, and coordinator-only portfolio generation with an explicit `--allowed-root`; the actual generated portfolio path is schema-validated end to end.
- Closed the bounded local Phase 4 release line with an isolated recovery/retention/audit rehearsal, a two-participant current-to-unknown federation rehearsal, truthful zero-observation usage qualification, full repository verification, and fresh exact-revision Independent QA.
- Corrected the final Dashboard observation boundary so terminal Work Items use `tested_revision` and retain older evidence as queryable history without firing stale-evidence alerts; nonterminal stale evidence remains actionable.
- Preserved explicit limits: federation remains a local read-only projection, participant repositories retain lifecycle authority, and this release does not claim production, multi-machine, protected-branch, or enterprise validation.

## 0.1.0-alpha.26

- Added read-only `usage preflight` inspection for registered-task topology, Codex Provider readiness, detailed thread-usage coverage, correlation qualification, and the next bounded action.
- Added an explicit `--probe-codex-account` capability check for `account/usage/read`; output retains only availability, field names, bucket availability and count, and latency while labeling all account activity `account-wide` and `unallocated`.
- Corrected the Codex App Server lifecycle so completed tasks and tasks attached to terminal Work Items receive bounded history reconciliation but are never resumed as live subscriptions; archived tasks remain detached, while active, waiting, and attention tasks on nonterminal Work Items keep the live-resume path.
- Added the documented post-initialize notification plus deterministic coverage for task topology, terminal history-only behavior, detailed usage, account-probe success and failure, privacy, and fail-closed attribution.
- Preserved explicit limits: no account total is assigned to a project or Work Item, no model call is made to count Tokens, no savings baseline is claimed, and recommendation, pricing, model switching, spending, and lifecycle mutation remain disabled.

## 0.1.0-alpha.25

- Added a managed seven-scenario adversarial policy catalog covering false completion, wrong revision, self-approval, unauthorized external action, stale scope, context loss, and notification noise across Solo, Collaborative, and High-Assurance profiles.
- Added fail-closed `evaluation run` scoring for prevented, detected, recovered, unknown, and escaped outcomes, including gate, revision, duty-separation, external-authority, recovery, rework, human-intervention, and notification measures.
- Added provider usage attribution for every provable Work Item, Position, observed lifecycle stage, task, attempt, provider, model, reasoning, service-tier, context, provenance, quality, and outcome dimension; unavailable values remain explicit rather than inferred.
- Added `usage report` with provider-delta aggregation, usage-driver groups, unknown-dimension counts, generated baseline output, privacy declarations, and unknown monetary cost without an approved price source.
- Added schemas, a project fixture template, profile fixtures, negative fail-closed coverage, CLI and upgrade capability flags, and operating documentation.
- Corrected Dashboard terminal Work Item semantics and made optional Codex history synchronization non-blocking and bounded before beginning Phase 4B.
- Preserved explicit limits: no Token or cost savings are claimed, recommendation and automatic routing are unimplemented, fixtures do not replace live exercises, and Phase 4B remains open until at least ten real varied Work Items establish a longitudinal baseline.

## 0.1.0-alpha.24

- Added a transparent versioned backup format for project-owned Temple state with explicit inclusions and exclusions, installed-version and Git metadata, sorted file records, modes, sizes, per-file SHA-256 checksums, and a deterministic content digest.
- Added `backup create` and `backup inspect`; creation stages outside the worktree and publishes only after complete payload verification, while inspection rejects missing, extra, linked, special, oversized, or checksum-mismatched content.
- Added mandatory read-only `restore preview` with project and installed-version compatibility checks, create/replace/identical actions, preserved target-only files, and a content-derived digest that invalidates stale plans.
- Added consent-gated `restore apply` with durable before-images and an external transaction ledger, automatic rollback for ordinary errors, and `restore recover` that refuses to overwrite changes made after an interruption.
- Added recovery CLI, boundary, tampering, stale-plan, compatibility, crash-injection, and post-crash human-change coverage plus operating documentation and Phase 4 status updates.
- Preserved explicit limits: this is local alpha recovery for Temple-owned organization state, not an encrypted or remote backup, full repository or application-data recovery, distributed transaction system, or production disaster-recovery claim. Clean-environment data-bearing restore and migration rehearsal remain Phase 4A exit evidence.

## 0.1.0-alpha.23

- Added explicit toolkit-only self-host initialization with a recorded source/project boundary, narrowly allowlisted byte-identical bootstrap adoption, doctor validation, and end-to-end refusal tests for ordinary or misplaced targets.
- Began Temple-on-Temple dogfooding without placing project Agent names or canonical work state into `project-overlay/`.
- Reorganized documentation by reader purpose and reworked the trilingual README around solo, team, and enterprise use cases, progressive disclosure, a compact operating diagram, evidence-bound claims, and future benchmark reporting.

## 0.1.0-alpha.22

- Reworked the trilingual public README as a human-first product entry, replaced the historical roadmap narrative with delivered/now/next/later views, and added a categorized documentation map with explicit guide, ADR, validation, research, pilot, changelog, and future generated-site boundaries.
- Added change-aware single-job CI, fast and full local verification commands, conservative documentation-only detection, lockfile-strict CI installation, documentation link validation, and a testing strategy that keeps live or release validation separate from ordinary pull requests.
- Added three authority-separated Human Inbox queues for still-live runtime requests, local business-fact proposals, and revision-bound Human Principal governance decisions. None of the three can substitute for another authority class or advance a lifecycle gate by itself.
- Added a loopback-only command gateway with same-origin and per-session-secret checks, bounded JSON requests, named routes, idempotency keys, and refusal of arbitrary mutation endpoints.
- Added explicit business-fact incorporation and High-Assurance governance checks for current state, exact candidate revision, active Principals, approval counts, and Developer-sponsor independence.
- Added an opt-in, read-only GitHub PR and Check Runs provider bound to one exact head SHA, environment-only credentials, ETag and rate-limit visibility, wrong-head degradation, deterministic fixtures, and a separate explicit normalized-evidence capture step.
- Added responsive Human Inbox and governance surfaces to the local dashboard and corrected mobile-width overflow found during headed browser validation.
- Added Phase 3C documentation and regression coverage. Repository verification passed all 129 tests at the feature revision.
- Preserved explicit limits: no live interactive Codex permission or business-question round trip and no live GitHub PR/Checks integration were forced; GitHub writes, remote access, long-duration soak, crash-at-every-write-point, and large multi-machine operation remain unimplemented or `not_run`.

## 0.1.0-alpha.21

- Added a provenance-aware live Observer that combines canonical repository state with generated runtime telemetry without transferring lifecycle or gate authority to the control plane.
- Added a pinned, capability-proven Codex App Server provider with initialization, bounded thread observation, explicit resume, disconnect reconciliation, safe plan and diff summaries, and in-memory-only runtime requests.
- Added stateful conditions for provider health, scope conflicts, orphaned runtime work, and explicit usage-budget anomalies, including cooldown and unknown-state handling that avoids fabricated certainty.
- Expanded the loopback HTTP/SSE dashboard with live provider capability labels, runtime freshness, operational metrics, canonical-versus-observed timeline provenance, and honest registered-only or unknown task states.
- Added Phase 3B documentation and regression coverage. Repository verification passed all 122 tests at the feature revision, and headed browser validation completed without console errors or warnings.
- Preserved explicit limits: Human Inbox commands and GitHub evidence remained Phase 3C work; universal Codex Desktop visibility, long-duration soak, large-journal performance, cross-clone convergence, remote access, and multi-machine validation remained outside the increment.

## 0.1.0-alpha.20

- Added a versioned normalized control-plane event model and replay journal below the Git common directory, with stable identities, monotonic cursors, bounded redacted data, checkpoint retention, single-writer exclusion, and linked-worktree state sharing.
- Added project-owned control-plane configuration and schemas, upgrade-safe seeding, provider capability contracts, canonical repository and deterministic fixture providers, and recoverable rebuild archiving.
- Added a loopback-only read surface for health, canonical snapshots, and SSE replay while explicitly rejecting mutation requests and preserving repository files as lifecycle authority.
- Added Phase 3 design, work-item, research, ADR, operating, and usage documentation plus Phase 3A regression coverage. Repository verification passed all 118 tests at the feature revision.
- Preserved explicit limits: the live Codex provider, Human Inbox, GitHub evidence, remote access, cross-clone consensus, long-running soak, and broader performance claims were not part of this foundation increment.

## 0.1.0-alpha.19

- Added Pack manifest v2 with explicit Skill entrypoints, references, scripts, assets, dependencies, provenance, compatibility metadata, full lock metadata, and checksum-safe install, upgrade, and removal.
- Added Draft 2020-12 runtime schema validation with exact document and instance paths plus a managed migration registry and lock-backed baseline/applied history.
- Added atomic Learning CLI operations, explicit v1-to-v2 migration, Lesson-to-Practice derivation, revalidation history and due/contradicted signals, Observer attention, and deterministic hit-rate/MRR evaluation.
- Added a project-owned Retrieval configuration and injectable local-hybrid provider boundary with provenance, reciprocal-rank fusion, privacy declarations, and deterministic failure fallback; no model, embeddings, vector database, daemon, or remote search is installed.
- Made High-Assurance selectable behind two-Principal, full-sponsorship, Developer/Independent-QA, and Developer/Release-Manager separation prerequisites. New High-Assurance Work Items record a risk tier and enforce scaled UI, normalized exact-revision evidence, rollback, and independent approval gates.
- Added an opt-in Archify adapter that accepts only an exact local Git checkout at the pinned MIT-licensed revision, installs into an isolated project-owned directory, records file digests, detects drift, and degrades safely when absent. It performs no download or execution.
- Added status v9, capability flags, ADR-0024 through ADR-0026, extension, High-Assurance, Archify, Learning, Retrieval, architecture, usage, roadmap, trilingual README, and Alpha.19 validation documentation.
- Bound High-Assurance to each Work Item so later profile changes cannot bypass exact-revision, evidence, rollback, or approval gates; `doctor` rejects derived-contract drift and risk severity mapping is explicit.
- Hardened the Archify adapter against dirty pinned checkouts, unsafe or duplicate manifest paths, symbolic links, and unrecorded installed files; local-hybrid semantic ranking can no longer replace canonical repository content.
- Kept retrieval and status inspection read-only when a legacy project has not yet received its project-owned retrieval configuration.
- Added the required `npm ci` clean-checkout prerequisite to all three README entry points, the usage guide, and `$temple-init` after clean-source validation exposed the stale dependency-free setup sequence.
- Preserved explicit limits: real multi-human/multi-machine contention, large-repository retrieval, configured local semantic infrastructure, regulated audit acceptance, external writes, deployment, and publication remain `not_run` or not performed.

## 0.1.0-alpha.18

- Added a project-owned normalized Evidence Registry and local adapters for exact Git revisions, supplied test observations, supplied runtime observations, explicitly unverified claims, risks, and rollback procedures.
- Added content-addressed repository artifacts, exact commit resolution, result-consistency checks, and doctor validation for registry structure, Work Item references, missing artifacts, and digest drift.
- Added a read-only Observer projection for active, blocked, QA-pending, approval-pending, and queued work, with revision-staleness, failed evidence, unverified claim, open high-risk, approval, and runtime-recovery attention.
- Added generated `.ai-org/views/observer.json` and static `.ai-org/views/overview.html`; `observe --no-write` changes no files, and neither mode exposes mutation or approval controls.
- Added ADR-0023, evidence and Observer guidance, managed observation templates and schema, upgrade-safe project-owned seeds, and end-to-end tests.
- Preserved authority boundaries: evidence capture never runs the observed command, satisfies a gate, writes an external tracker, performs a production action, or replaces Independent QA.

## 0.1.0-alpha.17

- Added a project-local `templew.mjs` launcher and `temple.cli-bootstrap/v1` lock contract that pins the framework version and, from a clean source checkout, the exact Git source revision. Development overrides are accepted only after an exact version check.
- Added lifecycle-stage Discipline and shared-resource requirements, project-owned resource definitions and reservations, capacity-aware wave construction, status and doctor observability, and explicit automatic release at terminal worker state.
- Added atomic `parallel prepare` as the claim-before-worker boundary. It validates a fresh deterministic plan, records claim, resources, and a runtime reservation together, restores touched state on failure, and uses per-entry fingerprints so every member of the same verified first wave can be prepared safely.
- Added a runtime-worker registry that distinguishes internal subagents from user-owned Codex tasks. Internal workers attach a runtime ID without entering the task registry; user tasks attach through `task register --worker-id` and remain visible as app tasks.
- Added ADR-0022, runtime-coordination documentation, managed schemas, status v8 projections, upgrade-safe project-owned seeds, trilingual README updates, and end-to-end tests for bootstrap mismatch, stage routing, capacity, rollback, multi-member preparation, runtime correlation, resource release, and stale-plan rejection.
- Kept lifecycle authority explicit: worker completion does not release an attached claim, create a handoff, advance workflow, certify Independent QA, or perform an external action. Real multi-machine contention remains retained and `not_run`.

## 0.1.0-alpha.16

- Added `temple parallel plan` for all active Work Items or one parent's recursive descendants, with deterministic dependency-safe waves, affected-path conflict separation, optional worker limits, and explicit active, sequential, and blocked dispositions.
- Added plan-only dispatch manifests with bounded Context Capsule commands, suggested task titles, Agent and Integration Owner identity, base revisions, paths, dependencies, and explicit proof that planning created no task, claim, or external action.
- Added repository-wide source fingerprints, stale-plan warnings in status v7 and doctor, and per-Work-Item parallel disposition in Context Capsules. Only the first wave of a fresh plan is immediately dispatchable, and every join requires replanning.
- Strengthened overlap resolution so an individual Work Item must name the exact conflict ID and a same-wave group exception requires bidirectional acknowledgement.
- Updated the core `$temple-work` Skill and Position instructions for parallel-by-default execution when scope is already authorized and runtime capacity exists, safe sequential fallback, explicit claims and task registration, and Integration Owner evidence joins.
- Added ADR-0021, parallel-orchestration documentation, trilingual README entry points, managed schema and capability flags, upgrade coverage, the hidden `temple chamber` easter egg, and focused automated tests for waves, dependencies, conflicts, capacity, blockers, no-write behavior, freshness, status, doctor, and context.
- Completed the retained greenfield cold-task recovery test in the private IdeaDock repository. A fresh task recovered product and organizational state without an old-chat summary, consumed a three-worker wave, joined exact revisions, rebuilt stale plans, and closed the first slice after distinct Quality Evaluation and Independent QA runs.
- Marked the Phase 1.5 exit gate complete with a `passed_with_limits` framework result. Clean-host CLI bootstrap, internal-subagent task correlation, lifecycle-stage discipline eligibility, shared Simulator scheduling, and real multi-human or multi-machine execution remain explicit follow-up scope rather than implied capability.

## 0.1.0-alpha.15

- Added a project-owned external-tracker contract with `repository-only`, `linked-tracker`, and `externally-planned` profiles plus parent-only, team-visible, and full mapping granularity.
- Separated company tracker items, Temple Work Items, and Codex tasks; root Work Items default to team-visible while child decomposition defaults to internal and inherits parent references only as context.
- Added explicit field ownership, provider and mapping validation, bounded normalized observations, reconciliation plans, project-owned evidence artifacts, generated tracker views, and protected lifecycle behavior that cannot be advanced by an external completion.
- Added tracker CLI commands for configuration, mapping, read-only inspection, planning, and explicit repository reconciliation; GitHub Issues supports bounded live reads through `gh`, while Jira and generic providers accept reproducible manual observations.
- Extended init, upgrade, doctor, status v6, Context Capsules, managed policies and Position instructions, trilingual README entry points, architecture, usage, collaboration guidance, ADR-0020, and end-to-end tests. This release performs no external tracker writes and stores no credentials.

## 0.1.0-alpha.14

- Added a project-owned specification index for product charters, requirements, Feature Specs, UX flows, UI contracts, API contracts, and technical designs, with explicit repository, external, derived, and unresolved legacy authority.
- Added revisioned `spec_refs`, `ux_refs`, `ui_refs`, and `contract_refs` plus Work Item `ui_delivery_mode`; approved current contracts are required at their lifecycle boundaries and stale references block later delivery until intentionally repinned.
- Added four explicit UI outcomes: `not-applicable`, code-first, preview-first, and design-led. Figma remains optional, while preview-first and design-led require an approved UI contract reference and every interface mode retains runtime review.
- Added contract-guided iterative product-specification guidance, enterprise federated/hybrid/Temple-native adoption, migrate-on-touch rules, tool-neutral UI interaction contracts, managed starting templates, and ADR-0019.
- Extended init, upgrade, doctor, status v5, Context Capsules, managed capabilities, repository checks, and end-to-end tests while keeping the specification index project-owned and external verification offline.

## 0.1.0-alpha.13

- Added selectable Solo and Collaborative profiles while reserving High-Assurance for later validation.
- Added Human Principals, Agent sponsorship, Position Membership pools, technical Disciplines, and Principal-backed Work Item claims without changing Position authority or default Assignments.
- Added collision-resistant Collaborative Work Item IDs, parent and dependency relationships, shared-contract and integration fields, deterministic parallel-readiness checks, and affected-path conflict handling.
- Extended init, upgrade, doctor, status v4, templates, schemas, documentation, and tests, while retaining large multi-human and multi-machine validation as explicitly `not_run`.

## 0.1.0-alpha.12

- Added Progressive Context Routing with a project-owned Context Map and generated work-item Context Capsules that route Agents to bounded canonical sources instead of treating chat or generated views as truth.
- Added `temple capability list/find` and a generated Capability Registry that observes core, optional-pack, and project-owned repository Skills without silently adopting extension files into `temple.lock`.
- Added `--affected-path` and `--context-ref` to work-item creation, safe pre-write validation, and overlap warnings for non-terminal work items that may edit the same scope.
- Added the local `repository-deterministic` Retrieval Provider plus a versioned provider contract for future semantic or hybrid adapters; this release installs no model, embeddings, vector database, daemon, or remote retrieval service.
- Extended doctor, status v3, upgrade migration, schemas, installed Agent instructions, trilingual README, architecture, usage, roadmap, ADR-0017, repository checks, and end-to-end tests for the new routing boundary.

## 0.1.0-alpha.11

- Added UI Designer as the tenth stable Position while retaining the lean five-Agent-Identity configuration; Product Manager, UX Designer, and UI Designer initially share the Product Design Identity.
- Defined code-first, preview-first, and design-led UI delivery modes so pre-implementation artifacts scale with risk, collaboration cost, and visual sensitivity rather than becoming a universal requirement.
- Added a managed, tool-neutral UI design policy and UI design-brief template. Figma is supported as one option but is not a core dependency; every mode still requires runtime visual review.
- Added a deterministic upgrade migration that preserves an existing UI Designer Assignment or assigns the Position to the single active UX Designer Identity, stopping safely when ownership is ambiguous.
- Added ADR-0016, a public UI design guide, aligned trilingual README and operating documentation, repository checks, and migration tests.

## 0.1.0-alpha.10

- Added the Engineering Learning Loop as a governed path from work evidence to Lessons, validated Practices, and optional promotion into the appropriate mechanism.
- Added a compact project-owned `.ai-org/learning/index.json`, managed Lesson and Practice templates, strict metadata and record-reference validation in `temple doctor`, and learning counts in `temple status`.
- Preserved learning across re-init and upgrade without adding it to framework-managed files; older installations receive only an empty seed when the index is missing.
- Clarified Position responsibilities, retrieval guidance, privacy and cross-project boundaries, and the distinction between a retrospective, Lesson, Practice, Skill, automated check, ADR, and instruction.
- Kept the retrospective Skill, Learning CLI, semantic retrieval, automatic promotion, and cross-project synchronization as unshipped candidates pending real project validation.

## 0.1.0-alpha.9

- Repositioned Temple as an **AI Development Organization Framework** spanning product intent, organization and authority, engineering methods, work orchestration, verification and delivery, and durable state and observability.
- Added and independently forward-tested the core `$skill-authoring` Skill and public project-extension guide with discriminating triggers, explicit authority, progressive disclosure, dependency and provenance disclosure, scenario design, completion-scope limits, and a validation ladder.
- Accepted ADR-0013 and separated four capability distribution classes: core, official pack, project extension, and third-party extension. Candidate development Skills remain preserved without expanding every project's default context.
- Made `temple.lock.managed_files` exact membership authoritative. Re-init, pack installation, removal, and upgrade now refuse to silently adopt or overwrite late untracked collisions, use exclusive creation and lock rechecks, and roll back earlier file mutations when a later operation fails, while unique project Skills remain untouched and untracked.
- Aligned the English, Japanese, and Traditional Chinese READMEs, Vision, Roadmap, architecture, usage, capability catalog, and installed instructions with the scalable and extensible framework contract and its current alpha limits.

## 0.1.0-alpha.8

- Added `temple work-item unresolved` for read-only listing plus exact-match resolution, merge, and deduplication under the project mutation lock; invalid or overlapping requests stop before writing and append evidence only when state changes.
- Persisted the Developer candidate revision during handoff so status can project the candidate before release closeout, while keeping Git-object verification as a later evidence-adapter responsibility.
- Added directly copyable post-init doctor and status commands for POSIX shells and PowerShell, using the active Node and CLI paths.
- Added the independently implemented core `$project-documentation` Skill and forward-tested it against the public README redesign; the audit corrected stale capability claims, prerequisites, private-repository access, verification, links, and revision wording.
- Replaced the oversized README with concise English, Japanese, and Traditional Chinese entry points. English is canonical; all other toolkit documentation is now English under ADR-0012 and an automated language check.
- Strengthened doctor and CLI handling for malformed unresolved-item data and added focused mutation, idempotency, command-copyability, candidate-projection, and Skill-routing tests.

## 0.1.0-alpha.7

- Completed the first greenfield lifecycle pilot with FlowDeck and explicitly froze it as a Temple validation sample rather than extending it into a formal product.
- Added a pilot retrospective that separates proven initialization, product definition, Build Quality, and exact-revision closeout from unproven recovery in a new Codex task, task registry behavior, and `$project-documentation`.
- Accepted ADR-0011 and added the pilot purpose, stop condition, excluded follow-on work, and post-closeout stop rule to installed instructions and the operating contract.
- Recorded the next Phase 1.5 hardening work: unresolved-item resolution, candidate-revision projection, and CLI discoverability. One system-fixture issue does not justify expanding the Skill set.
- Updated the roadmap, usage guide, capability catalog, Skill policy, and scenario evidence so that FlowDeck closeout is no longer misreported as completion of all Phase 1.5 work.

## 0.1.0-alpha.6

- Completed the second existing-repository pilot with AiPet `WI-0001`: Simulator lifecycle, six tests, four pieces of UI evidence, clean detached exact-revision Independent QA, and release closeout.
- Organized development capabilities from the Matt Pocock catalog into five optional packs: Build Quality, Architecture, Review, Exploration, and Git and Improvement. Pilot evidence selected `tdd` and `diagnosing-bugs` as the first Temple-native implementation direction.
- Added `codebase-design` and `retro` candidates and explicitly rejected overly broad, in-progress, Claude-specific, or Node-specific Skills as generic core capabilities.
- Added the opt-in Build Quality pack with independent implementations of `$tdd` and `$diagnosing-bugs`; core init does not install it by default.
- Added `temple pack list/install/remove`, a pack manifest, `temple.lock` pack metadata, and checksum-safe install, upgrade, re-init, and removal boundaries.
- Verified that dry-run does not write, conflicts do not produce partial installation, modified pack files are not overwritten or removed, and pack scenarios do not become confused with core Skills.

## 0.1.0-alpha.5

- Preserved `project-documentation` as a Phase 1.5 core candidate, explicitly separated human-facing README and project documentation from AI-facing instructions, and recorded pinned provenance and licenses for two external reference implementations.
- Merged two overlapping interview Skills into `$decision-interview` with conversational and evidence-backed modes. Upgrade removes the old managed Skill only when its checksum is unchanged.
- Narrowed `$temple-work` to explicitly authorized lifecycle mutation and added read-only and persistence authority boundaries to instructions, Position configurations, and decision and domain Skills.
- Added a canonical Skill registry, an exact repository Skill-set check, a Skill scenario matrix, and upgrade-removal tests.
- Preserved Matt Pocock's `research`, `resolving-merge-conflicts`, `wayfinder`, and `triage`, plus OWASP security review, as tiered candidates without expanding core installation directly.

## 0.1.0-alpha.4

- Changed repository identity to `temple-ai-dev-org`, renamed the central installation source from `template/` to `project-overlay/`, and preserved upgrade compatibility with the legacy package identity.
- Renamed interview Skills to the neutral `$decision-interview` and `$evidence-backed-decision-interview`; upgrade removes an old managed Skill only when its checksum is unchanged.
- Added an independently implemented `$domain-modeling` Skill and a project-owned domain-glossary template for Phase 1.5 ubiquitous-language, boundary, and invariant work.
- Added a capability catalog and Skill design policy that preserve TDD, diagnosis, prototype, review, and architecture candidates without installing an entire external catalog into every project.
- Added the MIT License, pinned provenance for Matt Pocock Skills, ADR-0008, and open-source adoption boundaries.

## 0.1.0-alpha.3

- Added the Phase 1.5 Greenfield Project Bootstrap Pilot to the roadmap after AiPet portability validation and before the Phase 2 operational MVP.
- Explicitly separated the central toolkit name from project identity: Temple remains the CLI and technical namespace, while project-facing text uses the project name or AI development organization.
- Adopted project-native wording in status views, the operating contract, instructions, Skills, Agent descriptions, and release closeout.
- Added ADR-0007 to record the long-term boundary between compatibility identifiers and project language.

## 0.1.0-alpha.2

- Added the `work-item create`, `handoff`, named-gate `transition`, and `close` CLI commands.
- Added the Codex task and thread registry, stable title suggestions, revisions, attention signals, and archive readiness.
- Added a short-lived project lock for canonical mutations so parallel CLI processes do not lose work-item, event, or task updates.
- Upgraded `status` to v2 with work-item owner, Agent, task, recent events, and observation signals.
- Added checksum-aware `upgrade`; managed conflicts stop before writing and project-owned state is preserved.
- Added `$temple-work`, release-record, manager-closeout, and task-registry templates.
- Completed the first real low-risk pilot with the English Learning Inbox Safari Share Extension.

## 0.1.0-alpha.1

- Created the three-layer Position, Agent Identity, and Assignment model.
- Added the `init`, `doctor`, and `status` CLI commands.
- Added two portable grill Skills and nine Codex Position configurations.
- Added managed, project-owned, and generated boundaries plus `temple.lock`.
- Added the optional Archify adapter contract, tests, and CI.
