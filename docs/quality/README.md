# Quality

This section defines Orb's testing strategy, verification commands, and review standards.

## Documents

- [`testing.md`](testing.md) — unit tests with fakes, headless UI tests and snapshots, `ORB_IT=1` integration tests, QTA cases under `qta/cases`, and the end-to-end acceptance checklist.
- [Orb first-use trials](orbtrial/README.md) — independent operator cases, live DeepSeek probes, scoring and pilot baseline.
- [`code-review.md`](code-review.md) — code-review checklist.

## Quality gates

Before handing off or merging any change:

- Run `gofmt` on changed Go files.
- Run `make check` (`go vet` and `go test` in `packages/core`, `apps/orbd`, `apps/desktop`, and `qta`).
- Run `make snapshots` when UI code changes and visually inspect the rendered PNGs in light and dark appearances.
- Keep secrets, audio recordings, and `.workspace/` scratch files out of the repository.
- Update documentation in the same change set when behavior, boundaries, or commands change.
