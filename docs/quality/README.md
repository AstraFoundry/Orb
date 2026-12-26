# Quality

This section defines Orb's testing strategy, verification commands, and review standards.

## Documents

- [Bounded harness experiments](bounded-harness-experiment.md) covers the task brief, evidence and independent review.
- [When one review becomes two](page-action-replay.md) explains why a candidate with more favorable verdicts lost a legitimate action.

- [Window readiness and skipped commands](duplex/recovery/README.md) — paired desktop cases, scripted replanning and native button effects.
- [Freehand drawing and live pictures](duplex/ink/README.md) on isolated Linux windows.

- [`testing.md`](testing.md) — unit tests with fakes, headless UI tests and snapshots, `ORB_IT=1` integration tests, QTA cases under `qta/cases`, and the end-to-end acceptance checklist.
- [Orb first-use trials](orbtrial/README.md) — independent operator cases, live DeepSeek probes, scoring and pilot baseline.
- [Shorter edits](duplex/ranges/README.md) — interrupted changes, repeated quantities and tabbed documents.
- [Editor feedback](duplex/restore/README.md) — change indicators, restored text and interrupted saves.
- [Target selection and repeated navigation](duplex/targets/README.md) — outcomes across page variants, delivery costs and ambiguous replies.
- [Desktop observation costs](duplex/observations/README.md) — read latency and preservation of an operator's edits.
- [Calendar rescheduling](duplex/calendar/README.md) — saved outcomes, review delays and takeover in an opaque grid.
- [Native input timing](duplex/phases/README.md) — review waits, pointer accuracy and interrupted file edits.
- [Moving a legend by voice](duplex/choices/README.md) — saved slide checks, interrupted menu choices and extra approvals.
- [Saving from a dialog](duplex/dialogs/README.md) — corrected chart, mixed-language form entry and window takeover.
- [Filling fields and verifying Save](duplex/fields/README.md) — Writer metadata, recovery and repeated browser tasks.
- [Confirming a local setting](duplex/switches/README.md) — spoken changes, repeated instructions and intervention during approval.
- [Reading and editing documents](duplex/documents/README.md) — spoken corrections, persisted styling, repeated outcomes and false claims.
- [Formatting during voice review](duplex/formatting/README.md) — saved Writer documents, outcome claims and paired live browser runs.
- [Document corrections](duplex/corrections/README.md) — interrupted Save, verified Undo and disk checks.
- [Cross-application recording](duplex/capture/README.md) — saved clips, reply verification, interrupted recording and browser repeats.
- [Desktop progress and review safety](duplex/progress/README.md) — saved mail, spoken intervention, approval changes and seven browser runs.
- [Linux duplex benchmark](duplex/README.md) — MiniWoB++ task scores, speech latency and interruption traces.
- [Workflow repeats and field verification](duplex/workflows/README.md) — task outcomes, spoken corrections and misleading receipts.
- [Desktop voice acceptance](duplex/steering/local-asr.md) — worker timings, interrupted approvals and release gaps.
- [`code-review.md`](code-review.md) — code-review checklist.

## Quality gates

See [test boundaries](#test-boundaries) for the evidence each check supplies.

Before handing off or merging any change:

- Run `gofmt` on changed Go files.
- Run `make check` for the [Rust daemon checks](testing.md#rust-daemon-checks) and the four Go modules.
- Run `make snapshots` when UI code changes and visually inspect the rendered PNGs in light and dark appearances.
- Keep secrets, audio recordings, and `.workspace/` scratch files out of the repository.
- Update documentation in the same change set when behavior, boundaries, or commands change.

## Test boundaries

**Which checks exercise hardware?** · [Test coverage · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart LR
    C["make check"] -->|runs| R["Rust and Go interoperability checks"]
    C -->|runs| U["Go vet and module tests"]
    C -->|runs| Q["Ready hermetic QTA cases"]
    S["make snapshots"] -->|renders| P["Headless MyGo frames"]
    L["Opt-in live runs"] -->|exercise| A["Provider and agent integration"]
    M["macOS acceptance"] -->|checks| H["Permissions, hardware and shortcuts"]
```

Hermetic tests cover contracts and snapshots cover layout. Live services and real device behavior require separate runs.

[`Makefile`](../../Makefile) · [`quality/testing.md`](testing.md)

The [return scenario](testing.md#returning-to-a-goal) exercises the real journal and playback receipt logic with simulated providers. The [operator trials](orbtrial/README.md#boundary-of-the-experiment) measure discovery and task outcomes under separate conditions. Device timing still needs the [macOS checklist](testing.md#4-end-to-end-acceptance-checklist).
