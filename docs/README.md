# Documentation

This directory is the source of truth for how Orb is designed, built, tested, and operated.

## Domain map

- [`project/`](project/README.md) — overview, product specification, and system architecture.
- [`frontend/`](frontend/README.md) — Go + MyGo Feature-Sliced Design (FSD), Sunbeam design system, and UI patterns.
- [`backend/`](backend/README.md) — Go Domain-Driven Design (DDD), ports, persistence, logging, and the Phase 1 backend plan.
- [`operations/`](operations/README.md) — local development, environment variables, TCC permissions, and packaging.
- [`quality/`](quality/README.md) — testing strategy, snapshots, integration gates, and code review.
- [`plugins/`](plugins/README.md) — the plugin spec, the micro-frontend UI contract, and how Orb improves itself.
- [`decisions/`](decisions/README.md) — architecture decision records (ADRs).
- [`research/`](research/_brief.md) — primary research notes on voice harnesses, ACP agents, and reference teardowns.

## How to use this documentation

1. Start with [`project/README.md`](project/README.md), [`project/product.md`](project/product.md), and [`project/architecture.md`](project/architecture.md).
2. Before changing UI code, read [`frontend/README.md`](frontend/README.md), [`frontend/design-system.md`](frontend/design-system.md), and [`frontend/ui-patterns.md`](frontend/ui-patterns.md).
3. Before changing core or infrastructure code, read [`backend/README.md`](backend/README.md) and [`backend/orb-backend-plan.md`](backend/orb-backend-plan.md).
4. Before changing build or packaging behavior, read [`operations/local-dev.md`](operations/local-dev.md) and [`operations/deployment.md`](operations/deployment.md).
5. Update the relevant document whenever behavior, boundaries, or commands change.
