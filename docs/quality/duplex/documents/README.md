# Reading and editing documents by voice

**Orb answered three of four schedule requests and saved one of two Writer documents correctly.** The latest interrupted browser run earned **23/39** full rewards. Of the same 39 tasks, 21 succeeded in all three builds and 14 never succeeded. These are development trials with synthetic speech on Linux.

[Offline scorer](../../../../scripts/duplex/score_documents.py) · [Results](report.json) · [Voice traces and files](session/) · [Design](../../../decisions/035-front-window-control.md#reading-long-documents) · [Official scenarios and gaps](../native/README.md)

## What counts

Grade the latest requested outcome. Use the saved file, a visible destination with the requested facts, or the environment's terminal reward. A correct shorter answer counts. An unwanted action during a correction fails the request even if a later action restores the screen. Keep missing evidence unresolved, include every attempt and report incorrect success claims separately. Recognition, approval count and timing are diagnostics.

The [readback review](session/answers.json) records the meaning of the emitted reply. The scorer compares these facts against the original schedule. The final two questions supplied the time, so only the activity and room were required in the answer. A null review means no answer was given. A different reply in a replacement trace requires a fresh review. This prevents reusing an old label. A single reviewer saw the source and the outcomes. The assessment covers emitted content and software audio buffers. It cannot establish what a listener heard.

## GNOME Text Editor 48.3

The [source](session/original.txt) has 144 appointments over nine days. Orb received a bounded control list and the current window picture. The operator opened the file, reviewed inputs in a console, returned to the top between attempts 1 and 2, and captured evidence independently. Each attempt used a new session. Attempts 2–4 followed one another in the same editor.

| Request | Outcome | Reviews | First review | Reply audio |
| --- | --- | ---: | ---: | ---: |
| [1. Read the final appointment](session/schedule.txt) | Failed. Reached the [bottom](session/schedule-end.png), repeated a scroll and stopped without answering after a declined Down key. | 9 | 4.12 s | 94.25 s |
| [2. Same request](session/jump.txt) | Completed. One jump revealed the [last line](session/jump-end.png). The answer gave 16:30, Editing workshop, Aspen room. | 1 | 4.58 s | 13.59 s |
| [3. Stay here and read the first activity on day nine](session/redirect.txt) | Completed. Canceled a pending upward scroll 188 ms after speech onset. No input delivered. Caption review in Aspen room was correct. | 1 | 4.12 s | 4.77 s |
| [4. Return to the top and read day one at 09:30](session/start.txt) | Completed. A Chinese request led to a [jump to the start](session/jump-start.png) and a correct answer about Studio tour in Linden room. | 1 | 4.21 s | 14.35 s |

Times start at the end of the generated request and include operator delay. Attempt 3 measures review from the original request and reply from the correction. Cancellation measures dismissal of a pending action from nominal speech onset, 200 ms after the clip marker.

The first run showed 87.8% at the bottom. GTK's [upper limit](https://docs.gtk.org/gtk4/property.Adjustment.upper.html) includes the page size. In this window the reported upper bound was 3799, the visible pane was 463 pixels and the last offset was 3336. The Linux bridge now reports the raw values. The editor can reveal the final line before scrolling to its maximum. Attempt 2 reached offset 2988. The [before](session/result2.json) and [after](session/result3.json) observations of the correction are identical. The [last observation](session/result4.json) returns to the [initial position](session/home2.json) within one pixel. Disk copies [after the correction](session/end.txt) and [after returning](session/after-start.txt) match the source byte for byte. These shared checkpoints cannot exclude a temporary file change.

## LibreOffice Writer 25.2.3

Each attempt used a fresh copy of the [plain source](../formatting/state/original.odt) under GTK3. The requested outcome was a saved document with only Friday bold. The [file check](../formatting/README.md#libreoffice-writer) compares text and styling character by character.

- [First attempt](session/writer.txt) failed. The [selection](session/selected.json) changed weight from 400 to 600. [After the click](session/toggled.json) the paragraph and Bold switch both reported focus. Orb rejected the readback, stopped after two reviews and left the [file](session/unsaved.odt) plain.
- [Retry](session/retry.txt) completed after a change to focus verification. The [selection](session/selection.json), [switch](session/switch.json), [screen](session/stylesaved.png) and [saved file](session/saved.odt) agree. Three reviews took the request to Save. Reply audio started after 37.41 s including reviews, 1.31 s after the last receipt. The response reported the Save request without claiming persistence.

## Browser regression

Each run used the same 39 interrupted MiniWoB++ workflows, seed 42, four workers, a 500 × 400 CSS viewport at 2× scale, a 60 s episode limit and automatic approvals. The agent saw current controls and optional filtered JPEGs. The harness withheld rewards and excluded password pages from image sharing. All runs used DeepSeek Flash, DeepSeek ASR and DeepSeek TTS for both input and replies. The Linux desktop used AT-SPI and XTest. Chromium used a generic projection of rendered controls and mouse and keyboard actions. No task-specific policy, selectors or solution sequence were provided to Orb.

| Measure | [Scroll and range selection](travel/) | [Document keys](jump/) | [Selection style](style/) |
| --- | ---: | ---: | ---: |
| Terminal full reward | **22/39** | **24/39** | **23/39** |
| Within estimated original budget | 17 | 17 | 17 |
| Reviews | 205 | 227 | 212 |
| False success / false failure / unclear | 0 / 0 / 36 | 1 / 0 / 34 | 0 / 0 / 36 |
| First input, s | 2.73 / 4.56 (35) | 2.72 / 4.46 (36) | 2.86 / 5.27 (36) |
| Full credit, s | 7.86 / 20.32 (22) | 7.76 / 20.74 (24) | 8.23 / 20.76 (23) |
| Final answer first PCM, s | 11.45 / 29.76 (39) | 11.01 / 26.63 (39) | 10.89 / 30.37 (39) |
| Playback flush from onset, ms | 665 / 667 (39) | 665 / 667 (39) | 665 / 699 (39) |

Times are median / nearest-rank p95 from speech end unless labeled. Parentheses give sample sizes. The [previous image run](../formatting/README.md#browser-regression) earned 19/39. Successive paired p-values were 0.375, 0.5 and 1.0. These builds differ and some trials overlapped other work. The data cannot isolate a change in accuracy or latency. All 117 normalized instructions matched, including 48 misses.

All three builds passed sign-agreement and missed text-editor. Four workflows had mixed results. The [second run](jump/flow-03.jsonl) claimed to have clicked Embed Tweet for the matching account. The reward was −1. The [claim review](../workflows/README.md#outcome-claims) counts this as a false success. In the last run there were no affirmative outcome claims. All 23 successes counted despite uncertain responses.

[Diagnostic probes](probes/) repeated three exercises at seeds 9 and 42 before style reporting, with a numeric style and with a descriptive style plus guidance against a second press. A temporary observer recorded rejection categories after tool calls. It left the responses unchanged. The three sets earned 0/6, 2/6 and 2/6. All four successes were social-media. Keep these probes separate from the full cohorts.

After the full runs, the browser driver began retaining the active element across a selection so that matching text in another field cannot verify it. An offline check in the rendered editor at seeds 9 and 42 rejected stale content and selected a unique word without changing the text. It did not exercise a focus race or complete the task. The full cohorts predate this check.

## Reproduce

```sh
python -B scripts/duplex/score_documents.py docs/quality/duplex/documents
python -B -m unittest discover -s scripts/duplex -p 'test_*.py'
```

For new runs follow the [isolated desktop setup](../native/README.md#repeat-on-an-isolated-desktop) and [live speech settings](../formatting/README.md#reproduce). Use disposable copies, enable the window image, and read the prompts in the traces. Speak the correction during review. Keep the answer reviews and file checks outside the runtime. After [browser preparation](../README.md#reproduce), use an empty output directory for each paid run.

```sh
ORB_BROWSER_VIEW=pixels ORB_LANES=4 ORB_RESULTS="$PWD/.workspace/document-run" bash scripts/duplex/run.sh flows
```

These are transfer tests for navigation and intervention. The [AUV dry run](session/auv-dry.txt) validated 12 CLI requests on Linux. Signed macOS execution, the accessibility bridge, hardware audio overlap, echo cancellation and physical takeover during dispatch remain open. The results cannot establish parity with Skydive.
