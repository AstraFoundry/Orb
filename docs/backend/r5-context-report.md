# R5 report — context, memory, proactive

Checked 2026-12-06. No contract in `packages/core/{llm,gateway,task,realtime,protocol}` changed. Nothing under `apps/desktop/ui/` was edited. Not committed.

The previous run had already landed the packages. This pass kept that design, fixed the host snapshot payload and the monitor clip test, and aligned narration dedup and the memory tool with the reference contracts.

## Verification

```sh
cd packages/core && go vet ./memory ./perception ./proactive && go test ./memory ./perception ./proactive
cd apps/orbd && go vet ./infrastructure/{memory,perception,proactive,store,borrow,skills} && go test ./infrastructure/{memory,perception,proactive,store,borrow,skills}
cd apps/desktop && go test ./infrastructure/{store,borrow,skills,watch}
```

All of those passed. Desktop `store`, `borrow`, `skills`, and `watch` are compile-only aliases (no tests of their own). `ORB_IT=1` was not set, so `TestLiveDashScopeMonitor` skipped.

## What landed

| Package | Ported from | Behavior |
| --- | --- | --- |
| `packages/core/memory` | qwen-audio-agent `server/src/memory/{tools,context,scopes}.mjs`, `providers/markdown/context-store.mjs`, `learning/extractor.mjs`; Qwen-Live-Harness `src/memory/{store,session,updater}.ts` for libraries and session-end consolidation | Selectable libraries. `user` holds standing interaction preferences. `memory` holds durable facts and is injected as passive data. Read, append, and replace are one compare-and-swap of both documents. Exact replace matches once, and a match that covers only part of an HTML comment is ignored. Append drops duplicate bullets. Session observer keeps final user turns and assistant text that was not a delivery. Extractor runs outside the voice loop, drops sensitive lines, requires four user turns, refuses `user` edits unless the transcript states a standing preference, and waits 30 minutes per library. |
| `apps/orbd/infrastructure/memory` | Qwen-Live-Harness local libraries | `<data>/memory/<id>/{name,current}`. Document pairs publish by renaming one generation directory. Selection is `<data>/memory/selected`. Extraction audits are one JSON line each in `extraction.jsonl` (library, time, status). Dialogue and patch text stay out of the audit. |
| `packages/core/perception` | Qwen-Live-Harness On Demand / Live Feed (`README.md`, host snapshot boundary) | `Visual.Look` sends one pinned snapshot to a tool-free vision turn and retries a temporary model error on those same bytes. `RunLive` sends 1 fps frames at a max height of 720. `Context` keeps 32 text observations from final transcripts, agent tool/turn/failure events, and screen answers, for five minutes. |
| `apps/orbd/infrastructure/perception` | Orb Client Protocol `screen.snapshot` | Asks the authenticated host for `protocol.ScreenSnapshot` and checks JPEG dimensions before any model sees the bytes. |
| `packages/core/proactive` | qwen-audio-agent `server/src/task/{recurrence,reminder-scheduler}.mjs`; Qwen-Live-Harness `src/proactive/{scheduler,monitor-protocol,realtime-monitor,media-cadence}.ts` | Cron, once/daily/weekly/weekdays reminders, session events, URL/path watches, and audio/visual monitors. Proposals from `Create` stay off until `Enable`. An explicit `schedule_reminder` call is armed, because the user named the time. Overdue reminders after restart fire 30 seconds apart. A failed save publishes neither the trigger transition nor the feed item. Notices become feed items and are spoken only after `DeliveryHeard`. Monitors sample 1 fps and two-second clips, ignore `Func_call`, and in event mode wait for `wait` before the same condition can fire again. Narration strips filler and perception wrappers, then suppresses an unchanged summary. |
| `apps/orbd/infrastructure/proactive` | Qwen-Live-Harness manual clip commit; former `infrastructure/watch` | `proactive.json` is the scheduler snapshot. A missing file imports Phase 1 trigger rows once. `Watcher` hashes page text or bounded path metadata and suppresses unchanged content. `DashScope` opens a text-only realtime session (`tool_choice: none`), sends a two-second PCM chunk (silent carrier for vision), commits it, then requests one reply. `Run` subscribes to task events, recovers finished runs, and starts monitors beside the scheduler. |
| `apps/orbd/infrastructure/{store,borrow,skills}` | Phase 1 desktop adapters, moved | Same SQLite store, borrow scanner, and skills service, now under the daemon module. `<data>` still comes from `ORB_DATA_DIR` or `~/Library/Application Support/Orb`. |
| `apps/desktop/infrastructure/{store,borrow,skills,watch}` | — | Type aliases onto the daemon packages so the old import paths still compile. The host bootstrap no longer calls them. |

`memory.Service` satisfies the Main Agent `Memory` port (`Retrieve`). `perception.Context.Render` is the perception string the agent config already accepts.

## Where Orb differs

- Markdown scopes are the memory model in ADR 007. Qwen-Live-Harness also stores structured long-term and short-term fields and optional embeddings. Those stores are not in this port. Retrieval ranks fact paragraphs by query terms and fences them as JSON reference data. Standing preferences stay plain text.
- The memory tool follows `tools.mjs`: `append` uses `content`, `replace` uses `old_text` and `new_text`, `read` may omit the document or pass `all`, and `query` filters paragraphs. A sensitive value, a stale revision, a missing match, and an ambiguous match come back as a tool result (`sensitive_memory`, `stale_document`, `edit_not_found`, `ambiguous_edit`). A disk failure is the only Go error.
- HTML comments are stripped from retrieval and tool reads. qwen-audio-agent keeps one observed-inference notice comment. Exact edits still operate on the raw document.
- The monitor system prompt states the `wait` / `Reply:` protocol and tells the model to treat the clip as evidence. It does not include Qwen-Live-Harness's third-party tool catalogue. `Func_call` is still accepted and ignored, matching `parseMonitorAction`.
- Narration is `MonitorOptions.Narrate`. Qwen-Live-Harness also carries `source_request`, `style_override`, and `fallback_language` on the task. Orb puts language and style in the trigger instruction ("in the user's language").
- Perception keeps text. Raw frames stay in the live sender or the two-frame monitor buffer and are dropped after the clip is taken.
- Feed rows are stored oldest first. The daemon projection sorts them newest first for `application.State`.
- Session triggers ignore `task.FromTrigger` and `task.FromMonitor`, so a fired automation cannot schedule another one by completing.

## Integration left for R1

`apps/orbd/internal/runtime` already opens the Markdown libraries, builds `memory.Service` for the Main Agent, projects triggers and feed items, and runs `Scheduler.Run`. These entry points are ready and not all wired:

- `proactive.Run` starts monitors, task observation, and recovery together. The runtime currently calls `Scheduler.Run` and `ObserveTask` itself, and does not call `RunMonitors`.
- `QueueVoice` pushes notices on each commit. The voice loop polls `QueueFeed` on its ticker instead.
- `perception.RunLive` is the 1 fps feed. The voice loop's `look_at_screen` handler calls `Visual.Look` directly and does not record the answer on `perception.Context`. `Visual.Tool` does both.
- `memory.Tool` and `Scheduler.ReminderTool` are the optional realtime tools. The runtime consolidates with `Extractor.Consolidate` on its own dialogue slice. `memory.Session` is the observer that pins the library for the connection and ignores delivery audio.

## Gaps

- No embedding index and no Qwen-Live-Harness LTM/STM field schema.
- Monitor evaluation against a live DashScope model is gated on `ORB_IT`, `ORB_IT_MONITOR_MODEL`, and `DASHSCOPE_API_KEY`. It did not run here.
- The vision model is whichever `llm.Model` the caller passes. Choosing a vision profile belongs to the model registry.
