# ADR 0088: Explicit structured source-review protocol

Superseded in 3.0.0: Workkeel 3.0.0 removes the `prepareClaudeSourceReview`
helper (`src/workkeel-claude-review.mjs`), which no command used. The command
supervisor left the core with the source-checkout delivery helpers. The full
decision is in Git history; use a Workkeel 2.1.0 source checkout for both.

What still holds: a JSON envelope or an exited process does not make prose a
structured review or prove a reported result. External execution, protocol
compatibility and usage counters do not prove review quality, grant access or
justify changing task routing; task acceptance remains separate.
