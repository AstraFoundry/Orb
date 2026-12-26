# Rust orbd migration and validation

**Development baseline only. Keep real page writes out of trials.** The Rust daemon passed its focused checks on Linux x86-64. Repository-wide checks failed. macOS release qualification remains open.

## Page writes remain a release blocker

The [page dispatcher](../../apps/orbd/src/runtime/tools.rs) checks the inspected page version and tool availability. An ordinary `write` also requires a user turn. These checks do not establish which action, target or number of writes the user authorized. A `destructive` tool returns `needs_confirmation` without dispatching. Spoken follow-up confirmation remains unresolved.

In the [page action replay](../quality/page-action-replay.md), omitting `args` and then supplying `{}` let one requested review become two writes. The candidate stopped the duplicate but blocked an authorized review on a second project. Both builds wrote to the simulated window when the scripted model ignored a refusal or acted on a quoted example. This migration excludes the rejected candidate.

## Process boundary

[ADR 064](../decisions/064-rust-daemon.md) records the design. The reference is AstraFoundry/Orb at `c37bf3fbc865362674fcc629b32dbc31475cc57a`.

- The [Rust executable](../../apps/orbd/src/main.rs) owns discovery, locking, controller leases, scheduling, agent subprocesses, voice and tool loops, storage, surfaces and plugins. It neither launches nor links the [Go daemon](../../apps/orbd/main.go). It embeds the existing [11 SQL migrations](../../apps/orbd/infrastructure/store/migrations) and [three editorial images](../../packages/core/editorial/art).
- The [Go desktop client](../../apps/desktop/infrastructure/orbclient/client.go) retains the window, microphone, screen capture, input review and platform permissions. Desktop and QTA dependencies still require Go packages. The [Go server](../../apps/orbd/internal/server/server.go) remains a comparison and rollback target. All 44 [desktop command names](../../packages/core/protocol/command.go) appear in Rust dispatch. Behavioral parity remains unproven.
- The [draft workflow](../../apps/orbd/src/plugins/drafts.rs) accepts prompt fragments and configurable built-in settings. Static checks bind the files to a base generation. Only the authenticated desktop can approve, reject or undo a proposal. The planner cannot grade, promote or publish it. Prompt contents require human review.

## Recorded Linux results

| Check | Outcome |
| --- | --- |
| Native builds | Rust debug and optimized builds passed. The Go rollback build passed. Both produced Linux ELF executables. |
| `make check-orbd` | Formatting, Clippy with warnings as errors and 86 Rust tests passed. The Go database test separately invoked one ignored Rust driver. |
| [Go desktop interoperability](../../apps/orbd/tests/interop/daemon_test.go) | Passed private discovery, competing ownership, authentication, single-controller lease, host actions, idle shutdown, settings and reconnect after restart. |
| [SQLite handoff](../../apps/orbd/tests/dbinterop/store_test.go) | Passed Go-to-Rust takeover, Go readback of a Rust-created database and readback after upgrading schema 002. Writers closed the database between handoffs. |
| [Process tests](../../apps/orbd/tests/process_test.py) | Four passed with a real daemon, scripted local provider and simulated ACP peer. They covered goal delegation and receipts, invalid or stale permission answers, cancellation and worker cleanup after forced exit. The authorized file write stayed in a temporary home. |
| Original Go and UI checks | Core and desktop vet and tests passed. `make snapshots` passed. Go orbd vet and tests failed. QTA vet passed and tests exited 1. |

Go orbd failures included Linux references to Darwin/cgo-only `checkGauge`, `checkStudio` and `checkSignals`, an unavailable recognition model and a five-second lock timeout in `TestBranchSessionLeaseSurvivesAbruptOwnerExit`. The QTA failure remains undiagnosed. The combined `make check` target stops at Go orbd vet on Linux. The other module results above come from separate invocations.

## Reproduce the focused checks

Use the [local toolchain](../operations/local-dev.md) with Rust 1.89 or newer, rustfmt, Clippy, a C compiler for SQLite and Go 1.27.3 with cgo. The recorded run used Rust 1.101.0, Python 3.12, aiohttp 3.14.5 and websockets 16. Run from the repository root with the locked dependencies available.

```sh
make check-orbd
make orbd-native
make orbd-native ORBD_IMPL=go
```

The [Makefile](../../Makefile) runs both Go interoperability packages with `rustinterop`. The native targets build without installing or starting a daemon. Rust is the default at `apps/orbd/target/release/orbd`. Go builds to `apps/orbd/target/rollback/orbd`.

## Remaining risks and untested paths

- Apple silicon packaging, signing, launchd, Keychain, live OAuth, microphone, native speech playback and production installation remain untested. No live provider, paid call, real agent authorization, hidden task or independent acceptance run was used.
- Continuous recognition drafts, background visual sampling, ink previews, curve recovery, app opening and navigation still differ. Provider reattachment, coordinator behavior, legacy profile imports and proactive hooks need comparison.
- Online research, illustration generation and editorial coverage remain incomplete. Publishing requires supplied evidence. Archiving requires an explicit call. Forced termination can interrupt a goal merge across SQLite and external files.

## Roll back a trial

1. Before the trial, stop the current owner and back up the entire closed data directory. Point `ORB_DATA_DIR` or the daemon's `-data-dir` at a private disposable copy.
2. Quit the trial client and stop its daemon. Wait for children, locks and SQLite handles to close. Retain the trial copy for diagnosis.
3. Point `ORB_DATA_DIR` at a fresh copy of the backup. Clear any `ORB_DAEMON_BINARY` override before `make run ORBD_IMPL=go`. For Apple silicon bundle staging, use `make orbd ORBD_IMPL=go`.
4. Verify settings, history, Markdown, surface revisions and plugin generations. Switching binaries cannot reverse external actions or restore credentials. SQLite coverage is limited to the handoffs above.
