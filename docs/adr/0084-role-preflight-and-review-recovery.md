# ADR 0084: Role preflight and interrupted review recovery

Status: Accepted for the bounded native dispatch reliability implementation

Superseded in 3.0.0: Workkeel 3.0.0 moves interrupted review recovery out of the
core, and role preflight left with the goal and Codex host runtimes. The full
decision (the `createTrustedRoleHost` role preflight and the
`recoverInterruptedReview` attempt chain) is in Git history and in the Workkeel
2.1.0 source.

What still holds: a 2.x recovery chain for the current delivery stops
`task review` and `task close` before any write. Recovery never revived the
implementation claim, authored a verdict or accepted a task. See the
[native dispatch decision](0081-native-dispatch-and-reading-state.md).
