# B1 report — application layer

Checked 2026-12-06. Nothing under `apps/desktop/ui/` was edited. Domain was not edited. Not committed.

`cd packages/core && go vet ./... && go test ./...` passes. `go test -race ./...` passes.

```go
orb := application.New(application.Deps{Agents: …, Store: …, Brain: …, Hearing: …, Speech: …, Audio: …, Skills: …, Borrowing: …, Watcher: …, Notifier: …, Clock: …, Logger: …})
orb.Start(ctx)
var _ application.Orb = orb
```

`New` returns `*App`. `Start` is on `*App`, not on the `Orb` interface. `facade.go` and `state.go` signatures are unchanged.

## What exists

| File | Role |
| --- | --- |
| `app.go` | `Deps`, `New`, `Start`, settings defaults, health, onboarding, the single conversation worker |
| `hub.go`, `clone.go` | Mutex, copy-on-read `Snapshot`, subscribers called outside the lock, one notification per 16 ms burst |
| `brain.go` | System prompt, memory block, session roster, last 16 turns, 16 tools, chip updates, 6-round cap |
| `voice.go`, `clauses.go` | Listen, phases, clause playback at 24 kHz, 200 ms barge-in, 300 ms preemptive generation |
| `sessions.go` | Registry, event merge, AllowReads, restore to Idle, lazy resume, summary, feed on turn end |
| `feed.go` | Act, dismiss, urgent needs-you, notify, persist |
| `triggers.go`, `cron.go` | 5-field cron, session triggers, watch poll, disabled-until-armed suggestions |
| `skills.go` | Probe, learn, borrow, facts |
| `fakes/` | In-memory ports and a manual clock for tests |

Typed `Say` and spoken input share the brain loop. A spoken reply is split on `。！？.!?，;` and at 60 runes. The ASCII comma is not a break, and a decimal point inside a number is not one either. Playback advances `Turn.Spoken` after each clause. Barge-in flushes audio and cancels the brain and speech contexts. It does not cancel ACP sessions. A reply that has not started speaking is dropped; once speech has started the Orb turn is marked interrupted and `Spoken` is kept. A backchannel (`嗯`, `啊`, `mm`, `uh-huh`, `ok`, `对`) inside the 200 ms window does not barge.

AllowReads auto-answers `allow_once` for `read`, `search`, `fetch`, and `think`. Anything else waits. There is no permission timeout. A finished turn writes a summary of at most 12 words, posts `FeedSessionDone` with Open, and in Balanced or Eager speaks one sentence when the mic is idle. Failures post `FeedNeedsYou`, not session-done. Restored sessions are Idle until the next `Prompt`, which calls `Agents.Start` with the stored remote id.

`create_trigger` saves the trigger disabled and posts a suggestion card. Accept arms it. Watches poll every 5 minutes (`Deps.WatchEvery` overrides that). The first fingerprint is a baseline and is not persisted, so a restart re-baselines and a change while Orb was down is missed. A due cron is not replayed on startup; `NextFire` is moved into the future. Firing runs the instruction through the brain without speech unless the outcome is worth saying under the proactivity rules, then posts `FeedWatch` or `FeedBrief`.

Defaults: language from `LC_ALL` then `LANG` (`zh` → Simplified Chinese, otherwise English), Proactivity Balanced, Approval AllowReads, workspace `$HOME/code` when that directory exists else `$HOME`, brain DeepSeek `deepseek-flash`, voice `af_sarah`. `CompleteOnboarding` sets Onboarded and, when listening, speaks a one-sentence greeting. Health type-asserts `Checker` then `ReadyProbe`. `Brain.Check` is on the Brain port itself.

## Additive contract

`ports.go` gained three optional interfaces. Ports that do not implement them stay valid.

- `Checker` — `Check(ctx) Dependency`
- `ReadyProbe` — `Ready(ctx) error`
- `MicrophoneRequester` — `RequestMicrophone(ctx) error`

`Deps` is new: the nine ports from the plan, plus `Clock`, `Logger`, and `WatchEvery`. `Clock` is `Now` and `After`, so tests can advance time. A nil clock is the wall clock. A nil logger discards logs. No domain fields were added. Watch fingerprints live in process memory because the store has no column for them.

## Untested or limited

Focused tests cover the clause splitter, cron (including day-of-month OR weekday), hub coalesce and snapshot isolation, the tool loop and its 6-round cap, AllowReads versus an execute permission, watch suppression and arming a suggestion, session restore plus event merge, barge-in with a fake clock, and cancelling a speculative reply before it is spoken.

Not covered by a test: the onboarding greeting, borrow and skill learn, the rest of the tools one by one, AskAlways, session-trigger firing, quiet hours around speech (the helper is unit-tested), health rows, and the 300 ms timer that commits a speculative reply when nobody talks over it. Cron walks minute by minute and does not model a DST gap. `open-session` and `open-url` actions do nothing and leave the card up, for the UI to navigate.
