# Quality

This section defines Orb's testing strategy, verification commands, and review standards.

## Documents

- [`testing.md`](testing.md) — unit tests with fakes, headless UI tests and snapshots, `ORB_IT=1` integration tests, QTA cases under `qta/cases`, and the end-to-end acceptance checklist.
- [Orb first-use trials](orbtrial/README.md) — independent operator cases, live DeepSeek probes, scoring and pilot baseline.
- [`code-review.md`](code-review.md) — code-review checklist.

## Quality gates

See [test boundaries](#test-boundaries) for the evidence each check supplies.

Before handing off or merging any change:

- Run `gofmt` on changed Go files.
- Run `make check` (`go vet` and `go test` in `packages/core`, `apps/orbd`, `apps/desktop`, and `qta`).
- Run `make snapshots` when UI code changes and visually inspect the rendered PNGs in light and dark appearances.
- Keep secrets, audio recordings, and `.workspace/` scratch files out of the repository.
- Update documentation in the same change set when behavior, boundaries, or commands change.

## Test boundaries

**Which checks exercise hardware?** · [Test coverage · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart LR
    C["make check"] -->|runs| U["Go vet and module tests"]
    C -->|runs| Q["Ready hermetic QTA cases"]
    S["make snapshots"] -->|renders| P["Headless MyGo frames"]
    L["Opt-in live runs"] -->|exercise| A["Provider and agent integration"]
    M["macOS acceptance"] -->|checks| H["Permissions, hardware and shortcuts"]
```

Hermetic tests cover contracts and snapshots cover layout. Live services and real device behavior require separate runs.

[`Makefile`](../../Makefile) · [`quality/testing.md`](testing.md)

The [return scenario](testing.md#returning-to-a-goal) exercises the real journal and playback receipt logic with simulated providers. The [operator trials](orbtrial/README.md#boundary-of-the-experiment) measure discovery and task outcomes under separate conditions. Device timing still needs the [macOS checklist](testing.md#4-end-to-end-acceptance-checklist).
