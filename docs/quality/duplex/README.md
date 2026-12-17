# Orb voice and computer use on Linux

[Release decision and coverage of published examples](acceptance/README.md) · [Recomputed results by cohort](acceptance/report.json)

[Online voice and ink](ink-voice/README.md) · [Freehand drawing and live pictures](ink/README.md) · [DeepSeek speech and corrected slide](deepseek/README.md) · [Final answers and live chart corrections](playback/README.md) · [Workflow repeats and local audio](workflows/README.md) · [Live steering and latency](steering/README.md) · [Real desktop trials](native/README.md) · [Games with spoken guidance](games/README.md)

**Task completion is the primary measure.** Check the saved result, visible change or environment reward against the user's latest request. A materially wrong target, missing required step or forbidden side effect fails the task. Track recognition, additional requests, approvals, latency and spoken claims separately. Report missing evidence as unresolved and keep all attempts in the denominator.

[Manual takeover and navigation](takeover/README.md) stopped 18 pending inputs across three applications. Median navigation step time dropped from 1.27 to 0.95 s on Linux. Switching between two Calc documents exposed stale ink. All three repeats after cleanup left the other document clear.

[Unseen desktop requests](unseen/README.md) completed two of three voice tasks. A file was identified without a precise location. In a separate, speech-free trial three new labels were marked correctly and an ambiguous request drew nothing. Two marks initially had the wrong shape.

[Draft checks](drafts/README.md) withheld two incomplete programs in all six replays. A renderable one was withheld once in three. Live edits saved a workshop schedule, one of two traffic lights and a bar chart. All ten new grid requests failed to save. Only the last grid attempt and bar chart used the final read-only check.

[Multiline planning](plans/README.md) saved four of four ordinary documents. One interruption canceled a pending edit in 250 ms. A separate draft stayed unsaved in Mousepad. Four attempts to produce and save the moving grid missed the first request. One recovered with an extra Save request.

[Single-request document edits](line-edits/README.md) saved three of six ordinary documents across builds. One of six color edits produced [moving red and blue stripes](line-edits/result1.png). The grid exhausted its step budget after 17 approvals.

[Running shader](shader/README.md) reached four distinct rotating spheres after 22 spoken requests and 27 reviews. A fresh attempt failed to animate, recolor and save in one turn. A separate color edit followed by an explicit Save worked. The operator recorded the [result](shader/grid.mp4).

[Generalization audit](transfer/README.md) found one test phrase in the prompt and a missing editor in a single-tab window. A fresh browser seed earned 78/130. Real editors reached four of five initial goals and three of three separate follow-ups.

[Shorter edits](ranges/README.md) reduced four Undo approvals to two in both new interrupted edits. The second took 16.10 seconds from correction to first reply audio. Two duplicate-value edits saved the right quantity.

[Editor Save and Undo](restore/README.md) reached the requested file state on Save and restored three of four interrupted edits. All four pending saves stopped in 153–187 ms. The latest correction required four Undo approvals.

[Target selection and navigation](targets/README.md) earned **52/78** across two page seeds. Of the 39 workflows, 23 succeeded twice. The preceding revision earned 50/78. All transcripts matched. The latest replies left 77 outcomes unclear.

[Observation timing and takeover](observations/README.md) compared the same eight-step edit across builds. Outside review it took 25.52 and 21.86 seconds. Another successful run took 31.61 seconds outside review after a detour. A user edit during review stopped the pending selection in 162 ms after approval. A fresh request preserved the user edit on disk.

[Calendar rescheduling](calendar/README.md) moved the right meeting in three of five attempts across builds, including all three after adding visible word targeting. The three saves took 58–72 seconds to first reply audio. A separate stale approval stopped before dispatch after a change visible only in the picture.

[Instrumented Linux runs](phases/README.md) verified all six saved files across three repeated tasks. Waiting for reviews accounted for 25.06 of 45.67 seconds in the shortest slide trial. Three pending actions stopped within 154–188 ms of a spoken change.

[Moving a legend by voice](choices/README.md) verified four of six initial files across builds. Two spoken corrections canceled the old click in 186 ms each. Only one of those tasks saved the revised choice without further instruction.

[Dialog focus and native labels](dialogs/README.md) reached three of five initial outcomes, including a corrected Impress chart saved by the agent. Both misses recovered after further instructions. The takeover blocked a stale approval.

[Filling fields and verifying Save](fields/README.md) found the intended metadata on disk in two of four initial Writer attempts. Both missed saves recovered after spoken guidance. Three interrupted browser runs scored **21/39, 17/39 and 21/39** with all 117 normalized triggers matching. A qualified forwarding claim was misleading.

[Spoken settings changes](switches/README.md) reached the intended state on five of seven first attempts. One further request recovered with guidance. A stale approval stopped safely and the requested change remained undone. Both spoken redirections canceled the original click within 190 ms. The earlier build made a correct change while incorrectly reporting that it had done nothing.

The [earlier interrupted browser run](switches/README.md#browser-regression) earned **22/39** after removal of the driver's synthetic terminal label. The previous run earned 24/39 with one false success. In that 22-win run, 29 tasks lost the view after input, including 22 successes and seven misses.

[Reading and editing documents](documents/README.md) verified three of four schedule requests and one of two Writer saves across builds. In three interrupted browser cohorts, 21 tasks succeeded every time and 14 never succeeded. The latest earned **23/39**. All 23 successes had uncertain spoken outcomes. The preceding run contained one false success. All 117 instructions matched, including 48 misses.

[Writer formatting and live browser views](formatting/README.md) verified three of seven saved results across builds, including a spoken correction during review. One incorrect result was reported as successful. Browser controls earned **21/39** and controls with optional images earned **19/39**. All 78 transcriptions matched, including 38 missed tasks.

[Spoken corrections before Save](corrections/README.md) verified two corrected quantities on disk. Two of four interrupted Undo trials needed extra guidance. The [browser repeat](corrections/README.md#browser-regression) earned **25/39** with one false failure and 37 unclear outcomes. Final answer first audio took 10.05 s at the median and 22.96 s at p95.

The [previous interrupted workflow test](editing/README.md#browser-regression) earned full reward on **24/39**. The final answer began a median 10.95 s after the user finished speaking. All 39 replies left the task outcome unclear. In the preceding run six successes had shortened speech inputs. All six counted.

In the [Shotcut study](editing/README.md), Orb edited the last eleven seconds, exported [I Love Me.mp4](editing/I%20Love%20Me.mp4) and played it twice. Independent decoding confirmed the intended gain and saturation. The assisted study took 34 spoken requests across builds and 60 local reviews. Orb remained unsure about playback. The full Premiere example is still open.

In [nine recording and reply trials](capture/README.md), eight drafts had the correct recipient, message and new recording. The last five succeeded on one spoken request each, with nine approvals through Save. The [concurrent browser run](capture/README.md#browser-regression) earned full credit on 24/39 tasks. All 39 instructions transcribed correctly. Orb confirmed only one of its 24 successes.

The [live game trial](live-keys/README.md) used ordinary desktop tools in Chromium. Eleven approved arrows took the score from 0 to 56. Two spoken stops canceled pending moves within 250 ms, while the confirmed stop took up to 1.92 s from voice onset. One description of the board was wrong.

The [calendar study and three workflow repeats](navigation/README.md) found correct spoken readback after guided navigation and two failures without a shortcut. The last full run earned 21/39 with one false booking report. A focused retest after the fix yielded eight uncertain answers. The feature remains experimental.

The [foreground window study](vision/README.md) answered three visual questions with DeepSeek Flash. Controls alone led to three abstentions. The separate line highlight needed a retry and took 12.37 s. The signed Mac path remains unverified. A [separate browser regression](vision/README.md#separate-regression-on-interrupted-workflows) earned full credit on 22/39 with two false failure reports. Final answer p95 rose to 24.40 s.

The [Linux workflow study](progress/README.md) solved 23/39 browser workflows. Repeated transitions fell from 28 to 8 and final answer p95 from 27.56 to 18.23 s. First reply audio took longer at the median. One Thunderbird trial required intervention to prevent attaching the wrong file.

The [interruption trials](turns/README.md) reduced median flush time from 1,317 to 665 ms on 39 browser tasks. The repeat earned full credit on 23 and missed one transcript. All 12 real editor interaction checks passed, with two transcription mismatches. The release remains experimental.

The [DeepSeek repeat](deepseek/README.md) solved 21/39 and delivered final answer PCM in 39/39. The median was 10.49 s from the end of speech to the first packet of the final answer. Both the microphone clips and replies used DeepSeek TTS. The corrected Impress file passed with seven approvals and no extra request.

The [local repeat](playback/README.md#final-reply-and-task-credit) earned full credit on 22/39. All 39 final captions reached synthesis. The median first buffer of the final answer took 13.94 s. One win was reported as incomplete and 37 results remained unclear. Two real Impress corrections produced verified files after one additional request each.

The [earlier repeat](workflows/README.md#interrupted-browser-workflows) solved 24 of 39 and returned audio in all 39. It had three incorrect failure reports and 32 unclear outcomes. Median first reply audio took 5.88 s.

The browser results below predate the recognition guard change. The separate [repeat audio test](native/README.md#separate-interruption-diagnostic) measured zero false interruptions in eight acknowledgment probes, with slower cancellation.

**In the first run Orb stopped the greeting in all 39 interrupted workflows.** The median stop time was 418 ms. It solved 23 workflows and produced new audio in 33. Spoken acknowledgments triggered unwanted cancellation in all eight separate probes.

[Local speech worker, desktop latency and takeover](steering/local-asr.md) covers a later revision on real Linux windows.

## Browser results

| Run | Full credit | First input, s | Full credit, s | First reply audio, s |
| --- | ---: | ---: | ---: | ---: |
| All pages | 71/130 | 2.20 / 4.95 (120) | 3.89 / 7.78 (71) | 9.35 / 17.78 (113) |
| Workflow subset | 23/39 | 2.17 / 5.02 (38) | 6.00 / 8.32 (23) | 7.82 / 19.57 (33) |
| Same workflows during playback | 23/39 | 2.19 / 5.06 (38) | 6.21 / 8.15 (23) | 5.58 / 17.47 (33) |
| Eight of those workflows during playback | 5/8 | 2.26 / 6.82 (8) | 5.74 / 6.37 (5) | 5.58 / 18.72 (7) |
| Same eight, one at a time | 4/8 | 2.05 / 2.51 (8) | 5.54 / 5.89 (4) | 4.74 / 13.74 (6) |

Times show median / p95 with event counts in parentheses. The workflow subset is included in the 130 pages. The eight-task parallel sample is included in the 39 interrupted workflows. Across all runs there are 177 browser episodes and 36 independent interruption probes.

- **Task reliability.** Both runs passed 21 workflows and missed 14. Two improved and two regressed. All ten inbox tasks passed twice. Flight booking failed in both variants, as did the daily calendar and food ordering. Password controls were intentionally unavailable on the login tasks.
- **Failure detail.** The baseline had 44 unfinished pages and 15 terminal misses, including three partial rewards. The interrupted workflows had 12 unfinished pages and four terminal misses. Ten of the 12 unfinished workflows emitted a generic voice error. Five errors followed at least eight actions. The [eight-round limit](../../../apps/orbd/infrastructure/realtime/cascade/response.go) warrants investigation. A tool round may contain multiple actions, and the event does not distinguish the limit from a model or synthesis failure.
- **Voice delay.** In the interrupted workflows, the final transcript took 661 ms and the first tool call took 1.31 s at the median. The first synthesis call to the first audio buffer took 4.27 s at the median across 33 replies. In nine of 23 wins the audio started before the page reported success. Six workflows produced no reply audio. Reducing time to the first synthesized chunk is a priority.

## Interruption behavior

| Measured from speech onset | Duck, ms | Flush, ms | Cancel pending review, ms |
| --- | ---: | ---: | ---: |
| Browser workflows (39) | 217 / 223 | 418 / 461 | No pending review |
| Explicit stops, edits and redirects (24) | 185 / 220 | 386 / 419 | 386 / 430 |

No old audio chunks appeared after a flush in the observation windows. All 24 deliberate interruptions canceled the pending action. No input was delivered in any of the 36 review probes. Four silent controls produced no false stops.

**Short acknowledgments need work.** “Okay” and its Chinese equivalent both stopped playback and dismissed the pending review in every trial. All eight first partial transcripts arrived after the flush, with a median of 1.11 s from speech onset. The [arbitrator](../../../packages/core/realtime/arbitrator.go) waits 200 ms after speech detection before committing. The four English “Stop” clips halted playback without producing a final transcript. Some longer English redirections were mistranscribed. Fast cancellation alone does not establish that the next instruction was understood.

## How to read the numbers

- The p95 uses nearest rank. Missing events stay in the task denominator and are excluded from latency distributions. For eight serial trials p95 is the maximum.
- Duck and flush start at the first non-silent user sample. Other times start at the nominal end of the trimmed utterance. First input is the first returned browser input call. Success time is the first observation of a full reward. First audio is the first new reply buffer from Orb, which can be an acknowledgment. Generation and playback completion are separate events.
- [MiniWoB++](https://github.com/Farama-Foundation/miniwob-plusplus/tree/63ef788082fc5f51bd8f134ff8135831f6621457/miniwob/html/miniwob) supplied all 130 local HTML exercises. Each ran once in test mode with seed 42. The [binary score](https://github.com/Farama-Foundation/miniwob-plusplus/blob/63ef788082fc5f51bd8f134ff8135831f6621457/miniwob/reward.py) requires a terminal state and raw reward exactly 1. The page budget was extended from 7–30 s to 60 s for voice. Of the 71 baseline wins, 70 were observed within the original budgets. This is an estimate from timestamps. The run is unsuitable for leaderboard comparisons.
- The [39 workflows](../../../scripts/duplex/workflows.txt) and [eight serial checks](../../../scripts/duplex/serial.txt) are local selections. Each repeated the same seed with a scripted spoken greeting underway. Speech started 200 ms into playback. Live model output, utterance length and CPU load vary. The comparisons are descriptive. The baseline shared some CPU time with calibration and interruption probes.

## Test boundary

Debian 13.7 on amd64, four CPU cores of quota, 16 GiB memory, Chromium 156.0.8078.79, Go 1.27.5 and Python 3.12.14. Four concurrent workers ran batches of 13, then one task at a time for the serial sample.

The [driver](../../../scripts/duplex/web.py) served the public bundle inside offline Chromium. It mapped rendered text, control geometry and icon metadata to window items. The model received the visible exercise through Orb's computer tool. The driver kept reward and hidden state out of observations and omitted password controls. Orb checked fresh observations. The fixture approved reviews automatically and Playwright delivered input only to the disposable page. AUV, the native desktop, human approval time, microphone, echo cancellation and speaker hardware remain unmeasured.

The [browser test](../../../apps/orbd/internal/runtime/duplex_bench_test.go) used a common synthetic instruction, “Please complete the exercise shown on the screen.” The page supplied each task's details. The [audio adapter](../../../scripts/duplex/audio.py) streamed 16 kHz PCM in 32 ms frames to Silero VAD and English Zipformer. Orb ran its turn logic, realtime arbitration, cascade and computer tool against live DeepSeek Flash. Kokoro synthesized each clause on CPU before the adapter returned 24 kHz PCM. The greeting and probe playback used paced 20 ms buffers. Speech timing starts after input clip generation and local model setup.

The [review probes](../../../apps/orbd/internal/runtime/duplex_overlap_test.go) used a scripted model, bilingual X-ASR and a pending Send action with no permitted input. Four rounds repeated the same nine synthetic clips, including silence. Cancellation measures dismissal of an outstanding review. It cannot undo an action already delivered.

## Reproduce

Run from the repository root. Reporting and the archive regression tests use only Python’s standard library.

```sh
ORB_RESULTS="$PWD/docs/quality/duplex" bash scripts/duplex/run.sh report
python -B scripts/duplex/test_report.py
```

For a fresh run, install Chromium, Bash, Git, curl, tar, bzip2, Go and Python with pip. The preparation step downloads the benchmark and Silero VAD. Live runs default to DeepSeek ASR and TTS and prompt for a paid key on standard input. The service receives synthetic speech, text and, for desktop tasks, accessible observations. For the archived local speech setup, explicitly set `ORB_BENCH_VOICE=legacy` before preparation and the run. Use a new results directory for each run.

```sh
bash scripts/duplex/run.sh prepare
export ORB_RESULTS="$(mktemp -d)"
bash scripts/duplex/run.sh all
echo "$ORB_RESULTS"
```

Use `overlap` for controlled interruption probes after preparation, or `browser` for the live suite. Set `CHROMIUM` to override `/usr/bin/chromium`. Set `ORB_LANES` to 1–4 to vary concurrency. No key is needed to inspect the [per-task timings](tasks.csv), [aggregate counts](summary.json), [baseline](s42-raw.jsonl), [interrupted tasks](flow-raw.jsonl), [serial sample](serial-raw.jsonl) or [probe traces](overlap.jsonl).
