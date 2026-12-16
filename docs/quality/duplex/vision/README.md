# Answering from the foreground window

In three paired voice questions, all three image-assisted replies matched the visible content. All three controls-only replies abstained. No input, approval, drawing or false completion occurred in these six turns. Median time from the end of speech to first response PCM was **6.24 s** with images and **8.50 s** with controls alone. The latter measures a refusal to guess. These are individual observations, with no direct Skydive measurements.

| Real application | Expected answer from the independent screen capture | Controls only | With window image | Image read | Estimated signal |
| --- | --- | ---: | ---: | ---: | ---: |
| [Impress](bar.png) | Horizontal bars, red largest, legend right | [8.88 s](bar-tree.txt) | [6.24 s](bar-image.txt) | 1.35 s | 6.42 s |
| [Impress](pie.png) | Pie, red largest, legend above | [7.36 s](pie-tree.txt) | [7.30 s](pie-image.txt) | 1.33 s | 7.52 s |
| [Chromium](shader.png) | Line 17 animates the blue component | [8.50 s](shader-tree.txt) | [6.07 s](shader-image.txt) | 1.55 s | 6.29 s |

The two response columns measure first PCM. Signal is estimated for the image arm. English chart questions and the Chinese code question had matching final transcripts in both arms. Each image arm used one fresh JPEG. Each control arm used the initial observation and two follow-up searches. No playback stalls were estimated. The longer answers with images finished later in all three pairs.

## Pointing at code

The [separate Chinese request](point.txt) asked for a highlight. DeepSeek ASR wrote “直” for “只”. A first proposal included invalid annotation text and was rejected. The second used a matching label and ID after a new observation. The [mark](mark.png) enclosed only the assignment on line 17, with no click or change to the program. The [trace](mark-image.txt) places that receipt 12.37 s after speech ended and first reply PCM at 13.72 s. This remains a slow recovery. A single correct mark cannot establish reliability.

## Method and limits

- Real LibreOffice Impress documents [VoiceCloud.pptx](../deepseek/VoiceCloud.pptx) and [Sales.pptx](../playback/Sales.pptx) and a live [GLSL editor](https://thebookofshaders.com/edit.php) in Chromium. Each was opened by the operator on a disposable 1360 × 960 X11 display. The shader was running. The model received no answer key, DOM access, prepared control or application-specific script.
- Each arm used a fresh voice runtime, a freshly synthesized microphone clip and the same written question. DeepSeek TTS provided Tide input and Stella output. Speech detection ran locally. DeepSeek ASR transcribed the audio and DeepSeek Flash made decisions. Audio clips vary slightly in length. The pie ran controls first. The bar and shader ran images first.
- The native harness used AT-SPI and XTest. It exercised the production conversation, computer session and provider adapter with automatic refusal of reviews. It bypasses the signed Mac application, daemon transport, full set of optional voice tools and AUV. The tests cover two parts of the official examples, not a complete presentation or shader creation workflow. No game, browser benchmark or full official suite score is inferred.
- The clock starts at the clip event plus 200 ms of lead silence plus its duration. Estimated signal adds the measured sample offset to the first PCM time. This excludes preparation of the synthetic microphone clip and does not measure physical speakers. The transcript and response text are logged. Semantic scoring was manual against the captures. [Timing and transcript checks](results.json) are computed offline.

## Diagnostics kept out of the paired run

[Earlier traces](diagnostics/) record separate iterations. The `pixel` prefix means image sharing was requested. A zero-byte observation was dropped. The `tree` prefix means controls alone.

- A first local timing wrapper matched the word REVIEW inside PREVIEW and waited for input. The stalled trial was terminated. The runner now distinguishes the two events. Only completed trials from the corrected runner are compared.
- [Duplicate tree walks](diagnostics/pixelBar.txt) caused repeated capture deadlines. [Under load](diagnostics/pixelCircle.txt), a failed visual answer took 54.16 s from the prompt clock, including synthesis and user speech. [One controls-only answer](diagnostics/treeCircle.txt) incorrectly described a populated slide as blank. The generic Linux reader now skips collapsed menu descendants. Comparing open and closed File menu reads in Impress retained identical 144 and 117 items respectively. The read-only search budget is two additional requests.
- [An unsolicited mark and incorrect relative position](diagnostics/pixelFinalCode.txt) and [a wrong target](diagnostics/pixelMark.txt) showed why a visible number is insufficient. The latter marked the Update switch in place of line 17. Read-only questions now exclude marks. Image-assisted targets require an ID and matching label. This cross-check cannot detect a model choosing both the wrong ID and its actual label.
- [A later run](diagnostics/pixelLabeled.txt) failed after the image dropped and a mark lacked a target. A subsequent [correct line](diagnostics/pixelGuided.txt) had a [box extending across the preview](diagnostics/wide.png). Text marks now shrink to matching static text runs. The click rectangle is unchanged.

## Separate regression on interrupted workflows

The [39 MiniWoB++ tasks](regression/) used seed 42, four workers, automatic approvals and the same DeepSeek voice path as [the preceding validation](../progress/README.md). This controlled browser benchmark has no window images. It tests the shared speech and action loop. It provides no evidence of success on a live desktop or parity with Skydive.

| Metric | Previous validation | Repeat |
| --- | ---: | ---: |
| Full credit | 23/39 | 22/39 |
| Full credit in original time | 19/39 | 18/39 |
| Same input, initial view and resulting view as a prior step | 8 | 17 |
| Model requests | 333 | 370 |
| Flush from speech onset, median / p95 | 665 / 666 ms | 665 / 707 ms |
| First input, median / p95 | 3.14 / 3.91 s | 3.27 / 5.87 s |
| First PCM, median / p95 | 7.43 / 16.98 s | 9.56 / 24.40 s |
| Final reply PCM, median / p95 | 9.97 / 18.23 s | 10.19 / 24.40 s |

All 39 transcripts matched and all 39 final replies produced audio. Results improved on choose-date-nodelay and declined on email-inbox-forward-nl-turk and social-media. Three discordant pairs give an exact two-sided p of 1. Only 12 paired final answers started earlier. This run does not isolate an explanation for the slower tail.

[Outcome review](outcomes.json) used the [prior rules](../workflows/README.md). No unqualified positive claims, three negative and 36 unclear. The negatives contradicted full credit on buy-ticket and email-inbox. The sign-agreement failure agreed with its score. The post-run guard withholds a failure inferred solely from a closed view after input. It passed targeted tests. These counts still describe the original live responses. There was no subsequent cloud rerun of that change.

## Reproduction

Use the [native setup](../native/README.md) on a disposable Linux display with no private data. Prepare the window manually. Run one arm per process, changing `ORB_BENCH_PIXELS` between 0 and 1. Use `ORB_NATIVE_SPEAKER=zh` for `shader.txt` and `point.txt`. The interactive key prompt is hidden. Traces contain spoken words and visible labels.

```sh
export ORB_TEST_DISPLAY="$DISPLAY" ORB_LIVE=1 ORB_SPEECH=1 ORB_BENCH_SIGNAL=1
export ORB_BENCH_VOICE=deepseek ORB_NATIVE_SPEAKER=en
d=docs/quality/duplex/vision
ORB_BENCH_PIXELS=1 python scripts/duplex/measure_native.py "$d/chart.txt"
# Optional paid benchmark. Use a separate empty output folder.
ORB_RESULTS="$(mktemp -d)" bash scripts/duplex/run.sh flows
# Inspect the stored results offline.
python -B scripts/duplex/score_vision.py "$d"
```
