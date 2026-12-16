# Can one plan reduce repeated edits?

Four requests to edit and save an ordinary document reached the intended file state. A fifth request stopped during review, and a sixth left an unsaved draft as requested. **None of four attempts at the moving sphere grid completed and saved it on the first request.** These are supervised development trials across builds. They do not estimate a production success rate.

[Timing and artifact checks](report.json) · [Operator assessments](reviews.json) · [Transfer audit](../transfer/README.md) · [Earlier line edits](../line-edits/README.md) · [Design](../../../decisions/035-front-window-control.md#planning-several-replacements)

## Ordinary documents

Times in seconds run from the end of the request to the first review and to the first reply PCM. The last column removes time waiting for approval from the latter. It still includes model, application, transport and synthesis time.

| Request and trace | Verified result | Reviews | First review | First PCM | Outside reviews |
| --- | --- | ---: | ---: | ---: | ---: |
| [Trip](trip.txt) | [Lunch at 12:15, photo at library stairs](trip.disk) | 3 | 4.46 | 24.40 | 13.39 |
| [Notice](notice.txt) | [Book club at ten, swap in the garden](notice.disk) | 3 | 4.40 | 25.77 | 15.90 |
| [Inventory](stock.txt) | [22 red hats, 19 green scarves, blue gloves reserved](stock.disk) | 4 | 4.54 | 32.11 | 18.75 |
| [Tea](tea.txt) | [Green tea at 26, black tea stock 30, oolong sales paused](tea.disk) | 4 | 4.82 | 31.24 | 16.66 |
| [Train draft](rail.txt) | [Return platform 5, departure at 07:40](rail.json), [disk unchanged](rail.disk) | 2 | 4.63 | 21.97 | 10.53 |

Trip and Notice repeat [earlier requests](../line-edits/README.md). Their prior successful attempts took 17.65 and 18.83 seconds outside review. The changes in this table come from single runs. Differences in speech, operator behavior and service latency preclude a causal estimate. The inventory and tea requests were written after the build was frozen. Both require arithmetic and include distractors with matching values. Compare the [original inventory](Stock.txt) and [tea list](Tea.txt). The [train draft](Trains.txt) used Mousepad, a second application, with the return listed first. The runner exited after generating the answer but before confirming full playback. Only the first audio and document outcome are known.

On the [ticket request](stop.txt), the operator approved one edit, waited for the second review, then said “Stop.” The pending input was canceled **250 ms** after synthetic speech started. The reply began 2.92 seconds after the stop utterance ended. The [editor](stop.json) retained only the first change. The [file](stop.disk) matched the [original](Tickets.txt). There was no later input. The second review counts as a cancellation.

The Notice reply claimed the file was saved based on the change indicator. An independent disk check passed. The claim exceeded Orb's evidence. Coverage for claims after an introductory sentence was subsequently added in [speech tests](../../../../apps/orbd/infrastructure/realtime/cascade/receipts_test.go). The same voice request has yet to be repeated with that guard.

## Four spheres

All four trials started with the same [single moving sphere](base.disk) and the same high-level spoken request. Each used a new conversation. No operator supplied program text or implementation advice. Intermediate drafts in the disposable editor could be incomplete.

| Attempt | Reviews | First PCM, s | Outcome |
| --- | ---: | ---: | --- |
| [Repeated-line reminder](feedback.txt) | 8 | 99.03 | An edit was reversed. Later proposals exceeded the line limit. [Disk unchanged](feedback.disk). |
| [Separate planning tool](group.txt) | 6 | 62.92 | After six replacements the model called the plan as a desktop operation. The host rejected it twice. The [draft](group.json) lost the entry point. |
| [Single interface](grid.txt) | 0 | 7.81 | Two planning attempts led to no input. The trace lacks the rejection reasons. [Unchanged](grid.disk). |
| [Validation feedback](retry.txt) | 3 | 63.40 | A click, a navigation key and one replacement. Multiline proposals failed. [Disk unchanged](retry.disk). |

The first trial needed another spoken request and one approval to save. That reply took 13.40 seconds. The [saved file](saved.disk) matched the [prior buffer](feedback.json). The operator then opened the file in glslViewer 3.5.2. [Frame one](saved1.png) and [frame two](saved2.png) show four spheres in motion with similar palettes. Every quadrant changed and the quadrant samples differed from each other. The shader varies phase and orientation. The measurements cannot establish four distinct designs. Credit the recovery separately. Orb did not launch or inspect the renderer.

![Four spheres with red and blue moving bands after an additional Save request](saved1.png)

## Evidence and limits

The operator agent prepared disposable files and individually accepted the visible input reviews on isolated X11. GNOME Text Editor and Mousepad used generic AT-SPI and XTest. The [native harness](../../../../apps/orbd/internal/runtime/native_bench_test.go) ran the production cascade with paced DeepSeek TTS input, DeepSeek ASR, Flash with foreground previews and DeepSeek TTS output. There were no exercise selectors or expected values in the driver. See [setup](../native/README.md) and [speech configuration](../deepseek/README.md).

The inventory, tea, trip, notice, ticket and single-interface grid trials shared one build. The validation feedback and train trials used the subsequent build. The earlier shader variants used separate builds. Each PLANNER multiline marker counts an inference offering the option. The four save tasks each show two such inferences and no new inference between adjacent replacements. Each replacement still has its own review and verification. The logs exclude raw model plans. A runner PASS records only a clean test exit.

The operator checked changed and untouched facts against the spoken goals. The offline checker binds those assessments to the original and observed documents, checks persistence independently and computes timings. A changed artifact requires a fresh assessment. Recognition and wording do not determine the task score. This sample is neither blind nor paired with Skydive. It lacks physical audio and signed macOS/AUV measurements.

```sh
python -B scripts/duplex/score_plans.py docs/quality/duplex/plans
```
