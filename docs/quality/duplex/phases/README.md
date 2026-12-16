# Where the time went

All six saved files met the last spoken request. These were repeats of three tasks on successive builds. The two replies claiming a completed save matched the files. The other four acknowledged a save request. The operator reviewed every proposed input.

[Timing and results](report.json) · [Scorer](../../../../scripts/duplex/score_phases.py) · [Earlier slides](../choices/README.md) · [Earlier recipe edits](../corrections/README.md)

## Timings in seconds

| Task and voice trace | Reviews | Wait for operator | Wait until canceled | Outside review | First reply audio |
| --- | ---: | ---: | ---: | ---: | ---: |
| [Move legend to top](baseline.txt) | 6 | 25.07 | 0 | 24.85 | 49.93 |
| [Remove duplicate click delay](revised.txt) | 8 | 37.68 | 0 | 33.52 | 71.21 |
| [Align the control positions](aligned.txt) | 5 | 25.06 | 0 | 20.61 | 45.67 |
| [Change chart type and redirect](redirect.txt) | 8 | 36.37 | 6.23 | 41.85 | 84.44 |
| [Edit two amounts and redirect](recipe.txt) | 5 | 26.83 | 11.22 | 32.55 | 70.60 |
| [Repeat after shortening the final reply](retake.txt) | 5 | 17.06 | 5.11 | 27.30 | 49.47 |

First reply audio runs from the end of the **initial** clip to the first reply PCM sample. The time outside review includes later speech, perception, inference, validation, input, readback and synthesis. It cannot predict performance with automatic approvals. The test operator was an agent issuing individual decisions through the terminal. Waiting time includes scheduling and operator work. The audio clock excludes physical speaker latency.

## Impress

Each of the first three attempts opened a [fresh copy](baselinestart.png) of the [same chart](../dialogs/confirmed.pptx). The [baseline](baseline.pptx) needed two double-clicks to enter editing. Removing a fixed 300 ms Linux delay shortened single-click dispatch from 407–411 ms to 107–140 ms in the [second run](revised.pptx). That task took longer overall because the model took a different path through the context and File menus. The [third attempt](aligned.pptx) entered the chart in one double-click. Comparing just these three runs cannot isolate the effect of each change.

A separate unscored inspection found conflicting [screen and window coordinates](bounds.txt) before the first pointer motion. Only 57 controls matched by role, label and bounds [before](probe0.json) and [after](probe1.json) that motion. After checking full-size panes against the parent bounds, [a fresh window](aligned0.json) matched 133 of 134. The document title differed. The trial driver has no application, label or task checks for this adjustment.

The longer task began with a [pie chart](redirectstart.png). Orb changed it to bars, dropped a proposal after a layout change and read the panel again. During approval of Bottom the operator changed the request to Right. The pending click was canceled in **188 ms**. The [saved slide](redirect.pptx) contains horizontal bars and a right legend. All four files retained June, July and August with values 10, 25 and 17 and no legend overlay.

## GNOME Text Editor

The [starting recipe](../corrections/state/initial.txt) specified 100 g flour and 150 g sugar. Each spoken request asked for 125 g flour and 90 g sugar. During [Save review](pending.png) the operator changed sugar to 80 g. Both old shortcuts were canceled before dispatch, in **154 and 187 ms** after nominal speech onset. File copies [before](recipe-pending.txt) and [after](recipe-interrupted.txt) the interruption and on the [second](retake-pending.txt) [attempt](retake-interrupted.txt) still matched the original bytes.

Both [first](recipe-saved.txt) and [second](retake-saved.txt) files contained 125 g flour and 80 g sugar. The other ingredients and amounts stayed intact. The original speech used Chinese numbers. The recognizer returned digits and abbreviated units. The scorer accepts equivalent quantities and units and checks the stored ingredients independently of the transcript.

On the repeat, the short local acknowledgment recognized a final Save clause separated by a comma. It covered the verified edit and the dispatched save request. Time from the last host receipt to first PCM fell from 5.54 to 1.37 seconds. Most of the end-to-end difference came from shorter waits for operator input and interruption.

## Reproduce

Use the [isolated Linux procedure](../native/README.md#repeat-on-an-isolated-desktop) with live foreground images, DeepSeek Flash, DeepSeek ASR and DeepSeek TTS. Select Chinese voice replies with `ORB_NATIVE_SPEAKER=zh`. Use monotonic milliseconds on stdout and timestamp the voice requests, excluding the key. Review actions individually. Capture the original and resulting files outside the desktop agent. The [Linux harness](../../../../apps/orbd/internal/runtime/native_bench_test.go) records review decisions and driver entry and exit separately. A trace with missing phase markers cannot supply timings.

Run `python -B scripts/duplex/score_phases.py docs/quality/duplex/phases` from the repository root. These runs used XTest in real applications with synthetic microphone clips. Mac Accessibility, AUV dispatch and acoustic latency still require a signed Mac run.
