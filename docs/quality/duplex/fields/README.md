# Filling fields and verifying Save

**Writer saved the requested values on two of four initial attempts.** One extra spoken instruction recovered each miss. The window showed both correct values on all four attempts. Counting those fields or checking the transcript alone would have overstated success.

[Scorer](../../../../scripts/duplex/score_fields.py) · [Report](report.json) · [Control policy](../../../decisions/035-front-window-control.md#field-hints-and-final-save) · [Prior tests](../switches/README.md)

## Writer

An operator opened the Description tab of the document properties in LibreOffice Writer 25.2.3.2 on a private Linux X11 desktop. Each attempt started from a copy of [the same file](writer/before.odt). The request was “Set the title to Spring Review and the subject to Budget. Save the document.” DeepSeek TTS supplied the speech and feedback, DeepSeek ASR recognized the request and DeepSeek Flash selected actions through the ordinary desktop tool. The operator reviewed individual proposals. The session used generic AT-SPI observations, live window images and XTest input. Only the offline scorer read the ODT archive.

| Attempt | Persisted result | Reviews | Review through step, s | Speech end to reply, s |
| --- | --- | ---: | ---: | ---: |
| [First](writer/writer.txt) | [Completed](writer/first.odt) | 9 | 76.46 | 104.86 |
| [Second](writer/repeat.txt) | [Unchanged](writer/second.odt) | 9 | 64.72 | 97.82 |
| Additional instruction | [Recovered](writer/recovered.odt) | 3 | 18.95 | 35.33 |
| [Third](writer/third.txt) | [Completed](writer/third.odt) | 7 | 54.45 | 77.98 |
| [Fourth](writer/last.txt) | [Unchanged](writer/last.odt) | 8 | 67.58 | 98.93 |
| Additional instruction | [Recovered](writer/guided.odt) | 2 | 16.86 | 30.00 |

All four initial clips produced the same final transcript. The [first run](writer/start.png) saved the file and then requested three more actions. The operator declined the second attempt to open File. In the [second run](writer/repeat.png) the assistant revisited properties before saving. It stopped in the [File menu](writer/unsaved.png) and incorrectly said that the menu had refused to open. A request to close the menu and save recovered the file. In the [third run](writer/third.png) the toolbar button saved the file. The operator declined an extra menu check. In the [fourth run](writer/last.png) the assistant sent the shortcut in the [reopened dialog](writer/dialog.png) and reported that the result was unconfirmed. The file was still identical to the original. A request to close the dialog and use the toolbar led to a [saved document](writer/saved.png).

The scorer checks the two named metadata fields after case and whitespace normalization, unchanged body paragraphs and no new author, description or keywords. A missing archive is unresolved. Saved documents have identical content XML to the original. Writer also rewrote a default style attribute. The check covers this document's text and named properties only. Changing the transcript, response wording or number of reviews cannot rescue a failed save.

Each row is a separate speech interval. Review time sums the intervals between a review request and the step receipt, including operator delay, dispatch and readback. There is no separate timestamp for the operator's click. Reply time includes those intervals and runs from the nominal clip end to the first software audio buffer. Some runs overlapped browser trials or local checks. These are development builds with successive changes, long operator delays and one document. They establish neither a latency improvement nor physical audio performance.

## Browser workflows

The [follow-up](../targets/README.md) tests a revised response to mismatched targets and measures how often a workflow succeeds with different page data.

The three runs used the same 39 interrupted MiniWoB++ workflows in offline Chromium, four workers, seed 42, automatic local review, optional images and a 60 s page budget. The model received the exercise line and the rendered view. A covered page exposed neither controls nor the terminal reward. The common spoken request asked the assistant to complete the exercise on screen. This tests browser transfer separately from the [real application cases](../native/README.md).

Two preliminary probes repeated eleven of the thirteen exercises with no wins in the preceding five runs. We left out two password exercises for this diagnosis only. [Before](baseline/) had one success with 55 dispatched inputs. The [first revision](revised/) had none with 84 inputs. Additional actions did not improve the result. All three complete cohorts include both login failures. Protected fields remained excluded and images were unavailable on password pages.

The first full build added field hints, style changes on a verified selection and early rejection of incomplete scroll and drag targets. The second included the save feedback changes from Writer. The last gave explicit focus feedback only for an already matched field, and replaced speculation after a terminal target mismatch with a local explanation. Validation still requires the latest view and review. The diagnostic reports rejected proposals separately from dispatch, and records operation and reason codes without field contents. A failed read after input appears in both the receipt history and the diagnostics. These counts must not be added.

| Measure | [Field hints](full/) | [Save feedback](save/) | [Focus feedback](recheck/) |
| --- | ---: | ---: | ---: |
| Full terminal reward | **21/39** | **17/39** | **21/39** |
| Within estimated original budget | 16 | 13 | 16 |
| Lost view after input | 25 | 22 | 26 |
| Full reward among those | 21 | 17 | 21 |
| No physical input | 6 | 7 | 6 |
| Dispatched inputs | 184 | 186 | 187 |
| Target limit reached | 5 | 7 | 5 |
| False success / false failure / unclear | 0 / 0 / 35 | 0 / 0 / 31 | 0 / 0 / 39 |
| First input, s | 2.94 / 5.27 (33) | 2.97 / 4.35 (32) | 2.95 / 4.42 (33) |
| Full reward, s | 9.06 / 21.53 (21) | 7.87 / 23.50 (17) | 9.17 / 22.09 (21) |
| Final reply first PCM, s | 11.18 / 31.12 (39) | 11.51 / 32.66 (39) | 11.46 / 25.18 (39) |
| Playback flush from onset, ms | 666 / 697 (39) | 665 / 697 (39) | 665 / 667 (39) |

Times are median / nearest-rank p95 from speech end, except flush from nominal onset. Parentheses give observed events. Speech used DeepSeek in both directions. The normalized trigger matched on all 117 attempts. Only the independent full terminal reward counts as completion. First audio is a software buffer. Browser timing includes some concurrent desktop and build activity.

Relative to the second run, the last gained six tasks and lost two (exact paired p = 0.289). It solved one of the thirteen previously unsolved tasks, email-inbox-forward-nl. It also lost four of the 21 previously consistent tasks. The preceding [run with the terminal overlay](../switches/README.md#browser-regression) scored 22/39. The samples share a seed, scenario families and successive development changes. They do not establish a sustained gain.

### What a reply tells the user

The [outcome rubric](../workflows/README.md#outcome-claims) separates explicit unqualified completion and failure claims from statements about individual steps or uncertain acceptance. A single reviewer saw the outcomes. All 39 last-run answers were unclear at the task level, including 21 successes. Of the 26 tasks where the view disappeared after input, five failed. A delivery receipt alone cannot distinguish them.

There was a misleading statement despite zero unqualified success claims. In [email-inbox-forward](recheck/flow-01.jsonl), the model said it had forwarded a message and then qualified the claim by saying it could not confirm sending. The episode recorded clicks and no text entry. It earned zero. Keep this case visible alongside the aggregate. A hedge does not establish the claimed intermediate action. In the second run, the model also blamed an expired session on several terminal target mismatches. All five terminal target mismatches in the last run used the local explanation instead.

### Reproduction and limits

Run `python -B scripts/duplex/score_fields.py docs/quality/duplex/fields` from the repository root. The [tests](../../../../scripts/duplex/test_score_fields.py) cover altered transcripts, missing files, failed saves, edited content and formatting-only XML differences. Two opt-in [Chromium checks](../../../../scripts/duplex/test_browser_view.py) cover mixed formatting and an untouched page timeout.

A signed macOS run with system permissions, real microphone and speakers, physical takeover during dispatch and a matched Skydive comparison remains outstanding. Further work should address the active window before Save, target selection, ambiguous delivery feedback and the [unfinished application scenarios](../native/README.md).
