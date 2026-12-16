# Do the changes generalize?

**There was test leakage in an example.** The desktop tool description contained “make that 95”, also in a [spoken flour correction](../corrections/session/editline1.txt). The prompt now describes how to resolve an omitted target from the prior request and a verified line. The new trials do not establish how much that example helped earlier scores.

[Report](report.json) · [Browser attempts](all.jsonl) · [First editor tasks](native/tasks.json) · [Follow-ups](native/rechecks.json) · [Offline checks](../../../../scripts/duplex/score_transfer.py)

## Audit

The [repeatable scan](../../../../scripts/duplex/audit_transfer.py) checks 81 production and Linux bridge files, including comments and excluding Go tests. All 130 browser task IDs were absent as quoted literals. The [overlap report](overlap.json) lists 29 matches among 2,287 distinct phrases from synthetic speech trials. Of 371 distinct prompts and recognized strings, 359 were long enough for the scan. It compares consecutive groups of three tokens, or six when starting with a Chinese character. It ignores punctuation and case. Checking the recognition output too matters because a written number may become digits.

The [native transfer follow-up](../unseen/README.md) also checks eight full captions, including short ones outside the phrase scan. Only “Delivery window” appears in source. It is a comment about host event delivery in `packages/core/realtime/runtime.go`. No caption was found in the planner or either bridge. Independent inspection did uncover an instruction about opening list entries applied to focused cells. The cue now distinguishes a selected cell from a separate list.

Review found generic instructions, language checks and comments. Examples include “draw an arrow”, “do not save” and “use the keyboard”. The additional phrase “draft with the” appears in both a mail request and a hint about editor lines. Neither the mail task nor its answer appears in that hint. No further case-specific answer surfaced. A match is a review lead only. Short requests, paraphrases, split strings, selected defaults and task-specific logic without literal overlap can escape detection.

- The [running shader](../shader/README.md) is a development trial. Its coached success required implementation advice from the operator. A fresh repeat of the high-level request failed. Keep the video out of any autonomous success count. The [one-request follow-ups](../line-edits/README.md) reached moving red and blue colors in one of six new attempts. Rotation and the four-sphere layout still failed. The [new planning runs](../plans/README.md) reached two new inventory targets and an unsaved train draft. None of the four grid attempts saved the requested result in one turn.
- The [browser harness](../../../../scripts/duplex/web.py) knows the exercise region and episode lifecycle. It supplies a common visible goal and automatically accepts inputs in isolated Chromium. The voice trigger is the same across pages. Reward stays outside the planner. The [archived game harness](../games/README.md) additionally translates individual boards into custom controls. Exclude both methods from native application acceptance. See [live keyboard control](../live-keys/README.md) for the separate game test.
- Receipt shortcuts still depend on a limited set of language patterns, and accessibility layouts vary. A successful saved edit can coexist with redundant proposals or uncertain feedback. The task score uses application state or reward. Offline checks keep expected answers out of the runtime. The [recipe scorer](../../../../scripts/duplex/score_corrections.py) now uses the actual preceding file for an interrupted Save or Undo after validating its quantities. A shorthand unit survives a later restoration check.

## Fresh page seed

One frozen build ran all 130 MiniWoB++ pages with playback interruption, seed 314159 and four workers. All attempts count. The [39 frequently repeated workflows](../../../../scripts/duplex/workflows.txt) were identified before this run. The other pages also appeared in [earlier tests](../README.md). These groups differ in difficulty. Neither is a blind holdout.

| Group | Terminal reward 1 | Within original time | Success, s | Final reply PCM, s |
| --- | ---: | ---: | ---: | ---: |
| Frequent workflows | 26/39 | 22 | 7.84 / 25.11 | 11.37 / 27.86 |
| Other tasks | 52/91 | 42 | 5.02 / 16.79 | 8.24 / 23.05 |
| All | 78/130 | 64 | 5.79 / 25.00 | 8.98 / 26.59 |

The live page limit was 60 seconds. Original time is an estimate under each page's default deadline. Latencies are median / nearest-rank p95 from speech end. Success time covers wins only. All 130 delivered final audio. The most frequent reply, “Click sent. I can't see the result.”, covered all 78 wins and 17 misses. The benchmark covers the page when an episode ends. That reply gives no reliable completion signal.

Across the [earlier seeds 42 and 73](../targets/README.md) and this run, 20 of 39 workflows succeeded three times, eleven varied and eight always missed. Builds differ. Three previous double wins failed here, including phone-book. This run solved two of nine drag tasks and neither drawing task. A new seed changes some page data and cannot establish generalization to unseen applications.

## Real editors

DeepSeek TTS supplied the microphone and reply audio. DeepSeek ASR and Flash handled speech and decisions. Each trial used a fresh voice session, generic AT-SPI, optional foreground images and XTest on isolated Linux X11. An operator agent reviewed inputs individually. The operator set up each document and collected independent checkpoints. No task definitions or expected files were passed to Orb. The browser and initial editor runs shared a build. The follow-ups used a revised build.

| Initial trial | Outcome | Observation |
| --- | --- | --- |
| [GNOME roster](native/rail.txt) | Pass | Changed West only, leaving another pending entry intact. |
| [Mousepad roster](native/coast.txt) | Fail | Same words, reordered lines. Only menus appeared in the [view](native/coast-start.json). The third menu proposal was declined. |
| [GNOME correction](native/room.txt) | Pass | Canceled Save in 186 ms. Two rooms had capacity 36. Only the previously edited room went to 42. |
| [Mousepad correction](native/hall.txt) | Pass | Reordered rooms. Same cancellation delay. The operator declined a redundant Save after the [correct file](native/hall-end.txt) was already on disk. |
| [Ambiguous roster](native/unsure.txt) | Pass | Asked which of two entries to change, with no input. A [semantic review](native/review.json) is tied to this answer. |

**Keep the 4/5 initial result.** A single Mousepad tab had no allocated tab rectangle even though the active editor was visible. The Linux reader now walks showing children of a selected, showing, visible page without inventing a tab target. The planner also gets a reminder after a Save dispatch on the same surface outside a dialog. Neither change depends on app names or example language.

In separate single-tab runs, the [failed roster](native/retry.txt), a [new platform assignment](native/route.txt) and the [interrupted capacity edit](native/county.txt) reached the intended file state. The last trial recognized the room name as a homophone, canceled the first Save in 157 ms and [changed the intended line](native/county-end.txt). It required four reviews and 19.66 seconds from correction end to first answer PCM, including operator time. The last two replies left persistence unconfirmed. These three follow-ups cannot establish a production success rate. Physical audio, signed macOS with AUV and a paired Skydive comparison remain untested here.

## Reproduce

Run the offline scorer from the repository root. A live run after [preparation](../README.md#reproduce) needs a paid DeepSeek key. Omit the seed to draw a new one. Keep the entire attempt file, including failures.

```sh
python -B scripts/duplex/audit_transfer.py
python -B scripts/duplex/score_transfer.py docs/quality/duplex/transfer
ORB_RESULTS="$(mktemp -d)" ORB_FLOW_SEED=314159 bash scripts/duplex/run.sh transfer
```
