# Application layer

`packages/core/application` defines Orb's use cases, its UI contract, and the ports it requires from infrastructure. Like `domain`, it imports only the Go standard library.

## The UI contract (`state.go` and `facade.go`)

`state.go` and `facade.go` are owned by the lead and are the only surface the native UI calls:

- **`State`** (`state.go`): an immutable snapshot of everything the UI renders (`Voice`, `Conversation`, `Agents`, `Sessions`, `Feed`, `Triggers`, `Skills`, `Borrowables`, `Facts`, `Settings`, `Health`, `Onboarded`). `Snapshot()` returns a fresh copy; callers never mutate slices in it.
- **Settings and health types** (`state.go`): `Language` (`en`, `zh-Hans`), `Proactivity` (`quiet`, `balanced`, `eager`), `ApprovalPolicy` (`ask`, `allow-reads`), `BrainProvider` (`deepseek`, `openai-compatible`, `local`), `Dependency`/`Readiness`, `Levels`/`Meter`, and `OpenSession`.
- **`Orb` interface** (`facade.go`): safe for concurrent use. Methods return quickly; long-running work runs in goroutines and surfaces through `Subscribe` notifications and `State`.
  - Observation: `Snapshot()`, `Subscribe(fn)`, `Levels()`.
  - Voice and conversation: `Listen(on)`, `Interrupt()`, `Say(text)`.
  - Sessions: `OpenSession`, `Prompt`, `Cancel`, `Close`, `Answer`, `Timeline`, `MarkRead`.
  - Feed: `Act`, `Dismiss`.
  - Automations, skills, memory: `EnableTrigger`, `DeleteTrigger`, `Learn`, `DeleteSkill`, `Forget`.
  - Agents and borrowing: `ProbeAgents`, `EnableAgent`, `ScanBorrowables`, `Borrow`.
  - Setup and settings: `UpdateSettings`, `CompleteOnboarding`, `RequestMicrophone`.

## Ports (`ports.go`)

Infrastructure adapters plug into the application layer through narrow interfaces in `ports.go`:

| Port | Purpose |
| --- | --- |
| `AudioDuplex` | Echo-cancelled mic capture (16 kHz mono float32, ~20 ms frames), speaker playback (24 kHz mono float32), `Flush()` for barge-in, and `Levels()` |
| `Hearing` / `HearingStream` | Streaming VAD, end-of-turn detection, and partials/finals (`SpeechStarted`, `SpeechPartial`, `SpeechFinal`, `SpeechAbandoned`) |
| `Speech` | Streaming TTS returning 24 kHz mono float32 chunks, cancellable via `context.Context` |
| `Warmer` | Optional. `Warm(ctx) error` loads models in the background at `Start` so the first listen does not wait. Hearing and Speech implement it. |
| `Brain` | Streamed chat completions with tool calls (`Stream`), connection warmup (`Warm`), and readiness check (`Check`) |
| `Agents` | Local ACP agent catalog, probe, session start/load, prompt, cancel, permission answer, close, and `AgentEvent` stream |
| `Store` | Persistence for settings, onboarding flag, sessions, timeline entries, conversation turns, feed items, triggers, skills, facts, and agent preferences |
| `Skills` | Load on-disk/borrowed skills, execute a skill command, and learn a new skill |
| `Borrowing` | Scan other agents' config directories and borrow selected items |
| `Watcher` | Fingerprint URLs and directory trees and return changed excerpts |
| `Notifier` | OS notifications when Orb is unfocused |

## Concrete use-case implementation (in progress)

The concrete `Orb` facade implementation in `packages/core/application` (state hub with coalesced subscriber notifications, voice loop orchestration, brain tool loop, trigger scheduler, and attention policy) is in progress. Until wired in `apps/desktop/bootstrap/core.go`, `main.go` falls back to `ui/shared/runtime/preview`.
