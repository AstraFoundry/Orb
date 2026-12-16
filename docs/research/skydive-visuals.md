# Drawing over a live desktop

## Recommendation for Orb

Give the model a drawing tool with no input capability. The Mac owns the transparent surface, the picture it refers to and the lifetime of each mark. Keep the clean view of the shared application independent of the marks. This is a proposal. [Current behavior](skydive.md) and [release evidence](../quality/duplex/acceptance/README.md) cover earlier builds.

## What is already there

| Component | Current path | Change first |
| --- | --- | --- |
| Agent | [Computer tool](../../apps/orbd/internal/runtime/computer.go) and [protocol](../../packages/core/protocol/computer.go) use observed IDs or verified text for pointing. | Introduce a separate, typed scene update. Keep arbitrary coordinates out of physical input. |
| Mac | [AppKit](../../apps/desktop/infrastructure/macos/computer_darwin.m#L372) creates up to 16 transparent panels for individual marks. The close button has its own interactive panel. [Startup](../../apps/desktop/bootstrap/computer.go#L109) requires AUV even for pointing. | Use one reusable panel per shared display. Separate permission to observe and explain from permission to operate. |
| Live providers | [Voice](../../apps/orbd/internal/runtime/voice.go#L1100) polls every second during a live audio session and skips repeated JPEG hashes. [Capture](../../apps/desktop/bootstrap/core.go#L176) runs screencapture and sips against the main display using temporary files. | Stream into memory. Filter Orb windows before encoding or change detection. |
| DeepSeek | The [cascade](../../apps/orbd/infrastructure/realtime/cascade/cascade.go#L89) cannot accept streaming images. [Flash](../../apps/orbd/infrastructure/llm/preview.go) can attach a single verified window JPEG to an inference on the official endpoint. | Select a fresh observation at the relevant moment. Preserve the existing model and endpoint checks. |

## Agent drawing

For “circle the tallest bar and label it”, let the model choose the bar and the label. The host resolves its location, lays out the label and draws the connecting line. A correction such as “move the note to the left” should update one object while preserving the circle. Do not require a pointer move, document edit or approval for a pure annotation.

Proposed model tool `draw_scene` for a chart drawn entirely in pixels. The rectangle is in the exact picture shown to the model. The model uses short names scoped to the current scene.

```json
{
  "replace": true,
  "marks": [
    {"id": "peak", "kind": "ellipse", "box": [322, 148, 406, 441]},
    {"id": "why", "kind": "label", "anchor": "peak", "prefer": "right", "text": "Tallest bar"},
    {"id": "link", "kind": "arrow", "from": "why", "to": "peak"}
  ]
}
```

1. Prefer a current control ID or a unique visible caption. For a diagram or canvas, accept picture coordinates only from a turn that received that picture. Allow independent illustrations in a bounded blank area. Exclude letterboxing, appended icon strips and the review UI from addressable content.
2. The daemon attaches the response and observation identity privately. The host checks the session, sharing generation, display, window, geometry, current intent and base scene revision. Reject stale batches and invalid references atomically. Validate finite bounds, point counts, text length and total area. The tool accepts data only. Keep script execution, arbitrary markup, clicks and keyboard input outside this path.
3. Start with rectangles, ellipses, arrows, text and polylines. Make edits by ID and allow removing one mark or clearing all. Animate complete paths locally using a display clock. For long paths, add ordered begin, append and end operations. Cancel unfinished paths on interruption. A late chunk cannot resurrect erased ink. Never render incomplete model JSON.
4. Return the committed revision, visible IDs and actual bounds. Pass compact scene metadata alongside the next clean picture when the user refers to an existing mark. If asked to click it, acquire a fresh control observation and follow [the normal review path](../decisions/035-front-window-control.md). A drawing is never a click target.

## Transparent surface

Keep the existing borderless nonactivating `NSPanel`, clear background and [mouse transparency](https://developer.apple.com/documentation/appkit/nswindow/ignoresmouseevents). Disable shadows and prevent key and main window status. Present without activating Orb. Keep the MyGo review and close controls in separate small windows. A transparent full-screen view that accepts input would still steal drags and scrolling.

Render on the main thread with a retained layer tree, one group per mark. Use Core Animation shape layers for geometry and native text layout for labels. Clip to the shared surface. Keep the stroke layer independent so an update never clears the whole screen. Limit each label to the space available away from its anchor. Retain the user's position when only text changes.

Bind every frame to its content rectangle in picture pixels and a destination rectangle in AppKit points. For top-left picture coordinates, compute `u = (x - content.minX) / content.width` and `v = (y - content.minY) / content.height`. The AppKit point is `(destination.minX + u * destination.width, destination.maxY - v * destination.height)`. Apply the flip once and convert to panel-local coordinates. Use the actual capture transform, including crop, scaling and display rotation. A Retina scale factor alone misses resizing and negative display origins.

On scroll or zoom, resolve a semantic anchor again or hide the mark. Invalidate pixel marks when their underlying content changes. Hide immediately on window, Space, display or permission change, including a switch between two documents of one process. Preserve the existing window check as a fallback. Stop, revocation and disconnect clear pending chunks, panels and frame buffers.

## Live vision

```mermaid
flowchart LR
    S[Shared window or display] --> F[ScreenCaptureKit filter]
    F --> B[Newest clean frame]
    B --> V[Visual observation]
    AX[Accessibility] --> V
    V --> M[Agent]
    M --> D[Drawing batch]
    D --> P[Click-through panel]
    P -. Scene IDs and bounds .-> V
    M --> R[Fresh input review]
    R --> A[AUV]
    A --> S
```

- **Capture locally.** Use a long-lived [SCStream](https://developer.apple.com/documentation/screencapturekit/scstream) while sharing is active. Default to a [window filter](https://developer.apple.com/documentation/screencapturekit/sccontentfilter) for a window grant. Display sharing needs an explicit display grant and an exclusion for Orb's application and any separate overlay processes. Never expand a missing window into full-screen capture. Drop protected, incomplete or incorrectly scoped frames. Recheck sharing at capture, delivery and use.
- **Keep capture and inference independent.** As a starting experiment, sample locally at 5–10 fps during activity and throttle when idle. Hold only the newest complete frame and one in-flight encode. Keep the last accepted frame ID, monotonic capture time, display generation, geometry and input sequence. Use [dirty rectangles](https://developer.apple.com/documentation/screencapturekit/scstreamframeinfo) and local tile differences to schedule work. A change threshold is unsuitable as proof of an action or target.
- **Choose frames by intent.** At speech onset, pin a recent frame for “that one”. On speech end, compare the latest frame. If the referent moved, resolve again. After a physical action, require a fresh, post-dispatch readback. Wait for a relevant change or a bounded timeout and report uncertainty on timeout. A correction supersedes prior pending work even if the picture stayed identical.
- **Route by provider.** For an image-streaming session, try 1 fps at 720p with an immediate first frame, subject to provider limits. For DeepSeek Flash, keep local capture running during speech and reviews. Select a validated picture for the next inference using [Session.Preview](../../apps/desktop/infrastructure/computer/preview.go). An explicit “watch until it finishes” can request a separate read-only check after a relevant change. Coalesce repeats and expire the watch. Keep DeepSeek ASR and TTS. This gives fresh visual context at decisions, with no claim of continuous audiovisual model inference.
- **Protect the voice loop.** [SendImage](../../packages/core/realtime/runtime.go#L200) currently runs inside the conversation command loop and can reach a [synchronous socket write](../../apps/orbd/infrastructure/realtime/internal/socket/socket.go). Put encoding outside that loop. Give a single transport writer priority for interruption and audio, bound image size and drop superseded frames. A queued image must be checked against the current session again at send time. Measure delay when a write is already in flight.

## Evidence and limits

[Freehand commands and live interruption](skydive-ink-live.md) traces the incremental command and stale-picture branches in this build.

[OpenAI](https://openai.com/index/meet-skydive/) describes graphics over the user's screen and desktop video while actions run. The [verified helper](skydive-42668.json) was checked again with REA `inspect-macho-function-starts --limit 0`. The arm64 file had 77,468 starts and SHA-256 `1d88c39b3933e46e785f795099e91bcd0ac0dd39a18489d3a60d681844266493`. Evidence ID `ev_ef30522e15ddd88772f295169eb4f7150b7ad0bd145deb42ae56151296a51543`. The following observations come from the separate [Swift metadata walk](skydive-steering.md#evidence-from-the-shipped-mac-client) and string offsets in that file.

| File offsets | Observation |
| --- | --- |
| `0xe86ec0`, `0xe86f90`, `0xed5560` | DesktopDrawing has an ID, points, styling and picture size. Shape kinds include arc, polyline, label and platter. The client describes sizes in picture pixels. |
| `0xe87d20`, `0xe87f10`, `0xe88014`, `0xed5d70` | Stroke phases, sampled motion, smoothing and pacing coexist with an interrupted-stroke message requiring a new absolute point. |
| `0xe87098`, `0xe87188`, `0xe885c4`, `0xe886bc` | DesktopDrawingOverlay references a panel, ink and tracking. Drawing has identified nodes. InkTracking and InkClosePanel include passthrough state. |
| `0xe6ff94`, `0xe7066c`, `0xe70894`, `0xeb2340` | DesktopVideo has latest frame state, forced frames and a display transition. ModelVideoCadence has an interval. Capture settings include UI inclusion and cursor composition. A ScreenCaptureKit error refers to hiding Skydive windows. |

These are client capabilities. The model's exact output format, default frame rates, default visibility of ink and server scheduling remain unknown. One string about invisible ink at `0xed4590` specifically describes a remote desktop.

**Qwen Live Harness.** At [b2d17b8](https://github.com/QwenLM/Qwen-Live-Harness/blob/b2d17b8706b226ff7792683ecd8f050f18f9752e/README.md#L95-L97), on-demand vision uses a separate visual agent. Live Feed defaults to 1 fps at 720p. The [host](https://github.com/QwenLM/Qwen-Live-Harness/blob/b2d17b8706b226ff7792683ecd8f050f18f9752e/packages/qwen-live-harness-host/src/main/index.ts#L1185-L1304) captures immediately, skips overlapping requests, rejects old generations and retries smaller JPEGs. The [orchestrator](https://github.com/QwenLM/Qwen-Live-Harness/blob/b2d17b8706b226ff7792683ecd8f050f18f9752e/packages/qwen-live-harness/src/orchestrator/live-session.ts#L1457-L1515) retains a single pending frame until audio starts and clears it on source changes. Reuse those scheduling rules. Its [two-second monitor chunks](https://github.com/QwenLM/Qwen-Live-Harness/blob/b2d17b8706b226ff7792683ecd8f050f18f9752e/packages/qwen-live-harness/src/proactive/media-cadence.ts) belong to background observation.

**AUV.** The inspected [overlay facade](https://github.com/moeru-ai/auv/blob/5360d9dcdda076e8767e0bd7bc6146e79ba04b88/crates/auv-driver-overlay/src/lib.rs#L79-L104) supports Mac overlays but gates its live animator to Windows. Reuse its [capture exclusion pattern](https://github.com/moeru-ai/auv/blob/5360d9dcdda076e8767e0bd7bc6146e79ba04b88/crates/auv-driver-macos/native/swift/Sources/AuvMacosNative/Capture.swift#L69-L101) in Orb.app. Excluding only the AUV subprocess would leave Orb's own windows visible to the capture.

## Build and verify in order

1. **Clean capture and click-through.** Compare the [marked](../quality/duplex/takeover/newwindow-other.png) and [clean](../quality/duplex/takeover/flushrepeat-other.png) Linux Calc captures. Of 1,305,600 pixels, exactly 336 differ, all the original ink color. A whole-picture digest changes on ink alone. On a signed Mac, verify a visible stroke does not appear in the model feed. Drag across it, type, scroll and switch windows. Check the actual target, selection, focus and clipboard.
2. **One drawing batch.** Ask an independent tester to pick a new chart, a text label and a freehand area. Verify placement on standard and Retina displays, mixed scale and a second display to the left. Interrupt a path, correct one label, then revoke sharing mid-encode. Count wrong anchors, focus theft, surviving marks and stale pictures separately.
3. **Live steering.** Repeat [visual questions](../quality/duplex/vision/README.md), [calendar changes](../quality/duplex/calendar/README.md) and [recording with reply](../quality/duplex/capture/README.md) on fresh material. Compare first-request task completion and unsupported success claims. Record frame age at inference, speech end to first visible mark and audible reply, stop time, approval count, bandwidth and audio gaps under a slow upload. Use the same tasks and devices for a paired Skydive comparison.

The Linux screenshots establish a capture feedback risk. They do not verify Mac filtering. No signed Mac or new provider test was performed for this design.
