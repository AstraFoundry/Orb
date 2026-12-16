# Editor feedback during Save and Undo

**One save and three of four interrupted edits achieved the requested result.** The first Undo succeeded despite an uncertain reply. The third Undo left a line blank despite an unchanged disk file. These trials span successive revisions. Only the last one used the new continuation logic.

[Follow-up with shorter edits](../ranges/README.md) · [Report](report.json) · [Scorer](../../../../scripts/duplex/score_restore.py) · [Design](../../../decisions/035-front-window-control.md#verifying-local-editor-transitions) · [Earlier corrections](../corrections/README.md)

## Saved quantities

In GNOME Text Editor 48.3 a [spoken request](edit.txt) changed flour to 125 g and sugar to 80 g. Before Save, the [editor](edited.json) had both amounts and a dot beside the document name. The [file](edited.txt) was still the original. After Save, the [editor](saved.json) retained the text and the dot disappeared. Orb reported that the change indicator cleared. The [file](saved.txt) independently confirmed both edits with the rest intact. Three operator approvals contributed to a 35.55 s wait from speech end to first reply audio. The last receipt to first audio took 1.43 s.

## Spoken reversal

Each attempt requested 50 g of cocoa. During the Save review, speech asked to undo that change and leave the file unsaved. The desired result was the prior editor text and file with 45 g. Partial success receives zero points. A review is a decision request, including a canceled one. Times include operator waits. The last two runs started with an additional selection and a refused attempt to type into a nonempty editor. A separate replacement then succeeded.

| Trial | Result | Reviews / Undo reviews | Cancel, ms | Speech end to audio, s | Last step to audio, s |
| --- | --- | ---: | ---: | ---: | ---: |
| [First](undo.txt) | [Restored](restored.json) | 6 / 4 | 186 | 31.28 | 1.31 |
| [Allow selection of restored text](again.txt) | [Restored](againrestored.json) | 6 / 4 | 153 | 39.35 | 4.43 |
| [Short acknowledgment](final.txt) | [Line blank](finalrestored.json) | 6 / 3 | 187 | 23.88 | 2.99 |
| [Continue with separate reviews](repeat.txt) | [Restored](repeatrestored.json) | 7 / 4 | 186 | 23.12 | 1.41 |

The editor selected the restored span on the first trial. Orb stopped and asked for verification. On the second trial it confirmed the original text but also said the file had not been saved. The disk was unchanged, though the host had no direct evidence about writes. On the third trial it stopped too early and asked whether to continue. The operator restored the missing line outside the session and cleared selection before the [next start](retrybase.json). This repair earns no credit.

On the last run the [pending edit](repeatpending.json) was visible only in the editor. The first three Undos removed fragments of the inserted text. From each partial receipt to the following review took 265, 263 and 277 ms. The fourth Undo restored the original text. Orb said only that the text was back. The [final disk file](repeatrestored.txt) matched the [starting file](retrybase.txt).

## Measurement boundary

The isolated Linux desktop used the ordinary Orb computer session, live AT-SPI, XTest, preview images and manual approval of each input by an operator agent. DeepSeek TTS supplied Mandarin speech in both directions, ASR transcribed it and Flash planned actions. The application driver had no special recipe or editor actions. The independent scorer checks the full text, pending and final disk copies. Cancellation starts 200 ms after the corrective clip marker. Audio latency starts at the end of that clip and ends at the first software buffer. No physical audio or signed macOS observation was measured.

The [browser trials](../targets/README.md) lost access to the window after input in 61 of 78 attempts on the reminder build. Of 77 ambiguous replies, those 61 cover both successes and failures. The editor offers independent visible evidence. No terminal reward or hidden browser feedback was added to the agent.

```sh
python -B scripts/duplex/score_restore.py docs/quality/duplex/restore
```
