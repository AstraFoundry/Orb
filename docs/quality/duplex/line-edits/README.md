# Can Orb edit two places from one request?

Three of six requests on ordinary documents reached the right saved result across experimental builds. The latest English and Chinese repeats and a new capacity calculation succeeded. Editing the running shader remains unreliable. Only one of six attempts at the first change succeeded. Rotation and the grid failed on the follow-up. These are development trials with individual operator approval.

[Artifact and timing checks](report.json) · [Previous coached result](../shader/README.md) · [Generalization audit](../transfer/README.md)

## Documents

| Spoken task | Outcome | Reviews | Seconds to first reply PCM |
| --- | --- | ---: | ---: |
| [Itinerary](schedule.txt) | Lunch changed in the [buffer](schedule.json). The photo location and [file](schedule.disk) were unchanged. | 1 | 15.61 |
| [Notice](notice.txt) | The line reference was rejected twice. [No change](notice.disk). | 0 | 7.24 |
| [Notice repeat](zh.txt) | Two correct proposals. A character went missing in the [editor](zh.json). Readback stopped Save. [Disk unchanged](zh.disk). | 2 | 22.24 |
| [Itinerary repeat](en.txt) | [Saved](en.disk) lunch at 12:15 and moved the group photo to the library stairs. | 3 | 30.00 |
| [Notice with paced input](paced.txt) | [Saved](paced.disk) the book club at ten and the swap in the garden. The other nine o'clock event stayed unchanged. | 3 | 32.53 |
| [New clinics](fresh.txt) | [Saved](fresh.disk) four additional West seats, from 16 to 20, and moved Central to Studio A. South kept its 16 seats. | 3 | 31.38 |

Compare the original [itinerary](Agenda.txt), [notice](Bulletin.txt) and [clinics](Stations.txt) with the saved files. An operator checked each requested change and all unaffected facts, allowing spacing changes. The three successful requests took 17.65, 18.83 and 18.15 seconds outside review. The Chinese reply asserted Save and qualified it later. The marker was visible evidence. Only the evaluator checked the file. This phrasing escaped the speech guard because the assertion came later in the answer.

## Shader

The operator opened the same [gray shader](../shader/start.frag) in the editor. The same high-level speech request asked for dynamic red and blue colors and a save. Each attempt used a fresh conversation. No source-level advice was supplied.

- [Initial run](first.txt) rejected a multiline proposal and a mismatched target label before input. [Line numbers](revised.txt) produced a proposed deletion of the lighting definition. The operator declined it. [Line prefixes](prefix.txt) led to more invalid proposals. Both experimental interfaces were removed.
- [Literal line choices](last.txt) still proposed removing a live definition. The operator declined it. The last two attempts allowed incomplete intermediate drafts in the disposable file. [One attempt](draft.txt) stopped during range selection with no change to the [buffer](draft.json). Subsequent inspection found a caret at 411 instead of the expected 407. Selecting the same range separately succeeded in 12/12 probes [before](selection-before.txt) and 12/12 [after](selection-after.txt) a brief settling check. The cause remains uncertain.
- [Last attempt](settled.txt) needed five reviews, including an extra click and three edits, and 56.78 seconds to reply, 30.34 seconds outside review. The operator opened the [saved source](settled.disk) as Sky.frag in glslViewer 3.5.2 and verified [color](result1.png) and [motion](result2.png).

![Red and blue moving bands rendered from the saved file](result1.png)

The [next two requests](rotate.txt) used the saved result. Multi-axis rotation stopped before input. Four distinct moving spheres took **17 approved replacements** before the 24-call limit. Five proposed replacements exceeded the available line length. The [unsaved editor](layout.json) still referenced two missing variables. The [file](layout.disk) was unchanged. First reply PCM took 224.16 seconds after speech, 118.83 seconds outside review. The last five edits all rewrote the same line. A subsequent planner hint counts consecutive verified revisions on one line. In a [subsequent trial](../plans/README.md), the reminder left an unsaved draft that needed a separate request to save.

## Method

Use [native Linux setup](../native/README.md) with [DeepSeek speech](../deepseek/README.md), Flash, a private Xvfb display and GNOME Text Editor 48.3. Each request ran through paced synthetic speech and the production conversation and desktop session. The Linux bridge uses generic AT-SPI and XTest. An operator agent prepared files, changed windows, reviewed proposals, checked artifacts and ran the renderer after Save. Each document attempt started with the original file. Window layouts and speech duration varied. No signed macOS host, AUV, physical audio, blind holdout or paired Skydive measurements were involved.

For a separate [input check](input.jsonl), type ten short Chinese phrases twice into a disposable focused text area. Alternate the order of default XTest typing and xdotool's 60 ms delay option. Select the previous text before each write and compare the accessible buffer after 140 ms. Default typing delivered nine complete phrases. Paced typing delivered ten, with median dispatch rising from 34 to 129 ms. The sample cannot establish a reliable error rate.

The [offline checker](../../../../scripts/duplex/score_lines.py) distinguishes disk changes from pending edits and measures timing independently. A changed file alone cannot establish success. A runner PASS only marks a clean exit. Rerun from the project root.

```sh
python -B scripts/duplex/score_lines.py docs/quality/duplex/line-edits
```
