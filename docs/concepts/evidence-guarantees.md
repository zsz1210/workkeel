# Evidence guarantees

A task record holds several kinds of evidence with different guarantees. A Git
commit fixes some, a stored SHA-256 digest fixes others, and some are recorded
only by path. This page says what each kind fixes, when Workkeel
checks it again, whether it can stop `task close`, and what is still only the
author's word.

No kind of evidence proves that the text inside a report is true. Workkeel checks
bindings: which commit, which file, which digest, which actor. A report that says
"all tests pass" is a claim by its author until someone reruns the tests.

## Summary

| Evidence | What is fixed | Checked again | Can stop close |
| --- | --- | --- | --- |
| File committed in the candidate | The file's content, through the candidate commit | Summary checks the path is still in that commit | No |
| Report outside the candidate | Only the path | Summary checks the file exists now | No |
| Observation (`task observe`) | Digest of each referenced file, at record time | Every summary and every new observation | No |
| Completion report (`task evidence-check`) | Nothing is stored | Only when someone runs the check | No |
| Requirement outcomes | Digests of decision sources; evidence files match the digests the current report lists | Sources at every lifecycle command; reports at handoff, passing review and close | Yes |
| Approval sources | Digest of each approval, data-policy and Skill file at task creation | Only at `critical` close and in `task assess` | `critical` only |

## Lifecycle evidence: `--evidence` on handoff, review and close

The record stores each path with a `source`, and no digest.

### Committed in the candidate (`source: "candidate"`)

When the file at that path is part of the delivered commit, Workkeel reads it
from Git and records `source: "candidate"`. The commit ID fixes the content: the
file in that commit cannot change while the commit exists.

- **Checked again:** `task summary` shows `status: "committed"` when the path is
  still a file in the delivered commit. It shows `history-unavailable` when that
  commit is missing, for example in a shallow clone.
- **Close:** does not re-read handoff or review evidence. It reads only the
  evidence passed to `close` itself, which must exist and be non-empty.
- **If lost:** when the commit is gone, the status becomes `unavailable` or
  `history-unavailable`, `quality.evidence_current` becomes false and the
  summary asks you to recover the evidence. Recover it from another clone that
  still has the commit.
- **Still the author's word:** what the file says.

### Outside the candidate (`source: "workspace"`)

When the file is not in the delivered commit, Workkeel reads it from the working
tree and records `source: "workspace"`. A reviewer's report is usually this kind,
because the candidate was fixed before the review was written. It stays
`workspace` after you commit the report later.

- **Checked again:** `task summary` shows `status: "present"` when a file
  exists at that path now, with `current_digest`, the digest of the file as it is
  now. No digest was stored when the report was submitted, so there is nothing
  to compare it with.
- **What `present` means:** a file exists at that path today. It does not mean
  the file is the one that was submitted. If you committed the report right after
  the review, `git log -- <path>` shows its history from that commit on; nothing
  in the record ties the submitted text to that commit.
- **Close:** not checked.
- **If lost:** `status: "unavailable"`, `quality.evidence_current: false`, and
  the summary's next action asks you to recover the evidence. If no copy
  exists, the task record still holds the path and the summary text, nothing
  more.
- **Still the author's word:** the content, and that it was not edited after
  submission.

To make a report as durable as candidate evidence, commit it in the candidate
before handoff, as the builder does in the [first task](../getting-started/first-task.md).

## Observations

`task observe` writes an observation record under
`.ai-org/observations/<task-id>/`. It stores the digest of each evidence file the
observation references, read when the observation is recorded. The record's own
file name is the digest of its content.

- **Checked again:** whenever a summary is read and before a new observation is
  recorded. Workkeel recomputes the record digest and each evidence file digest.
- **On a mismatch or a missing file:** the summary's `observation.status` becomes
  `unavailable` with the attention reason `observation-unavailable`, and new
  observations for the task are refused.
- **Close:** not checked.
- **What is fixed:** unlike a requirement outcome report, the observation record
  itself stores the evidence digests taken when it was recorded, so editing an
  evidence file alone is detected. The digests live only in the observation
  file; someone who rewrites the whole record and renames the file to its new
  digest is not detected.
- **Still the author's word:** the observed values, such as a check result or a
  progress count. A matching digest shows the evidence file matches the record;
  it does not show the check was run.

## Completion report

`task evidence-check` reads a `workkeel.completion-evidence/v1` report whose
entries carry a path and a SHA-256 digest that the author wrote. It rereads each
file now and compares digests. It also checks that the report names the current
HEAD, that every approved criterion is covered with status `pass`, and that no
findings are open.

- **Stored:** nothing. The check writes no record (`mutation_status: "no-write"`).
- **Checked again:** only when someone runs the command again.
- **Close:** not checked. The check is optional.
- **If lost:** a rerun reports the missing or changed file.
- **Still the author's word:** the observations and statuses in the report. The
  result says so itself: `semantic_correctness: "requires-review"` and
  `independent_acceptance: "not-evaluated"`.

## Requirement mapping and outcomes

A `workkeel.requirements/v1` document listed in the task's data policy maps
approved decisions to paths. Each decision names its source files with a SHA-256
digest and a quote.

- **Decision sources:** every lifecycle command except `cancel`, and Doctor for
  active tasks, rereads each source and requires the same digest and the quote.
  A changed source stops claim, handoff, review and close.
- **Outcome reports:** when requirements apply to the task's write paths,
  handoff needs one `workkeel.requirement-outcomes/v1` report from the builder and
  a passing review needs one from the reviewer. Each report is bound to the
  task, the contract digest, the candidate, the requirement-set digest and its
  actor. Each outcome lists evidence files with digests.
- **Checked again:** handoff checks the builder's report. A passing review checks
  the builder's report again and the reviewer's report. Close checks both. Each
  time, Workkeel reads the report from the working tree, checks its bindings and
  outcomes, and compares every evidence file with the digest that report lists
  now.
- **What is fixed:** the evidence files, relative to the digests in the report as
  it stands. The report itself is not pinned: Workkeel stores neither its digest
  nor a copy. If someone edits an evidence file and updates its digest in the
  report, keeping the bindings and the `pass` statuses, the checks still pass.
  A report that passes at close need not be the one submitted at handoff or
  review.
- **Close:** yes. A missing report, a report with broken bindings or a failing
  outcome, or an evidence file that no longer matches the report's digest stops
  close.
- **If lost:** close stops until a report with matching bindings and passing
  outcomes is back. Restore the submitted report from a commit or backup if you
  have one. If you cannot, cancel the task and start a new one rather than
  write a replacement.
- **Still the author's word:** each outcome's `status` and `observation`, and the
  report as a whole. Workkeel checks that every applicable requirement has a
  `pass`, not that the work meets it.

## Approval sources

When a task is created, Workkeel stores the SHA-256 digest of the approval
record, each data-policy file and each Skill file the contract names
(`authority_pins`), and the HEAD commit at that moment
(`approval.approved_at_revision`). It reads those files from the working tree,
so an uncommitted file is pinned too. It also stores the digest of the project
policy.

- **Policy:** checked before every lifecycle command except `cancel`, and by
  Doctor for active tasks. A changed policy stops the task with
  `Task policy changed after approval`; the summary shows `policy_current: false`.
- **Approval, data-policy and Skill files:** editing them later does not stop an
  active task. Only `critical` close compares the approval record committed in
  the candidate with its pin. `task assess` reports a pinned file it cannot read,
  without comparing digests. The summary does not show the pins.
- **If the file changed:** the file at that path today may not be what was
  approved. If it was committed when the task was created, read the approved
  text with `git show <approved_at_revision>:<path>`. If it was never committed,
  only the digest remains: you can tell that a candidate text matches, but you
  cannot recover the original.
- **Still the author's word:** that a person approved. Principals and
  Agents are attributed names, not authenticated accounts.

## What to trust when you read a summary

- `committed`: the file is in the delivered commit. Its content is what that commit
  holds.
- `present`: a file exists at that path now. It says nothing about the content.
- `current_digest`: the digest of the file as it is now, for your own comparison.
  It was not recorded at submission.
- `evidence_current: true`: the policy is unchanged and every recorded evidence
  path is still readable. Workkeel does not compare workspace report contents.
- A matching observation digest: the evidence file is byte for byte the one
  pinned in the observation record, unless the whole record was replaced.
- A matching requirement evidence digest: the evidence file matches the digest
  in the outcome report as it is now. It does not show that the report is the
  one submitted.
