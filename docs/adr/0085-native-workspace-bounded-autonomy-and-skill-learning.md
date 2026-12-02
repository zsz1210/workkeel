# ADR-0085: Native workspace, bounded autonomy and versioned Skill learning

- Status: Implementation candidate; independent acceptance required
- Superseded in 3.0.0: Workkeel 2.0.0 removed the native workspace. Workkeel
  3.0.0 removes native learning, the Skill lifecycle and learning retrieval, and
  then goals, bounded autonomy and the improvement cycle. The full decision is in
  Git history and in the Workkeel 2.1.0 source, which also ships the last native
  Skill lifecycle and learning guides.

What still holds, through the task lifecycle: a finished execution is not
accepted work, and settings, observations or learned procedures never create task
authority. Workkeel 3.0.0 leaves existing `.ai-org/learning/` records in place and
does not read, change or delete them. All maintainer data stays outside public
source under [ADR-0083](0083-public-source-private-state.md).
