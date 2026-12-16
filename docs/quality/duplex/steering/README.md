# Live steering on a Linux desktop

**Archived setup.** Live suites now default to [DeepSeek speech](../deepseek/README.md). To reproduce these older audio settings, export `ORB_BENCH_VOICE=legacy` before preparation and the run.

**Release decision — experimental.** Orb pointed to the right control in ten of ten typed requests on the final live run. Three highlights used a circle instead of the requested highlight tool. A spoken correction during an Impress edit cancelled the pending click and preserved the chart request after a fix. Verification against inconsistent application state still needs work.

[Study and references](../../../research/skydive-steering.md) · [Earlier official scenarios](../native/README.md) · [Browser benchmark](../README.md)

[Follow-up with pinned Qwen3-ASR, bilingual reviews and failures](local-asr.md)

## Method

These were real GNOME Text Editor and LibreOffice Impress windows in a private X11 session. The DeepSeek Flash cascade used the Orb tool handler, session, AT-SPI observations, XTest input and a local overlay. The driver was application-independent. The model chose each step. Prompt files contain user requests only. Automatic measurement declined every review. Two fresh GPT-6.1-terra users separately drove the supervised slide tests through an interactive console and inspected screenshots.

DeepSeek saw accessible items. The desktop did not transmit images. The Linux driver bypasses the Mac app, permission panel, AUV and the daemon socket. A separate integration test covers the socket. Screen reading and microphone operation in the shipping Mac application still need independent testing. No external message was sent.

## Typed requests

Times in milliseconds are median / nearest-rank p95. Each row uses the same [ten requests](typed.txt) in order. With ten trials p95 is the maximum. The first view is receipt of accessible items, which may come from a recent sample. The target time ends at the first successful mark on the intended control, excluding any preceding clear. Completion includes the final text event. These are driver receipts, without pixel-level display timing.

| Revision | First view | First target mark | Response done |
| --- | ---: | ---: | ---: |
| [Earlier on demand](baseline-trace.txt) | 968.5 / 1731 | 2149.5 / 3847 | 3080.5 / 4446 |
| [Local reference, on demand](demand10-trace.txt) | 945 / 1491 | 1924 / 3525 | 1924.5 / 3525 |
| [Same revision, live](live10-trace.txt) | 223.5 / 639 | 1487.5 / 2255 | 1490.5 / 2255 |
| [Live after preamble and contrast fixes](liveend-trace.txt) | 245.5 / 431 | 1501.5 / 2571 | 1502 / 2571 |

The 30% difference in median target time between the first and last rows combines several changes and enabling live sharing. The middle two rows isolate the mode on one revision, with a 23% difference. Runs were sequential, with a remote provider and no randomization. These observations do not establish population latency or equivalence with Skydive.

For [five additional prompts](transfer.txt), all five targets were correct in the [transfer run](heldout-trace.txt). A requested green circle used the default ink. Two items shared the New Document label. The trace establishes which ID was chosen, with no independent confirmation of which duplicate a person would have preferred.

## Voice and interruption

Five [prepared utterances](spoken.txt) used Kokoro input streamed in 32 ms chunks to Silero VAD and English Zipformer. Each utterance began after 200 ms of silence. The caller used the English voice in the two runs below. The voice-end estimate adds the printed clip duration to the leading silence and clip event time. Playback receipts came from the harness. No hardware speaker, acoustic echo cancellation or physical microphone was measured.

| Run | Correct target | Onset detection | Final transcript | First view | First successful mark | First reply PCM |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| [Local reference](voice10-trace.txt) | 4/5 | 190 | 663 | 824 | 1741.5 | 2069 |
| [After preamble fix](voiceend-trace.txt) | 4/5 | 188 | 667 | 809 | 1695.5 | 2142 |
| [After local refusal receipt](lastvoice-trace.txt) | 4/5 | 186 | 652 | 700 | 1797 | 4719 |
| [Final full run](release-trace.txt) | 4/5 | 186 | 665 | 665 | 1716.5 | 3165 |

Values are medians in milliseconds. Onset detection starts at speech onset. All other columns start at speech end. Only successful trials enter the mark column. The first two runs mistook the final spoken request for a click on New Tab. The harness declined the review. The second run blamed the editor for the refusal. The cascade now returns a local decision receipt for a declined single step. On warm successful calls, reuse of the fixed cue can make audio available in the same millisecond as the mark. This result does not generalize to open-ended speech.

On the final build, the first four requests reached their targets and the last prompted a clarification. The last transcript was “twilight thee new talbutt”. Kokoro also reported skipping the quoted word “twilight” in the clarification. First reply audio ranged from 1.59 to 10.27 seconds after speech ended. The first view can be returned immediately after recognition because of local sampling. These five trials are too few for a reliable tail estimate.

The local-refusal run correctly stopped after a proposed Main Menu click was declined. The final utterance produced an arrow and then a contradictory spoken answer. Orb now ends a final mark on the host receipt even when the model produced a preamble.

A separate [three-repeat probe](confirm.txt) replayed the same synthetic English request for New Tab on the final build. [Greedy decoding](confirmation-trace.txt) led to three proposed clicks, all refused. The local response accurately reported all three refusals. With [modified beam search](beam-trace.txt), one trial asked for clarification, one highlighted the target and one circled it. Every transcript in both runs was wrong. Correct target selection after a recognition error can be a guess. This small probe gives no basis for changing the default decoder.

## Editing a slide during speech

1. [First zero-shot user](usertrials-trace.txt) changed the requested legend position during review. The click stopped 187 ms after speech onset. Orb lost the bar-chart requirement and proposed Column after selecting Bar. Follow-up requests and refusals were necessary. [Rendered slide](agent.png).
2. [Second zero-shot user](repeatlive-trace.txt) repeated the exercise after carrying forward the interrupted request. The click stopped after 186 ms. The model retained the bar-chart requirement. The [slide](repeat.png) showed horizontal bars and a right-hand legend. An unnecessary request to reopen Chart Type subsequently expired.
3. [Supervised repeat](latest-trace.txt) after guarding repeated opening clicks used a fresh copy. The pending step stopped about 155 ms after speech onset. The model resumed editing, selected Bar, confirmed, then selected Right and confirmed. Compare [before legend adjustment](last.png) and [after](verify.png). It reported uncertainty after two more observations. No additional approval was requested. No slide was saved.

The visible chart and legend were correct, but the application sidebar still displayed Pie. The model could not see the canvas. The last post-correction approval completed at 94.67 s and the reply ended at 118.54 s from the voice command, including manual review and processing three open slide decks. The driver took over four seconds for a first observation. Sampling now backs off after slow reads. This final scheduling change has a deterministic concurrency test. The slow three-deck test has no paired timing after that change.

## Failures retained during iteration

- Early live trials [one](post-trace.txt), [two](post2-trace.txt), [three](post3-trace.txt), [four](post4-trace.txt), [five](finaltext-trace.txt) and [six](typed-trace.txt) exposed missing clears, duplicate marks, a spurious capture review, invalid arguments and incorrect claims. Refused captures did not write a file.
- Replaying the short local cue without the original tool calls caused [six replies with no action](manual-trace.txt) in on-demand mode. Replacing that cue with a generic message led to [four interrupted responses](ondemand-trace.txt). Carrying the old request as a user message led to [extra marks](onfinal-trace.txt). The current session binds the last pointed item on the host. Ordinary completed point commands stay out of model history.
- [Earlier English recognition](talk-trace.txt) and [bilingual recognition](talk2-trace.txt) used the Chinese voice speaking English. [An English voice](talk3-trace.txt) still produced a claim of an arrow without a matching receipt. Subsequent trials with [English](spoken-trace.txt) and [Chinese](accent-trace.txt) voices both reached four of five controls. A short-claim filter reduces specific false positives. It cannot guarantee calibrated replies.

## Reproduction

Prepare the [Linux dependencies](../README.md) and an isolated X11 display with a window manager, AT-SPI, xdotool and GNOME Text Editor. Use a blank draft and a secure terminal. Each run prompts for the test credential. The measurement tool never grants reviews. Traces include test text and visible labels. Never use a personal desktop.

```sh
export ORB_TEST_DISPLAY="$DISPLAY"
suite=docs/quality/duplex/steering
ORB_LIVE=0 python scripts/duplex/measure_native.py "$suite/typed.txt"
ORB_LIVE=1 python scripts/duplex/measure_native.py "$suite/typed.txt"
ORB_LIVE=1 ORB_SPEECH=1 ORB_NATIVE_SPEAKER=en python scripts/duplex/measure_native.py "$suite/spoken.txt"
```

For steering, use the [interactive instructions](../native/README.md) with those three environment switches. Prepare a disposable presentation with an editable pie chart. Start the spoken revision during the Chart Type review. Verify the old review disappears and no input arrives until another local decision. Check the rendered slide and any inconsistent sidebar labels separately.

To compare the two Linux recognition modes, repeat the speech command with `confirm.txt` in place of `spoken.txt`, first with the default decoder and then with `ORB_ASR_DECODING=modified_beam_search`. The shipping Mac recognizer uses a different worker.

The text and audio baseline runs used a monotonic wrapper around the same test binary. Later runs used the checked-in measurement tool. A line beginning with a number gives elapsed milliseconds from the most recent prompt. A prepare command resets this clock as well. An INK line records the requested style before the host adjusts illegible combinations. A PASS line only means the harness exited normally.
