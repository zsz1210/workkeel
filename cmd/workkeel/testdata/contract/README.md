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
`<volatile-N>`; everything else is kept exactly. Review the
diff of the goldens before committing; a new `<volatile-N>` needs a reason.
A single script can be re-recorded with `-run 'TestScripts/NAME$'`.

## Golden form

The goldens hold the comparison's own normalization plus what makes them the
same on every run (see `contract_golden_test.go` for the exact rules):

- `<timestamp>`, `<claim-id-N>`, `<history-hash-N>`: values the step generated
  (as in a live comparison).
- `<stored-claim-id-N>`, `<stored-history-hash-N>`: values an earlier step
  generated and stored; fixture values from the script stay exact.
- `<since:T>`: an ongoing lifecycle's elapsed time or current phase, as the
  instant T it was measured from.
- `<now-env:NAME>`, `<now-env:NAME-7d>`: the time a `now-env NAME` command set,
  or a whole number of days before or after it; `<run-time>`: any other time
  from this run's clock (from the script's start to two hours later), stored
  times of earlier steps included. Times from the script file stay exact.
  ` local` marks the long en-US form (with its zone name).
- `$WORK`: the script's work directory; `workkeel-mutation-<lock:DIR>.lock`:
  the mutation lock of the project at `$WORK/DIR`.
- `<volatile-N>`: a word that differed between recordings; replay accepts any
  word there, and every `<volatile-N>` with the same N in a step must hold the
  same value.

A step stores the exit code, stdout, stderr, the files the Node run changed,
added (`files`) or removed (`removed`), and the mutation locks before and after
the run. Unchanged files are compared with the step's starting files. Text that
is not UTF-8 is stored as `{"base64": ...}`.
