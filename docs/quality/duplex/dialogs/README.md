# Saving from a dialog

**Three of five initial tasks reached the requested state.** The two misses recovered after additional speech. One miss was a deliberate takeover. The other was a field selection error. The final mixed-language attempt and the corrected slide both succeeded without extra guidance.

[Scorer](../../../../scripts/duplex/score_dialogs.py) · [Report](report.json) · [Design](../../../decisions/035-front-window-control.md#dialog-focus-and-field-names) · [Previous Writer attempts](../fields/README.md)

## Artifact checks

| Request | First result | Recovery |
| --- | --- | --- |
| Set title to Spring Review and subject to Budget, then save | [Saved both](original.odt) | — |
| Save the added sentence while the operator opens properties during review | [Unchanged file](blocked.odt). No save. Takeover protected | [Saved](resumed.odt) after fresh authorization |
| Convert the pie chart to horizontal bars. Move the legend from the requested bottom to the right during approval and save | [Saved PPTX](confirmed.pptx) with the same data | — |
| Set title to Roadmap and subject to Design in Chinese | [Unchanged file](mixed.odt). Could not match a control | [Saved](helped.odt) after naming the fields in English |
| Repeat the original Chinese request on a fresh copy with native field labels | [Saved](linked.odt) as Road Map and Design | — |

The [first Writer trace](original.txt) starts at the [properties panel](start.png) on a copy of [this document](../fields/writer/before.odt). In the earlier study a shortcut went to a reopened dialog. Here the assistant accepted both fields, returned to the document and used one save shortcut. Reply audio began 973 ms after the step receipt. The assistant left the save unconfirmed. The file established success.

Next the operator typed [an unsaved sentence](unsaved.png) directly and asked for a save. The operator opened the [properties dialog](takeover.png) before granting the pending review. Orb stopped. The archive is byte-identical to the prior save. A new voice request let Orb confirm the dialog and save the added sentence. This covers a change during approval. It leaves physical takeover during OS dispatch untested.

The [mixed-language trace](mixed.txt) and [repeat](linked.txt) start on [separate](chinese.png) [copies](linked.png). In the first, ten fields shared a generic role name. On the repeat, native label relationships allowed the operator to review Title and Subject separately. The title is ordinary prose. Road Map and Roadmap both preserve the intended meaning. The scorer accepts both spellings for this request and normalizes case and whitespace. It still checks the subject, other metadata and original body text. It never scores the words in the transcript or answer.

## Correcting an Impress chart

[Source](../playback/Sales.pptx) · [Starting view](chartstart.png) · [Trace](slide.txt) · [Format prompt](chartend.png) · [Result](stored.png)

Unlike the [previous trial](../deepseek/README.md#chart-correction), the agent handled the save and format confirmation. The first request asked for horizontal bars and a bottom legend. The operator spoke over the pending Chart Type review and requested a right legend and Save. Orb canceled the old proposal **187 ms** after nominal speech onset. The replacement instruction changed the requested legend position while retaining the bar chart. We count one task and charge all reviews to it.

The saved chart contained horizontal bars, a right legend, no overlay and the original values 10, 25, 17 for June, July and August. The assistant turned “Show the legend without overlapping the chart” off and back on unnecessarily. The [sidebar still showed Pie](chartbar.png) after the bars appeared. The independent chart check reads the saved PPTX. The assistant had no access to that check. Its spoken save claim was correct on disk. A closed format prompt alone cannot establish that in general.

## Time and intervention

| Request | Reviews | Review through step, s | Speech end to first reply audio, s |
| --- | ---: | ---: | ---: |
| English metadata | 6 | 40.31 | 57.81 |
| Save interrupted by takeover | 1 | 5.27 | 10.50 |
| Fresh save request | 2 | 14.34 | 21.46 |
| Chart with spoken correction | 13 | 92.92 | 126.05 |
| Chinese metadata | 0 | 0 | 8.54 |
| Naming both fields | 6 | 42.63 | 65.20 |
| Chinese metadata with native labels | 6 | 42.10 | 65.78 |

Time starts at the end of the latest speech clip. In the chart row, review time includes the first instruction as well. Review through step includes operator decision, execution and readback. These logs cannot separate the human decision time. Playback times measure software buffers. Speech onset is 200 ms into the synthetic input stream. All six save shortcut reviews started outside a dialog. The takeover occurred after one such review started.

The tests used LibreOffice 25.2.3.2 in a private Linux X11 and D-Bus session, DeepSeek Flash, DeepSeek ASR and DeepSeek TTS for both synthetic microphone clips and replies. The operator opened fresh documents and the initial Writer panels and reviewed inputs individually. The agent used the generic desktop tool, AT-SPI, current window images and XTest. Scorers ran offline. Successive builds added dialog state, refined the transition messages and resolved native field names on the final repeat. This small set does not establish generalization or a latency improvement.

Recompute with `python -B scripts/duplex/score_dialogs.py docs/quality/duplex/dialogs`. The signed Mac, attached sheets, physical audio and comparison against Skydive still need testing.
