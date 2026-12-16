# Manual takeover and navigation on Linux

**All 18 attempts stopped the pending key before dispatch.** On the same desktop, 36 separately approved navigation steps reached the driver exactly once. Each immediate control view matched an independent observation at least 350 ms later. Only 24 showed a change in accessible controls. These tests exercise host behavior and omit speech, inference and human review time.

[Report](report.json) · [Scorer](../../../../scripts/duplex/score_takeover.py) · [Driver test](../../../../apps/orbd/internal/runtime/takeover_bench_test.go) · [Earlier voice requests](../unseen/README.md)

## What was measured

Each run used a new computer session in a private Xvfb and D-Bus desktop with real AT-SPI and XTest. The test allowed only one pair of opposite arrow keys and approved those proposals instantly. The operator event moved the pointer two pixels, verified that X11 reported the change, then advanced the host input counter. The foreground control view remained unchanged. This checks reaction to a delivered operator event. It cannot test the macOS hardware event monitor or cancellation of an AUV command already running.

The first 12 runs injected motion after approval and revalidation at the input gate. The six additional runs injected motion during the configured 550 ms pacing interval. In those six, the host returned **9.25–15.15 ms** after the event reached it. The interval excludes the time to move the pointer and obtain the X11 confirmation. Separate concurrency tests cover a queued observation and a stale background sample.

## Navigation cost

In each application the order was previous bridge, revised bridge, revised bridge, previous bridge. Each condition contributes four steps per application. Both used the [same executable](versions) and the same three applications remained open. The revised bridge leaves navigation settling to the host's cancellable timer. The old bridge waited another 300 ms in the driver. Step time includes preflight, dispatch and readback.

| Window | Median before | Median after | Accessible changes per condition |
| --- | ---: | ---: | ---: |
| [Thunar list](list-start.png) | 1,155 ms | 825 ms | 4/4 |
| [Mousepad](notes-start.png) | 1,232 ms | 947 ms | 0/4 |
| [LibreOffice Calc](grid-start.png) | 2,274 ms | 2,140 ms | 4/4 |
| All | 1,273 ms | 947 ms | 8/12 |

The median driver call fell from 341 to 40 ms. Calc still spent over two seconds per step, including the repeated accessibility walks. Mousepad did not expose the caret position. A stable response there cannot establish movement. The second [pacing build](pace-versions) separately repeated six handoffs and twelve navigation steps. It is excluded from the timing comparison.

## Marks after a window change

Two [Calc windows](windows) shared the same process and screen position. After a successful caption mark, the operator activated the other document. A root screenshot taken about 460 ms later showed whether the ring followed the document. Count the exact blue ink over the full screenshot. The [unmarked desktop](plain.png) had none. This check is specific to the recording's color and independent of the planner.

| Version | Original window | Other window | Residual ink pixels |
| --- | --- | --- | ---: |
| Previous bridge | [Marked](oldwindow-ink.png) | [Stale mark](oldwindow-other.png) | 336 |
| Window watch only | [Marked](newwindow-ink.png) | [Stale mark](newwindow-other.png) | 336 |
| Flush destroyed panels | [Marked](flushwindow-ink.png) | [Clear](flushwindow-other.png) | 0 |
| Repeat | [Marked](flushrepeat-ink.png) | [Clear](flushrepeat-other.png) | 0 |
| Repeat | [Marked](flushlast-ink.png) | [Clear](flushlast-other.png) | 0 |

The annotation test reports successful delivery on all five trials. Only the later screenshots establish cleanup. Some traces include a rejected background read because the window changed during the walk. The Mac implementation now checks the owner window on its overlay timer. Its native behavior and timer cost remain untested.

## Repeat

Use the [isolated Linux setup](../native/README.md#repeat-on-an-isolated-desktop) with the target window in front and run `TestNativeTakeover` from the tagged `orbbench orbqta` test binary with `ORB_BENCH_NAVIGATION=1`. Set `ORB_BENCH_VERTICAL=1` for down and up. Set `ORB_BENCH_PACING=1` to exercise the pacing interval. Use only disposable documents because the driver sends real keypresses. For the window test, use [the caption procedure](../unseen/README.md) and switch between two documents in the same program while the mark is visible.

Run `python -B scripts/duplex/score_takeover.py` with Pillow to check the archived results. These are component tests. Do not add them to the voice task success count.
