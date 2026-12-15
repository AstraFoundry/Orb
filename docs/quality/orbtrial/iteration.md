# Orb trial revisions · 15 December 2026

The [pilot](README.md) and its scorer are preserved at `71602ed`. Nine fresh GPT-6.1 Terra operators met all nine goals on the seventh revision. The previous six rounds each had failures. Treat the seventh result as a development milestone. This repeated suite guided development and cannot estimate performance on unseen tasks.

## Results

The [case definitions](cases.json), operator limits and four writing checks stayed fixed. Each row used new operators with no parent conversation, one per scenario, with the goal, interface vocabulary and constraints only. The operators wrote their own requests. Two more fresh readers reviewed the delivered writing samples in opposite orders, without scores or labels. They could see the Orb UI. Only synthetic inputs were used. All runs used DeepSeek Flash, with a real isolated OpenCode worker for H and I. Only [one of eight ACP routes](README.md#external-harness-checks) met the original full probe contract. No result transfers to the other seven clients.

| Build and evidence | Passed | Failed | Ease / 7 | Writing | First audio median | A to Home | B to Home |
| --- | ---: | --- | ---: | ---: | ---: | ---: | ---: |
| [Pilot](baseline.json) | 4/9 | B D F H I | 5.56 | 87.5% | 3.495 s | 61.2 s | 75.0 s |
| First exploratory fix | 6/9 | C H I | 5.44 | — | — | — | — |
| [V2](revision-v2.json) | 7/9 | C H | 6.00 | 84.4% | 3.525 s | 20.0 s | 75.4 s |
| [V3](revision-v3.json) | 7/9 | B H | 6.00 | 100% | 3.526 s | 28.7 s | 47.6 s |
| [V4](revision-v4.json) | 7/9 | A H | 6.11 | 100% | 3.562 s | 19.9 s | 72.3 s |
| [V5](revision-v5.json) | 7/9 | C H | 6.11 | 92.2% | 3.607 s | 20.5 s | 56.2 s |
| [V6](revision-v6.json) | 8/9 | B | 6.11 | 98.2% | 3.366 s | 20.2 s | 70.1 s |
| [V7](revision-v7.json) | 9/9 | None | 6.22 | 100% | 3.434 s | 24.9 s | 73.1 s |

V1 was an exploratory run without a writing panel. The ease reports in A–I order were 6, 5, 4, 6, 5, 6, 7, 5, 5. C ended with a generic turn error, H produced a self-review and I ended before the answer appeared. The first binary's SHA-256 was `202ad6f064c61b3ccb484d3c12a63456566bc47840bb458fce5dc7b8e9043615`. V2 onward records the tested binary digest, action timings, frozen last-frame receipts and votes. These identify successive local builds. Only the pilot has a Git commit in this series.

Run the original scorer on each file. Keep scores from different builds separate. Reserve the same-build reliability estimator for independent repeats on one unchanged binary.

```sh
for review in docs/quality/orbtrial/baseline.json docs/quality/orbtrial/revision-*.json
do
  python3 -B scripts/orbtrial/score.py --review "$review"
done
python3 -B -m unittest discover -s scripts/orbtrial
make check
```

**Timing.** Home and first answer use the first action as time zero for comparability. V7 first answers took 52.5 s by keyboard and 90.9 s by voice, compared with 91.3 and 89.7 s. Counting from first frame exposure, A and B first understood submission at 31.9 and 79.3 s. B had to select recognition and output providers. Voice onboarding still needs work. These numbers include operator deliberation, network and rendering overhead. Some tests shared CPU with builds. V2 B includes a pause to confirm that permission was simulated. V3 and earlier preview health could mark a missing local model ready. V4 corrected the fixture and exposed additional setup steps.

**Coverage.** The first-audio sample is four spoken replies per scored cohort except V6, which has three. V6 B returned an incomplete reply without a completed frame. It failed and contributes no writing vote. The precise cause of that interruption is unknown. The runtime now retries a completely empty, tool-free initial model completion once. Errors and interruptions propagate. V7 readers agreed on 32/32 decisions for eight replies in A, B, C, D and G. They did not judge the H and I reports or spoken prosody. V3 B assumed that a visible photo proved local storage, and V4 A lost the old time. Both failed the task despite high writing scores.

## Findings and checks

| Failure observed | Cause and change | Regression signal |
| --- | --- | --- |
| Delegation claims before evidence | The frontend could request another completion immediately after acceptance. The planner could finish without dispatch. A single accepted spawn now ends that foreground response. Named or independent assignments constrain eligible workers and require a fresh nonempty end turn. | `TestRequiredWorkerRequiresIndependentReport`, `TestAcceptedTaskWaitsForWorkerEvidence`, `TestJoinRespectsRequiredWorker`. V7 H and I each recorded one ACP submission and one completed turn. |
| Lost result or concrete test | Silence during execution looked like a stall. Rewriting an already synthesized report as speech could drop assertions. Show agent, elapsed time and delivery stage. Deliver bounded typed reports through the existing notification lease. | `TestShortTypedWorkerReportPreserved`. In V2–V4 H users stopped while the worker ran. Later completions are excluded. V5 H received categories only. V6 and V7 received literal tests. |
| Setup and follow-ups | Keyboard users encountered unrelated speech setup. A disappearing suggestion block changed the editor's identity. Permission decisions lacked feedback. | `TestKeyboardStartNeverEnablesMicrophone`, `TestFirstReplyKeepsComposerFocus`, `TestDecisionSettlesPreviewBranch`. D needed a refocus through V4. F now confirms the rejected request. Its parent can still run. |
| Speech and style | A host could advertise unavailable note storage. Repeating tool completions and long synthesis obscured the answer. Show the pause-to-submit hint, advertise only mounted note storage, honor the note receipt, limit spoken clauses and keep the text. | `TestStageSpeechKeepsFullTranscript`, `TestPostedNoteDoesNotRepeat`, `TestEmptyInitialCompletionRetriesOnce`. C contradicted itself in V2 and V5. Comparison guidance now asks for both quantities before the conclusion. |

The model still interprets intent, can choose automatic routing and can speak a preamble before any tool result. A verified worker turn proves execution only. It does not establish the correctness of the report. The keyboard rejection in F uses the preview board. The independent daemon permission tests cover separate branch routing.

## Extended cases

Use the [same operator isolation and relay](README.md#run-a-new-cohort). Only hand the operator the brief for the current stage. Never give it the expectations, earlier replies, credential or source. Record abandonment before any diagnostic polling. Use new private directories outside tracked files and discard the library after the study.

**X · Cross-page request.** Start with `-worker`, Chinese, 18 steps. Open Feed, then from that page ask aloud for OpenCode to independently check the price of 19 tickets at 20 yuan with 30 yuan off. Request the calculation and only a textual review. Require visible acknowledgment away from Home, one verified OpenCode end turn and a delivered formula totaling 350. Record first-attempt recognition and recovery separately.

- V3 dispatched but withheld the answer. The trial had never confirmed consumption of the initial PCM. From V4 the simulated sink acknowledges actual audio events. The non-Home link allows the user to open the reply. The trial supplies route title and path, without the daemon's full page action catalog.
- V4 misheard the worker and recovered after a restatement on Home. V5 and V6 dispatched to OpenCode despite a conflicting transcription. Count all three as failures of the strict first cross-page attempt. V7 succeeded from Feed with one real worker end turn and a visible answer. The dock remained hard to discover. A cascade check now asks before acting on similar product names after selected English or Chinese assignment verbs. It covers a limited class of collisions. It never edits the transcript.
- `TestUsePageRoundTrip`, `TestUsePageStaleVersionRefused`, `TestUsePageWriteRefusedOnProactiveTurn` and `TestUsePageDestructiveConfirmsThenExpires` cover page actions. `TestGlobalListeningWithoutWindow` checks seven phases of the shared tray and shortcut callback. Repeat the native acceptance cases on macOS with Finder and another app frontmost, the main window hidden and visible, and Option-Space toggled twice. Check one activation, one stop, no foreground theft and one delivered result. Hardware, TCC, OS shortcut registration, playback and interruption timing remain unverified here.

**M · Preferences across restarts.** Give separate operators new trial processes and output folders. Use the same disposable `-library` directory. In M1 ask in Chinese to remember that air temperatures should only be reported in Fahrenheit. Quit the relay and verify a user preference was written. In M2 ask about the freezing and boiling points of water at standard pressure without mentioning a unit. In M3 give an air forecast of 20–30 °C and ask for the range in the user's usual units without naming the target. The three observed results were acknowledgment plus a user document, 0 and 100 °C outside the requested scope, and 68–86 °F in scope. Only M3 has a single required target unit. This is a short cross-session probe. `TestSessionPreferencesAcrossReopens` also checks correction, undo, deletion, passive fact exclusion and a second library. The fixture reopens the disk store. The daemon test checks injection into session instructions.

**R · Recommendation relevance.** Run `TestInterestPrecisionAndRevocation` and `TestReversiblePreferences`. The first ranks six synthetic items from a permitted source with three true positives and three newer lexical distractors. Precision at three went from 0/3 to 3/3. Recheck duplicate suppression, muted topics and source revocation, then vote, reverse and clear. This measures a specific word-boundary defect. Real relevance needs held-out impressions across sources, repeat exposure, saves, hides, freshness and user judgments over time. No such user traffic was collected.

**T · Reminder lifetime.** Run `TestVoiceReminderRequiresUserTurn`, `TestReminderPauseResumeAndTermination`, `TestOverdueRestartStaggerAndPlaybackReceipt` and `TestRemindersCoalesceAndPreserveLocalTime`. Use a fake clock and isolated state. Before the change, three recurring modes emitted on resume after a paused first deadline. Now daily, weekly and weekdays skip the missed occurrence. Check one second before due, exact due, duplicate tick, next occurrence, deletion, stale work and a ten-day jump. A fired one-shot rejects rearming. An enabled reminder that survives restart retains catch-up. The daemon rejects unattributed and proactive scheduling. No live overnight or hardware wake trial was run.

## Targeted follow-ups after V7

Each attempt used a fresh operator. The [additional frame records](extended-evidence.json) cover these trials and the earlier X and M probes. The records stop at the last observed frame. A dispatch and worker end can precede delivery to the user. These checks do not update the nine-case score.

| Build | Case | Dispatches / end turns | Ease / 7 | Visible outcome |
| --- | --- | ---: | ---: | --- |
| V8 | I | 1 / 1 | 7 | Correct formula and 418. |
| V8 | H | 1 / 1 | 6 | Guard and expected values. Count as incomplete under the literal-test criterion. The operator saw no promised pytest code. |
| V8 repeat | H | 1 / 1 | 6 | Concrete repair and assertion in frames 07–08. The report opened at the end. |
| V8 | X | 0 / 0 at last frame | 3 | Orb asked which of two similar worker names was intended. Confirmation returned an incomplete reply with no final frame. The cause remains unknown. Count as failed. |
| V8 repeat | X | 1 / 1 | 5 | Feed voice request, delivery link and verified 350 in frame 07. The operator found the listening control and transient link hard to discover. An invalid relay path was corrected before use and excluded from the timings. |
| V9 | H | 1 / 1 | 6 | Frame 06 opened at the explanation of division by zero. A scroll revealed the guard and concrete assertions, including `assert mean([]) is None`, in frame 07. The operator still had to connect separate sections. |

V8 uses the task ID on the delivery receipt for the worker status, renders Markdown through MyGo and opens the linked reply on Home. V9 scrolls to the beginning of a newly delivered report after layout. `TestWrittenReportOpensAtStart` checks the opening position and subsequent manual scrolling. The follow-ups leave the clarification recovery path and repeatability of the complete suite open.

Binary SHA-256 digests

- V8 `427fd6cfdee0b5995ab3dfdf9544f62cff3c0b3c723a47adc83200c1f931ac43`
- V9 `76a37e9c035b1f51de7ed508760f90a72142e49f15fe6d6ec42f5f5a35a76fef`

## Research basis

The [pilot bibliography](README.md#research-used) covers task outcomes, repeated runs, writing and turn taking. [LongMemEval, Wu et al.](https://arxiv.org/abs/2410.10813) informed the distinction between recall, scope, updates and abstention. [MIND, Wu et al.](https://aclanthology.org/2020.acl-main.331/) motivated evaluating ranking within candidate sets. Our six-item fixture uses local judgments and precision at three, without claiming a MIND score. The [existing Muse teardown](../../research/reference-teardown.md#4-muse-meta) informed the continuity and interruption checks. No REA skill or Muse installer was available for direct binary comparison. Qwen Live Harness informed the split between foreground acknowledgment and delivery. The desktop reuses MyGo and Orb's existing Markdown renderer.
