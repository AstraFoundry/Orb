# Quality

This section defines Orb's testing strategy, verification commands, and review standards.

## Documents

- [`testing.md`](testing.md) — unit tests with fakes, white-box QTA (`TestQTA...`), headless UI tests and snapshots, `ORB_IT=1` integration tests, hearing-corpus evaluation, the macOS acceptance checklist, and the novice end-to-end scenario.
- [`code-review.md`](code-review.md) — code-review checklist.

## Quality gates

Before handing off or merging any change:

- Run `gofmt` on changed Go files.
- Run `make check` (`go vet ./...` and `go test ./...` across `packages/core`, `apps/orbd`, and `apps/desktop`).
- Run `make snapshots` when UI code changes and visually inspect the rendered PNGs in light and dark appearances.
- Keep secrets, audio recordings, and `.workspace/` scratch files out of the repository.
- Update documentation in the same change set when behavior, boundaries, or commands change.
