# Changing a selection during review

**Three of seven Writer attempts produced the requested file.** One failed attempt claimed success. In the last attempt, speech canceled a pending Bold click in 186 ms. The [saved document](state/underline.odt) underlines only “team” and leaves “Friday” unchanged.

[Voice traces](session/) · [Files](state/) · [Results](report.json) · [Offline scorer](../../../../scripts/duplex/score_formatting.py) · [Design](../../../decisions/035-front-window-control.md#reviewing-a-text-selection)

## LibreOffice Writer

An operator agent opened a disposable [one-sentence document](state/original.odt) and reviewed each proposed action in a console. Orb used DeepSeek Flash, DeepSeek ASR, DeepSeek TTS for microphone clips and replies, live window images, the desktop session and the Linux AT-SPI and XTest driver. No selectors, text targets or task sequence were added to the driver.

The goal was to save the original sentence with one word styled. A correction during review replaced the original goal. The offline check reads ODT XML and compares the text and direct formatting on each character. Equivalent adjacent style spans count. This check covers bold, italic and underline on this Latin fixture. It does not render arbitrary documents or resolve inherited styles. Missing files are unresolved. The first two attempts sent only Find or selection and never applied a style or requested Save. Their traces establish failure without separate file copies.

| Attempt | Latest goal | Assessment |
| --- | --- | --- |
| [1](session/writerfirst.txt) | Bold Friday | Failed. Opened Find. Two invalid typing proposals. |
| [2](session/writerselect.txt) | Bold Friday | Failed. [Selected Friday](session/writerselected.png), then proposed clicking the paragraph twice, including after guidance. Both declined. |
| [3](session/writerbold.txt) | Bold Friday | Failed. Orb reported success. [Saved text](state/miss.odt) was plain. |
| [4](session/writertoggle.txt) | Bold Friday | Completed. [File](state/bold.odt) and [screen](session/writerfirstsaved.png) agree. A redundant Save proposal was declined. |
| [5](session/writeritalic.txt) | Italicize draft | Completed. [File](state/italic.odt) and [screen](session/writeritalic.png) agree. |
| [6](session/writerredirect.txt) | Underline team instead | Failed. Canceled Bold in 185 ms and selected team. The driver rejected the split button. [File](state/redirect.odt) stayed plain. |
| [7](session/writerrepeat.txt) | Underline team instead | Completed. Canceled Bold in 186 ms, changed the selection, pressed the primary action and requested Save. [File](state/underline.odt) and [screen](session/writerunderline.png) agree. |

The initial three attempts shared a document. The operator dismissed Find and cleared selection between attempts. Later attempts each used a fresh copy. These are development trials across revisions, including failed attempts and operator guidance. Writer is a transfer test for the [official steering examples](../native/README.md), separate from the browser text editor exercise.

In attempt 3, the accessible toolbar center differed from the rendered button by about one menu row. The session had accepted click delivery as evidence of progress. The Linux bridge now rechecks the accessible toggle and presses its primary action directly. The host checks the state transition and selection before continuing. The last answer reported a change and a Save request. Only the file check established persistence. The [claim review](session/outcomes.json) counted two positive answers, including one false success. It treats feedback about a single step as unclear.

Ten voice requests produced 24 reviews, three refusals and two interruptions. First review took a median 4.10 s and p95 5.03 s from speech end. On the final correction, time to the first reply buffer was 24.63 s including approvals, or 1.11 s after the final input receipt. The clock restarts for each spoken request. Cancellation starts at nominal new speech onset, 200 ms after the clip marker. It measures dismissal of a pending action. Delivered input cannot be recalled.

## Browser regression

The two runs covered the same 39 interrupted MiniWoB++ tasks. Both used live control observations. One also allowed viewport JPEGs. Both used a 500 × 400 CSS viewport at 2× scale, seed 42, four workers per run, automatic local approvals and the 60 s page budget. The runs partially overlapped. The agent received the visible exercise, never the reward. No task-specific action logic was used.

| Measure | [Controls](controls/) | [Controls and images](pixels/) |
| --- | ---: | ---: |
| Terminal full reward | **21/39** | **19/39** |
| Within estimated original budget | 17 | 16 |
| Review requests | 232 | 185 |
| False success / false failure / unclear | 0 / 2 / 36 | 0 / 0 / 32 |
| First input, s | 2.46 / 4.20 (38) | 2.78 / 4.69 (33) |
| Full credit, s | 7.36 / 18.24 (21) | 7.70 / 22.65 (19) |
| Final answer first PCM, s | 9.31 / 27.33 (39) | 9.76 / 35.25 (39) |
| Playback flush from onset, ms | 665 / 677 (39) | 665 / 699 (39) |

Times are median / nearest-rank p95 from speech end unless labeled. Parentheses give measured events. All 78 normalized instructions matched, including 38 misses. A single reviewer with access to reward applied the [claim rubric](../workflows/README.md#outcome-claims) to the emitted replies. Neither group made a positive completion claim. The two false failures remain task successes. The high uncertainty rate limits conclusions about reporting accuracy.

Images were available on 37 tasks. The two login pages contained password fields. The driver withheld those images, masked benchmark diagnostics and excluded finished pages. The 205 successful preview calls took a median 80 ms and p95 238 ms. Three tasks gained credit and five lost it with images (exact paired p = 0.727). One run per condition cannot establish a benefit or a slowdown. Both runs missed text-editor. The browser driver lacks native text range support. The [earlier 25/39 run](../corrections/README.md#browser-regression) used on-demand observation.

**Invalid pilot runs.** Live priming originally exposed the exercise during the scripted greeting. All 78 pilot rows had tool and model times before clock initialization. 35 and 34 also had invalid first-input times. Both entire cohorts were discarded and rerun. The harness now blocks page access and real inference during the greeting. Both offline reporting paths reject invalid task clocks.

## Reproduce

Recompute the archived results without a model or API key.

```sh
python -B scripts/duplex/score_formatting.py docs/quality/duplex/formatting
python -B -m unittest discover -s scripts/duplex -p 'test_*.py'
```

Follow the [isolated desktop instructions](../native/README.md#repeat-on-an-isolated-desktop) with Writer 25.2.3, GTK3 and a fresh copy of the source. Set `ORB_LIVE=1 ORB_BENCH_PIXELS=1 ORB_BENCH_SIGNAL=1 ORB_SPEECH=1 ORB_BENCH_VOICE=deepseek ORB_NATIVE_SPEAKER=en`. Use the prompts in the last trace. Speak the correction while Bold awaits review. Inspect the file independently. Current code includes further selection revalidation and may differ from earlier trials.

For new paid browser runs, [prepare the suite](../README.md#reproduce), use empty output directories and review the replies independently afterward.

```sh
ORB_BROWSER_VIEW=controls ORB_RESULTS="$PWD/.workspace/control-run" bash scripts/duplex/run.sh flows
ORB_BROWSER_VIEW=pixels ORB_RESULTS="$PWD/.workspace/image-run" bash scripts/duplex/run.sh flows
```

These trials do not measure human response times, physical audio, the Mac AX and AUV path, or a running Skydive session. Signed macOS validation, the [remaining official workflows](../native/README.md#cases-from-the-videos) and reliable spoken confirmation remain open.
