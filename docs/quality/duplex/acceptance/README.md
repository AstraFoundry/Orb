# Skydive comparison and release decision

**Keep Orb experimental.** Linux trials show working voice corrections, pointing and saved edits. Completing longer tasks still involves many approvals, explicit coaching or both. There is no signed Mac result or matching Skydive run.

[Recomputed outcomes](report.json) · [Source audit](../transfer/README.md) · [REA evidence](../../../research/skydive.md) · [Research and architecture](../../../research/skydive-steering.md) · [Mac checklist](../../testing.md#front-window-control-on-macos)

## How much transfers?

- A [prompt example](../transfer/README.md) repeated the test phrase “make that 95”. It was removed. The effect on previous runs is unknown. The current scan found no quoted ID from the 130 browser tasks in 81 files. Phrase overlap cannot rule out overfitting to familiar layouts, defaults or task structure.
- Across two real [editors](../transfer/README.md), 4/5 initial goals succeeded. A roster edit failed after changing the editor and layout. Keep the 3/3 rechecks separate. In [Writer](../fields/README.md), all four dialogs looked correct. Only 2/4 files were correct before further instruction.
- An observer chose [three requests](../unseen/README.md) before seeing Orb's behavior. Two succeeded. A partial answer identified the file without pointing it out. Successful host-only marks on new labels do not replace this miss. One source document was familiar.
- Repeated [browser workflows](../transfer/README.md) earned 26/39 versus 52/91 on the remaining pages. All had appeared before. Across three runs with different seeds and builds, 20/39 always succeeded, 11 varied and 8 always failed. Differences in task difficulty and the changing builds prevent a causal estimate of overfitting.

## Coverage of published examples

These 15 rows group examples from [OpenAI Help](https://help.openai.com/articles/20001745), [Meet Skydive](https://openai.com/index/meet-skydive/) and accessible clips. The livestream replay returned HTTP 403. The rows are a coverage map, with no official denominator. [Early runs](../native/README.md) include typed requests and legacy speech. Later voice trials used DeepSeek ASR, Flash and TTS with software audio. Builds and starting states differ.

| Example | Strongest observed result | Qualification |
| --- | --- | --- |
| Show and enable dark mode | [Menu, mark and switch](../native/dark.png) | Opening the menu was explicit. [Other settings](../switches/README.md) succeeded on 5/7 initial requests. |
| Teach chart type | [Pointed to Chart Type](../native/teach.png) | Embedded chart in Impress. |
| Make bars, legend below | [Correct canvas](../native/bottom.png) | Initial run hit the step limit. Repeat used a higher budget. |
| Keep bars, legend right | [Correct canvas](../native/final.png) | A redirected run needed help closing the dialog. [Saved legend changes](../choices/README.md) succeeded on 4/6 initial requests. |
| Teach layer masks | [Pointed to the command](../native/mask.png) | GIMP needed a hint on the first attempt. Repeat succeeded. |
| Redraw and clear annotations | [Labels and arrow](../native/arrows.png) | A missing glyph and later [stale marks](../takeover/README.md) required fixes. |
| Switch apps and take over | [Old input stopped, queues empty](../native/checks.txt) | Offline data. Hardware takeover during AUV input is untested. |
| Quick Selection and recolor | [Pointed to Fuzzy Select](../native/trace.txt) | Prompted GIMP substitute. Recolor and Photoshop untested. |
| Explain and move a meeting | [3/5 saved moves](../calendar/README.md) | Same event across builds. Two correct explanations followed by successful moves. Last trial requested only a move. |
| Recipe and playlist | [Corrected quantities](../corrections/README.md), [playlist advanced](../native/play.png) | Separate tasks. Text recipe and preloaded music. No handwriting or shopping. |
| Prioritize inbox and plan a hike | [Guided draft](../native/draft.png) | Offline. Incomplete original message, no snap trigger or delivery. |
| Route and elevation | [Zoomed and located terrain](../native/zoom.png) | Operator opened maps. No continuous route, elevation chart or attachment. |
| Shader and branding | [Spinning grid](../shader/README.md) after 22 requests and 27 reviews | Detailed coaching. [Ten later grid saves](../drafts/README.md) failed. Branding and resizing remain open. |
| Record, attach and reply | [8/9 verified drafts](../capture/README.md) | Five on one request, three with follow-ups. Started with the animation running. No external send. |
| Edit video | [Assisted split, saturation, gain and export](../editing/README.md) | Early false split claim. Shotcut only. Premiere sequence, zoom, exposure, undo and speaker isolation remain open. |

## Feedback, time and takeover

The [reply review](browser-review.json) covers all 13 distinct final statements on the [130 browser attempts](../transfer/all.jsonl). Only explicit claims about the whole exercise count. A failed step or a dispatch receipt leaves completion unclear. Four answers reported noncompletion correctly. The other 126 left the outcome unclear, including **all 78 full rewards**. Zero false completion claims accompanied zero positive completion claims. The interface covers the page at episode end. This result cannot establish reliable feedback in native apps. In [Shotcut](../native/README.md), a saved project initially contained one clip despite a claimed split.

| Measurement | Median | Nearest-rank p95 | Population |
| --- | ---: | ---: | --- |
| Speech end to browser reward | 5.79 s | 25.00 s | 78 wins, 64 within original page limits |
| Speech end to first PCM of final browser reply | 8.98 s | 26.59 s | All 130 attempts |
| Move instruction end to reply PCM | 66.29 s | 72.12 s | 3 saved calendar moves |
| Speech end to Save receipt | 85.72 s | 89.35 s | 5 one-request recording successes, 9 approvals through Save each |
| Speech end to final reply PCM | 89.89 s | 97.83 s | Same 5 recording successes |

Times include review waits. Small-sample p95 values are observed maxima. PCM is a software buffer. The [corrected spreadsheet](../unseen/README.md) stopped a pending drag 190 ms after speech began. Reply audio took 60.05 s after the correction. [Manual input](../takeover/README.md) stopped 18/18 pending keys before dispatch. Six events delivered during pacing took 9.25–15.15 ms from host notification to return. Two switches left ink on another document before cleanup. Three repeats cleared it.

## What remains unverified

DeepSeek returned HTTP 401 before the next [live voice retest](../unseen/README.md). The current build still needs fresh tasks after restoring access. Freeze the build before an independent operator supplies requests, documents and desired outcomes. Keep every initial failure. Score the latest intended result, allowing equivalent wording. Record help, refusals, stale actions, unwanted effects and claims separately. Inspect outputs outside Orb.

Linux native trials used real AT-SPI and XTest. [AUV input](../steering/auv-linux.json) could not run with the available portal and device access. Browser rewards, [game-specific controls](../games/README.md), [live keyboard play](../live-keys/README.md) and direct host probes stay outside native task counts. The [signed Mac checks](../../testing.md#front-window-control-on-macos) still require actual AUV input, display changes, revocation, overlapping speech, acoustic echo and physical interruption. Compare the same tasks on both products before claiming parity.

## Recompute

From the repository root, with Python 3.12, Pillow, FFmpeg and ffprobe available, run the following offline checks. The [scorer](../../../../scripts/duplex/score_acceptance.py) reuses the individual artifact checks. It preserves the observer's judgments and reports each cohort separately. New reply wording requires a separate review.

```sh
python -B scripts/duplex/score_acceptance.py
python -B scripts/duplex/audit_transfer.py
python -B -m unittest discover -s scripts/duplex -p 'test_score_acceptance.py'
```
