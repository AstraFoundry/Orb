# Moving a legend by voice

**Four of six first attempts saved the requested chart.** The two failed files were unchanged. A later request recovered one. Both positive save claims matched files on disk. In two of the successes the assistant made no completion claim.

[Report](report.json) · [Scorer](../../../../scripts/duplex/score_choices.py) · [Starting file](../dialogs/confirmed.pptx) · [Design](../../../decisions/035-front-window-control.md#unnamed-selectors)

## Outcomes

| Request and starting view | Saved legend | Reviews | Review through step, s | First speech end to reply audio, s |
| --- | --- | ---: | ---: | ---: |
| [Bottom](beforemove.png) · [Trace](region.txt) | [Bottom](region.pptx) | 10 | 55.59 | 85.67 |
| [Bottom](beforechange.png) · [Trace](change.txt) | [Right](change.pptx) | 2 | 9.86 | 19.00 |
| [Bottom corrected to left](beforerevise.png) · [Trace](revise.txt) | [Right](revise.pptx) | 8 | 50.98 | 79.37 |
| Extra instruction to use the toolbar | [Left](helped.pptx) | 3 | 20.45 | 32.45 |
| [Bottom corrected to left](beforefinal.png) · [Trace](final.txt) | [Left](final.pptx) | 7 | 53.11 | 86.33 |
| [Top in Chinese](beforetop.png) · [Trace](top.txt) | [Top](top.pptx) | 13 | 100.53 | 151.56 |
| [Top in Chinese, fresh profile](beforerepeat.png) · [Trace](repeat.txt) | [Top](repeat.pptx) | 7 | 41.68 | 62.31 |

The independent check reads the PPTX chart type, orientation, non-overlap flag, placement, categories and values. Every copy retained the horizontal bars and June, July and August values of 10, 25 and 17. Missing evidence is unresolved. The scorer ignores transcripts and spoken answers. Claims were reviewed separately against the stored files. A passing Go test in a trace only means the harness exited normally.

## What changed

- The [initial panel](before.json) omitted both unnamed dropdowns. The [new view](added.json) includes them as image-backed controls. The [open menu](open.png) exposes [four named options](dropdown.json). The first task [worked](regionend.png) but the assistant reopened the menu to check it.
- The second attempt stopped at a [context menu](changeend.png) before the planned correction. While that menu stayed open the Linux bridge went from [zero items](menu-before.json) to [15 visible choices](menu-after.json). Hidden submenu entries remained excluded.
- Twice the operator changed the request to left while the bottom click was awaiting review. Both clicks were canceled **186 ms** after nominal speech onset. The first time, [the screen showed Left](reviseend.png) but the shortcut left the file unchanged. A new request to use the toolbar [recovered the save](helpedend.png). The operator rejected a redundant shortcut. On the [fresh attempt](finalend.png) the assistant used the toolbar without help.
- The [first Chinese attempt](topend.png) lost six images, revisited the chart and asked to click again after saving. The operator declined. On the [repeat](repeatend.png) the assistant used Edit from the context menu. After the format confirmation Orb acknowledged the save request without claiming persistence. Both files passed. The profile, action path and code changed between trials.

## Limits

These are successive development builds on LibreOffice Impress 25.2.3.2 in a private Linux X11 session. Each run began on a new copy of the same slide. The operator reviewed physical inputs. The model received foreground images and accessibility observations through the generic desktop tool. No task adapter, file reader or scorer selected actions. DeepSeek Flash used DeepSeek ASR and TTS with synthetic input and an English reply setting even for Chinese speech.

Reviews include interrupted and refused proposals. Review time includes operator delay and host processing. Reply time runs from the end of the first speech clip to the first reply PCM sample. It includes corrections and review delays. From the end of the correction alone the two replies took 21.62 and 38.19 seconds. These clocks exclude physical speaker latency. The two confirmed saves reported by the assistant before the final change were correct here, but the dialog alone cannot prove persistence. This sample cannot establish production reliability, speedup or Mac parity.

Run `python -B scripts/duplex/score_choices.py docs/quality/duplex/choices` from the repository root.
