# Contract goldens

`NAME.json` holds the Node result of every `contract` step in
`../script/NAME.txtar`, so the Go entry can be compared with Node without
running Node. The goldens were recorded from the Node CLI 2.x at commit
776ed937 (Workkeel 2.1.0) with Node 24.20.0; each file names the versions in
its `source` field.

## Modes

`WORKKEEL_CONTRACT_MODE` chooses how `go test ./cmd/workkeel/ -run TestScripts`
runs a contract step:

| Mode | Runs | Compares |
| --- | --- | --- |
| `replay` (default) | Go | Go with the golden |
| `check` | Node and Go | Node with Go (as before goldens), Go with the golden, live Node with the golden (drift) |
| `record` | Node and Go | Node with Go, then writes the goldens |
| `live` | Node and Go | Node with Go only; goldens are not used |

Steps that are not `-native` still hand off to Node through the Go entry
until that hand-off is removed, so `replay` still needs Node for them.

After each step the harness writes `$WORK/contract-node.stdout` and
`$WORK/contract-go.stdout`, both runs' stdout in golden form, for scripts
that inspect the two answers (contract-old-data.txtar). Scripts can use the
`[node-live]` condition, true in every mode but `replay`, to confirm stored
Node answers against live Node (native.txtar).

The Go unit tests that compare with Node modules (`internal/native`,
`internal/jsv`) keep Node's answers in `testdata/node-answers/TEST.json` of
their package; `WORKKEEL_NODE_ANSWERS=replay|check|record` works the same way
(see `nodeanswers_test.go`). `TestMutationLockSharedWithNode` tests Go and a
running Node together, so it always runs Node.

## Re-recording

Record only from the Node CLI version the goldens are meant to freeze, with
the Node version above:

```sh
WORKKEEL_CONTRACT_MODE=record go test ./cmd/workkeel/ -run 'TestScripts' -count=3
WORKKEEL_CONTRACT_MODE=check  go test ./cmd/workkeel/ -run 'TestScripts'
UPDATE_SCRIPTS=1 WORKKEEL_CONTRACT_MODE=record go test ./cmd/workkeel/ -run 'TestScripts/native$'
WORKKEEL_NODE_ANSWERS=record go test ./internal/native/ ./internal/jsv/
WORKKEEL_NODE_ANSWERS=check  go test ./internal/native/ ./internal/jsv/
```

Record mode needs `-count` of at least 2 (3 is the convention): each script
runs that many times and a golden is written only after all its runs pass.
Words that differ between the runs (Git commit IDs over generated records,
hashes over records with times, durations between earlier steps) become
`<volatile-N>`, bound to the starting files where they held the value;
everything else is kept exactly. When two stored times happen to be equal in
every recording, a slot lists both places, so two recording sessions can
differ in such lists; replay accepts either. Review the
diff of the goldens before committing; a new `<volatile-N>` needs a reason.
A single script can be re-recorded with `-run 'TestScripts/NAME$'`.

## Golden form

The goldens hold the comparison's own normalization plus what makes them the
same on every run (see `contract_golden_test.go` for the exact rules):

- `<timestamp>`, `<claim-id-N>`, `<history-hash-N>`: values the step generated
  (as in a live comparison).
- `<stored-claim-id-N>`, `<stored-history-hash-N>`: values an earlier step
  generated and stored; fixture values from the script stay exact.
- `<time@t:PATH#K|...>`: a time an earlier step stored: replay requires the
  value the step's starting files hold at that place (the K-th time in PATH).
  A slot lists every place that held the value in all recordings (at most
  two); each holds the same value, so either may be the one the run copied.
- `<since:T>`: an ongoing lifecycle's elapsed time as the instant T it was
  measured from (the task's stored start, bound as above);
  `<phase-since:MS>`: the same for the current phase, in milliseconds, which
  is computed from earlier phases and stays an unbound word.
- `<now-env:NAME>`, `<now-env:NAME-7d>`: the time a `now-env NAME` command set,
  or a whole number of days before or after it; `<run-time>`: any other time
  from this run's clock (from the script's start to two hours later) that the
  starting files do not hold. Times from the script file stay exact.
- `<now-env:NAME local@ZONE> GMT+9`: the long en-US form (`Tuesday, December 1,
  2026 at 7:00:00 p.m. GMT+9`) of a `now-env` time read in the step's
  `--timezone` ZONE, followed by the zone name as written; replay requires
  the exact wall-clock reading and name. In a zone with summer time, a name
  equal to the zone database's abbreviation for that instant (`EST`, `EDT`)
  is `<zone-abbr>`, so the golden holds in either season. Without a zone ID
  the offset is kept instead (`<now-env:NAME local+09:00> GMT+9`).
- `$WORK`: the script's work directory; `workkeel-mutation-<lock:DIR>.lock`:
  the mutation lock of the project at `$WORK/DIR`.
- `<volatile-N>`: a word that differed between recordings; replay accepts any
  word there, and every `<volatile-N>` with the same N in a step must hold the
  same value. `<volatile-N@w:PATH#K|...>`: such a word (eight characters or
  more, with a digit, such as a commit ID) that the starting files held at
  that place in every recording; replay requires that value.

## Known limit

Go's clock and IDs are not under the test's control, so `replay` checks some
time-derived values by form only: a `<volatile-N>` that is not bound (a
current phase's start, a commit ID or fingerprint over records with times),
`<phase-since:MS>`, and which of two places a `<time@...|...>` slot copied
when both held the same millisecond. `check` still compares these exactly
with live Node, so run it after changes while Node remains.

A step stores the exit code, stdout, stderr, the files the Node run changed,
added (`files`) or removed (`removed`), and the mutation locks before and after
the run. Unchanged files are compared with the step's starting files. Text that
is not UTF-8 is stored as `{"base64": ...}`.
