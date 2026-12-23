# Application layer

`packages/core/application` defines Orb's use cases, its UI contract, and the ports it requires from infrastructure. Like `domain`, it imports only the Go standard library.

## The UI contract (`state.go` and `facade.go`)

`state.go` and `facade.go` are owned by the lead and are the only surface the native UI calls:

- **`State`** (`state.go`): an immutable snapshot of everything the UI renders (`Voice`, `Conversation`, `Agents`, `Sessions`, `Feed`, `Triggers`, `Skills`, `Borrowables`, `Connectors`, `Facts`, `Settings`, `Health`, `BrainSources`, `Voices`, `Page`, `Onboarded`). `Snapshot()` returns a fresh copy; callers never mutate slices in it.
- **Settings and health types** (`state.go`): `Language` (`en`, `zh-Hans`), `Proactivity` (`quiet`, `balanced`, `eager`), `ApprovalPolicy` (`ask`, `allow-reads`), `BrainProvider` (`deepseek`, `openai-compatible`, `local`), `Dependency`/`Readiness`, `Levels`/`Meter`, and `OpenSession`.
- **`Orb` interface** (`facade.go`): safe for concurrent use. Methods return quickly; long-running work runs in goroutines and surfaces through `Subscribe` notifications and `State`.
  - Observation: `Snapshot()`, `Subscribe(fn)`, `Levels()`.
  - Voice and conversation: `Listen(on)`, `Interrupt()`, `Say(text)`.
  - Sessions: `OpenSession`, `Prompt`, `Cancel`, `Close`, `Answer`, `Timeline`, `MarkRead`.
  - Feed: `Act`, `Dismiss`.
  - Automations, skills, memory: `EnableTrigger`, `DeleteTrigger`, `Learn`, `DeleteSkill`, `Forget`.
  - Agents and borrowing: `ProbeAgents`, `EnableAgent`, `ScanBorrowables`, `Borrow`, `RemoveConnector`.
  - Setup and settings: `UpdateSettings`, `CompleteOnboarding`, `ConnectBrain`, `UseBrainSource`, `PreviewVoice`, `SetPage`, `RequestMicrophone`. `SetBrainSources` and `SetVoices` are how the daemon publishes the lists the UI shows.

`SetPage` records the page open in the window ([ADR 013](../decisions/013-open-page-as-orb-tools.md)). The daemon reads `State.Page` for `look_at_page` and `use_page`. `use_page` asks the desktop to run one of that page's tools through the host action `page.tool`.

## Foreground requests and follow-up

The realtime frontend may bind a request to any independent worker or a named product. The Main Agent still plans the work and the existing permission policy applies. An explicit worker constraint travels with a submission, participates in deduplication and limits eligible dispatch targets. A final answer requires a fresh successful worker report or artifact for constrained work. Acceptance alone cannot establish a review.

For a short completed typed task in its original text-only conversation, the runtime can deliver the Main Agent report verbatim through the notification lease. This requires a recorded agent and at most 2,000 runes. Audio, older conversations and longer reports keep the announcement path. Result turns carry the task ID where available. Realtime recognizes unambiguous worker choices from the model's structured call. Intent classification and the wording of preambles still depend on the model.

At session open the daemon supplies up to 2,000 runes of visible standing preferences from the selected library as quoted data. A changed preference takes effect on the next session. Passive facts stay out of this automatic input. A library read error yields a warning without content. The reminder tool requires a user turn and a future absolute time. Resuming recurring reminders skips paused occurrences. Continuously enabled reminders retain restart catch-up.

Feed ranking matches Latin words at word boundaries and permits contiguous Han text. The [validation log](../quality/orbtrial/iteration.md) describes the limits of each experiment.

## Visual context and tool reporting

[ADR 039](../decisions/039-model-visual-context.md) describes the context proposal, one-use picture and display receipt. With visual tools connected, Cascade selects a context before window priming. A separate image request can locate a pictured object. Native realtime sessions have access to the same `annotate_screen` tool through their provider. Neither path can turn a passive rectangle into an input.

[Progressive drawing](../decisions/040-progressive-display-ink.md) uses a local `InkPreview` flag on Cascade events and tool turns. Only an isolated drawing request can project argument fragments without a foreground preview. A response can extend its own mark until a single verified commit. Rejection or interruption retires the pending preview through the existing host action channel.

Worker names reach the model together with the connected catalog. Execution requires a valid worker selection. Generic continuation cannot renew a paused Save. The Feed page action accepts up to four structured `changes`, with explicit native review before persistence.

`RuntimeOptions.OnTool` receives the tool name, arguments, bounded summary and a success flag computed from the complete JSON result. Visual tool calls are excluded from plugin reporting. A completed `ResponseDone` can carry an optional model judgment about a correction. Unknown judgments contribute no sample.

## Ports (`ports.go`)

Infrastructure adapters plug into the application layer through narrow interfaces in `ports.go`:

| Port | Purpose |
| --- | --- |
| `AudioDuplex` | Echo-cancelled mic capture (16 kHz mono float32, ~20 ms frames), speaker playback (24 kHz mono float32), `Flush()` for barge-in, and `Levels()` |
| `Hearing` / `HearingStream` | Streaming VAD, end-of-turn detection, and partials/finals (`SpeechStarted`, `SpeechPartial`, `SpeechFinal`, `SpeechAbandoned`). Recognition is Qwen3-ASR 1.7B on the speech.cpp worker; Silero ends the turn. |
| `SpeechModels` | Installs the speech model in the background (`Install`), reusing Arion's verified file when it matches, and publishes progress with `SetSpeechModel`. |
| `Speech` | Streaming TTS returning 24 kHz mono float32 chunks, cancellable via `context.Context` |
| `Warmer` | Optional. `Warm(ctx) error` loads models in the background at `Start` so the first listen does not wait. Hearing and Speech implement it. |
| `Brain` | Streamed chat completions with tool calls (`Stream`), connection warmup (`Warm`), and readiness check (`Check`). The phase-1 port. The daemon's engine thinks with `llm.Registry` and reports that model on `Health.Brain` |
| `Brains` | `Connect` lists a provider's chat models and stores the key; `Use` switches to a published source, including one copied from Arion; `SetModel` accepts only a listed model. The daemon publishes sources, including `Models`, with `SetBrainSources` |
| `Voices` | `Preview` speaks a sample in a catalog voice through the host playback path and does not change `Settings.Voice`. The daemon publishes the catalog with `SetVoices` |
| `Agents` | Local ACP agent catalog, probe, session start/load, prompt, cancel, permission answer, close, and `AgentEvent` stream |
| `Store` | Persistence for settings, onboarding flag, sessions, timeline entries, conversation turns, feed items, triggers, skills, facts, and agent preferences |
| `Skills` | Load on-disk/borrowed skills, execute a skill command, and learn a new skill |
| `Borrowing` | Scan other agents' config directories, borrow selected items, list Orb's connectors (including icons the daemon has checked), and remove one connector plus its keychain secrets |
| `Watcher` | Fingerprint URLs and directory trees and return changed excerpts |
| `Notifier` | OS notifications when Orb is unfocused |

## Health

`Health.Brain` and `Health.Voice` name what the daemon is actually using. Detail is a name (`DeepSeek · deepseek-flash`, `Kokoro · 小北`, `macOS say`, `Qwen3-ASR 1.7B · on device`) or empty. An empty detail with `NotReady` means nothing is configured; the UI supplies the sentence. Hearing progress stays a number with an empty detail. A missing phase-1 `Brain` or `Speech` port is `NotReady` with an empty detail, so the readiness list does not show an English sentence in a Chinese window.

`Phrase` and `UserText` (`i18n.go`) write the sentences the desktop shows verbatim — `Problem` fields and returned errors — in `Settings.Language` (`en` or `zh-Hans`) at the point they are made. `allow-reads` auto-allows the same read-only commands as `task.ReadOnly`, not only the ACP kinds read, search, fetch, and think.

## Live state projection

The [daemon engine](../../apps/orbd/internal/runtime/engine.go) embeds the application facade and projects live state for subscribers. The [desktop bootstrap](../../apps/desktop/bootstrap/core.go) chooses the live transport for normal operation. Preview supplies scripted data for UI development.

**How does a state change reach the window?** · [Runtime · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TD
    A["Application snapshot"] -->|Base state| S["Engine.Snapshot"]
    L["Scheduler and decisions"] -->|Triggers and notices| S
    S -->|Enriched state| P["ProjectRuntime"]
    T["Tasks and session bindings"] -->|Current records| P
    P -->|Projected state| O["Branch and plugin overlays"]
    O -->|Snapshot| W["Server publisher"]
    W -->|State frame| C["orbclient"]
    C -->|Cached snapshot| U["runtime.Store"]
    V["Scripted preview"] -.->|Preview snapshot| U
```

The engine projects tasks and overlays branch and plugin state. The UI can read the snapshot without querying each subsystem.

[`Snapshot`](../../apps/orbd/internal/runtime/engine.go#L526) · [`ProjectRuntime`](../../packages/core/application/projection.go#L16) · [`publish`](../../apps/orbd/internal/server/server.go#L275)

## Preference context across restarts

Both voice session preferences and Main Agent retrieval read the active library. The 2,000-rune user context keeps the last paragraph and the opening directive when both fit, then fills remaining space with consecutive recent paragraphs in document order. A single oversized final paragraph is capped. The ordering reflects appends. Editing an old paragraph in place does not promote it. The full Markdown remains searchable by the memory tool. Passive facts are excluded from voice preferences and filtered separately for retrieval.

At session close [the extractor](../../packages/core/memory/extract.go) asks the existing tool-free model to classify up to five complete, self-contained user statements. Address, language and style preferences belong in `USER.md`. Facts and decisions belong in `MEMORY.md`. Orb checks each quote against retained user turns after whitespace normalization. It discards partial, invented, duplicated, sensitive and assistant-only selections. A correction must identify a unique whole bullet. A removal also needs the user to name the previous content. The normal atomic revision checks still apply.

A model can misclassify a genuine quote. The extractor is prompted to skip mixed or transient requests. The explicit memory tool remains available for precise edits. Extracted preferences never grant permissions. Passive facts stay separate from standing preferences.

[Cascade memory access](../research/orb-memory-recall.md) separates Orb history search, a read of saved facts and an explicit change to the selected library. Typed and spoken requests use the same scope checks. The model sees a tool-free readout of the receipt before answering. The selected library is pinned through session-close extraction. Extraction needs four eligible user turns. The [installed memory regression](../../apps/orbd/integration/memory_test.go) verifies disk contents and retrieval across a daemon restart.
