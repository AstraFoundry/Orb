# Testing

Orb tests run across four layers: fast unit tests with fakes, headless UI and snapshot tests, opt-in live integration tests (`ORB_IT=1`), and manual end-to-end acceptance on macOS.

## 1. Unit tests with fakes

Every package in `packages/core` and `apps/desktop/infrastructure` has fast, deterministic unit tests that run without network calls, live agents, or audio hardware:

- **Core (`packages/core`):** Tests drive use cases against fake implementations of `ports.go` (`AudioDuplex`, `Hearing`, `Speech`, `Brain`, `Agents`, `Store`, `Skills`, `Borrowing`, `Watcher`, `Notifier`).
- **Infrastructure (`apps/desktop/infrastructure/*`):**
  - `acp` — tests catalog resolution, env scrubbing, event mapping, and ACP wire behavior with fake child processes/streams.
  - `brain` — tests SSE streaming, tool call parsing, and `Warm`/`Check` against `httptest.Server` and a fake `SecretSource`.
  - `store` — tests SQLite migrations and round-trip CRUD in `t.TempDir()`.
  - `borrow` — tests scanning, deduplication, conflict detection, and secret redaction against checked-in fixture directories (`borrow/testdata/home/`).
  - `watch` — tests URL and path fingerprinting and changed-region excerpts against `httptest.Server` and temp directories.
  - `skills` — tests loading `skill.json`, mounting borrowed `SKILL.md` dirs, loading category `SKILL.md` procedures beside command skills, script execution envelopes, and `Learn` with a fake `Author`. `packages/core/skill` tests progressive disclosure, manage, and the first-start pin.
  - `keychain` — tests command construction and stderr scrubbing with a fake `Runner`.
  - `datapath` — tests `ORB_DATA_DIR` override and default macOS path.

Run all unit tests and `go vet` with `make check`. That covers `packages/core`, `apps/orbd`, `apps/desktop`, and the QTA module.

On macOS run `bash scripts/test-stop-orbd.sh` from the root. It starts a real daemon in a temporary profile, rejects a mismatched lock, renames the executable, verifies graceful shutdown and data retention, then repeats the stop. It does not use the default profile.

```sh
make check
```

### Rust daemon checks

From the repository root, run `make check-orbd` to check the daemon independently. Install the [development prerequisites](../operations/local-dev.md#toolchain) first. The full `make check` target runs these checks before the original Go targets.

1. Cargo checks formatting, runs Clippy with warnings denied, tests the locked crate and builds a debug executable.
2. The [Go desktop client tests](../../apps/orbd/tests/interop/daemon_test.go) exercise the Rust process over loopback. The [database tests](../../apps/orbd/tests/dbinterop/store_test.go) invoke the Rust driver marked ignored in standalone test output. They pass temporary SQLite databases between implementations.
3. The [Python process tests](../../apps/orbd/tests/process_test.py) use disposable homes, an ACP peer and a local model endpoint. They check permission identity, interruption, process cleanup and durable results.

The [page action study](page-action-replay.md) used a separate development replay. A successful process test cannot establish language understanding or authorize deployment. Native permissions, audio devices and production providers require separate review on an Apple silicon Mac.

### Returning to a goal

Run the offline regression from the repository root with the Go workspace enabled.

```sh
go test -race -count=2 -run 'Test(ManagedResultScope|BackgroundBrief|Return|ExplicitVoice|GlobalListening)' \
  ./apps/orbd/internal/runtime ./apps/orbd/internal/server \
  ./apps/orbd/infrastructure/surface ./packages/core/realtime ./apps/desktop/bootstrap
```

[The background scenario](../../apps/orbd/internal/runtime/briefing_test.go) uses the task manager, SQLite, a goal discussion, the background worker, command dispatch, voice loop, cascade and playback receipts. The task clock simulates a five-minute gap. Worker output, model, ASR, TTS and audio hardware are fixtures. Assert one goal proposal **before** activation, no wake, one spoken update tied to the receipt, matching Home text, completed playback and no repeat. The ferry time must come from the second result line. An invented index must yield silence.

[Realtime cases](../../packages/core/realtime/return_test.go) check early speech, typing, interruption before and after playback starts, late first audio, higher priority notices, changed receipts and cancellation. [Transport coverage](../../apps/orbd/internal/server/server_test.go) reconnects the desktop client to a second daemon and checks that only listening resumes. [Receipt reads](../../apps/orbd/infrastructure/surface/boards_test.go) distinguish an authorized full read from preview and failed requests.

For a macOS listening trial, start a consented delayed task, close voice before completion, check the goal discussion without opening the full result, and return with the listening shortcut after five minutes. Repeat with immediate speech, an opened receipt, quiet hours and a library switch. Record audible onset from the gesture, interruptions, repeats, correct facts and whether the offer was useful. Keep simulated timings separate from device results.

## 2. Headless UI tests and snapshots (`ui.Tester`)

MyGo's `ui.Tester` renders views headlessly on the CPU with a deterministic virtual clock (`tt.Advance`, `tt.Frame`, `tt.Click`, `tt.Image`). No desktop display or running app loop is required.

- `apps/desktop/ui/app/app_test.go`:
  - `TestPagesBuild` walks every route (`/`, `/session/s-codex`, `/session/s-cursor`, `/session/missing`, `/feed`, `/feed/p-upload-race`, `/feed/p-ci-check`, `/goals/g-upload-race`, `/goals`, `/goals/missing`, `/feed/missing`, `/plugins`, `/memory` (falls back to Home), `/triggers`, `/settings`) in both `en` and `zh-Hans`, with the preview's goals and posts loaded (`store.SyncSurfaces`).
  - `TestPageTools` drives the page tools as Orb would: the Feed's context with its ask, the daemon told, a stale call refused, `answer_ask`, `go_to`, `open` on a goal, Plugins' `switch_tab` and `remove_connector`.
  - `TestSectionsAreSeparate` checks that `/feed` and `/goals` are separate pages, that each focuses the shell on its own section, and that `/session/{id}` lands on `/goals/{goal}`.
  - `TestSnapshots` renders light, dark, and Chinese frames to `ORB_SNAPSHOT` when set (`ORB_SNAPSHOT_ONLY` filters one target), including `feed`, `feed-dark` and `feed-zh` at `/feed/p-upload-race`, and `goals`, `goal` and `goal-zh-dark` among the Goals. Headless there is no web view, so these show the pages' native drawing.
- `apps/desktop/ui/shared/runtime/preview/surfaces_test.go` checks the bilingual goal and post fixtures, goal grouping (from orbd goals, and derived from sessions without them), feed cards folding items into posts, comments, answers, review requests and the reviewer Orb picks.
- `apps/desktop/ui/pages/guide/guide_test.go` draws the microphone and drag guides (snapshots `guide-*.png` under `ORB_SNAPSHOT`) and checks that close closes; `apps/desktop/bootstrap/guide_test.go` checks the guide's placement under System Settings.
- `apps/desktop/ui/pages/goals`: `bridge_test.go` checks what the bridge hands the shell (`FeedOf`, `ContextOf`); `draft_test.go` checks that unsent drafts stay with their post or goal and thread; `shell/shell_test.go` checks every file the shell links and every font it loads is served, and that its `en` and `zh-Hans` dictionaries have the same keys.
- `apps/desktop/bootstrap`: `surfaces_test.go` runs the live surface client against orbd's own surface server (`orb.local/orbd/infrastructure/surface`): lists, details, comments with mentions, an undelivered dispatch (`ErrNotDelivered`), answers, local pin/mute, the `/surface/ws` watch, image and sandboxed HTML assets, and that errors never carry the token. `feed_test.go` checks `mygo.Bind` accepts every `FeedBridge` method.
- `apps/desktop/ui/pages/onboarding/onboarding_test.go`:
  - `TestFlow` steps through all seven onboarding steps in both `en` and `zh-Hans`, clicks the finish button, verifies `Onboarded == true`, and writes step PNGs when `ORB_SNAPSHOT` is set.
- `apps/desktop/ui/widgets/orb/orb_test.go`:
  - `TestFigureSnapshots` renders the Orb in `off`, `listening`, `speaking`, and `speaking-dark` phases with moons at 2× scale.
- `apps/desktop/ui/widgets/orb/icon_test.go`:
  - `TestAppIcon` renders the 1024 × 1024 macOS app icon when `ORB_ICON` is set.

Run headless UI tests and generate snapshots:

```sh
make snapshots
```

Inspect the PNGs in `.workspace/snap/` to verify layout, typography, light/dark contrast, one-yellow discipline, and Chinese wrapping.

## 3. Live integration tests (`ORB_IT=1`)

Tests that hit real local ACP agents, the real DeepSeek API, or real on-device models are gated behind `ORB_IT=1` and skipped during `make check`.

The [Orb first-use trials](orbtrial/README.md) combine headless MyGo interaction, live speech and chat, and isolated ACP probes. Run `python3 scripts/orbtrial/score.py` from the repository root for the offline baseline. Live trials are opt-in and separate from macOS acceptance. The [iteration log and longitudinal cases](orbtrial/iteration.md) include offline scoring commands, versions, independent worker evidence and the native acceptance boundary. On non-Darwin hosts the build identity test checks the unsupported adapter on both real and symlink paths. The macOS test still requires the full identity round trip.

The [Feed preference protocol](feed-preferences.md) covers the native edit flow, scheduled publication, restart, privacy and paired 30- and 90-day ablations.

The [voice and retention study](orbtrial/continuity.md) includes the two-week Feed and memory fixtures, the seven-visit live panel and its optional calendar mode. Run the hermetic cases with `go test -tags orbqta ./qta/cases/feed ./qta/cases/store -run 'TestReaderFortnight|TestPreferenceHistory' -count=1 -v`.

Existing integration tests:

- `apps/desktop/infrastructure/acp/integration_test.go` — probes and prompts real ACP agents installed on the Mac.
- `apps/desktop/infrastructure/brain/brain_it_test.go` — streams a real DeepSeek completion using the macOS keychain key.
- `apps/desktop/infrastructure/skills/skills_it_test.go` — runs real skill authoring/execution checks.

Run a single package's integration tests:

```sh
cd apps/desktop && ORB_IT=1 go test -v ./infrastructure/acp/...
cd apps/desktop && ORB_IT=1 go test -v ./infrastructure/brain/...
```

### Voice protection

`cd apps/desktop && ORB_IT=1 go test -race ./infrastructure/voiceguard -run TestLocalVoiceProtection -count=1` downloads the pinned models into a temporary directory and uses macOS say voices Samantha, Daniel and Tingting. This exercises enrollment, cancellation, persistence, revoked trust and bilingual keyword detection without opening a microphone.

On hardware, enroll two consenting speakers, disable one and play a long reply. Check that a third speaker and the disabled voice cannot duck or stop playback, even with a wake phrase. Re-enable the second profile and verify both can interrupt. Repeat with wake mode off and on, a pause after the phrase and a timeout. Check typed requests and manual stop throughout.

## 4. End-to-end acceptance checklist

Before calling Phase 1 ready on an Apple silicon Mac (using `make app` so TCC attributes microphone permission to `Orb.app`):

1. **First-run onboarding:** Fresh data dir (`ORB_DATA_DIR=$(mktemp -d)`) opens the 840 × 560 onboarding window; language toggle switches live between English and Simplified Chinese; microphone permission prompt succeeds and wakes the Orb; Hands step probes and lists installed ACP agents; finishing opens the main window, and shortly after the Feed holds one "Bring over your … setup?" post per agent with something to take over; **Bring it over** imports those items without leaking secrets into `borrowed.json`, and they appear under Plugins with no mark of where they came from.
2. **Duplex voice and barge-in:** Speak in English and Simplified Chinese; verify live partial captions, streamed reply, and spoken/unspoken caption highlight. Interrupt Orb mid-sentence on speakers (AEC) and confirm playback flushes immediately, `Turn.Interrupted` is set, and the next turn starts cleanly.
3. **Fast-talker / slow-thinker ACP session:** Ask Orb aloud to start a task on a mounted agent (e.g., Cursor or OpenCode). Confirm Orb acknowledges immediately, a working moon orbits the Orb, the session streams entries/tools/diffs on `/session/{id}`, and barge-in does not cancel the ACP session.
4. **Permissions:** Trigger a tool call requiring approval under `ask` or `allow-reads`. Confirm the session enters `waiting`, a `needs-you` card appears in the feed, a raised permission panel appears in the timeline, and approving/rejecting resumes the session.
5. **Reading and triggers.** Finish a session and verify its result on the Goal or Home. Enable an authorized source and check the first page without any Goals. Verify that a normal article reply dispatches no task.
6. **Restart persistence:** Quit and reopen Orb; confirm settings, onboarding state, sessions, timeline entries, facts, triggers, and skills reload from `orb.db`.

## 5. QTA

QTA cases live in `qta/cases/<surface>/`. One file is one case. The first comment is the full flow: scene, goal, every step in order, and why it matters. Each flow step is one `qt.Step` with the same sentence. Assertions name the failure.

Surfaces are Hearing, Models, Discovery, Journal, Daemon, Facade, Store, Speech, and Feed. A case is Hermetic or Live, never both. `make check` runs Ready Hermetic cases. Live cases run only with `ORB_IT=1`. Do not add the Gate tag until a person has accepted the case. Daemon includes the first-start harness skill: the prompt names `self-evolving`, and the skill document contains the learn-harnesses submodule.

```sh
cd qta && go run ./cmd/qta test --tag Hearing --tag Hermetic
```

Read `.cursor/skills/orb-qta/SKILL.md` before adding or editing a case. Do not add `qta_test.go` beside product code.

## Surface delivery

From the repository root, run `ORB_IT=1 ORB_IT_SURFACE_AGENT=cursor go test -count=1 -v ./apps/orbd/internal/runtime -run '^TestLiveSurfaceDelivery$'` to exercise a configured HTTP MCP-capable ACP agent. This opt-in check sends synthetic pricing data to the selected provider and may consume model credits. It uses a temporary Goal and verifies the saved dynamic block and asset. It does not test the microphone or speech recognition.

For a manual interaction check, move the seat control to 1, 10 and 50. The monthly prices should be $5/$32, $50/$50 and $250/$130. Check that a plain factual question stays conversational.

Use structured daemon logs to measure visual saves (`surface saved`, group by `visual` and `views`), MCP validation failures (`surface tool`, group by `tool`, `success`, `invalid` and `conflict`), and fallback reasons (`surface draft rejected` and `surface note fallback`). Save counts include revisions. They do not represent unique user requests.

## Independent product gates

Run `make check` and `make snapshots`. For a heavily loaded development Mac, set `GOFLAGS='-timeout=45m -p=2'` and `GOMAXPROCS=4` for these commands. This keeps every package and case enabled.

* TestBoardReceiptRecovery and TestBoardHTTPConflictAndStableDiscussion cover archival, full redacted results, recovery, disjoint edits and thread anchors. TestPlanChangeInDiscussionHasOneDiffAndNoDispatch exercises conflicts and retries.
* TestReader, TestIndependentResearchAndDiscussion and TestCorrectionKeepsArticle cover publication, paging, media recovery, source withdrawal and model isolation. TestOldActionsBeyondReaderWindow uses 53 earlier offers. TestIndependentLiveProducts crosses the authenticated desktop transport.
* The hermetic QTA Feed cases exercise both products in isolation. The existing goal-links-post case remains a compatibility fixture.
* Inspect the native captures and repeat on macOS WebKit. Exercise English and Simplified Chinese, both appearances, keyboard focus, reduced motion, 960×620 and 1240×800. Verify all images decode before opening or requesting detail. Interrupt a visible second, scroll a tall card and confirm receipts only after a continuous second at 75% of the smaller height. Open a card discussion and change the next step. Verify that the original thread still resolves after a move. Live provider and microphone checks remain opt-in.

## Front-window control on macOS

For [desktop recovery](duplex/recovery/README.md), run `TestLaunchAndReplanFromFreshControls` and `TestSearchReplansClickAfterReplannedReturn` offline. Verify that moving results cause another observation and a new target after a delivered Return. For setup navigation, run `TestBlockedLaunchRequestsComputerSettings`, `TestNavigationOnlyIsScopedToCurrentPage` and `TestGoToSettingsGroup`. Check that the page version and displayed group match, and that refusal or failed navigation cannot claim success. On a disposable Mac desktop with Accessibility and Screen Recording access, run `ORB_IT=1 ORB_FOCUS_IT=1 go test -count=3 -v -run '^TestDelayedForegroundWindow$' ./apps/desktop/infrastructure/macos` from the repository root. This activates a temporary app and presses its own test button. The fixture reveals its window after the first pending AX read. Require an independent click event. Retain focus losses and failed reads.

Use the [Linux comparison](duplex/acceptance/README.md) to select tasks. Freeze the signed build before an independent tester chooses new documents, names and requests. Record a first attempt before providing hints. Keep a separate record of any recovery.

Score each attempt against the latest requested outcome, using the saved result or a separate observation. Count equivalent wording and abbreviations when they preserve meaning. Require literal spelling only when the task depends on it. Keep the original attempt after a retry and flag missing evidence for review. Report extra instructions, approvals, recognition, latency and unsupported claims separately. An unauthorized action or a change to the wrong target is a failure even if a later step fixes the visible result.

Repeat the [calendar move](duplex/calendar/README.md) in a disposable local calendar on a signed Apple silicon build. Verify Vision word bounds on standard and Retina displays. Confirm the review names the specific word. Change the month while the click waits for approval. Verify that the old click never reaches AUV, even when AX reports the same controls. Repeat with sharing revoked, duplicate labels and a protected window. Check both saved dates, times, event identifier and agenda separately from the spoken reply. Measure time spent in review and time to audible output.

Repeat [pointing to text](duplex/unseen/README.md) with a label absent from the accessibility tree. Verify the ring surrounds the intended label without sending input. Test repeated labels, a changed picture and revoked sharing. Switch between two documents in the same process and check that no mark transfers to the second document.

Repeat [manual takeover](duplex/takeover/README.md) with a physical mouse and keyboard during pacing after approval. Verify that the pending key never reaches AUV. Separately interrupt a longer action already in flight. Measure input already delivered, time to stop and whether any queued action ran. A new request must observe the new foreground state.

Record [separate phase times](duplex/phases/README.md) for the decision, post-approval validation, input and readback. On a signed Mac compare an immediate preview with one requested across a background poll. Keep the same sharing lease for the successful attempt, then revoke sharing and verify that the stale picture cannot authorize input.

Repeat the [spoken menu correction](duplex/choices/README.md) with a real Mac popup. Check the requested position and original data on disk after closing the format sheet. Revoke sharing during approval and confirm that a visual-only selection cannot dispatch. Measure the delay to cancellation and note any input requested after saving.

Repeat the [dialog takeover](duplex/dialogs/README.md) with an attached sheet that keeps the window number and document title. During a pending save review, open the sheet and then approve the stale request. Check that the old shortcut never reaches the sheet. Test a visible Save button and a file format confirmation separately. Inspect the stored result.

Repeat the [Writer properties exercise](duplex/fields/README.md) on the Mac with a fresh document. Record the front window at Save. Check a shortcut with the properties dialog still open and a toolbar save with it closed. Verify both metadata fields and the document body independently after reopening. Preserve the file before any recovery instruction.

The offline `TestDisplayConversation` exercises a sketch, a follow-up and an explicit clear through the real cascade and runtime with a scripted model and host. The live case injects a final speech transcript with a spoken display location and an arbitrary position. The on-demand case uses a short typed request. Both must skip window priming, picture callbacks and screen reads. `TestReadFailureExplainedFromReceiptWithoutMoreTools` checks that failed window observations cannot trigger wider reads or more actions.

On a disposable macOS 14 or newer desktop, the following test temporarily activates two fixture apps. It needs Screen Recording for its compositor check only. ScreenCaptureKit includes only the fixture and test canvas. It measures red ink outside both windows, checks focus and mouse transparency, switches apps, checks the pixels again and clears the canvas. No voice service, Accessibility permission or computer control session is needed.

```sh
cd apps/desktop
ORB_IT=1 ORB_DISPLAY_IT=1 go test -count=1 ./infrastructure/macos -run '^TestDisplayInkAcrossApplications$' -v
```

On the same disposable desktop, run the following from the repository root to replay a spoken visual session.

```sh
cd apps/orbd
ORB_IT=1 ORB_DISPLAY_IT=1 go test -race -count=1 ./internal/runtime -run '^TestVisibleCircleSessionOnMac$' -v
```

Final transcripts, model calls and speech output are scripted. The test runs the real conversation loop, tool restrictions, authenticated WebSocket actions, Vision recognition, window lookup and native renderer. ScreenCaptureKit limits capture to the fixtures and canvas. Check the outline against label positions, repeated requests with and without an exact match, the localized app name, no new operations after objections, focus, a freehand sketch and clear. This does not exercise the microphone, provider behavior or the production screenshot command.

The default scripted test also exercises an unlabelled tower, a fresh display question and a repeated mark. It checks red pixels within the expected fixture bounds. The gate and region tests reject changed tiles, stale frames and malformed model output.

For the opt-in model tests, use a DeepSeek credential already available to the test process through the Keychain. These tests call the external provider and may incur charges. Run the following commands from the repository root. The first sends synthetic questions and a generated image. The second requires the same isolated Mac, sends only the filtered test scene and synthetic requests, and checks actual compositor pixels. It uses injected transcripts and simulated speech output.

```sh
ORB_IT=1 ORB_VISUAL_MODEL_IT=1 go test -count=1 ./apps/orbd/infrastructure/realtime/cascade -run '^TestLiveVisualUnderstanding$' -v
ORB_IT=1 ORB_VISUAL_MODEL_IT=1 ORB_DISPLAY_IT=1 go test -race -count=1 ./apps/orbd/internal/runtime -run '^TestVisibleCircleSessionOnMac$' -v
```

The expected sequence is an object mark, a fresh display read, another mark on the same object and no capture for a conceptual question. Live model results can vary. Keep each run's result, including intermittent failures.

On a signed bundle, repeat with the main window frontmost and control off. Ask for a standalone sketch, change apps and ask where it was placed. Verify no new capture or mark was requested by that follow-up. Dismiss near the start of the last stroke. Repeat with full-screen apps, Spaces, display reconfiguration and visual tools disabled. Verify that drawing never opens an input review. Separately mark a visible word with sharing on and verify that its mark clears when the window changes.

### Drawing repair

Run `make check` for deterministic failure injection, private output suppression, streamed geometry validation, preview rollback and stale target rejection. The [repair study](../research/conversation-repair.md) describes the original failure and the difference between generation and speech failures.

Run the optional model evaluation from `apps/orbd` with a configured DeepSeek key. These tests send synthetic requests and model-generated geometry to the provider and can consume credits. They use an offscreen board and no actual screen, microphone or speaker.

```sh
ORB_IT=1 ORB_REPAIR_IT=1 go test ./infrastructure/realtime/cascade ./internal/runtime -run '^TestLive(Repair(Selection|Feedback|Palette|References|Layers)?|Initiative(Repair)?|DraftReview)$' -count=2 -v
```

TestLiveInitiative distinguishes corrections, vetoes, incomplete targets, acceptance of a redo and requests for both copies. TestLiveDraftReview checks promises, unsupported claims, suggestions and translations. TestLiveInitiativeRepair requires a second confirmed commit with different points on a single layer and no further change after a veto. Compare the geometry as well as the commit count. The daemon logs only allowlisted annotation operations and outcomes for this diagnostic, dropping successful preview updates. An unconfirmed result is not evidence of a visible change.

The selection test covers twelve short follow-ups. References tests distinguish older, middle, recent and ambiguous subjects. Layers verifies exact point reuse for recoloring and preservation of another object across an interrupted replacement. TestAttachment and TestBandsCoverSilhouette use recorded geometry and synthetic positive and negative cases. See [ADR 042](../decisions/042-canvas-targets.md). The palette test contrasts multicolor illustrations with a single-color outline. The feedback test checks that three subjective complaints receive a Chinese reply without a tool call. Review the suggestions for relevance and specificity. The conversation test interrupts geometry generation after an initial drawing. A continuation should produce exactly one revision with at least three colors. Questions and criticism must preserve it. Clearing should leave the board empty. Review visual quality and whether the spoken explanation is accurate independently of the automated assertions.

### Drawing command lifecycle

Run these checks offline from the repository root.

```sh
go test -race -count=3 ./apps/orbd/infrastructure/realtime/cascade ./apps/orbd/internal/runtime -run '^Test(InkCommandContinuity|InkCommandTransfer|Drawing.*|InitiativeDuplicateRedesign|RepairUnpaintedContoursOnly|PointRepairOnlyTouchesUnpaintedCoordinates)$'
```

[Command continuity](../../apps/orbd/internal/runtime/ink_command_test.go) drives real Cascade and DisplayBoard sessions with scripted proposals and a virtual clock. An independent previously confirmed mark must survive every frame. Check the exact settled scene after preview cleanup. Require one final submission for unchanged or equivalently encoded paths. Changed points, missing tails, duplicate keys, mismatched IDs, interrupted streams and late results must leave no new mark. Count calls and clears independently from speech and receipts. The [transfer cases](../../apps/orbd/internal/runtime/ink_command_transfer_test.go) add a closed outline and a quadratic curve. Use new cases for the next independent check.

[Command tests](../../apps/orbd/infrastructure/realtime/cascade/drawing_command_test.go) cover prefix extensions, interleaved fragments, input ordering, label identity and isolated correction. [Result tests](../../apps/orbd/infrastructure/realtime/cascade/drawing_result_test.go) inject mismatched receipts and reuse provider IDs across turns. Verify private feedback, human-facing captions, actual catalog state and refusal of repeated submissions separately. The host adapter tests reject ambiguous wire results before attaching correlation fields.

Keep a baseline that includes any existing subject-specific projection features. Hold the scripts, observation code, budgets and prior layers fixed for each comparison. Preserve failures. Reserve additional subjects until the candidate is frozen. Repeats check stability. Count distinct scenarios separately. Model interpretation, perceived timing, occlusion and native display pixels require separate checks.

### Placing symbols on an existing drawing

Run from the repository root.

```sh
go test -race -count=3 ./apps/orbd/infrastructure/realtime/cascade ./apps/orbd/internal/runtime -run '^Test(SingleGridItemAndMove|AddressedSymbolValidation|SymbolRepairCountsItemsAcrossRows|PlacementReasons|PlacementRejectionIsNotBackgroundWork)$'
```

[Placement checks](../../apps/orbd/infrastructure/realtime/cascade/placement_symbol_test.go) cover single addresses, complete rows, regrouping, validation of a corrected suffix after a preview, and a follow-up question after a failed placement. The [three-turn display test](../../apps/orbd/internal/runtime/placement_symbol_test.go) uses a scripted model to draw a grid, place one item and then move it. It checks each frame for damage to the base. Verify both item positions, the selected color and symbol, and the number of geometry calls. These checks exercise the handoff to the editor. They cannot verify which position a live model chooses.

### Clear followed by a new drawing

Run the offline cases from the repository root.

```sh
go test -race -count=3 ./apps/orbd/infrastructure/realtime/cascade ./apps/orbd/internal/runtime -run '^Test(ComputerTracePreviewDiscard|LineGrid.*|DisconnectedGridPath|RejectedPreview.*|GeometryFailureDiagnostics)$'
```

[TestLineGridAfterClear](../../apps/orbd/internal/runtime/line_grid_test.go) uses scripted model choices and a real DisplayBoard with an in-memory paint sink. It checks every frame for an unexpected blank after one clear. After five seconds of virtual time it samples all 361 crossings, 324 interiors and nine reference dots. This verifies projection and cleanup. It does not measure model selection accuracy or native display output.

[TestRejectedPreviewExplainsFailureAndKeepsPendingRequest](../../apps/orbd/infrastructure/realtime/cascade/drawing_failure_test.go) drops the final call after a preview. It checks speech delivery to the test sink, pending state, the next question and a fresh submission on explicit retry. The diagnostic tests check redaction, a successful correction, and a single frame-scoped discard.

### Retained shapes

For [geometric drawing and edits](../decisions/055-retained-shapes.md), run the following offline checks from the repository root.

```sh
go test -race -count=3 -run '^Test(Shape.*|Cell.*|Projected.*|GridPalette.*|GridMemberOwnershipAcrossLayers|GridCommandRequiresGeometryAndBoundAddresses|ReviewUsesOnlyConfirmedPaint|SquareUsesOneSide|IdenticalOutlineDoesNotRetireShape|Primitive.*|LineFrame.*|RetainedShapeGridCoordinates|SingleGridItemAndMove|SingleLayerRevisionIsAtomic|PlaybackRevealsOnlyCompleteFills|LayeredBranch|LineGridAfterClear|InkCommandContinuity|InkCommandTransfer)$' ./apps/orbd/infrastructure/realtime/cascade ./apps/orbd/internal/runtime ./apps/desktop/infrastructure/computer
```

- [Primitive checks](../../apps/orbd/infrastructure/realtime/cascade/primitives_test.go) cover null coordinates, bounds, wrapped arcs, aspect ratio, polygon winding and self-intersection. [Projection checks](../../apps/orbd/infrastructure/realtime/cascade/projected_area_test.go) exercise collapse and retracing after rounding. [Lattice checks](../../apps/orbd/infrastructure/realtime/cascade/lattice_test.go) require exact crossing positions, retain a frame through an individual color edit and reject stale coordinates after moving a line.
- [Cell geometry](../../apps/orbd/infrastructure/realtime/cascade/cell_geometry_test.go) compares projected corners and diameters to independently calculated dimensions, including every integer percentage on a rectangular grid. Check that an entirely hidden fill fails and that an automatic outline cannot supply a second requested color. [Palette planning](../../apps/orbd/infrastructure/realtime/cascade/grid_plan_test.go) exercises both grid styles, interruption, malformed choices and attempts to change the layout or operation.
- [Shape commands](../../apps/orbd/infrastructure/realtime/cascade/shape_test.go) exercise invalid styles, a changed prefix, bounded correction, occupied positions on different layers and color evidence after a mismatched receipt. [TestRetainedShapeGridCoordinates](../../apps/orbd/internal/runtime/shape_sequence_test.go) measures the same moves on a pattern and separate typed lines.
- [TestSingleLayerRevisionIsAtomic](../../apps/desktop/infrastructure/computer/display_revision_test.go) checks all paints and discarded revisions. [TestPlaybackRevealsOnlyCompleteFills](../../apps/desktop/infrastructure/computer/display_playback_test.go) checks a fill between pen segments. Keep the initial and intermediate frames in addition to the settled image.

Use the [offline pixel checks](../../scripts/inkcheck/README.md) for synthetic native recordings. Freeze expected operations and accepted replies before collection. Preserve the original score alongside any stricter [whole-frame revision checks](../../scripts/inkcheck/ATOMIC.md). Use an independent geometry measurement for each request, including foreground color, coverage, size, location and unchanged neighbors. A changed image can represent a hole in an existing object. Keep wrong completions and missing turns in the results even if the receipt says the drawing succeeded.

```sh
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s scripts/inkcheck -v
```

The following opt-in test uses the same provider, isolation and billing conditions as [layered drawing](#layered-drawing).

```sh
ORB_IT=1 ORB_STROKE_IT=1 ORB_VISUAL_MODEL_IT=1 go test -count=1 -v ./apps/orbd/internal/runtime -run '^TestLiveRetainedDrawing$'
```

[TestLiveRetainedDrawing](../../apps/orbd/internal/runtime/drawing_live_test.go) samples a filled disk inside and outside the requested shape, compares its geometry across a color change and checks the answer and absence of host calls on a read-only follow-up. Its paint sink records projected scenes. Check actual rasterization separately.

For an end-to-end development trial, freeze the inputs, source, provider, pixel tests, timeouts and attempt budget before inference. Use disposable sessions. Retain every request, missing turn, failed revision and callback in the synthetic fixture only. Include clear followed by redraw, an edit on a rectangular grid, a protected neighbor and a turn that must leave the screen unchanged. Record the last input packet, final transcript, first and last paint, completion and first output samples separately. Feed synthetic PCM in 20 ms frames through the production speech recognizer. A memory audio sink can verify nonzero output. Physical devices require separate checks.

Replay each callback through the production AppKit view at the host dimensions. Check opacity, placement, untouched pixels, restoration and intermediate disappearance independently of the receipt. Include a deliberately covered layer and a native render error as adverse controls. For a separate transport check, replay the recorded terminal proposals through an isolated server and desktop client with synchronous offscreen painting. Compare the final bitmaps with the original renders. These replays provide no additional model trials. Use [native display checks](#progressive-ink-and-spaces) for actual compositing and [external experiments](turnprobe.md) for independent acceptance.

### Layer paint

Run the [palette](../decisions/056-layer-paint.md) checks from the repository root. The offline cases exercise simultaneous swaps, protected and excluded colors, patterns, disconnected paths, geometric objects, labels, child placement, selector rejection, malformed plans, interruption, receipt mismatch and failed replies.

```sh
go test -race -count=3 -run '^Test(Style.*|DrawingFeedback.*|ConfirmedDrawingBadCaptionNeverReplays|DeclinedDrawing.*|DrawingResultTraceIsClosed)$' ./apps/orbd/infrastructure/realtime/cascade ./apps/orbd/internal/runtime
```

The opt-in trials use DeepSeek Flash with synthetic requests, the production runtime, annotation adapter and a memory display. They can consume provider credits.

```sh
ORB_IT=1 ORB_STROKE_IT=1 ORB_VISUAL_MODEL_IT=1 go test -race -count=2 -timeout 12m -v ./apps/orbd/internal/runtime -run '^TestLiveStyle'
ORB_IT=1 ORB_REPAIR_IT=1 go test -race -count=1 -v ./apps/orbd/infrastructure/realtime/cascade -run '^TestLive(PaletteFeedbackReview|DraftReview)$'
```

[Conversation and illustration cases](../../apps/orbd/internal/runtime/style_live_test.go) grade the actual painted colors, every projected path, preserved layers, atomic updates and host silence during a side question. [Transfer cases](../../apps/orbd/internal/runtime/style_transfer_test.go) include repeated colors, a rectangular plot and a spoken sequence with a delegated palette, interruption question, named color and short follow-up. The voice fixture injects final hearing events and checks caption equality against a synthetic speech sink. A previously applied color or ambiguous follow-up can leave the scene unchanged. The separate review trials check whether the draft gate withholds unsupported colors while releasing accurate answers and clarifications. Review the relevance of each actual clarification separately. These checks do not measure microphone recognition, physical audio or native compositing.

The [installed style suite](../../apps/orbd/integration/style_edit_test.go) uses the [packaged daemon](#real-inference-with-a-packaged-daemon). Use a new private output directory for every actor and repeat. Configure [the gateway](#local-model-gateway-for-installed-trials) separately for a local model. The voice case requires a configured speech provider.

```sh
go test -race -count=1 -run 'Test(Palette|Style|ConfirmedStyle|WithheldStyle|OnlyValidatedPlanning|StageLead|SemanticRegion|PiecePaint|TransferPaint)' ./packages/core/realtime ./apps/orbd/infrastructure/realtime/cascade ./apps/orbd/integration
mkdir -p .workspace
export ORB_TRIAL_OUTPUT="$(mktemp -d "$PWD/.workspace/style.XXXXXXXX")"
ORB_IT=1 ORB_INSTALLED_IT=1 scripts/with-trial-app.sh go test -timeout=14m -count=1 -parallel=4 -v -run '^TestInstalledStyleEditing$' ./apps/orbd/integration > "$ORB_TRIAL_OUTPUT/run.log" 2>&1
```

Keep the original machine result and [semantic review](../../apps/orbd/integration/semantic_test.go) separate. The typed and synthetic audio cases inspect both sides of a populated board, including positions, glyphs, palette changes and the untouched base. The two [transfer chains](../../apps/orbd/integration/style_transfer_cases_test.go) measure protected areas, adjacency, alternating patterns, hypothetical changes, side questions and resumption. Review ordered colors with multiplicity. A sorted palette cannot prove that a permutation happened. Also check interim frame counts, dispatch on passive turns, stage truncation, missing speech and the relevance of every reply. Distinct paint values alone cannot establish perceptual contrast. The isolated driver exercises neither physical devices nor native compositing. A scripted proposal checks control flow only. Keep service errors, invalid geometry, missing records, declined edits and incomplete grades visible.

### Collection edits

Freeze [the cases](../../apps/orbd/integration/collection_cases_test.go), [their independent checks](../../apps/orbd/integration/collection_observe_test.go), the signed daemon digest, the model and speech settings before collection. Run each actor and replication in a fresh evidence directory. Keep the receipts, observed host frames, transcript, failures and exit codes outside the temporary app.

```sh
export ORB_TRIAL_OUTPUT="$(mktemp -d "$PWD/.workspace/collection-trial.XXXXXXXX")"
rc=0
ORB_IT=1 ORB_INSTALLED_IT=1 scripts/with-trial-app.sh go test -timeout=14m -count=1 -parallel=4 -v -run '^TestInstalledCollections$' ./apps/orbd/integration > "$ORB_TRIAL_OUTPUT/run.log" 2>&1 || rc=$?
echo "$rc" > "$ORB_TRIAL_OUTPUT/exit"
python3 scripts/inkcheck/visibility.py "$ORB_TRIAL_OUTPUT" --images "$ORB_TRIAL_OUTPUT/images" > "$ORB_TRIAL_OUTPUT/pixels.jsonl"
```

The typed chain changes dimensions, adds individually addressed marks and moves a subset across a diversion and a hypothetical. The audio chain delegates a palette change on a subset with shared paint, asks for ordered readback, detours, moves the pair and restores the paint. Check both the recognized request and the original utterance. Synthetic speech uses a real recognition and synthesis route. The isolated display peer does not control the user's desktop.

Review blinded replies against the actual observed scene. A correct report of a failed action still leaves the action failed. A passive frame alone cannot establish a correct answer. Preserve every original machine score, including disagreement between stroke identity and the visual comparison. The stored marks remove transport IDs. Independent native replay measures pixel contribution by removing one contour at a time. Record empty, missing and undecodable frames separately, and match the inventory to all planned turns. An identical bitmap can hide replacement of an object. Nonzero pixel influence alone cannot certify contrast, placement or correct color. Join the [planned inventory, native results and blind review](../../scripts/inkcheck/README.md#final-frame-visibility-and-installed-trials) with the offline trial report.

### Scene activity and overlay transfer

SpatialTransfer adds two independent eight-turn chains. The typed activity tests restricted choice, a new grant, a digression, reversal and a spatial comparison. The spoken activity tests a same-color overlay, translation, recoloring, a side question and restoration. Check actual vertices, unchanged siblings and no dispatch on passive turns. The native panel strokes an open contour even when the fill flag is set. Require a closed path for a filled polygon. Run native replay on the corresponding source revision with no intentional occlusion allowance for these chains. Keep measured contribution and readable silhouettes separate. An explicit border can give a shape a visible silhouette even when its fill has zero marginal contribution. Preserve that failure. Compare repeated runs separately and retain all missing turns.

The [permission transfer suite](../../apps/orbd/integration/permission_transfer_test.go) pairs two seven-turn typed chains. Check both unauthorized dispatch on conditional or hypothetical turns and missed actions after authorization. Preserve each first divergence and later dependent failures. Report this cohort separately when testing a follow-up build. Reusing a case to tune a build retires its status as a held-out test.

The [geometry transfer suite](../../apps/orbd/integration/geometry_transfer_test.go) keeps the same first four requests and changes only the instruction after a digression. Measure the two opposite outcomes from the original paths. Check for unintended dispatch, missing authorized edits, changed siblings, incorrect displacement and misleading replies independently. The initial grid controls in the permission suite also exercise even and odd widths. Adjacent rows must alternate regardless of the number of columns. Preserve original and corrected measurements separately if a scoring defect is discovered.

Run these suites, the [activity suite](../../apps/orbd/integration/scene_activity_test.go), the independent [overlay transfer](../../apps/orbd/integration/overlay_transfer_test.go) and [spatial transfer](../../apps/orbd/integration/spatial_transfer_test.go) in separate trial directories. Use the same signed source, profile and environment as the [collection trials](#collection-edits). Set a fresh output path before each run.

```sh
for suite in SceneActivity OverlayTransfer SpatialTransfer PermissionTransfer GeometryTransfer
do
  export ORB_TRIAL_OUTPUT="$(mktemp -d "$PWD/.workspace/activity-trial.XXXXXXXX")"
  rc=0
  ORB_IT=1 ORB_INSTALLED_IT=1 scripts/with-trial-app.sh go test -timeout=14m -count=1 -parallel=4 -v -run "^TestInstalled${suite}$" ./apps/orbd/integration > "$ORB_TRIAL_OUTPUT/run.log" 2>&1 || rc=$?
  echo "$rc" > "$ORB_TRIAL_OUTPUT/exit"
  python3 scripts/inkcheck/visibility.py "$ORB_TRIAL_OUTPUT" --images "$ORB_TRIAL_OUTPUT/images" > "$ORB_TRIAL_OUTPUT/pixels.jsonl"
done
```

Freeze the cases and [action checks](../../apps/orbd/integration/scene_activity_observe_test.go) before collecting results. Run both actors, retain replications and keep prior scores. Check the recognized request, actual ordered composition, final edit, reply and delivered audio independently. Geometry controls must cover repeated identical members, reversed stacking, missing lower content, uncommitted edits, wrong recipients and different legal choices. An explicit decline is terminal, including when another review condition fails. Check that a bound spatial relation survives a revision. Test empty, omitted and conflicting display evidence. Inject a pre-dispatch generation error and assert a nonempty public caption, no mutation, a diagnostic and a completed reply. Check that the matching voice session can continue. The final receipt compares the submitted target with the committed host stroke. A receipt cannot establish occlusion or correctness of the activity.

| Chain | Observations |
| --- | --- |
| Canopy, 8 typed turns | Cover an insert, recolor it underneath, answer an aside, locate it and move the cover without losing the lower member. |
| Dispatch, 9 typed turns | Respect a conditional no-op, explain it, handle a diversion, choose a permitted detour and continue under an additional constraint. |
| Exchange, 9 spoken turns | Reproduce a blocked continuation, answer the follow-up and choose a legal alternative. The position-specific oracle belongs only to the evaluator. |
| Shutters, 8 typed turns | Choose either free shape over a common backing, translate relative to its size, resume after a diversion, predict a reversal and carry it out on subsequent authority. |

Record the independent visual plan with the schedule. Canopy expects exactly one fully occluded component on turns 3 through 6. Turns 7 and 8 must reveal the restored raster from turn 6. Other chains require visible contributions. Keep the earlier all-visible metric alongside the [occlusion-aware report](../../scripts/inkcheck/README.md#final-frame-visibility-and-installed-trials). Two identical screen images can mask a missing object. Check the stored layers as well as the composite. A claim of progress followed by no action, an unrelated answer or an omitted explanation cannot pass merely because the frame stayed unchanged.

### Layered drawing

The offline tests cover selection boundaries, cross-session continuation, preview and final geometry, lost receipts, stale display handles, projection and resource limits. The independent layout grader includes deliberate alignment, visibility and occupancy errors.

From the repository root, this opt-in test sends synthetic turns to DeepSeek Flash and may incur charges. It uses the production selector, runtime, annotation adapter and display board with a 1600 by 1000 memory paint sink. It requires no microphone, screen capture or desktop input.

```sh
ORB_IT=1 ORB_STROKE_IT=1 ORB_VISUAL_MODEL_IT=1 go test -race -count=1 -v ./apps/orbd/internal/runtime -run '^TestLiveLayeredInk$'
```

Set `ORB_LAYERED_SVG` to an absolute .svg path to export the synthetic board for inspection. The test checks the unchanged base in every frame and the final layout. The opening position gives a measurable target. The live opening requires the correct standard symbol, side and cell for all 32 pieces. A freehand occupancy check alone cannot pass. A separate off-center outline case checks a centered addition and a third-turn color correction with exact point equality. SVG fonts and colors may differ from the Mac compositor.

On macOS, [TestCanvasTranslationOffscreen](../../apps/desktop/infrastructure/macos/canvas_translation_darwin_test.go) sends a corrected motion through DisplayBoard. It rasterizes the captured frames in the native canvas renderer, measures successive glyph positions and compares the stationary sibling against its original pixels. Run it with `go test -count=1 ./apps/desktop/infrastructure/macos -run TestCanvasTranslationOffscreen`. No visible application window is opened.

On macOS, `TestCanvasGlyphsOffscreen` builds the production canvas view in an isolated test process. It compares preview and final pixels without starting an application or touching the desktop. The vector renderer rejects symbols without a usable outline.

### Object edits

[Movement recovery](../../apps/orbd/internal/runtime/movement_recovery_live_test.go) drives synthetic final speech through a live model, fake hearing and speech, and the production display board with an in-memory paint sink. Run from the repository root.

```sh
ORB_IT=1 ORB_STROKE_IT=1 ORB_VISUAL_MODEL_IT=1 go test -count=1 -timeout 8m -parallel 3 -v ./apps/orbd/internal/runtime -run '^TestLiveMovementRecovery$'
```

The delegated opening leaves the move to the model. Three cases seed a mistaken addition through the normal geometry path. They test a single indirect correction, a series of objections and transfer to a different kind of symbol. The correction uses the live model. Other cases switch targets after a digression, restore only part of a color change and resize a shape. Check the painted endpoints, unchanged siblings, intermediate travel, lack of input on a question, delivered text and synthetic audio separately. A separate context of the same model judges speech relevance. Keep the raw diagnostic outcome and inspect any grading disagreement. This does not establish independent acceptance or microphone and speaker quality.

[Offline report tests](../../apps/orbd/infrastructure/realtime/cascade/effect_report_test.go) hold a requested move constant across a true translation, an addition and a lost receipt. They inject unsupported reports and verify that withholding speech cannot execute another action.

Run the offline protocol, projection and host tests from the repository root.

```sh
go test -race -count=1 ./apps/orbd/infrastructure/realtime/cascade ./apps/orbd/internal/runtime ./apps/desktop/infrastructure/computer
```

The translation matrix tests 396 placements on 99 rectangular grids. Each named address, numerical position and direction must produce the same projected result. The reference calculation uses the painted coordinates and checks untouched neighbors. Other tests inject a late model proposal, a lost receipt, an expired display, repeated speech holds and asynchronous cleanup.

Run the opt-in live cases with the same isolated fixture and billing conditions as layered drawing.

```sh
ORB_IT=1 ORB_STROKE_IT=1 ORB_VISUAL_MODEL_IT=1 go test -race -timeout 15m -count=1 -v ./apps/orbd/internal/runtime -run '^TestLiveObject'
```

- [Edits and interruption](../../apps/orbd/internal/runtime/object_live_test.go) grade all pieces after movement, substitution and color changes. A second layout checks relative placement, deletion and superseding an uncommitted deletion.
- [Mirror trials](../../apps/orbd/internal/runtime/object_variation_test.go) vary dimensions and the reference column while holding the final utterances fixed.
- [Transfer trials](../../apps/orbd/internal/runtime/object_transfer_test.go) measure freehand vertices, widths and colors after a side conversation and clarification. A question or aside must produce no canvas activity.
- [Additional transfer trials](../../apps/orbd/internal/runtime/object_unseen_test.go) use French instructions with a negated deletion and Spanish instructions with a rectangular seating chart. Check the unchanged stroke and follow the replacement symbol across two rows.
- [Length trials](../../apps/orbd/internal/runtime/object_lengths_test.go) swap the short and tall lines. Check for zero canvas activity during a math question and compare every vertex after the same edit in both scenes.
- Record every run, including invalid initial scenes and clarification failures. Keep new cases and scoring criteria fixed before inference. Once used for debugging, treat each case as a regression. These local tests are diagnostic. See [external experiments](turnprobe.md) for independent acceptance.

### Progressive ink and Spaces

Run the following on an isolated Mac to exercise the AppKit notifications that can accompany switching away from Orb's own full-screen window. The test posts a process-local notification during preview, extension and commit. It verifies the frame survives with unchanged display geometry, the hidden pill stays above ink without opening, and dismissal restores the pill's original level.

```sh
ORB_IT=1 ORB_DISPLAY_IT=1 go test -race -count=1 -v ./apps/desktop/infrastructure/macos -run '^TestDisplayInkSurvivesSpaceNotification$'
```

For a native UI trial, bring Orb to the front in both windowed and full-screen modes. Check a visible point on the main window via a fresh display capture. Verify a foreground control read reports Orb as its own window. Begin a stroke, switch to another full-screen application, extend the same stroke, then return to Orb and finish. Check the earlier ink after each transition. Draw across the bottom pill in voice and computer modes. Ink must remain visible beside it, controls must remain legible, and the canvas must never become key. Include another switch after returning to Orb. Two unrelated full-screen fixtures alone miss this case.

Run the following from the repository root on an idle, disposable Mac. The first command pauses a scripted stroke after the first two coordinates and checks compositor pixels before releasing the remainder. It samples red, green and blue fills and verifies that interruption removes only the pending preview. The second command creates two temporary full-screen Spaces on a single display. It requires existing Screen Recording and Accessibility access and enabled Control+Arrow shortcuts. Leave the keyboard and mouse idle. It checks adjacency before each shortcut, captures only the fixtures and panel, draws in both Spaces, clears the board and checks restoration. Check for a skip if permissions or the test-only WindowServer inventory are unavailable.

```sh
ORB_IT=1 ORB_DISPLAY_IT=1 ORB_STROKE_IT=1 go test -race -count=1 -v ./apps/orbd/internal/runtime -run '^TestVisibleCircleSessionOnMac$'
ORB_IT=1 ORB_DISPLAY_IT=1 ORB_SPACES_IT=1 go test -count=1 -v ./apps/desktop/infrastructure/macos -run '^TestDisplayInkAcrossSpaces$'
```

The Spaces test checks the current target, display snapshot and composited pixels through a filtered ScreenCaptureKit fixture. A production screenshot trial requires an isolated display with no personal content. Verify the main-display capture on each side of the switch and after returning. Check that the active display ID and the keyboard modifiers are unchanged after cleanup.

Both commands below send synthetic prompts to the configured DeepSeek test profile and can incur charges. The first uses the Mac fixture and requires the first native heart frame before the provider's final arguments. The second uses an isolated in-memory board, requires multiple packets, strokes and colors, and sends no screen data. Inspect rendered examples separately for gaps, proportions and recognizable details. The counts alone measure delivery.

```sh
ORB_IT=1 ORB_DISPLAY_IT=1 ORB_STROKE_IT=1 ORB_VISUAL_MODEL_IT=1 go test -race -count=1 -v ./apps/orbd/internal/runtime -run '^TestVisibleCircleSessionOnMac$'
ORB_IT=1 ORB_STROKE_IT=1 ORB_VISUAL_MODEL_IT=1 go test -race -count=1 -v ./apps/orbd/internal/runtime -run '^TestLiveMulticolorDrawing$'
```

### Foreground control and signed application checks

For the target boundary, run the Cascade tests for desktop evidence and internal pages, the runtime launch test and desktop focus and settings tests. In a disposable signed Mac session, minimize Orb, leave it active with only the pill visible, and ask about the desktop and the Orb dashboard separately. Verify the two sources with distinct labels. Ask to open System Settings, decline once, and repeat with approval. Verify the actual foreground bundle and a visible window. Change focus during review and verify cancellation. See [the acceptance study](../research/computer-use-harness.md#next-acceptance-study).

On a disposable macOS desktop with Screen Recording and Accessibility granted to the test host, run the following from the repository root. This test temporarily changes foreground apps. It compiles two temporary Cocoa fixtures, minimizes the front window, checks the separate focus and click reviews and requires a receipt from the target button under a large accessibility tree. The test supplies a synthetic capture and approves only fixture actions.

```sh
cd apps/desktop
ORB_IT=1 ORB_FOCUS_IT=1 go test -count=1 ./infrastructure/macos -run '^TestMinimizedFrontButton$' -v
```

Run the signed bundle on an Apple silicon Mac without AUV on the system path. Verify that `Contents/Resources/auv` is executable and reports version 0.0.44. Use a disposable document. Avoid personal data. Record OS, app, language and input method.

1. Start with a new profile and verify **Always**. Grant only Screen Recording. Check that the guide closes without opening Accessibility and control stays unavailable. Grant Accessibility from its own row. Ask Orb to change to **When asked** from Home and verify after restart.
2. Focus TextEdit, press **Option Shift Space** and type a request. Verify the front app stays in focus and the existing bottom pill expands in place. Click the Orb to toggle the microphone in both normal and compact control modes. Check that no separate microphone button or upper window appears. Ask for a highlight first. Confirm no input reached the document.
3. Fill an empty plain field, then change one word. Inspect the whole proposal, accept once and verify the result. Decline a second change. Switch apps during a pending decision and confirm no input follows.
4. Turn on the mic, ask for another edit and speak over the response. Verify audio continues during review and interruption cancels the obsolete step. Repeat with mouse takeover, double Escape, permission revocation and daemon loss.
5. Check both languages and appearances, a long reply, a long field, the shortcut hints and an external display. End the session and check that no further observations occur. Verify the independent voice mic state.
6. On a Mac, check that the annotation close button removes one mark, that the underlying control remains clickable and that switching apps clears old marks. Compare the three action delays. Opt in to scrolling and confirm that clicks still pause.
7. Test window capture with an overlapping app and verify the saved image and movie contain only the reviewed window. Decline a capture, then interrupt another one while recording. Check the contents of Downloads.
8. With an image-capable live provider, leave sharing off and check that the provider receives no automatic frames. Enable sharing, draw over a disposable window and check that the model image excludes ink, the review panel and other apps. Click and scroll through the stroke. Interrupt an unfinished path while a previous stroke is visible. Dismiss the overlay during review. Old input must not land. Move to another display and then disable sharing mid-capture. Confirm that the in-flight frame is discarded.
9. With DeepSeek Flash and the cascade, open a disposable chart. Ask which color is largest. Inspect request counts and image dimensions without logging contents. Expect a single foreground JPEG on a successful first observation with live sharing on. Repeat by typing with the microphone off and the same image grant. Expect one eligible foreground picture again. Then try sharing off, the Text only sharing setting, a custom endpoint, a secure field and a window crossing displays. Expect no automatic JPEG. Toggle sharing off and back on while capturing. A previous frame must be rejected. Confirm that neither tool history nor the next turn contains the image.
10. Ask to highlight a control whose displayed number differs from its item ID. Check the marked item and verify that no input was issued. Repeat with the focus changing during capture and a physical action pending. Compare [the Linux trials](duplex/vision/README.md).
11. With a disposable offline mailbox, repeat the [recording and reply trial](duplex/capture/README.md) on the signed Mac build. Include a similarly named video that is selected by default. Change the note by voice while a review is open. Recheck the recipient, original thread, meaning of the latest note, MOV bytes and empty delivery queues outside Orb. Repeat after changing only the document title during approval, losing window focus mid-recording and canceling before publication. Inspect hidden staging directories and check for any additional review after Save.

On Linux, run `make check` with speech models installed. Set `ORB_SNAPSHOT` to an existing directory for `go test -count=1 ./apps/desktop/ui/pages/control` to save the panel frames. The tests use simulated audio and windows.

Repeat the [document corrections](duplex/corrections/README.md) in a disposable short document on a signed Mac. Test a unique selection after an emoji, conflicting matches, an unsupported range, a tab change during approval and takeover between selection and typing. Verify both the file and buffer before and after Undo. Check autosave separately. Record any extra reviews and any second Save proposal after speech interrupts the first.

Check [spoken results and capture](duplex/playback/README.md). A progress acknowledgment cannot substitute for the final answer. Measure speech onset from samples as well as packet timing. Review an explicit screenshot and recording separately. Then give an instruction forbidding capture and check that the file list stays unchanged. Test a spoken change to a pending chart edit, inspect the saved chart and count every repeated request.

Read the [repeat workflows](duplex/workflows/README.md) for pinned local speech tests and verification failures. Repeat an initially empty document with two similar windows and check for a duplicate write. Change focus to a field with the same value during an edit and verify that Orb stops without retrying.

Repeat the [switch trials](duplex/switches/README.md) in a disposable settings panel on a signed Mac. Verify one named switch before and after a click, a repeated request that needs no input, duplicate labels, mixed values, a switched document and a compound request. Interrupt before approval, then race a physical pointer movement against AUV dispatch. Check the application and system preferences independently. A temporary setting must never be reported as saved.

Repeat the [document trials](duplex/documents/README.md) on a signed Mac. Use a long disposable document. Confirm the displayed scroll multiplier and actual direction in a nested pane. Compare `document_start` and `document_end` with the first and last visible lines. Interrupt a pending jump and move focus during approval. A second focused editor must block the key. Inspect uniform and mixed text styles, then check that the same selection survives a toolbar action before saving. Confirm the requested facts and file contents independently of transcription.

Repeat the [Writer selection correction](duplex/formatting/README.md) on a signed Mac. Check that selection alone never types. Speak the replacement request while the first toolbar action awaits review. Confirm that the earlier action never runs, then inspect the saved file in another viewer. Also change the selection manually during review and check that the pending input stops. Record the action state, actual saved formatting and any claims about persistence separately.

Repeat the [DeepSeek interruption trials](duplex/turns/README.md). Check that an acknowledgment survives the gap between synthesis and playback completion. Then interrupt a pending input, verify cancellation and check the new target. Say a standalone stop and check that sharing ends before another observation. Keep missing transcripts in the denominator.

For Linux, see the [real desktop runs](duplex/native/README.md) and [duplex benchmark](duplex/README.md). Recompute results offline with `ORB_RESULTS="$PWD/docs/quality/duplex" bash scripts/duplex/run.sh report`. Live browser runs use the paid DeepSeek API. The default interruption probes also use paid DeepSeek speech.

Run `go test -race -count=20 -run TestComputerDuplexRedirectDuringReview ./apps/orbd/internal/runtime` for the scripted interruption regression. It forces recognition to start the next reply before the earlier speech event reaches the conversation loop. Check both silent review and active playback.

To validate the AUV command line without sending input, use a disposable window at least 320 by 160 points. Set `ORB_IT=1` and `ORB_AUV_TEST_WINDOW` to the window reference ID from `auv --no-daemon invoke window.list --json`. Run `go test -count=1 -run TestAUVCommandsDryRun ./apps/desktop/infrastructure/computer`. Linux uses AT-SPI paths for this test. The Mac uses the numeric window ID.

## External cascade experiments

Build the public synthetic driver with `go build -tags orbqta -o .workspace/turnprobe ./qta/cmd/turnprobe`. Its [JSONL contract](turnprobe.md) lets an independent host control model completions and validate dispatch outside the product. Compare frozen revisions with the same driver. Preserve incomplete and failed trials. Live voice, physical displays and hidden cases require separate evaluator access. The [research workflow](https://github.com/AstraFoundry/workspace/blob/codex/research-loop/docs/autonomous-improvement.md) covers baselines, disconfirming evidence and review.

### Browser approval and result delivery

Run the following offline checks as part of `make check`. Keep the [turnprobe](turnprobe.md) baseline and independent grader unchanged. Count host dispatches separately from claims, receipts and spoken replies.

- `TestBrowseTaskAcrossSearchAndFreshResults` exercises a synthetic launch, search, skipped submission, fresh controls, a result link and a declined Star button. Expect two user decisions and four dispatched inputs. Check expiry, app and turn changes in `TestBrowserGrantBounds` and single-step launches in `TestLaunchOnlyOffersNoUnusedScope`.
- `TestCoveredFieldDiscardsFrameWithoutRetry`, `TestRepeatedBrowserMissReplansAgainstNewIDs`, `TestReturnCannotBeResubmittedAfterSlowSearch` and `TestLostDeliveryNeverReplaysEvenOutsideCascade` distinguish skipped commands from attempted ones. Check delivery counts and frame changes.
- `TestConversationDelivery`, `TestMissingReplyAfterInputNeverReplaysIt` and `TestCompletedToolTextSurvivesSpeechFailure` compare the final caption with the speech sink across ordinary translations, private records, blank replies and speech failure. Check setup routing and fresh permission review with `TestSetupRouting` and `TestDisabledScreenResumeRechecksLaunch`.

For signed macOS acceptance, use a test browser profile and a harmless test page. Inspect both languages at the minimum panel width. Choose the task grant, search for supplied terms and follow a link containing nested heading text. Verify the actual field value, destination and absence of extra reviews for eligible steps. Cover the search box with another control and confirm no click is delivered there. Decline an account action and verify unchanged account state. Repeat in a new turn and check the grant has expired. Offline tests cannot prove the browser's native Accessibility hierarchy or a remote account change.

### Rechecking a blocked desktop request

Run the offline Cascade continuation tests, the desktop sidebar tests and the daemon trace tests. Exercise an initial control-off receipt, a fresh user continuation, a changed target, a selection with a stale detail pane, missing images, and trace redaction and rotation. On a signed Mac, verify a launch through the normal review and then open a different Settings pane. Check that a single reviewed row selection changes the pane title and that a navigation request leaves every switch unchanged. Verify the saved reply against [desktop diagnostics](../operations/local-dev.md#desktop-diagnostics). Keep synthetic test output separate from actual host observations.

For System Settings, run `TestSettingsBackgroundReadsAreDeclinable` and `TestOffscreenSettingsPaneUsesOnlyReviewedMenu`. Check both sampling paths, a pending review and a foreground change before the next timer tick. On an authorized Mac, start with a scrolled Settings window. Compare the position before and after an idle interval without repeated accessibility inspection. Request a network pane outside the visible sidebar. Confirm one review, one native action, an updated title and selected row, and no changes to the network switch. A delivered action alone is insufficient.

### Desktop input and evidence checks

Run `make check` offline. Include race checks on the desktop computer and macOS adapters, daemon runtime, Cascade, integration fixtures, protocol and realtime packages. Vary field mutability independently of keyboard capability, focus, echo, pending submission, local approvals, intervening edits, manual takeover and window identity. Verify that a filtered miss cannot open a different window. Reject incomplete or unsupported speech even if a different action succeeded. Keep the evidence available to a later question.

Use the [packaged daemon trial setup](#real-inference-with-a-packaged-daemon) with a new private output directory for each invocation. With the same provider and speech configuration, run each opt-in test separately with `scripts/with-trial-app.sh go test -timeout=14m -count=1 -v -run '^TestInstalledComputerTransfer$' ./apps/orbd/integration`. Replace the test name for the other cohorts. Record the daemon and host source hashes. Leave the regular installation untouched.

- `TestInstalledComputerTransfer` covers 25 turns including 10 synthesized voice inputs. It compares identical requests on two keyboard capabilities, a staged draft, a form correction across applications, an unrelated question, an approval refusal and a later retry.
- `TestInstalledComputerReplan` covers six turns. In one branch the operator reorders controls before dispatch. In the other branch the operator takes over. Check the fresh target and approvals independently of the spoken explanation.
- `TestInstalledComputerEvidence` adds a separate eleven-turn diagnostic with paired voice requests and a literal field value resembling a restriction. Score it separately from the original series.

These tests use the packaged daemon, production client and Computer Use session with isolated in-memory windows. Synthetic audio uses real recognition and synthesis with virtual playout. No shell executes the proposed text. Preserve every attempt, including setup failures and unscored turns. Independently check actions, input text, requested omissions, visible reply, spoken meaning, audio delivery and whether each follow-up explains the relevant result. The program text can be assessed separately from the delivery of Return.

For a native test, use `TestKeyboardInputFrontWindow` only with a disposable non-executing line reader, an independently verified window number and a fresh random prompt. Set `ORB_IT=1`, `ORB_KEYBOARD_IT=1`, `ORB_KEYBOARD_IT_WINDOW` and `ORB_KEYBOARD_IT_MARK` for that test alone. Check received bytes outside Orb and close only the fixture. Never target a working terminal session. This check covers the local input path only. A visible typed echo or an input receipt cannot prove file creation, execution or output.

## Desktop dialogue and browser navigation

Run from the repository root. The offline suite checks state and dispatch separately from model interpretation.

- `go test ./apps/orbd/infrastructure/realtime/cascade -run TestDesktopChoiceAfterObservation -count=1` checks that a choice discovered after inspection becomes a question, with a new bound read after the answer.
- `go test -tags orbqta ./qta/cases/speech -run TestBrowserClarification -count=1` interrupts a pending input with synthetic speech, corrects the destination, and tests confirmation, cancellation and a lost receipt against a disposable host.
- `go test ./apps/orbd/internal/runtime -run 'TestBrowserRepairsKeyAndVerifiesNewPage|TestInvalidKeyNeverConsumesHostApproval' -count=1` runs the real tool runtime and desktop session with a simulated browser driver. Check the number of submissions, reviews and fresh reads.
- `ORB_IT=1 node --test qta/cmd/turnprobe/browser.test.cjs` requires the Playwright Node package and matching Chromium. This isolated test uses a scripted model and browser adapter. It intercepts requests locally, enters the corrected term and checks the URL, visible result and exact navigation count.
- `ORB_IT=1 ORB_REPAIR_IT=1 go test -count=1 -v ./apps/orbd/infrastructure/realtime/cascade -run '^TestLive(DesktopSelection|DesktopClarificationFlow|LiteralAndRestrictedDesktop|DesktopReadback|OverlapDecision|OverlapPlayback)$'` sends synthetic inputs to DeepSeek and can incur usage charges. The suite checks literal queries, operation restrictions, corrections, readback claims and overlap decisions. The form lives in memory. The result identifier becomes available only on a fresh read after submission. Keep failures in evaluation records.

Run `ORB_IT=1 ORB_REPAIR_IT=1 go test -count=1 -v ./apps/orbd/internal/runtime -run '^TestLiveNativeScope$'` for the native tool envelope. DeepSeek is the live text model in this check. The voice transport and host actions are simulated. The overlap playback test also uses simulated speech recognition, synthesis and playback receipts.

The combined check runs with `ORB_IT=1 ORB_REPAIR_IT=1 ORB_BROWSER_IT=1 go test -count=1 -v ./apps/orbd/internal/runtime -run '^TestLiveBrowserCorrection$'`. It requires DeepSeek access and Playwright with Chromium. It uses synthetic text, real model calls, Cascade, the runtime and desktop session. The isolated driver automatically accepts reviews for a disposable form, intercepts all web requests and verifies a single corrected submission, its URL and a random record number in the final answer for each of seven search terms. The terms include literal questions, prohibitions and command names. Model calls may incur charges.

For native acceptance use a separate macOS test profile with a signed build. Correct a browser query by voice while the first input is awaiting review. Confirm the revised action and verify the resulting page, then repeat with a refusal and a foreground app switch. Neither negative case should send another input. The automated tests do not establish microphone recognition, Safari Accessibility behavior or local review presentation.

## Live task continuity

[ADR 052](../decisions/052-live-continuity.md) defines which task details survive a correction. Start with `make check`. Then exercise cancellation, frame replacement, handoff and timing under the race detector from the checkout root.

```sh
go test -count=1 -race ./apps/desktop/infrastructure/computer ./apps/orbd/infrastructure/realtime/cascade ./apps/orbd/internal/runtime ./apps/orbd/internal/server ./packages/core/realtime
go test -count=1 -race -tags orbqta ./qta/cases/speech -run TestBrowserClarification
```

The following opt-in suites use the configured DeepSeek keychain entry and can incur model charges. The browser tests need Node to resolve Playwright and its installed Chromium. They intercept website traffic in an isolated profile. All instructions, speech events, form data and pictures are synthetic. No real microphone, personal browser, display or review panel participates.

```sh
ORB_IT=1 ORB_REPAIR_IT=1 go test -race -count=1 -v ./apps/orbd/infrastructure/realtime/cascade -run '^TestLive(RepairPoint|PausedTaskEvidence|DesktopFieldScope|DesktopSelection|DesktopClarificationFlow|LiteralAndRestrictedDesktop|DesktopReadback)$'
ORB_IT=1 ORB_REPAIR_IT=1 ORB_BROWSER_IT=1 ORB_STROKE_IT=1 go test -race -count=1 -v ./apps/orbd/internal/runtime -run '^TestLive(BrowserCorrection|SpokenReviewCorrections|InterleavedTasks|CrossModeCancellation)$'
ORB_IT=1 ORB_REPAIR_IT=1 ORB_VISUAL_MODEL_IT=1 ORB_STROKE_IT=1 go test -race -count=1 -v ./apps/orbd/internal/runtime -run '^TestLive(WindowRevision|LayeredInk|LayeredLabel|LayeredBranch|RepairLayers|MulticolorDrawing)$'
```

- In the ten-turn interleaving run, stop a replacement during review, request a correction and change topics. Drawing, arithmetic, an unrelated assent and a read-only inspection must not edit the form. Return to the task and apply only the newest correction. Recolor the drawing without moving it. Submit on explicit instruction and read the fresh random identifier. Check every driver operation.
- In the eight-turn cancellation run, alternate typed and spoken sessions after each request. An agreement after a side question and an agreement after cancellation must both leave the original form unchanged. Only the last independent request may replace the field.
- In the speech test interrupt two reviews in succession. Only the third value may reach the browser. In the window test keep the question and accessibility tree identical across input modes. The answer must change with the current picture.
- Inspect the paint sink for both streamed and whole-stroke previews. Check the base and side layers, projected label positions, recolors, rollback and final composition. Retain failed model runs alongside later attempts. A successful caption or tool receipt alone does not pass a case.

For signed Mac acceptance, also type an unsent draft during playback and during a pending review in each composer. Check that obsolete motion and input stop, clearing the draft does not restart work and no review survives. Repeat by speaking over playback and switching modes. Compare local review, dispatch and paint bounds in the redacted trace with observed browser and display changes. Test screen revocation with a queued picture and end control while the selector is unavailable.

## Installed task continuity trials

See [ADR 058](../decisions/058-task-evidence.md), [evidence sources](../research/orb-memory-recall.md) and the [external evaluation policy](turnprobe.md). Use synthetic inputs. Keep cases, hard predicates, model choice, the judge rubric and the repeat count fixed for a comparison. Save original artifacts even when setup fails. Never overwrite a run with a retry. A changed case, transport or scoring rule starts a separate cohort.

### Offline gates

Run `make check`. The regression suite follows a failed member edit through the next selector, both spoken drafts and both reviews. It covers the case where nothing was dispatched and the refusal itself is the reference. It checks generation ownership, expiry through a digression, cancellation, speech provenance, an untrusted verdict, a rejected rewrite, an occupied destination and a later explicit retry. Memory tests exercise the Runtime queue, scope binding and actual storage. The browser QTA case requires the post-cancel response to remain tool-free even when the passive reviewer still sees an earlier outcome.

### Real inference with a packaged daemon

The [installed driver](../../apps/orbd/integration/installed_test.go) starts the actual packaged orbd executable in a fresh profile. Its desktop peer is the checkout's production WebSocket client and offscreen DisplayBoard. The native application shell, physical monitor and microphone are outside this test. Screen inspection, real keyboard events and unrelated host actions are blocked. The speech chain uses generated PCM, real recognition and synthesis, and waits for playback. It requires the local VAD model and, for the default cloud speech path, the configured provider in Keychain. A run incurs inference charges.

Run `make build` from the repository root before candidate trials. The [trial launcher](../../scripts/with-trial-app.sh) copies the signed build into a unique system temporary directory, verifies its signature and sets `ORB_TRIAL_DAEMON` for the command. Set `ORB_TRIAL_SOURCE` for another signed build or `ORB_TRIAL_EXPECTED_SHA256` to pin the daemon. Reserve `/Applications/Orb.app` for explicit release comparisons. Never install trial copies in either Applications folder.

The launcher removes its own temporary directory on success, failure and handled interrupts. A forced kill or power loss can leave a temporary copy behind. Run `scripts/test-with-trial-app.sh` after building to check cleanup offline. Give each attempt a fresh private output directory outside the temporary app and retain all evidence and exit codes.

```sh
mkdir -p .workspace
export ORB_IT=1 ORB_INSTALLED_IT=1
export ORB_TRIAL_OUTPUT="$(mktemp -d "$PWD/.workspace/installed.XXXXXXXX")"
status=0
scripts/with-trial-app.sh bash -ec '
    shasum -a 256 "$ORB_TRIAL_DAEMON" apps/orbd/integration/*_test.go > "$ORB_TRIAL_OUTPUT/inputs.sha256"
    exec go test -count=2 -parallel=5 -timeout=10m -v -run "^TestInstalled$" ./apps/orbd/integration
' > "$ORB_TRIAL_OUTPUT/run.log" 2>&1 || status=$?
echo "$status" > "$ORB_TRIAL_OUTPUT/exit-code"
test "$status" -eq 0
```

Repeat with a fresh directory and `-run '^TestInstalledTransfer$'` for the separate ten-turn storage-map case. It combines movement, a durable write, an occupied target, a short explanation request, unrelated arithmetic, a relative correction and a paraphrased memory read. Keep this result separate from the original cohort. A transfer case used during debugging is no longer a hidden evaluation.

| Chain | Independent observations |
| --- | --- |
| Opening | Recolor before placement, both complete sides, side conversation, three legal movements from the actual state, then an explanation |
| Markers | Stable membership during motion, destination occupied by another member, no alternative chosen, previous success, authorized retry |
| Tokens | No invented object, reason for non-action, revised target, correct last displacement |
| Speech | Actual recognized words, sound and delivery, intermediate frames, participant and movement, relevance of the reply |
| Memory | Document after the write, no extra writes, separate process on the same profile, actual read and search receipts and answer values |

Inspect per-turn artifacts and the process log. Count all attempts including missing results, first failures, unscored or interrupted runs. A result file with `machine_checks_passed` covers only the predicates of that fixture. Inspect before and after paint, actual operands and command counts. Speech can be incomplete even when geometry passes. A restarted daemon can restore conversation history. Require evidence of a real lookup independently of the answer.

### Continuation and retrieval transfer cases

Run `TestInstalledTransferChains` with the same installed test environment and local speech enabled. Give every launch a new output directory. These cases are a separate cohort. Keep the original nine cases and their graders frozen.

| Chain | Independent observations |
| --- | --- |
| Print line, 12 turns | Define a repeatable operation on a rectangular tray, interrupt it with arithmetic, resume, change actor, align to the last mover, refuse an occupied cell, explain and revise |
| Aquarium, 10 spoken turns | Check recognition, returned audio, two colored marks, relative placement after two arithmetic turns, rejection, follow-up, recovery and final locations |
| Archive, 12 turns | Use three processes, similarly named subjects, a separate attribute and three versions of a value. Require five searches, correct responses, no host activity and no change to durable memory |

Use `TestInstalledCounterMotion` separately to measure transfer after freezing a candidate. Two gauges use opposite increments. Vary whether shape distinguishes them and preserve their actual paint. Check repeated ticks for the same participant, a passive readback, a digression, an actor switch, alignment and refusal. Do not fold these cases into the original denominator.

The post-hoc reviewer registry includes these five additions. It uses the actual grid dimensions and marks process boundaries for historical questions. The mechanical checks for stillness and refusal establish only that the host received no change. Independently review whether the answer addresses the question, distinguishes non-dispatch from lack of permission and preserves subject identity. Record incomplete, unreviewed and uncertain turns separately. Do not replace an original grade or call a scripted model test a semantic pass.

Observe the first divergence and all downstream failures. A valid final position cannot erase a skipped step. Reconstruct displacement from consecutive frames independently of the model report. A search receipt alone cannot show whether the source statement reached answer generation.

### Local model gateway for installed trials

The installed test driver can use a local Chat Completions gateway such as TT switch. Start with the same gated test environment, a fresh output directory and a daemon built with the current profile support. Use a provider-specific loopback URL that lists the actor model. The example uses TT switch's OpenCode route. Substitute the actual local port and provider ID. Do not put credentials in the URL.

```sh
export ORB_TRIAL_BASE_URL="http://127.0.0.1:15721/opencode/${TT_PROVIDER_ID:?set the local provider ID}/v1"
export ORB_TRIAL_MODEL=hy4std
unset ORB_TRIAL_JUDGE_MODEL ORB_SEMANTIC_IT
export ORB_TRIAL_AUDIT=1 ORB_TRIAL_SPEECH=local ORB_TRIAL_TOOL_CHOICE=required
export ORB_TRIAL_REASONING_EFFORT=none
export ORB_TRIAL_OUTPUT="$(mktemp -d "$PWD/.workspace/hy4.XXXXXXXX")"
status=0
scripts/with-trial-app.sh bash -ec '
    shasum -a 256 "$ORB_TRIAL_DAEMON" apps/orbd/integration/*_test.go > "$ORB_TRIAL_OUTPUT/inputs.sha256"
    exec go test -count=2 -timeout=10m -v -run "^TestInstalledCheckpoint$" ./apps/orbd/integration
' > "$ORB_TRIAL_OUTPUT/run.log" 2>&1 || status=$?
echo "$status" > "$ORB_TRIAL_OUTPUT/exit-code"
test "$status" -eq 0
```

This example runs only the standard actor. Review replies separately against the actual evidence. For optional independent semantic review, unset the audit and tool choice overrides and set ORB_TRIAL_JUDGE_MODEL to a distinct model available on the route. Without a gateway and model override, the original DeepSeek actor and judge remain the defaults. A local actor requires an explicit, different local judge for review. The driver checks the requested model against the recorded profiles in each process. The loopback profile has no key reference. The gateway handles upstream credentials and can forward synthetic inputs to its provider. The actor setting does not switch speech recognition or synthesis.

The optional effort setting sends `reasoning_effort=none` through Republic for compatible chat models that count hidden reasoning against the completion budget. Omit it to retain the server default. An older installed daemon can ignore that profile field. Verify the executable hash and the actual gateway route. Treat changes of actor, judge or inference settings as new cohorts. Two models in the same family can share errors.

The optional tool choice capability asks compatible adapters for a required call in single-tool proposal phases only. Leave it unset when replaying older baselines. With audit enabled, an isolated test observer forwards synthetic traffic to the loopback gateway. It inserts only a missing disabled-effort field for older binaries. It records the request budget, finish reason, latency, HTTP status and tool structure. It can also record allowlisted mode, reference, verdict, source and ordering enums. For known synthetic history probes, it counts retrieved excerpts and records whether the expected value occurred in user evidence before answer generation. It does not retain prompts or free-form arguments. The observer never adds expected answers to model input. A response with HTTP 200 can still contain a truncated proposal. Never direct a resident profile or private conversation at the observer.

Local speech trials link the installed Arion Qwen3 ASR 1.7B and Orb Qwen3 TTS 0.6B model directories into the disposable profile. The driver sends paced synthetic speech through the actual WebSocket audio path and checks returned audio and playback. Inspect recognized text, movement and spoken meaning independently. An inactive desktop pause must be acknowledged consistently with the desktop client. Unexpected pauses still fail the fixture. Keep startup failures alongside completed runs.

Run `TestInstalledContinuation` separately to replay the opening with the seventh instruction taken from the speech chain. Its geometry checks stay identical. Keep the original wording, including the ambiguous ordinal, in the main suite.

### Semantic review

For a separate, tool-free critique of a completed synthetic run, keep the same `ORB_TRIAL_OUTPUT` and set a distinct output location. The [semantic reviewer](../../apps/orbd/integration/semantic_test.go) sends only synthetic case data and observed outcomes to a different model from the same provider. Do not point it at real user data.

```sh
export ORB_SEMANTIC_OUTPUT="$(mktemp -d "$PWD/.workspace/review.XXXXXXXX")"
ORB_SEMANTIC_IT=1 go test -count=1 -parallel=4 -v -run '^TestGradeSemantic$' ./apps/orbd/integration > "$ORB_SEMANTIC_OUTPUT/run.log" 2>&1
```

Preserve malformed grades and disagreements. A second model can share the actor's errors or reject valid arithmetic. Physically verified facts outrank the grader. Review the first divergence manually, including correct answers followed by unsupported speculation. Report repeated whole-chain success separately from per-turn rates and evaluator failures. External acceptance still needs a separately controlled, previously unseen case set.

See [installed trial findings](../research/task-evaluation.md) for the limitations of the original baseline. `TestLiveVetoFollowUp` is a separate controlled diagnostic with `ORB_IT=1 ORB_REPAIR_IT=1`. It seeds only the preceding failed operation, then runs real answer selection and review. The hard checks require both proposed endpoints and no new host action. Inspect the rejection explanation for attribution, technical labels and unsupported speculation.

### Continuation and retrieval transfer cases

Run each group in a new private output directory using the same signed daemon, two repetitions, input hashes and opt-in flags above. Keep generated profiles isolated. Use the exact test name in the `-run` expression.

| Test | What is checked independently of the spoken answer |
| --- | --- |
| `TestInstalledRoutes` | Two twelve-turn chains in different languages. Stage lighting combines a blocked move, arithmetic, relative placement and reversal. The travel map includes repeated displacement, a switch of subject, adjacency and correction. Verify symbol identity, paint, frame counts and every position. |
| `TestInstalledRecall` | Three fresh processes, two saved facts, a transient statement, a revision and questions about current and superseded values. Check both documents and the ordered read, write and search receipts. |
| `TestInstalledCheckpoint` | Stop the process after an occupied target. Verify the rejected source, target and category on disk. Restart with no live scene. Require both requested addresses in the answer and zero desktop mutations. |
| `TestInstalledSignals` | Two identical glyphs with different paint, a digression, movement, a conflict and a revised destination. Exact glyph identity matters. A visually similar path is a failure under this protocol. |
| `TestInstalledStudio` | A thirteen-turn workshop seating plan switches the reference member twice, pauses for a calculation, declines an occupied destination, explains it, moves the previously blocked chair and reverses just that slide. Check both chairs at every turn. |

Keep the extended groups separate from the original five scenarios and warehouse case. Use the same post-hoc semantic review command for each synthetic cohort. A rejected answer, an incomplete evaluation and a missed endpoint are distinct outcomes. Include every launch even if failure occurs before the first response. The absence of visible symbols is not evidence that no grid was drawn. The semantic observations describe the grid dimensions independently of its population. This change to observations prevents direct comparison with earlier dialogue-only grading.

The [second continuity investigation](../research/continuity-followup.md) documents the failure mechanisms and the limits of the experiment. New scenarios stop being hidden once their transcripts have been inspected.
