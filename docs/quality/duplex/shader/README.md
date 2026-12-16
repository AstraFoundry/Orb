# Editing a running shader by voice

**Assisted result only.** Orb reached a spinning two-by-two grid after 22 spoken requests and 27 reviews across builds. The operator declined three proposals. All three initial creative requests needed coaching. In a fresh session the first request failed again.

[Three-second recording](grid.mp4) · [Final source](grid.frag) · [Measurements](report.json) · [Official example](https://openai.com/index/meet-skydive/)

![Four red and blue spheres with different stripe densities](grid1.png)

## Independent checks

| Requested change | Observed evidence | Intervention |
| --- | --- | --- |
| Dynamic reds and blues | [Gray start](initial.png) → [moving stripes](color1.png) · [later](color2.png) · [source](color.frag) | The first request did nothing. The operator asked for one short edit at a time. |
| Rotation across axes | [First](axes1.png) · [later](axes2.png) · [source](axes.frag) | A partial edit left an undefined variable. Several follow-ups fixed it. The [intermediate version](spin.frag) mixed independent coordinates. The operator explained composition. The saved version rotates the normal around X and then Z at different speeds. |
| Four different spheres | [Identical tiles](tiled1.png) → [four patterns](grid1.png) · [later](grid2.png) | The operator split tiling from pattern changes and explained why the index needed global coordinates. Each tile has a different stripe frequency. |

The operator prepared the [original document](start.frag) and opened GNOME Text Editor 48.3 alongside [glslViewer 3.5.2](https://github.com/patriciogonzalezvivo/glslViewer/releases/tag/3.5.2). The viewer reloaded each saved file. Orb made the edits through ordinary reviewed desktop input. The operator supplied detailed spoken programming advice, including which expressions to change. This is a development example with repeated exposure to the same problem.

The GLFW window lacked a readable AT-SPI surface. Orb could inspect the editor. The operator checked the render and recorded the viewer directly with FFmpeg. The silent 480 × 480 clip contains 72 distinct decoded frames at 24 fps. **No Orb recording credit.** Launching the tool, sending this render to a draft, placing a logo and resizing it remain open in this workflow. The [separate mail trial](../capture/README.md) used an already running browser animation.

## Where time went

The [initial session](session.txt), [steering](steer.txt), [second series](second.txt) and [last edit](pattern.txt) used 3, 6, 12 and 1 requests respectively. First reply PCM arrived a median **18.29 s** after speech ended, p95 **31.55 s**. Subtracting review intervals per request gives 13.24 s and 17.72 s. Review time totaled 141.79 s. These are per-request measurements, including failed requests. They exclude the gaps between instructions and rebuilds.

The operator declined a distorted transform, a conflicting edit and an unsolicited Save. A wrapped row caused one attempted selection to stop before typing. The [buffer](beforepattern.json) still contained the earlier expression. After changing generic cursor movement the same request succeeded. With the editor shrunk, the [clipped document](clipped.json) was withheld. [Enlarging it](restored.json) left the top scrolled out of view. Returning to the beginning after the trial exposed the [complete text](returned.json) matching the saved file.

## Fresh file

The [three-request repeat](repeat.txt) started with a new filename and the original source. Keep these outcomes separate from the coached sequence.

1. **Failed.** The original request for animated red and blue colors and Save only changed motion in the [buffer](repeat.json). The [file](repeat.frag) remained unchanged.
2. **Completed.** A request for orange and purple without saving changed the [editor](unsaved.json) and preserved the [file](unsaved.frag). The [viewer](unsaved.png) was still gray. The response described the new colors too early.
3. **Completed.** A separate Save persisted the [prior buffer](alternate.frag). The [viewer](alternate1.png) showed the requested colors and [motion](alternate2.png). The reply began by asserting persistence despite qualifying that later. Only the offline check confirmed it. A subsequent change limits action reports after a paired Save receipt. It has regression tests and no live repeat here.

## Method

Use the [DeepSeek setup](../deepseek/README.md) and [native runner](../native/README.md) on a private 1360 × 960 Linux X11 display. Run the viewer with software rendering and a 480-pixel square canvas. Keep the entire editor visible and focused. The harness used paced DeepSeek TTS input, DeepSeek ASR, Flash, DeepSeek TTS output, the production session and a generic AT-SPI and XTest bridge. The operator agent reviewed each proposed input individually. No application selectors, injected controls, source patches from the evaluator or expected output reached the planner. Physical audio and macOS with AUV remain untested.

Run the offline checks with FFmpeg and ffprobe installed.

```sh
python -B scripts/duplex/score_shader.py docs/quality/duplex/shader
```

The checker compares RGB samples every six pixels in the four quadrants. All six pairwise mean absolute channel differences were zero in the identical grid. In the two final stills the smallest was 10.90 on a 0–255 scale. Each quadrant changed between stills. These measurements detect repetition and motion. Visual inspection and review of the saved source establish the shapes, colors and axis composition. The checker compares files with actual buffers, accounting for the editor's final newline. It uses no reference implementation or transcript match. A trace ending in PASS indicates a clean runner exit only.
