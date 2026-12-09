# Testing

Orb tests run across four layers: fast unit tests with fakes (including white-box QTA cases), headless UI and snapshot tests, opt-in live integration tests (`ORB_IT=1`), and manual end-to-end acceptance (the macOS Phase 1 checklist plus a separate novice end-to-end scenario).

## 1. Unit tests with fakes

Every package in `packages/core`, `apps/orbd`, and `apps/desktop` has fast, deterministic unit tests that run without network calls, live agents, or audio hardware:

- **Core (`packages/core`):** Tests drive use cases against fake implementations of `ports.go` (`AudioDuplex`, `Hearing`, `Speech`, `Brain`, `Agents`, `Store`, `Skills`, `Borrowing`, `Watcher`, `Notifier`), plus protocol discovery/codec, session journal, gateway, goal, memory, perception, proactive, realtime, surface, and task packages.
- **Daemon infrastructure (`apps/orbd/infrastructure/*`):** The live backend adapters live in `apps/orbd/infrastructure`, with unit tests covering:
  - `asr`, `hearing`, `speech`, `speechmodel`, `speechregistry`, `ttsworker`, `models` — turn-taking state, hotwords, worker and voice-pack path resolution, and cloud/local adapter seams.
  - `brain`, `llm`, `realtime` — streaming, tool call parsing, provider registries, and realtime session/cascade adapters against fakes and `httptest.Server`.
  - `gateway` — ACP, A2A, native, and worktree adapters with fake child processes and streams.
  - `store`, `memory`, `surface` — SQLite migrations, round-trip CRUD, journal/context persistence, memory consolidation, and surface server/store behavior in `t.TempDir()`.
  - `borrow`, `proactive`, `skills`, `perception`, `mcpicon`, `oauthloopback`, `keychain`, `datapath` — fixture scanning, secret redaction, watch/lookout checks, skill loading and execution, keychain command scrubbing, and `ORB_DATA_DIR` resolution.
- **Desktop infrastructure (`apps/desktop/infrastructure/*`):** Desktop-local adapters (`acp`, `audio`, `datapath`, `macos`) test connector wiring, audio decode/resample/meter logic, path resolution, and macOS guide placement.

Run `go vet ./...` and `go test ./...` across all three modules (`packages/core`, `apps/orbd`, and `apps/desktop`):

```sh
make check
```

### White-box QTA (`TestQTA...`)

White-box QTA cases are ordinary Go unit tests named `TestQTA...` that run as part of `make check` (or selectively via `go test -run TestQTA ./...`). Do not add or wire a Python QTAF / QT4 runner: Tencent QTAF is an end-to-end device-farm runner and is the wrong layer for these unit and subsystem invariants.

Every `TestQTA...` test must restore its environment cleanly:

- Write files only under `t.TempDir()`.
- Apply environment overrides exclusively through `t.Setenv`.
- Stop any spawned processes, servers, stores, or locks in `t.Cleanup`.
- Never write to the real home directory or `~/Library`.
- Never leak auth tokens in error messages.
- Never require `ORB_IT=1`, network access, or speech-model downloads.

Current white-box QTA coverage locks the following contracts:

- **Model paths (`apps/orbd/infrastructure/models/models_test.go`):** Hearing (`silero_vad.onnx`) and Kokoro voice-pack paths resolve from a temp `ORB_MODELS_DIR`, fall back to `ORB_DATA_DIR/models` when `ORB_MODELS_DIR` is unset, prefer `ORB_MODELS_DIR` when both exist, and return a zero path set with the plain `"Speech synthesis models are not installed."` error when `voices.bin` is missing.
- **Turn-taking (`apps/orbd/infrastructure/hearing/qta_test.go`, `turn.go`):** Chinese sentence enders (`。`, `？`, `！`) finalize a turn at 500 ms of trailing silence with `SpeechFinal.At` anchored to speech end; a hypothesis before onset emits nothing until the onset-crossing chunk emits `SpeechStarted` and `SpeechPartial`; after `SpeechFinal`, further `advance` calls stay quiet until the caller resets `turnState` to zero; sub-onset chatter bursts do not latch the turn or block the next real utterance.
- **Discovery (`packages/core/protocol/qta_test.go`):** `Publish` writes `orbd.json` with mode `0600`, removes its temporary file, and round-trips through `ReadEndpoint`; a second `Publish` replaces the record and drops the previous token; unsafe records (mode `0644`, short token, port `0`, or PID `0`) are rejected with an empty endpoint and without the token in the error text.
- **Journal (`packages/core/session/journal/qta_test.go`):** Queuing work with `Note` does not flush until a session event arrives, and a turn-ending `EvTurnEnded` or `EvFailed` event still flushes and persists the queued instruction, reloads on reopen, ignores events after `Close`, and keeps all files inside its temp directory.
- **Daemon lock (`apps/orbd/qta_test.go`):** A second `lockDaemon` call while the first lock is held fails with `EWOULDBLOCK`; closing the first lock releases the file descriptor and allows the next `lockDaemon` to succeed, with no `orbd.lock` fd left open afterward.
- **Facade and store (`packages/core/application/qta_test.go`, `apps/orbd/infrastructure/store/qta_test.go`):** Barge-in flushes playback, marks the Orb turn interrupted, and does not cancel an in-flight ACP session; a backchannel (such as `"uh-huh"`) does not flush or interrupt the spoken utterance; a barge-in while a permission prompt is being spoken answers `reject_once` without cancelling the session; an Orb-created trigger starts disabled and does not fire as the clock advances; opening the store with an empty path resolves `ORB_DATA_DIR`, keeps `orb.db` inside `t.TempDir()`, and never writes to the home directory or `~/Library/Application Support/Orb`.
- **Preview (`apps/desktop/ui/shared/runtime/preview/surfaces_test.go`):** `Say` adds the goal it claims at the top of the list (most recent first) with the original request text in its detail, in both English and Simplified Chinese, while leaving the two baseline fixtures unchanged before `Say`.

## 2. Headless UI tests and snapshots (`ui.Tester`)

MyGo's `ui.Tester` renders views headlessly on the CPU with a deterministic virtual clock (`tt.Advance`, `tt.Frame`, `tt.Click`, `tt.Image`). No desktop display or running app loop is required.

- `apps/desktop/ui/app/app_test.go`:
  - `TestPagesBuild` walks every route (`/`, `/session/s-codex`, `/session/s-cursor`, `/session/missing`, `/feed`, `/feed/p-upload-race`, `/feed/p-ci-check`, `/goals/g-upload-race`, `/goals`, `/goals/missing`, `/feed/missing`, `/plugins`, `/memory` (falls back to Home), `/triggers`, `/settings`) in both `en` and `zh-Hans`, with the preview's goals and posts loaded (`store.SyncSurfaces`).
  - `TestPageTools` drives the page tools as Orb would: the Feed's context with its ask, the daemon told, a stale call refused, `answer_ask`, `go_to`, `open` on a goal, Plugins' `switch_tab` and `remove_connector`.
  - `TestSectionsAreSeparate` checks that `/feed` and `/goals` are separate pages, that each focuses the shell on its own section, and that `/session/{id}` lands on `/goals/{goal}`.
  - `TestSnapshots` renders light, dark, and Chinese frames to `ORB_SNAPSHOT` when set (`ORB_SNAPSHOT_ONLY` filters one target), including `feed`, `feed-dark` and `feed-zh` at `/feed/p-upload-race`, and `goals`, `goal` and `goal-zh-dark` among the Goals. Headless there is no web view, so these show the pages' native drawing.
- `apps/desktop/ui/shared/runtime/preview/surfaces_test.go` checks the bilingual goal and post fixtures, goal grouping (from orbd goals, and derived from sessions without them), feed cards folding items into posts, comments, answers, review requests and the reviewer Orb picks.
- `apps/desktop/ui/pages/guide/guide_test.go` draws the microphone and drag guides (snapshots `guide-*.png` under `ORB_SNAPSHOT`) and checks that close closes; `apps/desktop/bootstrap/guide_test.go` checks the guide's placement under System Settings.
- `apps/desktop/ui/pages/feed`: `bridge_test.go` checks what the bridge hands the shell (`FeedOf`, `ContextOf`); `draft_test.go` checks that unsent drafts stay with their post or goal and thread; `shell/shell_test.go` checks every file the shell links and every font it loads is served, and that its `en` and `zh-Hans` dictionaries have the same keys.
- `apps/desktop/bootstrap`: `surfaces_test.go` runs the live surface client against orbd's own surface server (`orb.local/orbd/infrastructure/surface`): lists, details, comments with mentions, an undelivered dispatch (`ErrNotDelivered`), answers, local pin/mute, the `/surface/ws` watch, image and sandboxed HTML assets, and that errors never carry the token. `feed_test.go` checks `mygo.Bind` accepts every `FeedBridge` method.
- `apps/desktop/ui/pages/onboarding/onboarding_test.go`:
  - `TestFlow` steps through all six onboarding steps in both `en` and `zh-Hans`, clicks the finish button, verifies `Onboarded == true`, and writes step PNGs when `ORB_SNAPSHOT` is set.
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

Tests that hit real local ACP agents, live LLM/realtime APIs, or real on-device audio and speech models are gated behind `ORB_IT=1` and skipped during `make check`.

Existing integration tests include:

- `apps/orbd/infrastructure/gateway/acp/integration_test.go` and `apps/desktop/infrastructure/acp/integration_test.go` — probe and prompt real ACP agents installed on the Mac.
- `apps/orbd/infrastructure/llm/live_test.go` and `apps/orbd/infrastructure/realtime/{dashscope,gemini,openai}/*_it_test.go` — live LLM and realtime provider checks.
- `apps/orbd/infrastructure/hearing/hearing_it_test.go`, `apps/orbd/infrastructure/speech/speech_it_test.go`, and `apps/desktop/infrastructure/audio/duplex_it_test.go` — live audio and speech model checks.
- `apps/orbd/infrastructure/skills/skills_it_test.go` — live skill authoring and execution checks.

Run a single package's integration tests:

```sh
cd apps/orbd && ORB_IT=1 go test -v ./infrastructure/gateway/acp/...
cd apps/orbd && ORB_IT=1 go test -v ./infrastructure/hearing/...
```

### Hearing corpus (offline audio evaluation)

Do not commit audio files to this repository. Download evaluation corpora on demand outside git (for example, into `.workspace/` or a CI cache). None of the Hugging Face datasets below are gated:

- **Other-speaker overlap (small CI fixture):** `GaryNTUEE125/libri2mix-16k-devtest`, `min/test` (`mix_clean`, `s1`, `s2`) for three short IDs (`2094-142345-0039_3729-6852-0025`, `2094-142345-0045_2830-3980-0001`, `1089-134691-0020_7021-85628-0000`), about 0.85 MB total. The speech stems are CC BY 4.0. Exclude `mix_both` and `noise` from commercial jobs because they include WHAM! audio under CC BY-NC 4.0. The full repository is 13.4 GB; a larger overlap evaluation uses `max/test` from the same repository (about 2.42 GB for `mix`, `s1`, and `s2`).
- **Background noise:** `FluidInference/musan`, three public-domain `noise/free-sound` WAVs (`noise-free-sound-0199`, `noise-free-sound-0063`, `noise-free-sound-0672`, about 0.6 MB) together with that folder's `LICENSE`. The corpus is CC BY 4.0. Skip `noise/sound-bible` (CC BY 3.0).
- **Paired noisy speech:** `JacobLinCool/VoiceBank-DEMAND-16k`, test parquet (about 132 MB, CC BY 4.0).

CPU-only metrics that do not require a GPU: event-scored word error, barge-in latency, interruption success, and false alarm rate on side speech.

## 4. Manual acceptance

### Mac Phase 1 acceptance checklist

Before calling Phase 1 ready on an Apple silicon Mac (using `make app` so TCC attributes microphone permission to `Orb.app`):

1. **First-run onboarding:** Fresh data dir (`ORB_DATA_DIR=$(mktemp -d)`) opens the 840 × 560 onboarding window; language toggle switches live between English and Simplified Chinese; microphone permission prompt succeeds and wakes the Orb; Hands step probes and lists installed ACP agents; finishing opens the main window, and shortly after the Feed holds one "Bring over your … setup?" post per agent with something to take over; **Bring it over** imports those items without leaking secrets into `borrowed.json`, and they appear under Plugins with no mark of where they came from.
2. **Duplex voice and barge-in:** Speak in English and Simplified Chinese; verify live partial captions, streamed reply, and spoken/unspoken caption highlight. Interrupt Orb mid-sentence on speakers (AEC) and confirm playback flushes immediately, `Turn.Interrupted` is set, and the next turn starts cleanly.
3. **Fast-talker / slow-thinker ACP session:** Ask Orb aloud to start a task on a mounted agent (e.g., Cursor or OpenCode). Confirm Orb acknowledges immediately, a working moon orbits the Orb, the session streams entries/tools/diffs on `/session/{id}`, and barge-in does not cancel the ACP session.
4. **Permissions:** Trigger a tool call requiring approval under `ask` or `allow-reads`. Confirm the session enters `waiting`, a `needs-you` card appears in the feed, a raised permission panel appears in the timeline, and approving/rejecting resumes the session.
5. **Feed, triggers, and skills:** Confirm a finished session posts `session-done` and speaks once when idle in `balanced` mode (and stays silent in `quiet` mode). Confirm an Orb-created trigger starts disabled until enabled, unchanged URL/path watches stay silent, and a learned skill executes with a JSON envelope.
6. **Restart persistence:** Quit and reopen Orb; confirm settings, onboarding state, sessions, timeline entries, facts, triggers, and skills reload from `orb.db`.

### Novice end-to-end scenario

Separate from the Mac acceptance checklist, run a manual usability pass with a novice operator who has not read the repository:

- **Setup:** Start from a cold `ORB_DATA_DIR`. Give the participant a concrete task—such as finding today's AAPL price or creating a one-page site titled `"Apple today"`—and let them complete it through the app window in a few clicks without repo guidance.
- **Linux note:** Environments without a microphone substitute typed input for speech.
- **Success criteria:** The app produces a visible result for the task and lists the corresponding goal on the Goals page.
- **Outside references:** Task framing and usability scoring draw on OSWorld and Brooke's System Usability Scale as conceptual references; do not copy their hidden labels or benchmark tasks into this repository.

### Interference while another app is in front

Product rules (from [`../project/product.md`](../project/product.md)): barge-in stops speech and does not cancel a background coding session; in Balanced (`balanced`), Orb speaks an urgent item when the user is idle and not talking, confirms once when work starts, and stays quiet while a mounted agent works; Quiet (`quiet`) mode never speaks unprompted.

The checks below are manual observations, not automated tests:

1. **Keystrokes stay in the front app:** Type in another foreground app. **Pass:** keystrokes stay in that app and are not taken as a prompt to Orb.
2. **No focus stealing on Feed items:** With a Feed item that needs the user, focus another app. **Pass:** Orb does not raise its window or cover the foreground app with a dialog.
3. **Ordinary shortcuts stay local:** Use ordinary shortcuts in the foreground app (such as select-all and regular typing), and note any shortcut the OS already owns. **Pass:** none of those shortcuts open a goal in Orb, and any OS-owned shortcut collision is recorded.
4. **Background work stays isolated:** Switch away from Orb while it shows work in progress. **Pass:** the in-progress work is not cancelled, and Orb does not write into the foreground app.
5. **Clicks while speaking are not barge-in:** Click inside another app while Orb is speaking. **Pass:** the click does not trigger barge-in and does not insert spoken text into that app.
6. **No duplicate text entry:** Type text into the foreground app, then inspect Orb. **Pass:** none of the text typed in the other app also lands in Orb's composer or a Feed reply field.
