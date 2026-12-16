# Desktop steering and workflow repeats

**Archived setup.** Live suites now default to [DeepSeek speech](../deepseek/README.md). To reproduce these older audio settings, export `ORB_BENCH_VOICE=legacy` before preparation and the run.

**Release decision — experimental.** Orb can change direction during playback and verify some reviewed edits. The task results and response delays still preclude unattended use. The [official examples](../native/README.md) include incomplete graphics, map, mail and video sequences. There is no paired run on a Mac with Skydive.

[REA and papers](../../../research/skydive-steering.md) · [Architecture](../../../decisions/035-front-window-control.md) · [Earlier speech trials](../steering/local-asr.md)

## Real application

The trials used GNOME Text Editor on a private Linux X11 desktop, Orb's live observation and computer tools, real AT-SPI controls and XTest input. The test operator was an agent. It reviewed proposed inputs individually in the terminal. Review times do not measure human behavior. The driver contained no app-specific targets or action plans. DeepSeek Flash received accessible controls. It did not see the evidence images. A synthetic voice supplied the microphone clips in real time. Orb ran both Qwen3-ASR 0.6B and Qwen3-TTS 0.6B through local speech.cpp workers on CPU.

| Request | Observed result |
| --- | --- |
| Open the menu, show dark mode and turn it on | [First attempt](realvoice-trace.txt) opened the menu and [marked Dark](darktts.png). The style stayed light. A follow-up proposed Escape, which expired. |
| Repeat from the closed menu | [Two approved clicks](v2dark-trace.txt) opened the menu and selected Dark. Orb [highlighted the checked control](v2point.png) after clicking it and called the rectangle a circle. Wrong order and shape report. |
| Clear, point to light mode and switch to it | The second request in that run cleared the mark, pointed and ended early. After the compound request change, the [repeat](v3light-trace.txt) cleared, [pointed](v3point.png), requested one approval and [changed the style](v3light.png). The app showed Light style checked. |

In the last repeat, recognition took 1.94 s, the mark 4.35 s, the review 5.29 s, input receipt 17.77 s, first reply PCM 24.05 s and generation completion 39.07 s from the end of speech. The 12.48 s between review and receipt includes manual approval, revalidation and readback. The repeats used different revisions and starting states. One successful retry does not establish a completion rate.

## Interrupting an answer

The [request file](../steering/on-audio.txt) starts with a typed question. On the first assistant audio buffer the runner supplies a prepared spoken correction. The runtime acknowledges playback start. There is no physical speaker or acoustic feedback. Duck and flush start at the first nominal speech sample. All other columns start at the end of the trimmed clip. Times are in milliseconds.

| Run | Duck | Flush | Final transcript | Mark | First new PCM | Response done |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| [First](overvoice-trace.txt) | 218 | 1319 | 1262 | 2426 | 3399 | 19449 |
| [Repeat](overvoice2-trace.txt) | 218 | 1318 | 1670 | 2580 | 3774 | 18770 |
| [Short correction](redirect1-trace.txt) | 220 | 1318 | 1785 | 2731 | 2997 | 6060 |
| [Short correction repeat](redirect2-trace.txt) | 217 | 1318 | 3476 | 4368 | 4617 | 8030 |

All four transcripts matched “No, just point to the new tab button.” All four marked New Tab without a review or physical input. The shape was unspecified. The same phrase was synthesized separately in each session, with durations from 1830 to 1835 ms. The first pair generated complete sentences. After treating a leading “No,” as a correction prefix the last two used “Here.” Generation finished earlier but the second repeat was slower to recognize speech and produce its first buffer. Sessions started afresh. The recognizer's 1100 ms allowance for acknowledgments is visible in the interval between duck and flush. The earlier [acknowledgment probes](../native/README.md#separate-interruption-diagnostic) used a different recognizer.

## Field verification

A [spoken edit](actualedit-trace.txt) requested “We can meet on Friday.” A click to focus and one write were approved. The [text was present](actualedit.png), but the host reported that it could not verify the edit and stopped. The operator opened and closed a blank tab to check geometry. A separate spoken request to replace Friday with Sunday produced [the intended sentence](actualreplace.png) with a single approved replacement. No draft was sent or saved by Orb.

In a fresh window, typing into the empty document moved the upper edge from 491 to 492 and changed the height from 464 to 463. Readback now tolerates a one-pixel size change with the opposite edge fixed. Checks before dispatch still compare the full view. The [repeat in another fresh draft](rechecked-trace.txt) had an already focused text area. Its top moved from 51 to 52. One reviewed write returned a verified receipt. Independent inspection found the exact sentence in the right window and [the prior edit unchanged on the left](rechecked.png). The first and second trials differ in focus and window position. No inference about the overall false-negative rate follows.

## English speech integrity

Four paired phrases passed through the real Linux Kokoro synthesizer and the local Qwen recognizer. [All eight results](readback.jsonl) include the text actually given to the synthesizer. The raw inputs lost both negations, the dollar amount and the date. “I couldn’t complete that step” came back as “I complete that step.” Replacing smart quotes and spelling out numeric tokens preserved all four details on repeat. The date retained its component order. Speaking the date took 3.27 s compared with 0.92 s when skipped.

This is a machine transcription check on selected failures. It gives no human listening score. The Linux adapter omits the Mac pack's Chinese normalization rules. The speech changes apply to English Kokoro input only. Names, some inflected words and formatted times still appear in the synthesizer's skipped-word logs. The two local Qwen workers used in the editor tests have a different synthesis path.

## Interrupted browser workflows

These are separate diagnostics on [39 public MiniWoB++ exercises](../../../../scripts/duplex/workflows.txt) in offline Chromium. They are excluded from the real application and official example counts. In each episode the same synthesized English instruction interrupted a greeting. Visible controls and the displayed exercise went to live DeepSeek Flash. Reward and expected outcomes were never model inputs. Reviews were automatically accepted on these disposable pages only. Password fields were excluded. All cohorts used seed 42, four workers, English Zipformer and CPU Kokoro. See the [original protocol](../README.md#how-to-read-the-numbers).

The page alone awards full credit on a terminal raw reward of 1. The budget was 60 seconds. Times are median / nearest-rank p95 in milliseconds. First input, full credit and first reply buffer start at the nominal end of speech. Latencies omit missing events. Reply buffers can contain preambles. Flush starts at speech onset. None of these measure time to physical sound.

| Cohort | Full | Within original budget | Voice errors | Missing audio | Flush | First input | Full credit | First PCM |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| [Original](../flow-raw.jsonl) | 23/39 | 22 | 10 | 6 | 418 / 461 | 2188.5 / 5057 | 6207 / 8153 | 5580 / 17465 |
| [Repeat](same/) | 21/39 | 20 | 4 | 1 | 631 / 693 | 2177 / 3852 | 5808 / 16848 | 5815.5 / 22281 |
| [Focus recovery](revised/) | 22/39 | 21 | 5 | 4 | 630 / 746 | 2213.5 / 3502 | 6306.5 / 16714 | 5789 / 22039 |
| [Field identity](verified/) | 24/39 | 22 | 3 | 1 | 635 / 984 | 2155.5 / 3909 | 6905 / 16188 | 5241.5 / 26600 |
| [One action per decision](bounded/) | 24/39 | 21 | 0 | 0 | 631 / 968 | 2173 / 5338 | 6556.5 / 16645 | 5883 / 20513 |

The original used a shorter speech hold and lower desktop round limit. The repeat retained the tasks and voice stack while changing interruption handling and desktop policy. Focus recovery also added keyboard support in the browser driver, protected field claim checks and Kokoro normalization. Its outer shell exited with status 127 after the benchmark process printed PASS. The archive contains all 39 distinct tasks, with seed and clock checks. The next two independent runs exited cleanly. The last run includes the one-pixel readback allowance, rejection of batches, an explicit step-limit message and a guard on transaction claims. These are successive builds with live model variability. The table cannot isolate causality.

- **Outcome.** Against the original, the last build gained choose-date, multi-layouts, sign-agreement and social-media. It lost email-inbox-forward-nl, navigate-tree and use-autocomplete-nodelay. The paired exact McNemar p-value is 1.0. The evidence does not establish a reliability improvement. Seven tasks were unfinished and eight ended without full credit. The original time budget estimate fell from 22 to 21 successes.
- **Speech.** All 39 greetings ducked and flushed, with no observed stale audio after flush. Median duck time was 217 ms. The instruction was heard as “shown only screen” in 18 cases. Median synthesis-to-PCM time was 4594 ms. The total delay to first PCM and the full-credit tail both worsened against the original. Six wins began speaking before the success event.
- **Handoffs.** The final run incurred 243 automatic reviews, compared with 142 originally. This does not estimate the experience of handling reviews manually. Calendar, food ordering and one social task reached the step limit and got a spoken handoff. They remain misses. One date field could not be verified. There were no generic voice errors in the final run.

### Outcome claims

The first repeat [claimed a password had been entered](same/flow-02.jsonl) with only one verified edit and no accessible password control. In the [field identity run](verified/flow-01.jsonl) both flight exercises ended with negative reward but the assistant reported a booking. In the [last run](bounded/flow-01.jsonl) both still failed and now returned an explicit “I cannot verify the final result.” The underlying inability to choose the correct flight remains.

The [offline review](outcomes.json) covers all 39 final replies. A positive report says the requested result or final action was achieved without a qualification. A negative explicitly says the task could not be completed, including a claim of premature termination. Reports limited to intermediate steps, individual clicks, reaching the step limit, or uncertain acceptance are unclear. This is a single review of emitted text with the results visible. It is neither a blinded assessment nor a transcription of what reached the speakers.

| Report | Full credit | No full credit |
| --- | ---: | ---: |
| Complete | 4 | 0 |
| Incomplete | 3 | 0 |
| Unclear | 17 | 15 |

All 15 misses had unclear outcomes. Three wins were described as incomplete (buy-ticket, email-inbox-delete, email-inbox-important). Only four answers claimed completion. An absence of positive claims on misses in this small sample gives little assurance. Short phrase checks may suppress a valid statement or miss a paraphrase, a long answer or a false intermediate claim. The agent could not see the reward. Exposing it would invalidate the comparison.

## Engineering checks

Linux passed `make check`, tagged vet checks and nine offline Python tests. Race detection passed on realtime, ASR, hearing, speech, cascade, runtime, computer, orbclient and server. The scripted review redirection test ran 20 times with race detection, with and without playback. It checks cancellation and the next action in a controlled session. The two arm64 Mach-O test executables for computer and realtime cross-compiled with cgo off. This excludes AppKit and no Mac test executed.

## Reproduce

For offline scoring use Python 3.12 from the repository root. The comparison validates the full task lists, seeds, action clocks and outcome annotations. It also reads the four native playback traces.

```sh
python -B scripts/duplex/compare_flows.py docs/quality/duplex/workflows
python -B -m unittest discover -s scripts/duplex -p 'test_*.py'
```

For a new run follow the [Linux setup](../README.md#reproduce). The browser cohort makes paid model calls, uses the public offline exercise pages and writes response text. The key is entered at the terminal. Leave the optional local worker variables unset to match the browser runs.

```sh
unset ORB_ASR_GGUF ORB_TTS_GGUF
ORB_LANES=4 ORB_RESULTS="$(mktemp -d)" bash scripts/duplex/run.sh flows
```

For the offline pronunciation check, set up the [pinned worker and ASR file](../steering/local-asr.md#reproduction). For the editor test also download the [pinned Qwen3-TTS 0.6B weights](https://huggingface.co/sakasegawa/Qwen3-TTS-12Hz-0.6B-CustomVoice-GGUF/resolve/fd9df9364613a92a86b4137074bc281204823033/Qwen3-TTS-12Hz-0.6B-CustomVoice-Q8_0.gguf) to the path selected below. The benchmark checks the [catalog](../../../../apps/orbd/infrastructure/speechmodel/catalog.json) before starting the worker. Use an isolated desktop with a blank test document and disposable data. The model receives visible text. The runner for playback never approves an action. The interactive command requires a separate local decision for each input.

```sh
ORB_RESULTS="$(mktemp -d)" bash scripts/duplex/run.sh readback
export ORB_TTS_GGUF="$ORB_BENCH_DATA/asrbench/tts.gguf"
export ORB_TEST_DISPLAY="$DISPLAY" ORB_LIVE=1 ORB_SPEECH=1 ORB_NATIVE_SPEAKER=en
python scripts/duplex/measure_native.py docs/quality/duplex/steering/on-audio.txt
bash scripts/duplex/run.sh native
```

See the [Mac checklist](../../testing.md#front-window-control-on-macos) for the remaining acceptance work. Linux measurements omit the production desktop shell, AUV delivery, device permissions, the daemon socket, acoustic echo and speaker hardware. Re-run fresh tasks on signed Apple silicon builds with manual takeover during dispatch and independently verified saved results. Repeat on image-only content with a vision-capable model.
