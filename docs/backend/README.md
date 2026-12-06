# Backend

Orb's backend follows **Domain-Driven Design (DDD)** in Go across two workspace modules: `packages/core` (`orb.local/core`) for the pure domain and application layers, and `apps/desktop` (`orb.local/desktop`) for infrastructure adapters and the composition root.

## Documents

- [`orb-backend-plan.md`](orb-backend-plan.md) — Phase 1 implementation plan, ownership table, and key technical decisions.
- [`domain.md`](domain.md) — `packages/core/domain` vocabulary and invariants.
- [`application.md`](application.md) — `packages/core/application` (`State`, `Orb` facade, `ports.go`, and use cases).
- [`infrastructure.md`](infrastructure.md) — `apps/desktop/infrastructure/*` adapters and `apps/desktop/bootstrap` composition root.
- [`interfaces.md`](interfaces.md) — how the Go facade replaces HTTP controllers in Phase 1 and defines the Phase 2 remote boundary.
- [`api-conventions.md`](api-conventions.md) — facade/port contracts, error handling, ACP wire rules, and skill JSON envelopes.
- [`database.md`](database.md) — SQLite (`orb.db`), migrations, and ID conventions.
- [`logging.md`](logging.md) — `log/slog` structured logging and secret/audio redaction rules.

## Dependency rule

```text
apps/desktop/bootstrap       (composition root: wires infrastructure into core and UI)
        |
        +---> apps/desktop/infrastructure/*  ---> packages/core/application ---> packages/core/domain
        |
        +---> apps/desktop/ui/*              ---> packages/core/{application,domain}
```

- `packages/core` imports only the Go standard library.
- `apps/desktop/infrastructure/*` implements the interfaces in `packages/core/application/ports.go`.
- `packages/core` never imports `apps/desktop`.
