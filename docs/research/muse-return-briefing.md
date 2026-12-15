# A first spoken update when the user returns

Orb now prepares a limited goal update in the background. A person explicitly opening voice after a break can hear it once. Opening a window, resuming the computer and receiving a scheduled reminder are separate events.

## Evidence and uncertainty

The [Muse 17.1 package analysis](muse-17-1.md) confirms a call-opening greeting mechanism and a conditional opt-out when the caller speaks early. It also identifies an optional thread ID and a control for recent conversation history. A personalized update following an absence remains user-reported. We did not reproduce it on a signed-in Muse client.

- [How We Designed Muse](https://muse.ai/blog/how-we-designed-muse) describes interruptible conversation, durable memory, ongoing goals, scheduled and event-driven work, and an evaluation of whether completed work is meaningfully new or needs user input. It also describes changing the level of proactivity conversationally.
- [Introducing Muse](https://about.fb.com/news/2026/09/introducing-muse-personal-ai-agent/) describes the personal agent and its persistent environment. The [privacy policy](https://muse.ai/privacy) describes changes pushed by connected services such as calendars. A timely remark could draw on those events alone.
- The [unofficial Mac guide](https://sakurabasystem.com/muse/en/articles/mac-app.html) distinguishes a quick chat shortcut from dictation and permissioned screen interaction. It does not establish what triggers the reported spoken behavior.
- [Horvitz, Principles of Mixed-Initiative User Interfaces](https://erichorvitz.com/chi99horvitz.pdf) motivates treating goal uncertainty and interruption cost as separate issues. [ProactiveBench](https://arxiv.org/abs/2410.12361) motivates labeling both useful and unwanted offers. Neither paper documents Muse.

The public sources do not establish a timeout, access to a foreground window on wake, a hidden prompt, speculative synthesis, or which components run locally. Cached candidates, a new model turn on activation and ordinary pending notifications can produce similar observations.

## Implemented scope

The [Orb worker](../../apps/orbd/internal/runtime/briefing.go) prepares an update from a completed task attached to the most recent explicit goal. Eager adds constrained selection and an optional suggestion on that goal. This background work runs without starting audio. Existing delegated triggers continue under their own authorization and delivery rules. Speculative execution, long-term interest ranking and automatic cross-app observation remain outside this change.

The [one-shot admission path](../../packages/core/realtime/return.go) keeps the existing old-result filter intact. Only a connected, explicitly requested listening transition can offer one eligible receipt. The cascade synthesizes the prepared words directly. Native speech models receive speech instructions and can vary the wording. Neither the five-minute gap, the 24-hour lifetime, the 650 ms listening window nor the four-second first-audio budget is a measured Muse constant. See [product rules](../project/product.md#returning-to-a-goal) and [reproduction](../quality/testing.md#returning-to-a-goal).

## Baseline before this change

1. [The desktop toggle](../../apps/desktop/bootstrap/app.go#L325) and [client command](../../apps/desktop/infrastructure/orbclient/facade.go#L13) send a desired microphone state. The [client reconnect path](../../apps/desktop/infrastructure/orbclient/client.go#L255) replays it. An on/off flag alone cannot establish human intent.
2. The [daemon loop](../../apps/orbd/internal/runtime/voice.go#L151) opens audio and separately handles scheduled speech. [Opening a session](../../apps/orbd/internal/runtime/voice.go#L268) sets ResultsSince to the current time. [Task synchronization](../../packages/core/realtime/delivery.go#L472) deliberately filters earlier ordinary results except eligible conversation audiences. Trigger and monitor results have separate eligibility. Preserve [the regression test](../../packages/core/realtime/runtime_test.go#L537) and the rationale in [the interference audit](voice-interference.md).
3. [Page declarations](../../apps/desktop/ui/app/app.go#L313) refer to Orb's own UI. They can be stale when another app is in front. [Perception context](../../packages/core/perception/context.go) retains only five minutes of recent observations. [Lookout](../../apps/orbd/infrastructure/proactive/lookout.go) verifies timeline evidence and [writes goal comments](../../apps/orbd/internal/runtime/engine.go#L300). It is an input to ranking. It does not select a first spoken turn.
4. Reuse the existing [Qwen-inspired delivery queue](../../packages/core/realtime/delivery.go#L255), [notification leases](../../packages/core/task/delivery.go#L32) and [turn arbitration](../../packages/core/realtime/arbitrator.go). A generic Runtime.Enqueue call cannot by itself acquire a task result lease. The internal task-result flag and task identity matter.

## Broader proposal

The following design explores additional cases beyond the implemented scope. It is a research plan, including alternatives to the provisional timing rules above.

**Start with background work.** The [follow-up package analysis](muse-background-work.md) separates a generated idea, a delegated job and a report. Build and test that sequence with voice disabled. The first milestone is an evidence-backed update that already exists when the user returns. A panel opening can surface it silently. Explicit voice activation adds a delivery opportunity.

1. **Infer a need.** On a verified event or patrol, identify one unresolved goal and a possible next step from allowed history. Preserve the source, supporting evidence IDs, observation time and expiry. Use [Lookout](../../packages/core/proactive/lookout.go#L63) for observations. Its default 15-minute patrol and two-hour cooldown are Orb settings. Its [current task filter](../../apps/orbd/infrastructure/proactive/lookout.go#L191) skips ordinary successful completions, so consume completion events separately. Keep Lookout read-only.
2. **Check delegation.** Match the proposed step to an active owner, goal, allowed source and existing grant. An inferred preference alone produces a proposal. A previously authorized check may run within its scope and budget. Require explicit acceptance for a new recurring trigger, expanded access or consequential action. Keep the [existing trigger rule](../project/product.md#self-configured-triggers-and-lookout-patrol).
3. **Dispatch once.** Reuse the [scheduler and task manager](../../packages/core/proactive/events.go#L16) for authorized work. Deduplicate by owner, goal, action and evidence revision. Preserve the link from observation to task and result, including joined work. Keep evidence separate from executable instructions. Stop if permission is revoked or the goal changes.
4. **Prepare the report on completion.** Compare against the last reported revision. Retain one verified change and any decision required. For example, a newly changed deadline merits a short update, while an unchanged check does not. Persist creation time, source revision, task ID, sensitivity and expiry. Track panel display, user opening and completed audio separately. Suppress repeats across channels and device reconnects.
5. **Deliver on return when useful.** Give optional work an explicit return-only delivery policy when submitted. [NeedsSpeech](../../packages/core/proactive/events.go#L139) already scans unheard trigger runs. Exclude return-only runs from that wake check and from ordinary proactive playback until an explicit return. Preserve existing reminder behavior. Compare first with a control using only novelty and unread state. Add an absence threshold only if measured usefulness improves.

**Protect the opening words.** Start capture at the gesture when permission allows. Verify whether the voice backend already retains startup audio before adding buffering. If it drops speech, preserve a bounded in-memory pre-roll and deliver it exactly once. Discard it on cancellation or session change. Latch the earliest credible input for this activation, including input before the session is ready. Cancel the pending opener before [ordinary barge-in handling](../../packages/core/realtime/runtime.go#L466) can defer or resume it. Once the caller has spoken, a later quiet interval cannot revive the opener.

**Before activation.** On a verified task transition or a lookout finding, keep a bounded candidate per active goal. Store the goal, task and evidence IDs, revision, event time, audience, sensitivity, one factual change and at most one optional next step. Keep the most recent explicit user goal and last genuine interaction time per owner and library. Background ticks, assistant speech and connection retries never refresh that time. Revalidate the record against the authoritative task or goal on delivery. Avoid a fresh model or screenshot request on the activation path.

**On activation.** Attach a single-use activation ID and origin to the explicit desktop gesture over the existing command boundary. Preserve the public Orb facade. Emit once when the gesture opens listening. Never replay this intent with microphone state on reconnect. Onboarding, dictation, text input, automatic wake and plugin restart do not qualify. When wake phrase or speaker protection is enabled, require the configured gate to succeed before personal speech. If the gate includes an utterance, let it take the turn.

**Rank only eligible evidence.** Start with the goal explicitly named or pinned by the user, the selected goal or card while Orb is frontmost, then the last unresolved request with a verified update. A pinned goal is a proposed signal. The current Orb page is available today. Treat a match to an external app as weak supporting evidence only, with user permission. Do not assume that an editor identifies a particular repository. Do not use continuous screen recording. Skip unrelated, muted, revoked, already covered, superseded or wrong-audience records. Favor a live blocker or decision, then a changed result, then an actionable suggestion. A tie across unrelated goals or no meaningful change yields silence. Keep approvals in the existing decision UI. A greeting cannot approve or dispatch work.

**Choose the channel.** Quiet mode or quiet hours suppress this feature. Balanced permits one material update tied to a high-confidence goal. Eager also permits one concrete proposal backed by evidence. An optional lower-confidence item can remain on the goal board. Avoid speaking personal details from a lock screen or an unverified session. A pending urgent notice takes the slot and suppresses the optional opening. Do not turn editorial Feed ranking into speech policy.

**Give the user the first opportunity.** As starting hypotheses, test a ten-minute absence, a 500 ms speech-onset window after the microphone is actually ready, a 1.5 s deadline for first audible output and a 30-minute same-topic cooldown. Measure from audio readiness and separately from the gesture. These are trial parameters. No prior interaction means no return. A new revision can become eligible again. Never delay microphone capture or buffer the user's first words to wait for the opener. Cancel on typing, voice onset, explicit stop, context change or a missed deadline. Recheck immediately before playback. On a barge-in, stop the optional update permanently for this activation. Ordinary queue deferral would let a stale opener fire after the user's answer.

**Keep ownership through playback.** Route an eligible previous result through a narrowly scoped result-admission path in syncTasks. Reuse the underlying result ID, current audience checks and claim lifecycle. Mark notification start and playback completion separately. A suggestion about a goal has a distinct receipt keyed by topic and evidence revision. Never mark the whole source report read because a teaser was played. Only a completed delivery supplies the short spoken summary and source identity for follow-up. If the user says “show me”, resolve that identity against current state and permissions. When interrupted, keep the full report available silently.

## How to tell what Muse uses

Start with the [pre-return execution experiment](muse-background-work.md#a-discriminating-mac-experiment). It separates background generation, authorized work and delivery on return. Use the following additional comparisons for the spoken interaction.

Run matched trials on the same client build, account settings and language with synthetic tasks. Use separate topics and counterbalance order to avoid cooldown effects. Log the activation method, time since the last user turn and mic closure, first audible latency, topic, exact fact correctness, duplication and cancellation outcome. Do not log raw media or personal text.

| Change one factor | Hold constant | Interpretation |
| --- | --- | --- |
| Return after 1, 5, 15, 30 or 60 minutes | Same pending change and entry point | Estimate a time effect. Repeat with an open but silent session to distinguish timers. |
| Leave task A unchanged, complete it, or make it need a decision | Absence and foreground app | Separate a greeting from a pending result or request. |
| Discuss A last, foreground B, then reverse the assignments | Equal new information for both | Determine whether the topic follows dialogue or the active surface. |
| Repeat with screen access off and on | Same foreground app and goal state | A difference suggests a permission-dependent signal. It cannot establish screenshot capture. |
| Open the window, explicitly open voice, or reconnect | Same pending change | Distinguish presence, voice activation and notification replay. |
| Give a short answer during connection, then a longer command starting at the same time | Same entry point, microphone and topic | Check first-word loss, greeting overlap and whether a short utterance is missed. Repeat after voice setup is complete. |
| Speak at 0, 250, 500 or 1,000 ms after readiness | Same candidate | Measure overlap, lost initial words, stop latency and late replay. |
| Reopen immediately, then after reading the update, then after a new revision | Same goal | Separate cooldown, read state and change-based deduplication. |

## How to evaluate Orb

Compare current Orb, an update card only, and an interruptible one-sentence update. Use independent context-free operators with the user goal only. Seed the same activity history, vary foreground relevance and include no-news controls. Hold out projects and wording. Score correct topic, factual grounding, appropriate silence, first-request completion, time to resume the task, unwanted speech and interruption recovery independently. Report sample counts and p50/p95 latency. Require zero disclosure across owners, prohibited speech, duplicated receipts or lost user turns in the scripted cases before a native pilot. Compare usefulness with human listeners separately.

### Offline implementation baseline

The [return regression](../quality/testing.md#returning-to-a-goal) passed on Linux with Go 1.27.3. A single uncached run had **40 of 40 passing leaf tests**, zero skips, across 12 top-level tests. Both repetitions under the race detector passed. Count each named subtest once and exclude its parent. The barge-in test exercises both sides of playback start within one test.

| Check | Passed |
| --- | ---: |
| Goal suggestion before explicit return and matching playback receipt | 1/1 |
| Fact selection, optional offer, duplication and sensitive input | 8/8 |
| Time bounds, latest focus and library isolation | 6/6 |
| Gesture, guard, transport replay and full-result reads | 10/10 |
| Yielding, interruption and first-audio expiry | 15/15 |

This measures regression coverage with controlled tasks and simulated audio. It gives no estimate of real users' satisfaction, Muse parity, provider accuracy or device latency. In particular, selection quality needs evaluation with a real model and held-out tasks.

### Earlier component checks

Ten existing tests passed during the first review. The background-work follow-up ran 14 tests, including some of the same cases, with Go 1.27.3 on Linux. All passed. The second command covers the follow-up. These tests establish current behavior only. The panel uses a preview host and cannot establish native timing. Test the actual daemon and playback path on a Mac before making product claims.

```sh
go test ./packages/core/realtime ./packages/core/proactive ./apps/orbd/infrastructure/proactive ./apps/desktop/bootstrap -count=1 -run '^Test(ResultsSinceKeepsOldWorkInFeed|BargeInFlushesAndNeverReplaysStartedDelivery|ResultIsHeardOnlyAfterTheMatchingPlaybackReceipt|NonUrgentDeliveryWaitsForTheQuietWindow|QuietHoursYieldsNonUrgentSpeech|NeedsSpeechForNoticesAndUnheardRuns|GlobalListeningWithoutWindow|LookoutValidatesEveryEvidenceRef|LookoutCooldownAndStableID|DaemonLookoutSourceUsesPersistedEvidence)$'

go test ./packages/core/proactive ./apps/orbd/infrastructure/proactive ./packages/core/realtime -count=1 -v -run '^Test(Lookout.*|WatchAndSessionEventsSubmitOnlyOnNewEvidence|NeedsSpeechForNoticesAndUnheardRuns|DaemonLookoutSource.*|ResultsSinceKeepsOldWorkInFeed|JoinedTriggerStillPublishesItsResult|OverdueRestartStaggerAndPlaybackReceipt|ResultIsHeardOnlyAfterTheMatchingPlaybackReceipt)$'
```
