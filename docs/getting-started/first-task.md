# Your first task

This walkthrough takes one small task through the whole Workkeel lifecycle:
approve, claim, deliver, review by a different Agent, accept, read the summary.
A second, shorter task shows what happens when a commit lands after the review
and how to recover.

## Who does what

| Role | Registered as | Does |
| --- | --- | --- |
| You, the human owner | Principal `owner` | Approves the task and the acceptance; tells each Agent what to run |
| Builder | Agent `builder` under `owner` | Claims the task, edits, commits, hands off |
| Reviewer | Agent `reviewer` under `owner` | Checks the delivered commit and records pass or fail |
| Approver | Agent `approver` under `owner` | Records the owner's acceptance with `task close` |

Only the builder and the reviewer have to be separate: two coding-agent
sessions, for example Claude Code and Codex, or two sessions of one tool (see
[With only one coding tool](#with-only-one-coding-tool)). The approver is an
extra registered name, so the closeout shows the owner's decision apart from the
builder's work. It does not need a third model session; you can run its command
yourself.

Principals and Agents are names you register, not authenticated accounts. Each
step names the role whose identity the command uses.

## Choose how to run it

Pick one path before you start.

- **A. Practice alone.** You type every command in one terminal, including the
  reviewer's. This teaches the commands. The review in step 7 is a simulation:
  the record names `reviewer`, but nobody reviewed the work independently.
- **B. Two sessions.** A coding-agent session builds, and a second, new session
  reviews. If both sessions use the same tool, change both `model_family`
  values in step 3 before you continue.

| Role | Path A | Path B |
| --- | --- | --- |
| Owner (you) | Your terminal: steps 1 to 4, and the decision in step 8 | Your terminal: steps 1 to 4; in step 8 you read the review and decide |
| Builder | Your terminal: steps 5 and 6 | Session 1, started in the practice repository: steps 5 and 6 |
| Reviewer | Your terminal: the simulated commands in step 7 | Session 2, opened after the handoff with the prompt in step 7 |
| Approver | Your terminal: step 8 | Your terminal: step 8, after you accept |

## 1. Build the CLI (you)

You need Git and the Go version that `go.mod` names. Workkeel 3.0.0 has no
prebuilt binary, Homebrew formula or npm package, so build it from the source:

```sh
git clone https://github.com/zsz1210/workkeel.git
cd workkeel
go build -o workkeel ./cmd/workkeel
./workkeel version
```

`version` prints `3.0.0`. Put the binary on your `PATH`. For the current
shell, run this from the clone:

```sh
export PATH="$PWD:$PATH"
workkeel version
```

The setting lasts until the shell closes. To keep it, add the same line with the
clone's absolute path to your shell profile, such as `~/.zshrc`. On path B,
coding-agent sessions also need to find `workkeel`, or you give them its
absolute path.

## 2. Make a practice project (you)

Work in a new directory outside the Workkeel source checkout. The project needs
a baseline commit before any task starts.

```sh
mkdir hello-docs && cd hello-docs
git init -b main
mkdir docs && printf '# Hello\n\nA tiny project.\n' > docs/guide.md
printf 'print("hi")\n' > app.py
git add docs/guide.md app.py
git commit -m baseline
```

## 3. Register the identities (you)

Save this policy as `task-policy.json`. It adds an `approver` Agent to the two
Agents that plain `workkeel init` registers.

If both sessions use the same coding tool, for example Codex for both, set
`model_family` to that family (`codex`) for `builder` and for `reviewer` now.
Registering a family an Agent does not use makes the record false. See
[With only one coding tool](#with-only-one-coding-tool).

```json
{
  "schema_version": "workkeel.task-policy/v1",
  "principals": ["owner"],
  "agents": [
    {"agent_id": "builder", "principal_id": "owner", "model_family": "claude"},
    {"agent_id": "reviewer", "principal_id": "owner", "model_family": "codex"},
    {"agent_id": "approver", "principal_id": "owner"}
  ],
  "approvers": ["owner"],
  "review_separation": "distinct-agent"
}
```

```sh
workkeel init . --policy task-policy.json
echo ".workkeel/" >> .gitignore
git add workkeel.lock WORKKEEL.md .gitignore task-policy.json
git commit -m "Set up Workkeel"
workkeel doctor .
```

**Commit:** `workkeel.lock`, `WORKKEEL.md`, `.gitignore` and the policy file.
**Do not commit:** `.workkeel/`, which holds per-machine settings.

Register every Agent before you create tasks. A task records the policy it was
approved under, and a later policy change stops its lifecycle commands with
`Task policy changed after approval`.

## 4. Approve the task (you, through the builder)

```sh
workkeel task new . --goal "Say who the guide is for" --acceptance "docs/guide.md names its audience" --write docs --risk standard --actor builder
git add .ai-org
git commit -m "Approve WK-0001"
```

The result shows `"id": "WK-0001"` and `"state": "intake"`.

`--actor` on `task new` names the Agent that will implement the task: only that
Agent can claim it. The approval itself is recorded for that Agent's Principal,
`owner`, which must be listed in `approvers`. Run this only after you, the
owner, have agreed to the goal, the criterion and the write scope.

`--write docs` limits the product changes this task may deliver to `docs/`.
Without `--write`, the whole repository is writable, so name the scope.
`standard` risk means the handoff needs at least one evidence file.

**Commit:** the new `.ai-org/work-items/WK-0001.json` record.

## 5. Claim and build (builder)

```sh
workkeel task claim . --id WK-0001 --actor builder
```

The state becomes `build`. The builder edits `docs/guide.md`, then runs its
check and saves the command, its output and its exit status as evidence:

```sh
printf '# Hello\n\nThis guide is for new contributors.\n' > docs/guide.md
mkdir -p .ai-org/artifacts/WK-0001
{ echo '$ grep -n "for new contributors" docs/guide.md'; grep -n "for new contributors" docs/guide.md; echo "exit status: $?"; } > .ai-org/artifacts/WK-0001/check.md
cat .ai-org/artifacts/WK-0001/check.md
```

A passing check shows `3:This guide is for new contributors.` and
`exit status: 0`. If the file shows `exit status: 1`, the guide does not name
its audience yet: fix the guide, run the check again and keep the new output.
Never type a result you did not see. Then commit:

```sh
git add docs/guide.md .ai-org/artifacts/WK-0001/check.md
git commit -m "Name the guide audience"
```

**Commit:** the product change and the builder's evidence file, in one commit.
Evidence committed in the candidate is fixed by that commit; see
[evidence guarantees](../concepts/evidence-guarantees.md).
Stage files by name. `git commit -a` would also sweep in the task record that
Workkeel has just updated, which is harmless here but causes trouble in the
recovery case below.

## 6. Hand off (builder)

```sh
workkeel task handoff . --id WK-0001 --actor builder --summary "Guide names its audience" --evidence .ai-org/artifacts/WK-0001/check.md
```

The state becomes `test`, and `candidate_revision` is the commit you just made.
Handoff refuses a candidate that changes files outside `docs/`, or one that
leaves uncommitted changes inside `docs/`.

## 7. Review (reviewer)

**Path B.** Start a new reviewer session that has not seen the builder's
conversation, in the same practice repository: open it there or `cd` into it
first. Give it this prompt. Replace `<candidate>` with the full commit ID from
the handoff result, and fill in the two paths:

```text
You are the reviewer Agent `reviewer` for Workkeel task WK-0001.
Practice repository: <absolute path to hello-docs>; work only there.
Workkeel CLI: <absolute path to the workkeel binary>
Candidate commit: <candidate>
Acceptance criterion: docs/guide.md names its audience
Approved write scope: docs/
Builder's evidence: .ai-org/artifacts/WK-0001/check.md, committed in the candidate

Read the candidate yourself with git show and run the checks you need.
The builder's evidence is a claim, not proof. Decide pass or fail on your own.
Write the checks you ran, their output and your judgment to
.ai-org/artifacts/WK-0001/review-r1.md, then record the judgment:
workkeel task review . --id WK-0001 --actor reviewer --judgment <pass-or-fail> --summary "<one line>" --evidence .ai-org/artifacts/WK-0001/review-r1.md
Do not change product files and do not run task close.
```

**Path A (simulation).** The commands below stand in for the reviewer session.
The report records a check you ran as the reviewer, not an independent review.

```sh
git show --stat <candidate>
{ echo '$ git show <candidate> -- docs/guide.md'; git show <candidate> -- docs/guide.md; echo "exit status: $?"; echo "Judgment: pass. Line 3 names new contributors."; } > .ai-org/artifacts/WK-0001/review-r1.md
workkeel task review . --id WK-0001 --actor reviewer --judgment pass --summary "Guide names its audience" --evidence .ai-org/artifacts/WK-0001/review-r1.md
```

The state becomes `release_gate`. Running the review as `builder` fails with
`Reviewer identity does not meet separation policy`: the reviewer must be a
different Agent from the implementer.

On a failed review (`--judgment fail`), the task stays in `test`. The approver
runs `task rework`, and the builder claims again and delivers a new commit.

## 8. Accept (approver, for the owner)

You decide whether to accept. The `approver` Agent records it:

```sh
workkeel task close . --id WK-0001 --actor approver --summary "Owner accepts the reviewed guide change" --rollback "Revert the guide commit" --evidence .ai-org/artifacts/WK-0001/review-r1.md
git add .ai-org
git commit -m "Record WK-0001 review and acceptance"
```

The result shows `"state": "done"` and `"external_release": "not-performed"`:
acceptance is local and publishes nothing.

Close accepts any registered Agent whose Principal is in `approvers`. For `low`
and `standard`, Workkeel would also let `builder` close, because `builder`
belongs to `owner`. Using a separate `approver` Agent keeps the record readable:
the closeout names who accepted, apart from who built. For `high` and
`critical`, the closing Agent must belong to the task's approving Principal.

**Commit:** the updated task record and the review report under `.ai-org/`.
Commits that change only `.ai-org/` never count as product changes.

## 9. Read the summary (anyone)

```sh
workkeel task summary . --id WK-0001
workkeel doctor .
```

In the summary, look at:

- `task_state: "done"` and `next_action`, which says acceptance was local.
- `closeout.actor`, which names `approver` under `owner`.
- `evidence`: `check.md` shows `source: "candidate"`, `status: "committed"`. The
  review report shows `source: "workspace"`, `status: "present"`, because it was
  written after the candidate. `present` means the file exists now; it does not
  prove the file is unchanged since the review.

## When a commit lands after the review

This second task goes wrong on purpose. It uses `low` risk, which needs no
evidence files.

```sh
workkeel task new . --goal "Add a contact line" --acceptance "docs/guide.md says where to ask questions" --write docs --risk low --actor builder
git add .ai-org
git commit -m "Approve WK-0002"
workkeel task claim . --id WK-0002 --actor builder
printf '\nAsk questions in the issue tracker.\n' >> docs/guide.md
git add docs/guide.md
git commit -m "Add a contact line"
workkeel task handoff . --id WK-0002 --actor builder --summary "Contact line added"
```

**Simulated review.** To keep this task short, you run the reviewer's command
yourself on both paths. It is not an independent review; with a real task, hand
the candidate to a reviewer session as in step 7.

```sh
workkeel task review . --id WK-0002 --actor reviewer --judgment pass --summary "Contact line present"
```

The review passed. Before anyone closes, the builder adds one more product
commit:

```sh
printf 'Replies take a few days.\n' >> docs/guide.md
git add docs/guide.md
git commit -m "Mention reply time"
workkeel task close . --id WK-0002 --actor approver --summary "Owner accepts" --rollback "Revert the contact line commit"
```

Close exits with status 1 and changes nothing. Your commit IDs will differ:

```text
Close stopped: HEAD 33ad8ea… has 1 unreviewed commit(s) after reviewed candidate
99443805…: 33ad8eadebe3 "Mention reply time". In-scope changed paths (up to 10):
["docs/guide.md"]. Choose one: (1) check out the reviewed revision 99443805…, then
close again to accept only what was reviewed; or (2) cancel this task and start a
new task for the new commits.
```

The reviewer passed `99443805`, not `33ad8ea`. Accepting HEAD would accept a
change nobody reviewed, so Workkeel refuses. It would refuse a later commit
outside `docs/` too. `task summary` now lists `head-moved-past-candidate`.

To recover with option 1 (you): keep the extra commit on a branch, move this
branch back to the reviewed commit, and close again.

```sh
git branch later-work
git reset --keep <reviewed-commit>
workkeel task close . --id WK-0002 --actor approver --summary "Owner accepts the reviewed contact line" --rollback "Revert the contact line commit"
git add .ai-org
git commit -m "Record WK-0002 acceptance"
```

Use the full reviewed commit ID from the error. `git reset --keep` stops rather
than discard uncommitted changes. It keeps the updated task record, because the
extra commit did not touch it; this is why step 5 stages files by name.

The extra change is still on `later-work`. Give it its own task, then bring it
back after the claim:

```sh
workkeel task new . --goal "Mention reply time" --acceptance "docs/guide.md states the usual reply time" --write docs --risk low --actor builder
git add .ai-org
git commit -m "Approve WK-0003"
workkeel task claim . --id WK-0003 --actor builder
git cherry-pick later-work
workkeel task handoff . --id WK-0003 --actor builder --summary "Reply time stated"
git branch -D later-work
```

Continue with review and close as in steps 7 and 8.

Option 2 is `task cancel` on WK-0002, followed by a new task that covers both
commits. Either way, do not edit task records by hand, delete files under
`.ai-org/` or `.git/workkeel/`, or reuse a review for a commit it did not cover.

## With only one coding tool

"Only one Agent" can mean three different things.

**One person, two Agent sessions.** This is the default and the walkthrough
above. Workkeel does not need a second person unless your policy sets
`review_separation` to `distinct-principal`.

**One coding tool or one model family, but you can open another session.** This
works for `low` and `standard` tasks. It is review by another session of the
same tool, not a cross-model review: the new session does not carry the
builder's conversation, but it shares the model's blind spots.

1. Register both Agents with the model family each one uses. If both are
   Claude Code sessions, set `model_family` to `claude` for `builder` and for
   `reviewer` in `task-policy.json`. Do this before you create tasks.
2. Let the builder session claim, build and hand off as in steps 5 and 6.
3. Open a new session of the same tool for the reviewer. Do not continue the
   builder's conversation under the reviewer's name. Give it the text from
   step 7 with the real candidate, and let it read, check and record its own
   pass or fail.
4. You decide whether to accept, and the approver closes as in step 8.

**One session that builds and then checks its own work.** Workkeel has no mode
that closes a task this way. That session can claim, build and hand off; a
different session must review before the task can close.

Do not:

- let one session review its own work under a second Agent name;
- register a model family the Agent does not use;
- lower the risk tier so the task fits one tool.

`high` and `critical` tasks still need a reviewer registered with a different
model family, plus the cross-review that the
[QA procedure](../operations/workkeel-review-assessment.md#independent-qa-and-release-gate)
requires. With the same family for both Agents, a `high` review stops with
`High-risk review requires a registered reviewer Agent from a different model family`.

## Next

- [Evidence guarantees](../concepts/evidence-guarantees.md): what `committed`,
  `present` and each digest let you trust.
- [Quick start](workkeel.md): request files, pre-claim work, rework labels and
  the complete command reference.
- [Adoption and risk tiers](../operations/team-adoption-and-risk.md): custom
  policies and what `high` and `critical` add.
