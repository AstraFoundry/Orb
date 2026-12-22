# 040. Draw and confirm display ink progressively

## Status

Proposed. The Apple silicon compositor and a streaming Cascade provider have been exercised with synthetic requests. Microphone input and other providers need separate trials.

## Context

[ADR 037](037-display-ink.md) isolated freehand drawing from window observation. A complete call could still arrive several seconds after the drawing request. The earlier stream adapter tied argument fragments to a window preview. That dependency withheld fragments for an independent sketch.

[Skydive](../research/skydive-ink-live.md#progressive-playback-check) tracks points already shown and keeps local motion state. Arion's overlay lifecycle remains useful for the passive panel. We found no reusable implementation in Arion or the local references for projecting model arguments into Orb's frame and tool receipts.

## Decision

1. The [context proposal](039-model-visual-context.md) chooses the brush, width and color. For a drawing, Cascade exposes a single geometry tool. The model defines the subject and all coordinates. A line uses point strings and explicit pen lifts. A multicolor illustration uses ordered records with a color, fill flag and a bounded absolute path. A text label waits for its complete argument.
2. A [local projector](../../apps/orbd/infrastructure/realtime/cascade/display.go) accepts complete coordinates or complete colored records as fragments arrive. It owns IDs, phases and sequence numbers. A [curve reader](../../apps/orbd/infrastructure/realtime/cascade/contours.go) samples quadratic and cubic segments on a centered square grid and translates each move into a separate stroke. Only numeric ink enters the compositor. No SVG documents, scripts or external assets are accepted.
3. Authorize a preview only on the current drawing turn and response. Each receipt must match the ink ID, phase and sequence. The complete call must preserve the validated, ordered prefix of the accumulated arguments under [ADR 054](054-drawing-commands.md). The [scene](../../packages/core/ink/scene.go) checks the cumulative prefix including position, color, fill and lifts. A malformed tail or cancellation discards provisional ink. A committed mark alone can produce a success receipt. Independent sketches acquire no screen pixels and grant no control.
4. The [desktop host](../../apps/desktop/infrastructure/computer/display_playback.go) plays the remaining distance in logical display points. Pen lifts and filled contours take no distance. A new fill appears whole. [Retained revisions](055-retained-shapes.md) keep the previous composition visible until the replacement is ready. The host skips overdue intermediate frames and verifies the display revision and cancellation before the final paint. The host restores earlier marks only while the panel revision remains current. A provider delivering one complete drawing still gets local playback.
5. Retain the primary-display panel across active Spaces, including when Orb itself enters or leaves full screen. AppKit can report screen parameter changes during these transitions. Compare the display IDs, primary designation, full frames, backing scales and rotations before retiring the scene. Window-bound guidance still requires its own current picture.
6. Register the existing voice and control pill by its MyGo native handle. The canvas holds a weak reference and raises the pill above the ink and its dismiss button for the lifetime of the canvas. Dismissing the canvas restores the previous level. Visibility and keyboard focus remain the host's responsibility.

## Consequences

First paint depends on the provider's first usable fragment. A multicolor shape can start once one record is available. A model may produce an awkward composition or output outside the grammar. A buffered provider cannot show a first mark before its complete call. The host bounds both playback time and scene size.

## Alternatives considered

Animating only after completion preserves all provider latency. A foreground preview would require a window picture for independent art. Accepting arbitrary markup would give the renderer a much larger input surface.

## References

- [Verification on macOS](../quality/testing.md#progressive-ink-and-spaces)
- [Ink, observation and interruption](../research/skydive-ink-live.md)
