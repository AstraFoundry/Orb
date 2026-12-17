# 036. Keep freehand drawing separate from desktop input

## Status

Proposed for Mac validation. [ADR 037](037-display-ink.md) updates the surface and picture requirements for standalone sketches. The window-relative path described here still applies to marks tied to visible content.

## Context

The [Skydive study](../research/skydive-ink-live.md) found separate preview progress, command updates and picture checks. An interrupted drawing can be removed. A delivered click cannot be assumed reversible.

## Decision

Add an ink-only branch to the existing computer tool. The runtime attaches the current private window token only after supplying a picture to the current turn. The first ink packet spends the token for physical input. The host can continue drawing on the same picture. New physical input requires another observation and normal review. The [protocol](../../packages/core/protocol/computer.go) rejects mixed packets. AUV receives no drawing points.

The [scene](../../packages/core/ink/scene.go) accepts up to 32 committed objects and one preview. Each ID starts at sequence zero. Pen and marker paths use absolute coordinates in thousandths of the original window, excluding the icon strip. A text label has one anchor. A delta appends points. A vertical bar lifts the pen between independent subpaths with at least two points each. The final path must preserve these breaks. A one-shot caption anchor maps points relative to the unique verified text box, with two logical points of vertical padding. The host uses the original window for the picture check. The caption never becomes an input target. Pause keeps the preview. Resume starts with another absolute point. Ready can supply a complete path with a matching prefix. A retransmission cannot paint twice. Cancel drops the preview and erase removes a committed ID. An explicit revision of the previous drawing replaces only the most recent mark at commit. The old drawing remains visible while previewing the correction. A direct request to revise a drawing suppresses a separate clear. The model can request replacement with the nested replace field. The host limits the implicit revision to the first completed ID in that user turn. The limits are 2,048 points per object and 8,192 per scene.

A typical tool sequence is

```jsonl
{"op":"ink","ink":{"id":"a","seq":0,"phase":"begin","tool":"pen","path":"130,300 240,210"}}
{"op":"ink","ink":{"id":"a","seq":1,"phase":"delta","path":"400,300"}}
{"op":"ink","ink":{"id":"a","seq":2,"phase":"ready"}}
```

Every packet that reaches the host is a complete tool call. For a first-round drawing request with an attached DeepSeek Flash picture, the [cascade](../../apps/orbd/infrastructure/realtime/cascade/ink_stream.go) also uses Republic's incremental tool arguments. These fragments are transient. The projection is limited to one computer call with an ink object, a fresh ID, a pen or marker and style before the path. A single mark can omit the redundant outer ink operation, ready phase and zero sequence. Explicit revisions, text and caption anchors take the ordinary completion path. Other models receive no argument streaming flag. The host remains authoritative for every update.

Only complete coordinate pairs followed by a delimiter qualify. After five points, the cascade can issue a provisional begin. Subsequent thresholds double up to 80 points, bounding extra desktop checks at five. A pen lift waits for the cumulative final path. Fragments never confer authority over the pointer, keyboard or another mark. The completed call must match the same ID and argument bytes, validate against the scene and extend the displayed prefix. A late batch, mixed fields, mismatched receipt or malformed tail after preview interrupts the response. An explicit stop still takes priority. The runtime also checks new standalone packets before spending a host observation, so the model can correct an invalid color, width or path without requesting another picture.

A drawing-only request narrows the tool schema. A receipt explains why committed ink is absent from later pictures. A final ready receipt can end a turn with a brief spoken cue. An explanation or another step requires finish=false. Three consecutive rejected drawing formats or invalid packets end that attempt. A new user turn resets the limit. Partial JSON is never rendered. The daemon uses the voice arbiter for a provisional hold and requests removal of unfinished ink on a committed interrupt. The cleanup is scoped to the original private frame. A terminal response or disconnected session discards an unfinished preview. A handoff between tool calls keeps it. Separate bounded host queues keep cleanup independent of a blocked frame read, a microphone prompt and a pending input grant. An independent native overlay revision covers dismissal and display changes. The Mac uses one transparent, non-key panel per current foreground canvas. The small close control has its own window. Closing the freehand canvas removes that canvas.

Use the [ScreenCaptureKit window filter](../../apps/desktop/infrastructure/macos/live_darwin.m) to keep control surfaces out of the picture. The [host](../../apps/desktop/infrastructure/computer/live.go) samples while explicitly sharing, retains one recent JPEG and checks the window and authorization around capture. During a foreground control walk the background sampler yields. Withdrawal shares a read lock with sampling to keep a slow walk from blocking cleanup. Neither can issue an input token. While a local review is open it continues to sample. A read during review cannot refresh an input token. Unlabeled visual controls require a matching pixel proof after approval and after a speech hold, including when the control tree stays unchanged. A display change, input generation change or elapsed freshness interval invalidates the sample. An input dispatch retires earlier samples, including an in-flight capture. Sharing off clears retained data. The cascade can use a fresh foreground image on demand. Providers with continuous image support can request changed frames. These paths have different delivery rates.

The [tile check](../../apps/desktop/infrastructure/computer/ink_region.go) is restricted to additive freehand drawing. A small change may be ignored only if every changed tile lies outside all expanded ink bounds and the changed tiles together occupy at most one percent of the picture. Controls, focus, window identity, authorization, manual input and the dispatch gate still need to match. Caption recognition and grid clicks retain their original picture proofs.

## Consequences

A window change may require another observation. Successive packets cost separate tool calls and local rechecks. The current implementation samples individual pictures. It does not expose incomplete provider arguments, move a real cursor to simulate a pen or continuously upload camera-like video to DeepSeek.

## Alternatives considered

[Qwen Live Harness](../research/skydive-visuals.md) informed the single pending image and interruption ownership. A full screen grab risks capturing the annotation itself. The current [AUV](035-front-window-control.md) Mac driver handles reviewed input. AppKit owns drawing so control grants cannot be expanded by a rendering command.

## References

[Online DeepSeek and X11 outcomes](../quality/duplex/ink-voice/README.md) · [Linux evidence and limitations](../quality/duplex/ink/README.md) · [Manual Mac checks](../quality/testing.md#front-window-control-on-macos)
