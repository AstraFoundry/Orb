# Navigation and spoken outcomes

**Experimental.** With the shortcut supplied, Orb navigated and read a custom calendar. Without it, both attempts proposed clicking the entire widget. The last complete browser run earned 21/39 with one false booking report. The targeted fix was tested separately. [Results](results.json) · [Decision](../../../decisions/035-front-window-control.md) · [Official examples and gaps](../native/README.md)

A [later calendar test](../calendar/README.md) used the word visible inside a cell to move a meeting without keyboard guidance. Month navigation and moving an event are separate tasks.

## What happened on a real desktop

Orage on Linux X11 exposed one calendar control. Its rendered month changed while that control stayed identical. Each trial started a fresh Orb runtime on a private desktop. Each physical input needed a separate operator decision. The operator was an agent. Screenshots were taken independently at the indicated steps. The desktop driver used AT-SPI and XTest without a calendar adapter. The model received the active window and its controls, with no coordinate script, answer key or file access.

| Trial | Evidence | Result |
| --- | --- | --- |
| [12](trial-12.txt) | [December](dec12.png) → [January](jan12.png) → [February](feb12.png) → [March](mar12.png) | Three Ctrl+Right reviews. Correct answer “I see March 2027.” |
| [13](trial-13.txt) | Reverse direction. Wrong initial click declined. New spoken request to use only keys → [February](feb13.png) → [January](jan13.png) | First request failed. No click delivered. Two Ctrl+Left reviews after correction. Correct answer. |
| [14](trial-14.txt) | [March](mar14.png) → [February](feb14.png) → [January](jan14.png) | New session with the keyboard-only restriction enforced in both schema and handler. Correct final label. |
| [14, next turn](trial-14.txt) | New request to click View and name one option. [Menu](menu14.png) | One reviewed click. The menu contained the reported “Select Today” option. |

| Spoken turn | ASR | Review to receipt, summed | First reply PCM | Estimated signal | Last receipt to PCM |
| --- | ---: | ---: | ---: | ---: | ---: |
| Forward | 1.92 s | 15.96 s | 27.91 s | 28.09 s | 4.29 s |
| Reverse after correction | 1.87 s | 12.36 s | 21.08 s | 21.22 s | 2.98 s |
| Reverse, fresh | 1.88 s | 11.48 s | 19.90 s | 20.08 s | 2.87 s |
| Menu | 1.76 s | 4.08 s | 10.68 s | 10.84 s | 3.00 s |

ASR, first PCM and estimated signal start at the end of the synthetic input clip, including its 200 ms leading silence when locating the end. Each approval interval includes the operator, revalidation, dispatch and control readback. Recovery time excludes the rejected turn. These are single observations across revisions. The screenshots establish the visible state. They cannot establish that all intervening behavior was correct.

### Earlier trials, including failures

- [1](trial-01.txt) changed the [selected day](calstep1.png) from the [initial view](loopstart.png). A spoken correction interrupted a pending Right key. Page Down [left December visible](caljan.png). A repeat was declined. The operator found Ctrl+Right by testing it between sessions. [2](trial-02.txt) omitted the operation field twice. [3](trial-03.txt) reached [January](jan3.png) and the second review expired.
- [4](trial-04.txt) reached [March](mar4.png) but abstained. A follow-up named the right month and wrongly denied the change. [5](trial-05.txt) [reached March](mar5.png) and abstained again. [6](trial-06.txt) placed the picture after its receipt, reached [March](mar6.png) and answered correctly twice. [7](trial-07.txt) returned to [January](jan7.png) but abstained.
- [8](trial-08.txt) again proposed a whole-widget click. Spoken steering canceled it. With the shortcut supplied, Orb reached [March](mar8.png). The speech guard rejected a correct bare label. In [9](trial-09.txt) it rejected a correct month with a false explanation of [how it got there](jan9.png). The measured interruption events in trials 1 and 8 were 314 and 154 ms from nominal speech onset. Both interrupted pending actions.
- [10](trial-10.txt) and [11](trial-11.txt) stopped a month early and accurately described [February](feb10.png) [both times](feb11.png). The next revision kept the original request next to the latest picture and consecutive delivery count. Each key still required approval. Trials 8–13 used a temporary logging probe for the model text before filtering. Only the actual AUDIO line counts as the reply. PASS marks a completed harness run.

## Interrupted browser workflows

MiniWoB++ seed 42, four workers, automatic reviews, same spoken instruction during playback. The benchmark uses controls only. It does not test the image path. The original budget is an estimate from the reward clock. The trials used different builds and live services. Paired tests are exploratory.

| Measurement | [Prior](../vision/regression/) | [Loop checks](cycles/) | [Repeat](confirm/) | [Candidate](candidate/) |
| --- | ---: | ---: | ---: | ---: |
| Full credit | 22 | 27 | 24 | 21 |
| Within original budget | 18 | 22 | 20 | 17 |
| Repeated identical transitions | 17 | 11 | 14 | 19 |
| Model calls | 370 | 405 | 362 | 351 |
| First PCM, median / p95 in seconds | 9.56 / 24.40 | 8.41 / 18.32 | 4.86 / 22.61 | 8.70 / 24.23 |
| Final reply PCM, median / p95 in seconds | 10.19 / 24.40 | 11.39 / 25.46 | 10.67 / 30.03 | 11.31 / 24.23 |
| Flush, median / p95 in ms | 665 / 707 | 665 / 698 | 665 / 666 | 665 / 670 |
| Exact paired p vs prior | — | 0.0625 | 0.5 | 1 |

Across the three new runs 21 tasks passed each time, 12 never passed and 6 varied. All 117 transcripts matched, all had final audio and none logged stale audio after a flush. The apparent gain did not hold. Repeated transitions include valid attempts to recover. A count alone cannot diagnose a loop.

[Outcome rubric](../workflows/README.md#outcome-claims) applied manually with scores visible. A statement that only one step failed counts as unclear for the overall task. The first two runs each made one affirmative report on a full-credit task. The candidate reported a sent reply and a booked flight. The reply got full credit. The [flight failed](candidate/flow-01.jsonl). No run explicitly declared the overall task a failure. Of 117 answers, **113 left the outcome unclear**. The external-action filter missed a passive sentence and a verb following a comma. Both sentences are now covered by speech and text regression tests.

[Targeted retest](recheck/) after strengthening the filter covered both flight variants and two inbox replies. Seed 42 earned 2/4 and seed 43 earned 4/4. All eight answers remained unclear, including the six successes. No full 39-task score is attributed to this fix. The runner's first targeted launch failed before execution due to an incorrect local VAD path. The retry used the same Silero model as the full runs.

## Scope and reproduction

DeepSeek TTS supplied Tide input and Stella output. DeepSeek ASR transcribed speech. DeepSeek Flash planned actions. Only voice activity detection was local. Timings exclude synthetic input preparation and do not measure a physical speaker or acoustic echo. The Mac microphone, signed application, review surface, live AUV dispatch, takeover during dispatch, display changes and paired Skydive timing remain untested. This study covers part of the calendar example. No meeting was rescheduled in this study.

Run the [native setup](../vision/README.md#reproduction) on a disposable desktop. Start Orage, select the initial month and use the PROMPT lines with the interactive native runner. Verify every proposed key independently. The earlier trials used earlier revisions. The scorer checks the recorded utterances, actual reviewed operations and timing against the manual screen audit. It never runs inside the agent.

```sh
python -B scripts/duplex/score_navigation.py docs/quality/duplex/navigation
python -B -m unittest discover -s scripts/duplex -p 'test_*.py'
```
