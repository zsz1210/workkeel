# Contract goldens

`NAME.json` holds the expected result of every `contract` step in
`../script/NAME.txtar`. `go test ./cmd/workkeel/ -run TestScripts` runs each
step with the Go `workkeel` command and compares it with its golden (see
`contract_test.go` and `contract_golden_test.go` for the exact rules). No
other program runs.

## How the goldens were made

The goldens were recorded in WOR-12 9a-6a from the Workkeel 2.x Node CLI
(2.1.0, commit 776ed937) with Node 24.20.0; each file names the versions in
its `source` field. At that time every step ran Node and Go from the same
starting files and had to agree, and the recording ran each script three
times: values that differed between the recordings (commit IDs over
generated records, hashes over records with times, durations) became slots
such as `<volatile-N>` or `<time@...>`, bound to the starting files where they
held the value.

The goldens are frozen. The tests no longer run the Node CLI (WOR-12 9a-6b;
its code leaves the repository in 9a-6b2), so they are not recorded again; a
change in Go's answer is a change against Workkeel 2.x and must be justified
and written into the golden by hand.

## Steps that hold Go's own answer

A step with `"answer": "go"` holds Go's answer instead of the recorded
Workkeel 2.x one (WOR-12 9a-6b1). These are the inputs that the Go entry used
to hand to the Node implementation (the DROP rows of the 2.x hand-off list)
and that Go now answers itself, plus one step whose starting state follows
from such an answer. The step's command, exit code, output and files are the
Go run's, recorded three times from Go the same way as above.

| Script | Steps | Workkeel 2.x (Node) | Go |
| --- | --- | --- | --- |
| contract-assess | 23 | the impact statement issue quotes V8's `JSON.parse` message | `Impact statement approval/text.md is not valid JSON` (G13) |
| contract-lifecycle-request | 107, 108, 109, 114, 115, 119 | a TypeError where the operation reads the odd field (`item.attempts.push is not a function`, ...); a null attempt (109) did not stop release; flag forms saved their CLI request first | `Unsupported task record: a field does not have the shape Workkeel writes`, exit 1, nothing written, no saved CLI request (G9) |
| contract-lifecycle-request | 120 | the CLI request saved by step 119 is reused | step 119 saved nothing, so this run saves it (follows from G9) |
| contract-parity-5c | 4-8, 10, 12, 13 | `Maximum call stack size exceeded`, or read normally at 300 levels | `Unsupported JSON: nested deeper than 256 levels`, exit 1, nothing written (G3) |
| contract-parity-5c | 36-42 | with PATH unset or empty, Git ran from libuv's default directories and the commands succeeded | `PATH is unset or empty, so git cannot be found; set PATH`, exit 1, nothing written (G1, 9a-K3) |
| contract-parity-5c | 46-48, 50, 51, 53, 54, 62 | TypeErrors on the odd record (`item.attempts.filter is not a function`, ...); cancel (51) succeeded | `Unsupported task record: a field does not have the shape Workkeel writes`, exit 1, nothing written (G9) |
| contract-rawbytes | 12, 13 | a PATH that is not UTF-8 was decoded; the decoded directory held a failing `git`, so no repository was found | the raw PATH is searched, the real `git` is found, and status and task new succeed (G1) |

`git` output over the `maxBuffer` limit is not in this list: Go now reports
it with the same catchable error as Node 2.x (`stdout maxBuffer length
exceeded`), so those steps keep their Node goldens.

## Goldens changed for Workkeel 3.0.0

WOR-12 9b changed the recorded goldens by hand where Workkeel 3.0.0 differs
from 2.1.0 only in its version, in the D10 field, or in values that follow from
them. Every other byte is still the recorded Workkeel 2.x answer.

- The CLI version: `workkeel.lock` files written by `init` and `upgrade` pin
  `3.0.0`; `upgrade` prints `"to": "3.0.0"` (and `"from": "3.0.0"` on a project
  this CLI set up); warnings carry `"cli_version":"3.0.0"`; the
  `cannot change a project pinned to` error and the `Run workkeel upgrade to
  move the project pin from ... to 3.0.0.` next action name `3.0.0`.
- `workkeel help advanced`: the compatibility line now reads "A CLI with the
  pinned major version (or 3.x with a 2.x pin) and not older than the pin is
  compatible."
- `runtime plan` (contract-runtime-skills, contract-inputs): the
  `transport_implementation` line is gone (D10).
- Pins that test a CLI older than the pin moved with the major version, so each
  still tests the same case: `pin-lock 2.9.0` is now `pin-lock 3.9.0` (in
  contract, -assess, -evidence-check, -lifecycle-request, -observe,
  -runtime-skills and -writes) and `static:pin-lock 3.0.0` is now `4.0.0`; the
  goldens name the new pin and `Install Workkeel 3.9.0 or a newer 3.x
  release` (`4.0.0`, `4.x`).
- Values derived from the lock content: the scripts commit `workkeel.lock`, so
  every commit ID after `init` differs, and with it every value computed from a
  commit ID (`approved_at_revision`, candidate and base revisions, saved CLI
  request keys and their file names under `.git/workkeel/cli-operations/`,
  operation IDs, request digests, observation file names under
  `.ai-org/observations/`, and the abbreviated `--revision` in a step command).
  Each old value was replaced by the value Go produces from the same steps; no
  other text changed. In contract-observation-summary, two iteration
  observations with the same `observed_at` are listed in file-name order (a
  stable sort, as in 2.x); their file names changed, so in steps 9-13 and 15
  the `it-6` entry now comes before `it-1`.

The script `native.txtar` expects `workkeel version` to print `3.0.0`.

## Hand-edited goldens

`contract-negative.json` shows that the comparison catches a difference. Its
steps with `"answer": "edited"` are copies of a recorded step changed in one
place by hand (exit code, stderr, a file only the golden has, a file the
golden removed, a file's content, its mode, a lock left behind, a stored time
printed differently); the script expects each `! contract` step to report
that difference.

## Golden form

The goldens hold the comparison's own normalization plus what makes them the
same on every run:

- `<timestamp>`, `<claim-id-N>`, `<history-hash-N>`: values the step generated.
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

A step stores the exit code, stdout, stderr, the files the recorded run
changed, added (`files`) or removed (`removed`), and the mutation locks before
and after the run. Unchanged files are compared with the step's starting
files. Text that is not UTF-8 is stored as `{"base64": ...}`.

## Known limit

Go's clock and IDs are not under the test's control, so replay checks some
time-derived values by form only: a `<volatile-N>` that is not bound (a
current phase's start, a commit ID or fingerprint over records with times),
`<phase-since:MS>`, and which of two places a `<time@...|...>` slot copied
when both held the same millisecond (9a-K6). In replay the weekday in a long
local time is not checked (9a-K7).
