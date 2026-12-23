# Skydive freehand ink and live interruption

**Two independent checks matter.** Can the next point extend the visible preview? Can this command still use the picture on which it was planned? Both can fail mid-reply. A partial drawing and an already delivered click have different recovery rules.

[Evidence index](skydive-ink-live.json) · [Verified Mac build](skydive-42668.json) · [Overlay proposal](skydive-visuals.md) · [Earlier steering study](skydive-steering.md) · [OpenAI product description](https://openai.com/index/meet-skydive/)

## Identified paint

A local static check on 2026-12-23 examined the bundled Skydive arm64 executable in build `26.1221.1002633`. Its UUID was `79FCA125-207E-38F2-AADF-14B91600558C` and SHA-256 was `6304c1cb303711ab6c3aa5f5cc2753b3dbe404c291750c4c3bbb234f29742f04`. REA identified the Mach-O image in `ev_76216e49b495ba557c19533cd38d02f02313fedd3da28d38c6eff33ae20bfaa1`. Walking the Swift type records in `__swift5_types` gave the following file offsets and selected fields.

| Offset | Type | Fields |
| --- | --- | --- |
| `0xe599bc` | PromptMetadata | drawingContext, recentCommands, pacing, displayTime |
| `0xe5c628` | InkPreview | id, picture, progress, ink |
| `0xe6b5fc` | DesktopDrawing | kind, points, color, fillColor, strokeColor, width, radius, id, text, pictureSize |
| `0xe6b8b4` | Drawing | canvasScale, viewBox, nodes, identified, rasterView |
| `0xe6f31c` | Ink | tool, gesture, color, size, speed, points, text |

These records establish a distinction between style, identified geometry and recent command context. They do not reveal the server prompt, editing protocol or whether the service issues palette substitutions. [Orb's layer paint decision](../decisions/056-layer-paint.md) describes the local implementation.

## Display and window targets

On 2026-12-17, ChatGPT 26.1212.42035 (42895) contained Skydive 26.1214.1002552. The helper SHA-256 matched the [indexed binary](skydive-ink-live.json). REA Mach-O inspection identified the arm64 image and AppKit dependencies under `ev_f90d229444d297e1d31bdfd3f84806d540c60d030b2323dc1aaf9915ed8e935d`. The following offsets come from independently decoding Swift field descriptors in that same helper.

| File offset | Descriptor | Observed fields or cases |
| --- | --- | --- |
| `0xe77e28` | LocalAnnotationBoard | displayUUID, ink |
| `0xe87098` | DesktopDrawingOverlay | target, panel, drawing, ink, tracking, annotationsVisible |
| `0xe87150` | Target | display, window |
| `0xe885c4` | InkTracking | windows, closePanel, passthrough |
| `0xe88a24` | RasterInkSurface | layers, strokes, regions, obscured |

The display board and target cases support a display-wide surface with independent window tracking. Static inspection does not recover the production routing rules, active defaults or model prompt. [ADR 037](../decisions/037-display-ink.md) documents Orb's own choice of display and lifecycle.

See the [intent audit](orb-intent-audit.md#skydive-evidence-ledger) for the picture, command history and overlay descriptors checked against this build.

### Progressive playback check

For the same arm64 image, the REA inspection record above and the dispatch inventory `ev_4bd2eacfd5a14070a65d73035ba9f5959ffac43322c5494b18fd4b4fd93cbf2e` establish the artifact. An independent decode of Swift field records and arm64 branch instructions confirmed the following file offsets.

| Record | Selected fields |
| --- | --- |
| `InkPreview` at `0xe77f80` | id, picture, progress, ink |
| `ReplyProgress` at `0xe87510` | previewedInkPoints, sleepCredit |
| `InkMotion` at `0xe87f10` | incomingTangent, samples, link, queuedDistance, queuedDuration |
| `InkPacing` at `0xe88014` | motions, lastFrame, deadline, frameSpeed, budget |
| `InkPlayback` at `0xe882f0` | tools, smoothing, previewing, speedMultiplier |
| `ToolState` at `0xe88378` | color, size, speed, gesture, tail, pacing |

Direct calls at `0x399f38`, `0x39eb3c` and `0xb01880` resolve to `0xba02fc`, `0xba047c` and `0xb4e298`, respectively. The preview count and local motion state support projecting an immutable prefix and playing the remaining path. These static observations do not establish service prompts, transport chunk boundaries, the curve algorithm, fill rules, timing or behavior across macOS Spaces. [Orb's design](../decisions/040-progressive-display-ink.md) uses its own bounded geometry and timing. Its Spaces test measures Orb alone.

## The command path

The shipped helper contains both a structured app-event path and a line parser. A structured ink update can become local command text. Neither representation establishes the raw tokens produced by the model.

| Layer | Evidence in the arm64 helper |
| --- | --- |
| Context | `PromptMetadata` at `0xe7476c` carries drawing context, pacing, pointer position, held modifiers, recent commands and display time. Template fragments include monotonic time, frame time and RTT. Enabled tools appear separately. |
| Event | `SkydiveAppEvent.commands` at `0xe8a810` carries a batch value and updates. `Update` at `0xe8aa08` has an ID, operation, optional input video capture timestamp in NTP milliseconds, optional command, placement, typing flag, append string, ink preview and points. |
| Operation | `begin`, `delta`, `ready`, `cancelled` at `0xe8aa84`. The update keys at `0xe8b140` are `op command preview append field commandType id inputVideoCaptureNTPMilliseconds`. They differ from its stored properties. Serializing the reflected struct would invent a wire format. |
| Queue | `AppEventQueues` at `0xe77e50` separates actions and writes. It tracks operations by string ID, typing and deferred actions. An action includes the update, receive time, display, optional steering revision, input observation, stop check and timing entry. |
| Preview | `InkPreview` at `0xe77f80` holds the ID, original Picture, ReplyProgress and accumulated Ink. An overlapping preview can raise an error at `0x39b21c`. |
| Playback | The shared formatter at `0xba070c` is called at `0x39af9c`, `0x39bc40` and `0xba6c14`. The desktop parser at `0xaeb424` handles line syntax. The direct app action and legacy command formats may take different branches. |

### Freehand vocabulary

The typed `Ink` record has a tool, optional gesture, color, size and speed, an array of **point strings**, and optional text. The separate geometric drawing system has numeric shapes and drawing IDs. In particular, a named circle and a freehand loop have different edit semantics.

| Typed vocabulary | Local form and behavior |
| --- | --- |
| `pen`, `pen2` through `pen7` | Independent tool state. Color, size, optional `@speed`, then space-separated points. The names alone do not establish seven brush styles. |
| `stroke`, `hold`, `lift` | Single stroke, continuation with a trailing `+`, and release with `up`. Each axis has its own relative flag. Start with an absolute point after interruption. |
| `eraser` | Rendered as `erase` in the local command string. |
| `bg` | `on` or `off` controls text backgrounds. Marker motion uses `move`, `down`, `up`. Position first, then set width and color on contact. |
| `text1` | A label begins at one point followed by a colon and text. The formatter rejects embedded line breaks on this path. |
| `selection` | Lift other tools first. Close the selection at its starting point and lift it before `copy`, `cut` or `paste`. Paste can take a position. Selection rejects color, size and speed. |

Illustrative local lines reconstructed from the formatter and parser, in picture pixels. These have not been replayed on a Mac.

```text
pen 120,96 155,82 192,96 +
pen 210,128 192,160
text1 220,128:Peak
bg move 122,172
bg down 190,172
bg up
```

At `0xba075c–0xba0768` a count above 2,048 branches to the invalid-path error. The same formatter checks for a comma and restricts point characters to digits, sign, decimal point and comma. This is a limit on one formatted path. Local speed validation compares against 1 and 10,000 at `0xaec990–0xaec9ac`. At `0xba10c4–0xba111c` gesture tag 1 adds the plus token and tool tag 8 gets the erase spelling. The typed tool order at `0xe8adc8` differs from the desktop order at `0xe87c24`. Translate by meaning.

### A worked example for the harness

Suppose a preview for command A on picture F already shows points P and Q. A delta appends R. The final command supplies P, Q, R and S with the same style. If three points have played, the remaining slice begins at S. If only two have played, it begins at R. A changed Q fails the prefix check. The exact recovery for that mismatch needs a runtime trace. The trailing `+` in the first example keeps the tool down across lines. It is independent of how many deltas delivered that line.

### Why a final stroke need not draw twice

1. **Accumulate.** At `0x399f38` the consumer calls `0xba02fc`. For tool tag 10, the routine checks an append string for LF and CR and calls Swift String.append. Other tools need a point array, which is appended at `0xba03dc`. Missing required input reaches the invalid-delta branch.
2. **Check continuity.** At `0x39eb3c` the consumer calls `0xba047c`. The comparison covers tool, optional color, size and speed. `0xba0650` compares point strings in order and permits a matching preview prefix. The label path additionally requires equal point arrays and compares UTF-8 text. Missing gesture is normalized to stroke. A final hold also accepts a preview stroke in the observed comparison direction.
3. **Play the remaining points.** The Objective-C ivar offset slot `0xdbcf30` identifies `ReplyProgress.previewedInkPoints` at object offset 32. At `0xaff828–0xaff854` the count and optional tag go into playback. The present-count path calls `0xb4e298` at `0xb01880` and starts the slice at the smaller of the prior count and path length. The preview branch saves the count at `0xaff8ac–0xaff968`. Another branch clears it. This supports incremental playback. A universal rollback policy on cancellation remains unverified.
4. **Animate locally.** `InkPlayback.ToolState` keeps position, color, size, speed, current gesture, begin and tail tasks, pacing and a label queue. `InkMotion` has waypoints, incoming tangent, samples, CADisplayLink, queued distance and duration. `InkPacing` adds deadline, budget and recovery fields. `InkText` separates received, confirmed and final text. The metadata does not identify a specific spline or frame rate.

The raster surface tracks strokes, regions, cached images and occlusion. A region references an owner and the window at attachment. The client distinguishes clearing desktop ink from pausing. The explicit clear message resets the tools. The pause message preserves visible ink and requires absolute coordinates on restart. A separate multi-display hint describes drawings persisting per display.

## What interrupts live vision

[OpenAI](https://openai.com/index/meet-skydive/) describes desktop video continuing while actions run. The local code supports retiring the right to act on an older observation without closing the capture session. A pixel difference by itself has no demonstrated authority to cancel a task.

### Timeline for a late command

| Stage | Observed check |
| --- | --- |
| Capture | `Picture` at `0xe75cc4` consists of an Int64 NTP value, a user-input observation and optional inspection layout. The observation carries a revision, optional local CMTime, feedback and advertised times per activity. NTP correlates the received command with the picture. Local time orders input against capture. |
| Before and after submission | `0x29bca0` and `0x29c34c` check a numeric local time strictly later than `captureAfter` when set. The first reads a generation under lock. The second checks it again at `0x29c494`. A frame prepared before invalidation can be rejected later. |
| Store | At `0x29c4f8` the recent-picture array count is compared with 1,024. At capacity the code removes an earlier entry and updates `retiredPictureNTP`. The stride is 112 bytes in this build. These are correlation records. The count cannot be used to estimate retained video duration or pixel storage. |
| Match | The lookup at `0x29c6c8` has a timestamped path. It rejects nonpositive and retired timestamps, then matches by equality at `0x29c850`. It also examines repeated timestamps. Other paths exist. The consumer can skip a command without a current display picture at `0x39a53c`. |
| Recheck | The display fence is read under lock at `0x39f048`. Switching, a generation mismatch or a missing observation can lead to `0x39f86c`. The client records the stale context and constructs a skipped result with reason `stale_context` before the call at `0x39f928`. |
| Resume | `0x29cd98` increments the submission generation, advances the retired timestamp and clears the recent set. Callers at `0x388964` and `0x3a17d8` then set `captureAfter`. The display-change recovery message asks for a fresh picture and verification of earlier effects before repeating work. |

There is a separate rule for dismissing annotations. The helper reads the host clock at `0x3a2d28` and stores `annotationDismissal`. The command branch at `0x39f424` selects tags 1 and 2, consistent with the order `move click drag scroll` in `Command.Kind` at `0xe8ab90`. It requires the observation time to be strictly newer when the dismissal time exists. The client also has a specific fresh-picture warning for a changed annotation. Closing an overlay can expose a different underlying target.

### Manual control, steering and speech

The three activity classes in `UserInputInterruption` are distinct from the five action scopes in `DesktopInput.InputScope`. Settings text spells out the following additional waits.

| User activity | Commands affected by the extra wait |
| --- | --- |
| Pointer movement | Clicks and drag starts |
| Key or modifier activity | Keyboard commands, clicks and drag starts |
| Click, drag or scroll | Commands generally |

The initializer reads three independent millisecond preferences at `0x3de0f0`, `0x3de1cc` and `0x3de2a0`. Each missing-value branch selects zero on this path. That reveals neither a user's effective settings nor the total pause. Each activity has its own revision, latest time, optional start and resume boundary. `0x21348c` builds user-input feedback with scope, since and latest fields. `0x29bdc4` contains `computer.input.nack`. The input guard also exposes begin, end, fresh-picture and uninterrupted checks.

Launcher steering has its own revision, composing flag, menu state, last pause and serial. The action queue carries a steering revision and optional stop callback. Client messages distinguish launcher steering from physical interference, describe skipping the affected remainder and mention held-input release. They explicitly warn that earlier commands may already have taken effect.

**Speech remains partly unresolved.** `MicrophoneMeter` has a spectral speech envelope and first-speech time. `TransceiverAudioSubmission` holds a SessionSteering reference. Neither proves the meter directly cancels desktop commands. The local speech threshold, handling of brief acknowledgments, server decision and precise cancellation instant need a paired runtime trace. There is no basis here for claiming a particular barge-in latency.

### Where to measure delay

The client can correlate frame and command timing. `FrameTelemetry` at `0xe8a994` holds a frame ID, capture NTP milliseconds, metrics and optional token totals. `AVASTiming.FrameKey` at `0xe74990` pairs a session UUID with a capture value. A command has an optional frame key. Keep unmatched commands visible in reports.

| Measurement | Evidence | What it helps isolate |
| --- | --- | --- |
| Frame handling | `0x219dd4` references `video_queue_to_send_ms`, `send_to_first_token_ms`, `input_prepare_ms`, `wait_to_inject_ms`, `ttft_ms` and `tbt_ms`. | Queuing, input preparation and generation. The client does not establish what the server injects or whether these intervals overlap. |
| Command delivery | `CommandTiming` at `0xe8bab4` and the keys at `0xbba3dc` include command ID, optional input capture time, `capture_to_ready_ms`, `ready_to_start_ms` and `execution_ms`. | An old picture at readiness, a delayed start or slow execution. |

For Orb, also timestamp the interrupt, the last delivered obsolete action, the first fresh picture and the first corrected mark on one local monotonic clock. Report obsolete actions after interruption even on a successful task. Measure task completion independently. These fields show which measurements are possible. They supply no observed latency values.

## Recommendation for Orb

Use [Qwen Live Harness](https://github.com/QwenLM/Qwen-Live-Harness/tree/b2d17b8706b226ff7792683ecd8f050f18f9752e) for the independently inspectable speech side. Its [provider](https://github.com/QwenLM/Qwen-Live-Harness/blob/b2d17b8706b226ff7792683ecd8f050f18f9752e/packages/qwen-live-harness/src/realtime/realtime-session.ts#L3914-L3942) associates interruption with the active response ID. The [orchestrator](https://github.com/QwenLM/Qwen-Live-Harness/blob/b2d17b8706b226ff7792683ecd8f050f18f9752e/packages/qwen-live-harness/src/orchestrator/live-session.ts#L3115-L3145) increments the input version at speech onset. [Task checks](https://github.com/QwenLM/Qwen-Live-Harness/blob/b2d17b8706b226ff7792683ecd8f050f18f9752e/packages/qwen-live-harness/src/orchestrator/live-session.ts#L3964-L3978) include speech state, generation, input identity, response ownership and revocation. [Image delivery](https://github.com/QwenLM/Qwen-Live-Harness/blob/b2d17b8706b226ff7792683ecd8f050f18f9752e/packages/qwen-live-harness/src/realtime/realtime-session.ts#L3183-L3201) drops frames under socket pressure.

1. Keep a bounded picture index for correlation. Preserve Orb's [one-use action token](../../apps/orbd/internal/runtime/computer.go) and [approval checks](../decisions/035-front-window-control.md). A matching historic record alone grants no input. Recheck sharing, current window, display, user activity and intent before each dispatch.
2. Use the existing [voice arbiter](../../packages/core/realtime/runtime.go) to pause pending work at speech onset. Keep capture and ASR running. Distinguish an acknowledgment from an actual correction before discarding the plan. Invalidate the old response on correction. Stop immediately on explicit stop or conflicting manual input.
3. Give each drawing an ID and sequence number. Reject a missing, duplicate or late delta without replaying prior points. Separate confirmed ink from preview ink. On interruption, cancel unfinished playback, preserve confirmed strokes and require a fresh absolute anchor. Keep drawing coordinates out of AUV input.
4. Test on real applications with the same build. Interrupt a long stroke at different stages, close a label over a button, scroll during approval, switch displays during encoding and correct a request while a click is in flight. Verify surviving marks, underlying focus, actual delivered inputs, duplicate edits and final task result. Measure speech to pause, last obsolete input, first valid new frame and first corrected mark separately.

## Reproduction and confidence

The target is the [helper shared by builds 41890 and 42668](skydive.md). No Mac code was executed. REA 7.1.0 supplied the function boundaries through 19 pages. Linux reported no provider for native dispatch metadata. A separate Swift reflection walk resolved nominal parents, field types and imported references. Objective-C ivar names identify offset slots. Capstone 5.0.7 and direct ARM64 instruction decoding supplied the branch evidence. Function names in the narrative describe roles. Optimized async continuations may occupy separate entries.

The [index](skydive-ink-live.json) records the file digest, page evidence IDs, function indices, direct call pairs, literal offsets and ivar slots. Offsets are relative to the preferred image base `0x100000000`. Verify the digest before reusing offsets. To reproduce the page containing the ink formatter, set `helper` to the executable inside Skydive.app and run

```sh
rea inspect-macho-function-starts "$helper" --offset 65536 --limit 4096 --json
```

Index 66261 should be `0x100ba070c`. A function start verifies a boundary only. Follow the callers and data references separately. No server prompt, model weights, captured network exchange or signed-device validation was available.

## Continuing a drawing in build 46709

The installed ChatGPT 26.1215.61830 (46709) bundled Skydive 26.1217.1002610 at `Contents/Resources/Skydive.app/Contents/MacOS/Skydive`. The arm64 image has UUID `E019DD73-15A3-34E9-A16D-E2254CE0B79A` and SHA-256 `c879ad275dd42ac5b51829d4ad0408dcc3ef4e06bcd6af3d55c6af9bab18f4aa`. REA Mach-O inspection returned `ev_5ffeb8188f15fa041e7c95f6a3c406f6310f95ddbd98e24f8f65b684fa6e5a59`. Offsets below are specific to this image.

The follow-up static check resolved relative pointers from Swift type metadata to field descriptors. Selected fields appear below. These are file offsets, independent of runtime load addresses.

| Descriptor offset | Type | Observed fields |
| --- | --- | --- |
| `0xe2d68c` | PromptMetadata | drawingContext, recentCommands, pacing, displayTime |
| `0xe30150` | LocalAnnotationBoard | displayUUID, ink |
| `0xe302a8` | InkPreview | id, picture, progress, ink |
| `0xe3f42c` | DesktopDrawingOverlay | target, drawing, ink, remoteInk, tracking, annotationsVisible |
| `0xe3f898` | ReplyProgress | previewedInkPoints, steeringRevision, displayGeneration |
| `0xe40224` | InkLayer | content, rect, time, window, source |
| `0xe40de0` | RasterInkSurface | size, layers, strokes, regions, obscured |
| `0xe40eb0` | Stroke | id, writer, start, end, content, bounds |
| `0xe42d8c` | Update | op, id, command, preview, append, inkPreview, points |

Adjacent ARM64 ADRP and ADD instructions reference compiled strings about clear and absolute restart (`0x33cd74` to `0xe72160`), pause with ink retained (`0xa49740` to `0xe8b0e0`) and a new absolute stroke after interruption (`0xac85e4` to `0xe8c980`).

These observations suggest distinct drawing context, retained surface state and preview accounting. Static references do not establish which paths run, what the service receives, the actual prompt, or the lifetime of a particular layer. No process execution, traffic interception or remote prompt extraction was used. [ADR 051](../decisions/051-layered-ink.md) records Orb's implementation choices.
