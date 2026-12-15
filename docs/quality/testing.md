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

```sh
make check
```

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
