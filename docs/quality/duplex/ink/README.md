# Freehand and foreground pictures on X11

[Scored runs](report.json) · [Design](../../../decisions/036-window-ink.md) · [Native test](../../../../apps/orbd/internal/runtime/ink_bench_test.go) · [Scorer](../../../../scripts/duplex/score_ink.py)

## Latest direct regression

All six completed the same interaction. In the first three, withdrawing an interrupted preview could wait behind the background accessibility walk. The next three shared a read lock between sampling and discard. One-shot picture delivery, drawing and physical dispatch remain exclusive. The table measures only callback to host receipt and the local move and recovery sequence. The first 34 [online voice trials](../ink-voice/README.md) preceded this locking change. Subsequent online trials include it.

| App | Discard before (ms) | Discard after (ms) | Move to rejection after (ms) | Observation to paint after (ms) |
| --- | ---: | ---: | ---: | ---: |
| Calc | [258](recheck1/trial.txt) | [7](cleanup1/trial.txt) | 301 | 1514 |
| Mousepad | [102](recheck2/trial.txt) | [4](cleanup2/trial.txt) | 63 | 495 |
| Thunar | [52](recheck3/trial.txt) | [6](cleanup3/trial.txt) | 100 | 559 |

The shared-lock run rejected the three late completions, preserved the previous layer, kept focus and passed the pointer test. One trial per application cannot establish a tail latency bound. The [tests](../../../../apps/desktop/infrastructure/computer/ink_test.go) also hold a read lock while withdrawing a preview. An additional [scene regression](../../../../packages/core/ink/scene_test.go) covers a delayed replacement packet after these runs.

The full direct archive contains 61 started probes with 42 completions across revisions, including the 51 early attempts, the four scheduling trials and the six above. Keep these local results separate from spoken task outcomes.

## Foreground scheduling on Calc

The voice results are reported [separately](../ink-voice/README.md). These four additional direct probes used a new private desktop each time. The baseline and foreground-priority versions ran in ABBA order. During ink and preview reads the revised sampler yields to the foreground. During local review it keeps taking pictures. Both versions validate the window, controls and current picture before committing the path.

| Log | Median packet (ms) | Move to rejection (ms) | Observation to paint (ms) |
| --- | ---: | ---: | ---: |
| [Baseline 1](baseline1/trial.txt) | 962 | 350 | 2047 |
| [Priority 1](priority1/trial.txt) | 711 | 730 | 1824 |
| [Priority 2](priority2/trial.txt) | 806 | 359 | 2084 |
| [Baseline 2](baseline2/trial.txt) | 1015 | 408 | 2629 |

All four completed. Median recovery went from 2,338 to 1,954 ms. The median of the per-window packet medians went from 988.5 to 758.5 ms. Rejection was slower in one priority run. This sample cannot establish a stable speedup. Five planned follow-up launches failed before X11 startup when a temporary Python launcher shadowed a standard library module. They produced no application observations or timings. The launcher was renamed.

## Interruption callback

All six applications passed a second run with a further interruption check. After recovery, the host drew a blue preview and received a discard request. It restored the previous mark in all six cases and rejected all six late completions. Median time from the tool callback to the host discard receipt was **6 ms**. This excludes the voice decision, socket transport and display refresh. The median time from moving the window to rejection was **68.5 ms**. Recovery took **617 ms** at the median and **2,203 ms** in Calc.

| Application and log | Packet median (ms) | Move to rejection (ms) | New observation to paint receipt (ms) | Discard (ms) |
| --- | ---: | ---: | ---: | ---: |
| [Mousepad](interrupt1/trial.txt) | 256 | 52 | 633 | 7 |
| [Xfce Settings](interrupt2/trial.txt) | 237 | 77 | 423 | 5 |
| [Thunar](interrupt3/trial.txt) | 290 | 86 | 868 | 21 |
| [LibreOffice Calc](interrupt4/trial.txt) | 956 | 317 | 2203 | 8 |
| [Xfce Appearance](interrupt5/trial.txt) | 219 | 54 | 415 | 4 |
| [Xfce MIME settings](interrupt6/trial.txt) | 257 | 60 | 601 | 4 |

[Before interrupt](interrupt2/unfinished.png) · [After discard and late packet](interrupt2/discarded.png) · [Reference before preview](interrupt2/recovered.png)

A separate [transport regression](../../../../apps/desktop/infrastructure/orbclient/ink_test.go) uses a loopback WebSocket with a pending review and two blocked reads. It checks that cleanup completes and the original review can still receive its grant. Its runtime is excluded from the table.

## Previous Linux run

All six windows completed the same tool sequence. Each window kept focus and received the pointer through the stroke. There were no duplicate paints, accepted late drawings or new red pixels detected in the sampled feeds. No physical input was requested from the agent. These six runs cover the local drawing and observation path only.

| Application and log | Packet median (ms) | Move to rejection (ms) | New observation to paint receipt (ms) |
| --- | ---: | ---: | ---: |
| [Xfce Settings](timing1/trial.txt) | 256 | 49 | 498 |
| [LibreOffice Calc](timing2/trial.txt) | 890 | 321 | 1965 |
| [Thunar](timing3/trial.txt) | 374.5 | 116 | 727 |
| [Mousepad](timing4/trial.txt) | 233 | 62 | 512 |
| [Xfce Appearance](timing5/trial.txt) | 260.5 | 58 | 572 |
| [Xfce MIME settings](timing6/trial.txt) | 263.5 | 70 | 747 |

The median across windows was 66 ms from initiating the move to rejection and 649.5 ms for recovery. The first interval includes xdotool and the geometry read. Calc took nearly two seconds to recover. The last two windows had no prior runs in these sets. One sequence per window gives no measure of reliability on new user requests.

[Visible label](timing1/label.png) · [Shared JPEG](timing1/live.jpg) · [After moving](timing1/moved.png) · [Corrected mark](timing1/recovered.png)

## Scope

These are tool-level trials on real application windows. The caller supplies drawing packets directly. No model, ASR, TTS, microphone, simulator widgets or app-specific tool is used. The trials measure the Linux host path through the normal daemon tool, desktop session, AT-SPI, window JPEG capture, and a separate Gtk drawing window with an empty input region. They cannot establish spontaneous model grounding, voice timing, Mac behavior or Skydive parity. Linux uses a solid marker color for pixel inspection.

The same test draws a red path, extends it, pauses, resumes, commits, retransmits the final packet, adds and erases a label, then cancels a second path. It moves the pointer through the first path and checks the real client directly under it. The final steps move the window, submit a late packet, then use a new observation for a different mark. A local timing starts before each tool call and ends at its receipt. The recovery interval runs from requesting another observation through the corrected paint receipt. Neither timing measures display scanout or a speech event.

The score checks the finished result on the desktop, a growing path, stable red pixels across a duplicate, removal of preview and label pixels, and the disappearance of old colors after motion. It also checks the X11 pointer target, the test's focus and receipt assertions, and the absence of new red-dominant pixels in the sampled live JPEG. A missing check prevents completion. An absent pointer result does not prove pointer interception. The image comparison cannot prove the absence of all annotation colors under every compositor.

## Development history

Across the first ten sets, 32 of 51 attempts completed. The initial nine sets completed 26 of 45 attempts. They cover different revisions. Earlier setup probes lacked a reliable window motion check and exposed cursor noise in the X11 capture. They are excluded from these sets.

The first four sets ran Thunar, Mousepad, Xfce Settings, Calc, Mousepad and Thunar in that order. These are engineering repetitions of one interaction in different apps. There is no independent generalization estimate.

| Set | Completed | Change under test |
| --- | ---: | --- |
| series | 2/6 | Require actual window motion and check recovery. |
| clean | 3/6 | Drop stale cached geometry and wait for an authorized fresh sample. Observe again after pointer motion. |
| tiles | 3/6 | Compare changed regions for drawing only. Set 3 had no active window and stays in the denominator. |
| final | 4/6 | Refine label bounds and restore the confirmed layer on a cancellation race. Settings changed after pointer motion. Calc had no picture. |

The next two runs, stored as `unseen1` and `unseen2`, are repeat diagnostics on familiar applications. A non-showing layout container in Calc reported the minimum signed integer for both axes in both coordinate systems. Handle unallocated structural containers as zero-sized and continue examining their children. [Calc](unseen1/trial.txt) completed and [Settings](unseen2/trial.txt) rejected a late drawing after pointer movement.

The `pointer` series retained a Settings retry on the previous binary, then added real X11 pointer polling to the host. Mousepad completed. Overlapping sessions had AT-SPI bus errors in runs 3 through 5. Their logs remain available. The `repeat` set isolated each session's bus, cache and runtime directories, then ran serially. Pointer polling can miss a movement that returns to the same position between polls.

The serial repeat completed 3/4. Settings rejected the first new path after the pointer moved. A separate diagnostic found picture differences around the insertion caret and a thin scrollbar, far apart. Using one enclosing rectangle counted unrelated space as changed. The `area` set counted the 16-pixel tiles that actually changed. Settings completed. Calc lost its live sample during a loaded run. Three of the four runs completed.

The `timing` set measures freshness from the start of actual capture. A pre-capture accessibility walk still has to pass all generation checks. A frame read validates the specific picture available before its final control check. The last two applications use the same sequence on additional windows without any application-specific rules.

The `interrupt` set extends the `timing` sequence with a distinct discard callback and an attempted late commit. The scorer checks that the final red, green and blue masks match the last confirmed layer.

## Reproduction

Use a disposable, composited X11 desktop and a separate session bus per display. The runs used Xvfb at 1120 by 780, xfwm4, system Python with Gtk 3, PyGObject, python3-gi-cairo, pyatspi, Tk and Pillow, xdotool, xwininfo, FFmpeg and ImageMagick. Set the output directory to a new private directory. Place a disposable application in front with room to move. The test changes the window position. Never target a personal desktop.

```sh
export ORB_BENCH="$PWD/scripts/duplex" ORB_TEST_DISPLAY="$DISPLAY"
export ORB_INK_OUTPUT="$(mktemp -d)"
go test -count=1 -tags 'orbqta orbbench' ./apps/orbd/internal/runtime -run '^TestNativeInk$' -v >"$ORB_INK_OUTPUT/trial.txt" 2>&1
python -B scripts/duplex/score_ink.py
```

The scorer recomputes the checked-in evidence under this directory. To score another run use its `evaluate(Path(...))` entry point. Do not upload unrelated screen contents.
