## Problem

What user or maintainer problem does this change solve?

## Boundary

What is included, and what is intentionally left out?

## Verification

- [ ] Required gate passed: `go vet ./...` and `go test ./...` for prose only; also `go test -race ./...` and golangci-lint for behavioral changes
- [ ] Focused or runtime checks are listed below
- [ ] Public checkout passed `go run ./internal/repocheck/cmd/repocheck source-checkout` and the publication and history checks
- [ ] Actual tasks, plans, prompts, telemetry, raw output and review evidence stayed in the separate private workspace
- [ ] Third-party code, assets, and AI-assisted output were reviewed for license and privacy concerns

Verification summary (exact candidate, commands, results and limits; no private evidence attachments):

## Risk and rollback

What could regress, and how can the change be reverted safely?
