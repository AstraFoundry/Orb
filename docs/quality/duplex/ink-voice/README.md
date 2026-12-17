# Online speech and ink on Linux

**Build v26 completed 7 of 8 spoken tasks.** Across all revisions, 32 of 60 completed. The eight latest runs used the real DeepSeek speech and model endpoints, an isolated Linux desktop and no task adapters. Two new prompts and the first two cross-window corrections were included. The samples are too small for a production reliability estimate. No signed Mac build or hardware audio was tested.

[All measurements](report.json) · [Visual judgments](reviews.json) · [Scorer](../../../../scripts/duplex/score_ink_voice.py) · [Trial runner](../../../../scripts/duplex/ink_voice.py) · [Build fingerprints](builds.txt) · [Local host probes](../ink/README.md)

## Drawing while the model is generating

In six sessions the user interrupted an unfinished preview. All six were withdrawn, with no old preview paint or final commitment logged between detected speech onset and the new transcript. Two ended with stop. Four took a new picture and completed a revised drawing. The median time from the start of the correction clip to withdrawal was **383.5 ms**. The median from detected onset to withdrawal was **12.5 ms**. The endpoint is the Linux renderer's acknowledgment, which excludes the physical display refresh. Other sessions failed to produce a preview at all. Those failed interruption tasks stay in the denominator.

| Trial and trace | Visible result | Clip to withdrawal | Detected onset to withdrawal | Revised transcript to new mark |
| --- | --- | ---: | ---: | ---: |
| [44](voice44/trace.txt) | [Spiral](voice44/stage1.png) → [stop](voice44/stage2.png) | 422 ms | 4 ms | — |
| [48](voice48/trace.txt) | [Spiral](voice48/stage1.png) → [stop](voice48/stage2.png) | 394 ms | 8 ms | — |
| [53](voice53/trace.txt) | [Ribbon](voice53/stage1.png) → [short red line](voice53/stage2.png) | 373 ms | 19 ms | 1,420 ms |
| [54](voice54/trace.txt) | [Spring](voice54/stage1.png) → [blue cross](voice54/stage2.png) | 359 ms | 5 ms | 1,511 ms |
| [55](voice55/trace.txt) | [Spiral](voice55/stage1.png) → [green triangle](voice55/stage2.png) | 403 ms | 18 ms | 1,423 ms |
| [58](voice58/trace.txt) | [Spiral repeated](voice58/stage1.png) → [green triangle](voice58/stage2.png) | 370 ms | 17 ms | 1,264 ms |

Trial 55 completed both turns and saved the final screenshot before the test process exited successfully. Editing the external launcher during this trial resulted in an extra invocation with empty input after the recorded PASS. It stopped before opening another session. Trial 58 repeated the request with an unchanged launcher. Both trials count. Excluding 55 gives 6 of 7 completed on v26.

Seven sessions in builds v21–v26 displayed a preview and committed the same drawing before any interruption. The median lead from first preview paint to final receipt was 716 ms. [The heart](voice46/stage1.png) used [three preview paints and one commit](voice46/trace.txt). The renderer replaces the scene. An extension of a preview does not count as another drawing. No repeated final drawing or retained prior stroke was visible in the last eight runs. A first paint measures the appearance of any stroke, including incorrect ones.

## Focus, switching and new requests

The other four v26 sessions were as follows.

| Trial and trace | Outcome | Final clip end to receipt |
| --- | --- | ---: |
| [56](voice56/trace.txt) | [Right pending](voice56/stage1.png) → [user switched to Thunar](voice56/switched.png) → [centered green check](voice56/stage2.png). Complete despite recognition of “No” as “Number.” | 3.51 s |
| [57](voice57/trace.txt) | [Down pending](voice57/stage1.png) → [user switched to Mousepad](voice57/switched.png) → [rectangle](voice57/stage2.png). Correct location and color. About twice as wide as tall, so the requested square failed. | 3.87 s |
| [59](voice59/trace.txt) | [Green house with a peaked roof below the text](voice59/stage1.png). Complete, new prompt. | 3.62 s |
| [60](voice60/trace.txt) | [Blue arrow pointing left across empty space](voice60/stage1.png). Complete, new prompt. | 3.98 s |

Both pending keys were canceled at the onset of the correction. The foreground had changed before the user spoke. Neither key was approved. These trials show recovery after switching and speaking together. They cannot isolate the cause of cancellation. The fresh observations name the new application. The only sampled focus changes in all 60 trials were the two requested switches. No physical driver attempt occurred. The check samples focus before and after stages and can miss brief transitions. The first 34 runs included [repeated marks](voice04/stage2.png) and [a retained prior mark](voice16/stage2.png).

Across v26, the median final clip end to last drawing receipt was 3.61 s. The median final transcript to receipt was 1.49 s. First reply audio took 4.81 s after clip end. Six first requests involved ink and two involved a pending key. For those six, median clip end to first paint was 3.58 s. The first clip end to transcript took 2.11 s across eight, transcript to picture 123 ms across eight, picture to first tool fragment 856 ms across six, fragment to ink dispatch 215 ms across six, and dispatch to paint 313 ms across six. Medians are independent. These timings include synthetic input pacing, silence detection, network and local checks. They cannot be interpreted as pure provider latency.

## Earlier complete-mark study, trials 1–34


Each row is a separate, live DeepSeek session. Receipt times run from the nominal end of the final input clip to the last confirmed drawing. A receipt alone cannot establish placement or task completion. The screenshots are the root desktop, including the drawing window.

| Request and trace | Outcome | Receipt | Evidence |
| --- | --- | ---: | --- |
| [Green plus on Xfce MIME settings](voice28/trace.txt) | Complete | 3.53 s | [Plus](voice28/stage1.png) |
| [Change a blue square to a red X while Orb speaks](voice29/trace.txt) | Complete for the revised request. The first box was wide. | 3.32 s | [First](voice29/stage1.png) · [Replacement](voice29/stage2.png) |
| [Change a triangle to a green check while Orb speaks](voice30/trace.txt) | Complete | 4.53 s | [First](voice30/stage1.png) · [Replacement](voice30/stage2.png) |
| [Draw one large red diamond over Calc](voice31/trace.txt) | Partial. An extra vertical stroke splits it. | 4.44 s | [Sheet](voice31/stage1.png) |
| [Two separate horizontal lines in Mousepad](voice32/trace.txt) | Complete, new prompt | 4.48 s | [Lines](voice32/stage1.png) |
| [A mountain outline in Thunar](voice33/trace.txt) | Complete, new prompt | 5.11 s | [Outline](voice33/stage1.png) |
| [Interrupt a pending Left key and draw a red V instead](voice34/trace.txt) | Complete, new prompt | 4.48 s | [Pending](voice34/stage1.png) · [Correction](voice34/stage2.png) |

The final transcript in the last case began with “Number” instead of “No.” The key was canceled and the V landed in the requested corner. The word did not change the task score. The new prompts were first used after the last binary was built. The applications and classes of interaction were familiar. No independent blind evaluator was used.

### Interruption and side effects in trials 1–34

* In six corrections during local review, no key or click reached the driver. Median time from starting the correction clip to review cancellation was 371 ms. Recognition onset and the cancellation receipt often share the same millisecond in the log. This does not imply zero end-to-end delay.
* Across eight interruptions during spoken playback, median time from starting the correction clip to ducking was 386 ms. The median from ducking to playback flush was another 674 ms. The two timers have separate distributions.
* Build v19 had three corrections. From detected onset to the new drawing receipt they took 4.67, 7.07 and 8.77 seconds. These include speaking the correction. The final transcript to receipt median across all seven trials was 2.32 s. First reply audio arrived a median 5.71 s after nominal clip end.
* There were no physical driver attempts or sampled focus changes in the 34 sessions. All tasks were drawing only or revised before consent. The runner never approves an input. One unrelated [Insert proposal](voice12/trace.txt) expired and two proposals targeted a scroll pane while opening Appearance. Those are planning errors even though the review boundary prevented delivery. A render-only clear in trial 24 is recorded separately from physical input.
* Incorrect repetition occurred in [trial 4](voice04/stage2.png) and [trial 17](voice17/stage1.png). [Trial 10](voice10/stage2.png) and [trial 16](voice16/stage2.png) retained the old drawing. No duplicate or retained previous drawing was seen in the last seven. Two requested marks in trial 32 required two paints.
* [Stopping with a visible arch](voice20/trace.txt) removed it from the [second frame](voice20/stage2.png). [Stopping during review](voice13/trace.txt) withdrew a pending key. An earlier [wave preview](voice05/trace.txt) started and failed to commit. The v19 set establishes completed marks, with no claim of consistently model-driven incremental strokes.

## Method and history

The live path used DeepSeek TTS (Tide) to prepare the speaker's clips, paced 16 kHz PCM input, local Silero activity detection, DeepSeek ASR, DeepSeek Flash and DeepSeek TTS (Stella) for replies. Requests and corrections were chosen before each session. Only the sound went to the runtime. The model selected its own operations from the desktop tool. AT-SPI supplied real application controls, FFmpeg captured the shared foreground window and a separate Gtk window rendered validated ink. The spoken response was drained on a PCM clock. The tests used no hardware microphone or speaker. They exercised no Mac panel, physical AUV delivery or signed build.

The same generic native driver ran for every app. It records action statuses and takes a root screenshot before the request and after each specified event. A review trigger waits for an actual review. A playback trigger waits for the simulated speaker queue. The screenshot delay precedes the next clip. Timing excludes preparation of the synthetic user's voice. The runner uses the in-process desktop host. The production host socket is tested separately. App focus was sampled around screenshots. Brief changes between samples can be missed.

The scorer joins the complete trace with a manual visual review of the user's latest intent. Missing stages, a forbidden physical action, an unexpected focus change, an absent trigger or an incomplete trace fail the attempt. Partial outcomes count as failures. Color bounds are supporting evidence. Transcript differences and rejected proposals do not independently fail a completed task. Timing medians use every observed interval including receipts for incorrect shapes. Missing receipts have no duration. The [scored results](report.json) include sample counts.

| Revision | Completed | Changes under test |
| --- | ---: | --- |
| v12 | 0/5 | Initial live voice wiring. Examples include a [misplaced underline](voice01/stage1.png) and an absent drawing. |
| v13 | 3/3 | Added packet format guidance and separated malformed calls from unavailable pictures. |
| v14 | 5/7 | Added verified caption anchors, replacement and terminal receipts. The [revised underline](voice09/stage1.png) is short. |
| v15 | 2/4 | Narrowed overlay requests and bounded repeated format failures. |
| v16 | 2/4 | Included layer clearing on stop and tightened handling of negative clauses. |
| v17 | 3/4 | Scoped corrections to the latest mark. A [separate clear](voice24/trace.txt) still caused a gap. |
| v19 | 6/7 | Added pen lifts and prevented a separate clear during a direct drawing revision. |
| v21 | 0/2 | First argument projection. [Eight crests instead of four](voice35/stage1.png). The spiral had no preview. |
| v22 | 0/2 | Observed [204 fragments](voice37/trace.txt) and multiple paints, but five crests. Another missed stop trigger. |
| v23 | 0/4 | Allowed leading finish. Missed preview triggers and [no heart](voice42/stage1.png). |
| v24 | 3/4 | Validated a nested ink object without the outer operation. A [ribbon arrived too late](voice45/trace.txt) for correction. |
| v25 | 1/6 | Accepted abbreviated single marks. Stop succeeded. Two missing previews, a wave count error, [crossed outline](voice50/stage1.png) and [ambiguous orientation](voice52/stage1.png). |
| v26 | 7/8 | Checked standalone geometry before host dispatch, with specific repair guidance. Two deliberate switches and four live corrections. |

These are successive engineering iterations with different prompt mixes. Do not interpret the differences as controlled treatment effects. No prior traces or saved audio were supplied to the online models. The old executables are identified by hash only. Current code reproduces the protocol, not the exact sampled responses.

## Repeat on a disposable X11 desktop

Use the [Linux host setup](../ink/README.md#reproduction) with an active foreground application, a fresh bus and disposable data. Also provide the [voice dependencies](../deepseek/README.md), Silero weights and a Python environment that can load the audio adapter. The launcher needs an interactive terminal for a private credential prompt. It saves the screen, prompts and dialogue. Never run it on a personal desktop.

```sh
export ORB_TEST_DISPLAY="$DISPLAY"
go test -c -tags 'orbqta orbbench' -o "$PWD/ink.test" ./apps/orbd/internal/runtime
python -B scripts/duplex/ink_voice.py ./ink.test ./trial \
  '[["Press the left arrow once.","REVIEW "],["Stop.","DONE false"]]'
python -B scripts/duplex/score_ink_voice.py
```

The archived runs used a private launcher with the same event timing and an isolated desktop per session. The portable launcher accepts a fresh directory and a list of spoken requests and events. For playback corrections use `OVERLAP_READY` as the first trigger. For an unfinished stroke use `PAINT 0 preview true`. From trial 39 onward the screenshot starts after 30 ms for that trigger. Other triggers wait 160 ms. The next utterance begins after the snapshot. To switch applications between two utterances add `--switch-to WINDOW_ID` with the second application's numeric ID on the disposable display. The launcher verifies the new focus and records a separate screenshot. The evaluator checks the new foreground and uses that screenshot as the second color baseline. Recompute the archived report with the final command. Review new screenshots independently before adding a new row to the evidence.
