# ADR 006: Documentation and multi-agent delegation workflow

## Title

Split Orb's implementation across specialized agents with strict path ownership and lead-owned frontend and acceptance.

## Status

Accepted

## Context

Orb's Phase 1 spans deep research (voice harnesses, ACP wire probes, reference teardowns), multiple independent Go infrastructure packages (`acp`, `audio`/`hearing`/`speech`, `brain`, `store`, `borrow`, `watch`, `skills`, `keychain`), a native MyGo frontend, and project documentation. Running concurrent agents in one working tree without clear boundaries risks conflicting edits, broken UI contracts, and unverified commits.

## Decision

Assign clear ownership by directory and role:

- **Lead (human / primary session):** Owns `packages/core/domain`, `packages/core/application/{state,facade}.go` (the UI contract), `apps/desktop/ui/**`, `apps/desktop/bootstrap/**`, review, end-to-end acceptance, and all git commits.
- **Research and backend agents (`cursor-agent` and `codex`, dispatched via `scripts/agents/run.sh`):** Own `docs/research/*.md`, `packages/core/application/*` (use cases), and `apps/desktop/infrastructure/*`. Never edit `apps/desktop/ui/**` and never commit.
- **Documentation agent (Gemini):** Owns `README.md`, `CLAUDE.md`, and `docs/**` (excluding frozen research reports and `docs/backend/orb-backend-plan.md`). Never edits `.go` files, `go.mod`, or code under `apps/desktop/{ui,infrastructure}` or `packages/`, and never commits.

## Consequences

- Multiple backend packages and documentation can progress in parallel in the same working tree without merge conflicts.
- The UI contract (`state.go`, `facade.go`) stays stable while infrastructure adapters are built against `ports.go`.
- Every change is reviewed and committed by the lead after `make check` and visual/functional acceptance.

## Alternatives considered

- **Single agent doing research, backend, frontend, and docs sequentially:** Rejected. Slower and mixes UI craft concerns with low-level protocol/audio implementation.
- **Unrestricted shared edits across all directories:** Rejected. High risk of concurrent overwrites and drift in UI design-system rules.

## References

- [`../../CLAUDE.md`](../../CLAUDE.md)
- [`../backend/orb-backend-plan.md`](../backend/orb-backend-plan.md)
- [`../project/handoff.md`](../project/handoff.md)
