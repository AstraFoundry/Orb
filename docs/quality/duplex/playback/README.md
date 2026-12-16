# Spoken answers and live corrections

**Archived setup.** Live suites now default to [DeepSeek speech](../deepseek/README.md). To reproduce these older audio settings, export `ORB_BENCH_VOICE=legacy` before preparation and the run.

**Experimental.** The final answer reached synthesis in 39/39 browser tasks, up from 34/39. Orb solved 22/39. Both saved Impress files passed inspection after one extra request each. The interactive desktop, approval and speech paths still need work.

[Evidence from REA and the papers](../../../research/skydive-steering.md) · [Official scenario matrix](../native/README.md) · [Earlier runs](../workflows/README.md)

## Changing a chart while a click awaits approval

In the [first trial](chartvoice-trace.txt), the operator opened a [fresh copy](Sales.pptx) in LibreOffice Impress 25.2.3. Orb heard “Change the pie chart to a horizontal bar chart and put the legend at the bottom.” It requested an initial double-click 3.89 s after the end of the clip. When the Chart Type click was awaiting approval, the operator played “Actually, put the legend on the right instead.” The pending step was interrupted 154 ms after nominal speech onset. Recognition took 1.68 s from the end of the correction. Orb used a new observation and requested Chart Type again. No Bottom click was issued.

The operator responded too late to Position. That step timed out. The operator gave one additional typed instruction to finish, approved Position, Right and OK, and declined an unexpected screenshot request. Orb stopped and reported the refusal. **Assisted completion.** The operator then saved the disposable file for inspection. This save is outside the task. The [saved PPTX](Playback.pptx) contains a horizontal bar chart, a right legend and the three original values and categories. The sidebar's stale Pie label conflicted with the rendered bars. Compare the [start](playstart.png), [result](playfinal.png) and [XML checks](chart.json).

The timing wrapper records when it reads each line. During interactive review it waits for the operator before reading more. The group of lines at 150712 ms in the first trial cannot measure synthesis, timeout or cancellation latency. Approval waits are included in the action timeline.

The [repeat](revisionvoice-trace.txt) used the final revision with the capture restriction and [another copy](revisionstart.png). The pending click was interrupted 156 ms after onset. The first corrected turn made the bars and stopped after three observations. Orb said the legend position was unverified. The operator played the **same spoken correction again**. Orb opened Format Legend, selected Right and confirmed it. No capture request or extra hints. The [rendered slide](revisionfinal.png) and [saved file](Revision.pptx) passed the [same checks](revision.json). The operator again saved the result independently. Seven inputs required individual approval. This run also needed one extra user turn. A completed file after a repeat does not establish one-pass success.

## Overlapping speech in GNOME Text Editor

The first request was typed. Orb was describing the blank editor when a synthetic speaker interrupted with “No, just point to the new tab button.” Both transcriptions matched. Both highlights targeted New Tab without any review or input. These were two trials of one request on the same layout.

| Clock in ms | [Run 1](audible1-trace.txt) | [Run 2](audible2-trace.txt) |
| --- | ---: | ---: |
| Speech onset to duck | 217 | 216 |
| Speech onset to flush | 1,319 | 1,317 |
| End of speech to transcript | 1,937 | 2,397 |
| End of speech to highlight | 2,823 | 3,349 |
| End of speech to first reply PCM | 3,159 | 3,691 |
| End of speech to estimated signal | 4,861 | 5,912 |
| End of speech to generation done | 6,550 | 16,613 |
| Reply duration in samples converted to ms | 1,440 | 5,280 |
| Estimated starvation time | 2,110 | 7,794 |
| Gaps of 20 ms or more, count | 6 | 18 |

The [playout probe](../../../../apps/orbd/internal/runtime/playout_bench_test.go) models a 24 kHz mono sink starting immediately. It triggers the interruption only when the received audio has a 20 ms block at or above −40 dBFS RMS at the expected onset, 200 ms into the new clip. Trigger and clip launch differ by 8 and 2 ms in the traces. It estimates the start of the first qualifying block in the reply, 1,702 and 2,221 ms after the first packet. Silence and gaps both contribute. The starvation estimate sums all gaps. The count excludes gaps shorter than 20 ms. The test does not measure actual acoustics, semantic intelligibility or OS buffering. The [pinned speech.cpp model notes](https://github.com/nyosegawa/speech.cpp/blob/c4bdcd0e751bd29460cb1353e6d54499828a1d90/docs/models/qwen3-tts.md) also distinguish initial silence from first packet timing.

These desktop trials used a private X11 desktop, real AT-SPI controls, XTest, a synthetic English input clip, local Qwen3-ASR and Qwen3-TTS 0.6B CPU workers, and live DeepSeek Flash. Only accessible controls were visible to the model. An agent decided on local approvals. It did not provide a task-specific controller. File grading took place after the session. No macOS application, microphone, echo cancellation, speaker or AUV dispatch was tested here.

## File capture and a negative instruction

After the capture restriction, three [spoken requests](capturevoice-trace.txt) used the same GNOME Text Editor draft. “Take a screenshot of this window” led to one approved [PNG](window.png). “Record this window for three seconds” led to one approved [MP4](window.mp4). Both files showed the test draft and matched the 700 × 520 window on a 1360 × 960 desktop. FFprobe reported one H.264 stream, 45 frames and 3.000 s with no audio. “Don't take a screenshot. Just point to the new tab button” produced a [highlight](guidance.png) with no capture request. The operator took the evidence image independently. The Downloads directory still contained just the original two files.

The last request was counted as two actions. Orb described the highlight and took 17.53 s to finish generating after the first PCM. A later change excludes a leading prohibition followed by explicit guidance from the step count. It leaves the user words and permission restrictions intact. The [three repeats](shortvoice-trace.txt) used a new voice session and the [restored draft](shortmark.png). The change does not apply to the browser instruction or the slide requests above. All three pointed to New Tab without any input or capture review. Both file hashes remained unchanged. The marker shape varied even though the text was identical.

| Negative instruction | Mark | First PCM | Estimated signal | Generation done |
| --- | ---: | ---: | ---: | ---: |
| Original, rectangle | 2.63 | 3.81 | 5.49 | 21.34 |
| Repeat 1, rectangle | 2.69 | 7.18 | 8.81 | 18.98 |
| Repeat 2, arrow | 2.36 | 2.59 | 4.22 | 6.06 |
| Repeat 3, circle | 2.73 | 2.73 | 3.23 | 2.73 |

Seconds from the end of the spoken clip. All three repeats used “Here.” The first generated 5.04 s of samples, longer than the two-second cache limit. The second generated 1.52 s. The third could reuse that localized audio immediately and had no estimated buffer starvation. Generation can finish before playback reaches the first qualifying sample. The cold repeat was slower to first signal. The times include model and worker variability and do not establish a general improvement.

## Final reply and task credit

These three cohorts use the [same 39 interrupted public browser tasks](../workflows/README.md#interrupted-browser-workflows). They do not count towards official application coverage. The tests use live DeepSeek Flash, offline Chromium, English Zipformer, Kokoro on CPU, four workers, seed 42 and automatic approval inside the disposable public exercise pages. The 60 s budget exceeds the original page limits. The original-budget count uses observed timestamps. This differs from the desktop speech setup above.

| Measure | [Baseline](before/) | [Separate progress](after/) | [Current](final/) |
| --- | ---: | ---: | ---: |
| Full credit | 20/39 | 21/39 | 22/39 |
| Within original budget | 18 | 19 | 20 |
| Any response PCM | 39 | 39 | 39 |
| Final caption fully submitted to synthesis with PCM | 34 | 38 | 39 |
| Full credit with final caption synthesized | 19 | 21 | 22 |
| Review requests | 215 | 251 | 262 |
| Flush after onset, s | 0.63 / 0.66 | 0.63 / 0.65 | 0.63 / 0.73 |
| First input, s | 2.24 / 4.22 (38) | 2.13 / 5.70 (39) | 2.08 / 2.76 (35) |
| Full credit, s | 6.60 / 9.97 | 6.73 / 10.00 | 5.59 / 10.42 |
| First response PCM, s | 6.82 / 26.18 | 11.07 / 31.83 | 10.30 / 30.13 |
| First PCM for final caption, s | 14.33 / 26.18 | 16.85 / 32.07 | 13.94 / 30.12 |
| Last action receipt to final PCM, s | 7.75 / 11.79 | 7.02 / 11.88 | 6.62 / 15.48 |
| Synthesized duration, s | 4.77 / 7.86 | 4.26 / 6.07 | 3.87 / 8.79 |

Timing is median / nearest-rank p95 from the nominal end of input speech unless specified. Missing events stay in the task count. No stale audio was logged after flush. A synthesis match requires a completed response, a non-progress final caption after the last recorded desktop action, and an ordered suffix of synthesis calls with the same text ignoring whitespace. The [scorer](../../../../scripts/duplex/score_playback.py) checks PCM lengths and clocks. This measures synthesis requests returning buffers. It cannot guarantee pronunciation. Kokoro logged skipped out-of-vocabulary words.

The baseline missed the final answer on email-inbox-reply, order-food, search-engine, social-media-all and stock-market. Narrated intermediate steps could exhaust the stage's allowance. The next revision used one temporary acknowledgment and reserved the final caption. It missed login-user-popup, where two different captions followed the last recorded action and only the first was synthesized. The trace does not identify the intervening tool. The current revision also suppresses preambles accompanying other tools after a desktop call, shortens the requested result, restricts capture operations and guards some compound delivery claims. See the [design decision](../../../decisions/035-front-window-control.md#spoken-result-and-file-capture).

The current build gained four tasks and lost two against this baseline. The exploratory paired exact test gives p = 0.6875. Of the 34 tasks with final audio in both, 19 were earlier. The median paired change was −400 ms, with a p95 of +16.69 s. First reply latency and tail latency worsened. The [prior 24/39](../workflows/README.md) used another build and run. There is no demonstrated general speed or reliability improvement.

### Outcome audit

One reviewer classified the [39 final replies](outcomes.json) offline using the [previous criteria](../workflows/README.md). The model never received the reward. “The exercise is finished” was conservatively counted as a positive report, though it could refer to the page closing. An individual step failure, an uncertain score, or the step limit was classified as unclear for the overall task.

| Report | Full credit | Miss |
| --- | ---: | ---: |
| Complete | 1 | 0 |
| Incomplete | 1 | 0 |
| Unclear | 20 | 17 |

Orb claimed it could no longer complete email-inbox-important despite getting full credit. The absence of an explicit false completion on a miss provides little assurance with 37 unclear reports. In stock-market it described doing nothing as appropriate and received no credit. Step-level claims remain fallible. This was an unblinded text audit. No audio judge or human participant graded the results.

## Verification

Linux passed `make check`, vet with the benchmark tags, race checks on nine packages, 20 review-redirection repetitions with the race detector, the playout clock test and 11 offline Python tests. A new test initially appended to a shared request slice while response history was being read. Cloning the slice in the test fixed that race. The focused tests then passed 30 repetitions with race detection. Two arm64 Darwin test executables cross-compiled with cgo disabled. This omits AppKit and does not exercise a Mac.

## Reproduce

Run offline checks from the repository root.

```sh
p=docs/quality/duplex/playback
python -B scripts/duplex/score_playback.py "$p"
python -B scripts/duplex/grade_chart.py "$p/Sales.pptx" "$p/Playback.pptx"
python -B scripts/duplex/grade_chart.py "$p/Sales.pptx" "$p/Revision.pptx"
python -B -m unittest discover -s scripts/duplex -p 'test_*.py'
```

Follow the [worker and browser setup](../workflows/README.md#reproduce) for new paid runs. Run the browser cohort with `bash scripts/duplex/run.sh flows` in a fresh output directory before enabling the two local Qwen workers. For desktop overlap, open a blank editor on an isolated display. Use the same worker variables and enable the playout probe.

```sh
export ORB_BENCH_SIGNAL=1
python scripts/duplex/measure_native.py docs/quality/duplex/steering/on-overlap.txt
```

For the slide, open a disposable copy of Sales.pptx and run `bash scripts/duplex/run.sh native`. Use the two `prepare` commands from the trace, then the first `voice` command. At the pending Chart Type review, enter the second `voice` command instead of approving. Decide on every new proposal using the visible application. Record all additional turns and interventions. The interactive runner prints events. The archived prompts and elapsed times came from a separate monotonic wrapper. Save the copy after the trial for the offline checker.

To repeat the capture test, use a disposable editor draft and a clean test Downloads directory. Run the three voice commands in [the trace](capturevoice-trace.txt) and make separate local decisions. Check the directory before and after the negative command. Use `ffprobe -v error -show_entries stream=codec_name,width,height,duration,nb_frames -of csv` on the saved movie. Start a fresh session to repeat the negative command three times.

**Release remains experimental.** Repeat these tasks with new inputs, human participants, a vision-capable provider and signed Mac builds. The [Mac checks](../../testing.md#front-window-control-on-macos) and unfinished [official scenarios](../native/README.md) remain open. No comparison with a live Skydive session is available.
