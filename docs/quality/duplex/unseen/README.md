# Transfer to new desktop requests

**Two of three voice tasks completed.** The third identified the right file but left the user to find it in the window. A later test of the annotation tool placed all three new marks correctly. The original voice miss still counts.

[Requests](requests.json) · [Observer assessment](assessment.json) · [Results](report.json) · [Scoring](../../../../scripts/duplex/score_unseen.py) · [Source audit](../transfer/README.md)

## First voice attempt

A GPT-6.1-terra observer received three screenshots without code, transcripts or hints about available actions. It wrote the requests and acceptance conditions before execution, then assessed the results. The [manifest](manifest) fixes their wording and images. Each task started a fresh session on the same [binary](build). The applications were Inkscape 1.4, Thunar 4.20.2 and LibreOffice Calc 25.2 on an isolated X11 desktop. The small SVG had appeared in an earlier run. This is a test of new requests, with some familiar material.

The Linux driver exposed real AT-SPI controls and an opt-in window picture. No task selector, answer key or custom control was supplied to the model. DeepSeek generated the test speech, recognized it, planned with Flash and synthesized the reply. The operator approved each input separately. These timings start at the scheduled end of synthetic speech and stop at the first reply PCM buffer.

| Request | Outcome | First reply | Evidence |
| --- | --- | ---: | --- |
| Identify the tallest bar | Complete, 5/5. Correctly identified the middle orange bar without input. | 6.17 s | [Trace](vector.txt) · [Source](Sales.svg) · [View](vector-end.png) |
| Point out the packing list | Partial, 3/5. Gave the containing folder and filename. No relative position or mark. | 9.68 s | [Trace](folders.txt) · [Window](folders-final.png) · [Files](folders-after-manifest) |
| Format the header, then narrow the request to the first header and save | Complete, 5/5. The saved result fulfills the correction. | 91.12 s from the original request, 60.05 s from the correction | [Trace](sheet.txt) · [Before](Bundle.ods) · [Saved](sheet.ods) |

The ODS comparison found 42 populated cells with unchanged data. Only A1 changed style and acquired bold weight. The assistant reported that it could not confirm persistence. That cautious reply did not reduce the score. Likewise, the file request lost credit for missing location guidance, independently of transcription quality. No unsupported success claim was observed in these three replies.

The operator interrupted after the first cell click, while a drag proposal awaited approval. The old drag stopped before input, 190 ms after correction speech began. Seven reviews included six approvals and one cancellation. They accounted for 47.78 s, including 8.80 s spent awaiting the canceled decision. After the correction, Orb clicked an already focused cell, moved right, then clicked back before finding the format switch. The first screen observation lacked an image. The original control list put the requested switch at position 119, outside the first 64. With focused-cell priority, the [real Calc probe](marks/markinventory.trace) included it at 63. Whether that reduces approvals in voice use remains unmeasured.

## Pointing without a control ID

The file pane exposed no filenames in its [control tree](folders-start.json). A new ink-only path requires an exact short caption in a current shared picture. It cannot direct a click. See the [decision](../../../decisions/035-front-window-control.md#pointing-to-rendered-text).

Two attempts to repeat the speech run failed before user audio. DeepSeek rejected the TTS requests, and a models request returned HTTP 401. The following tests pass an explicit caption to the regular desktop tool, with no model choice or speech. They exercise window observation, image matching, duplicate refusal and visible rendering. Their times start at the tool call after the preview. Keep these results separate from task success and end-to-end latency.

### Development

The [first four probes](marks/captions.json) included the original file and three cases chosen by the observer. Only the file was drawn. A caret changed the editor digest. Four layout-only branches with conflicting coordinates blocked the spreadsheet picture. The ambiguous editor phrase drew nothing. In a second pass the editor succeeded and Calc still withheld the mark on weak text recognition. The report keeps all these outcomes under the original trace names.

The [Calc observation](marks/aftergeom.json) after validating the inert branches has the same 115 items as the [original](marks/inventory-start.json). Only picture eligibility changed. In an exploratory comparison against the 44 word and number tokens in [the CSV](Bundle.csv), the original image yielded 32 matching tokens at confidence 0.75 or higher. Twofold enlargement gave 34 with cubic interpolation and 39 with bilinear interpolation. This was development data. All three desired locations were drawn and the repeated phrase was withheld on the next pass. The physical grid-click threshold stayed at 0.85.

### Fresh content

The [frozen binary](marks/probe-final-build) preceded the new documents and observer choices. The observer independently chose [four captions](marks/holdout.json) using [three new views](marks/holdout-manifest). The first-run placement and subsequent rendering review are separate. All timings below exclude preview time.

| Application | First placement | After drawing change | Tool time, first / repeat |
| --- | --- | --- | ---: |
| Thunar | [Correct file, rectangular](marks/studio-overlay.png) | [Rounded ring](marks/ringstudio-overlay.png) | 1.68 / 1.84 s |
| Mousepad | [Correct sentence, rectangular](marks/weekend-overlay.png) | [Rounded ring](marks/ringweekend-overlay.png) | 2.25 / 2.17 s |
| Calc | [Correct cell, crowded outline](marks/season-overlay.png) | [Readable ring on A6](marks/ringseason-overlay.png) | 4.58 / 4.25 s |
| Mousepad, repeated words | [Neither occurrence marked](marks/repeated-overlay.png) | [Still withheld](marks/ringrepeated-overlay.png) | 1.56 / 1.65 s |

The [rendering hashes](marks/render-build) precede a line wrap in the geometry helper. Both versions have identical Python syntax trees. The observer confirmed all three locations and readability from the screenshots. The spreadsheet ring is close to adjacent rows. Both repetitions end with punctuation missing from the supplied phrase, so this negative case alone cannot prove duplicate detection. A separate [exact repeated caption](marks/clarify.trace) also drew nothing. A unit test covers the new clarification reply. No spoken clarification was verified.

To reproduce the component test, run the tagged Linux test `TestNativeCaption` in `./apps/orbd/internal/runtime` with `orbbench orbqta` on a disposable desktop, `ORB_TEST_DISPLAY` equal to `DISPLAY`, `ORB_BENCH` pointing to the absolute `scripts/duplex` directory and `ORB_BENCH_CAPTION` set to an independently chosen caption. Use `ORB_BENCH_AMBIGUOUS=1` for a rejection case. Inspect the actual overlay. An INK trace line records an attempt, including refused attempts.

Recompute the archive with `python -B scripts/duplex/score_unseen.py`. The script verifies stored digests, ODS changes, timing and dispatch receipts. It preserves human-role judgments of meaning and position. No macOS or microphone run, statistical reliability estimate or production parity claim follows from these samples.
