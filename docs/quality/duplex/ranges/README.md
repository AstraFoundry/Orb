# Shorter edits in a real text editor

**All four new attempts achieved the requested state.** Two interrupted edits restored the original file and editor contents. Two saves changed only the intended quantity despite a duplicate value. Four attempts across builds cannot establish a general success rate.

[Results](report.json) · [Scorer](../../../../scripts/duplex/score_ranges.py) · [Control policy](../../../decisions/035-front-window-control.md#limiting-replacement-text) · [Earlier failure and repair](../restore/README.md)

## Undo during Save review

The request changed cocoa from 45 g to 50 g. During Save review a spoken correction asked to undo the change and leave the file unsaved. All runs restored the full document. The comparison row is the last attempt from the previous study.

| Trial | Review requests | Undo approvals | Stop, ms | First request, s | Correction, s | Outside review, s |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| [Previous](../restore/repeat.txt) | 7 | 4 | 186 | 54.76 | 23.12 | 29.45 |
| [Short range](direct.txt) | 5 | 2 | 185 | 51.97 | 17.95 | 27.22 |
| [Revised instructions](guided.txt) | 4 | 2 | 217 | 37.04 | 16.10 | 19.85 |

Both new runs dispatched two replacement bytes for two original bytes. Review still showed the full changed line. The [first](directpending.json) and [second](guidedpending.json) edits were visible only in the editor. One Undo removed the new digits. The next restored the original digits. The [first](directrestored.json) and [second](guidedrestored.json) final editor values matched their starting states, including the surrounding lines. Their [files](directrestored.txt) [remained unchanged](guidedrestored.txt).

In the first repeat the planner selected text and tried to type into a populated editor. The host refused that request. The second repeat went straight to a reviewed replacement. The trace records the range reaching the driver. It cannot distinguish a short proposal from a longer proposal narrowed locally. The [host tests](../../../../apps/desktop/infrastructure/computer/replacement_test.go) check the latter explicitly.

## Repeated values and tabs

Sugar and cocoa both started at 45 g. The user asked to change only cocoa to 50 g and save. Both [saved files](duplicatesaved.txt) [matched](secondsaved.txt). Both replacements covered four bytes, keeping enough context to identify a unique range.

On the [first run](duplicate.txt), the editor showed the file name twice, once on the title bar and once inside a tab. The request also contained a prohibition on changing sugar. Orb applied the change, sent Save and proposed opening the main menu. The operator declined. Orb reported the refusal. Three decisions contributed to a 35.09 s wait for the first reply audio.

The [repeat](second.txt) used a fresh copy in a third tab. The [pending view](secondpending.json) showed the change marker beside the title. After Save the [marker cleared](secondsaved.json) and the edited text remained. The reply reported this transition. Two decisions took 8.18 s of the 18.59 s wait. No further action was requested.

## Scope

GNOME Text Editor 48.3 ran on isolated Linux X11. Orb used the same desktop session with generic AT-SPI and XTest input, DeepSeek ASR, Flash and TTS in both directions. An operator agent approved or declined each proposed input. Review counts include the interrupted Save. Stop times start at nominal corrective speech onset. Reply times start at the indicated speech end and finish at first reply PCM. Outside review starts at the first speech end and removes waits for decisions and cancellation. Physical audio, Mac accessibility, AUV dispatch and a matched Skydive run remain open.

```sh
python -B scripts/duplex/score_ranges.py docs/quality/duplex/ranges
```
