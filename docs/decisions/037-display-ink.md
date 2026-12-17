# 037. Draw standalone sketches on the primary display

## Status

Proposed. The desktop compositor test passed on an Apple silicon Mac. Signed voice trials and multiple displays remain open.

## Context

A request for a sketch supplies its own subject. The [window ink path](036-window-ink.md) required a foreground observation and an image delivered to that turn. Orb excludes its own process from external Accessibility reads. A successful main-screen description could therefore be followed by a failed window observation. Even a successful window mark was clipped to that window and retired on a focus change.

We compared the installed ChatGPT build 42895 with the [Skydive analysis](../research/skydive-ink-live.md). The embedded arm64 helper matched the [recorded digest](../research/skydive-ink-live.json). Static Swift field descriptors identify a display board, a drawing panel and both display and window targets. This supports separating the two surfaces. It does not establish the default selection rule or the service prompt.

## Decision

- Apply [turn limits](../../packages/core/realtime/routing.go) to the [model selection](039-model-visual-context.md) and check again at execution. A main-display question gets at most one configured screen description. An explicit single-window read keeps the narrower source. Feed a failed observation to one explanation with tools and preview callbacks removed. Distinguish Orb in front from missing controls. Preserve hard stops for unverified actions. Feedback by itself requests no new inspection or drawing.
- For [standalone drawing](../../apps/orbd/infrastructure/realtime/cascade/context.go), offer only the [ink schema](../../apps/orbd/infrastructure/realtime/cascade/display.go), or only clear on an explicit clear request. Skip the foreground prime, preview and editor planner. The model supplies the shape. A Cascade sketch confirms one complete mark and can preview its strokes progressively under [ADR 040](040-progressive-display-ink.md). Keep a brief positive receipt in conversation history without the path, controls or token. It describes the past commit and cannot confirm current visibility.
- Keep the existing computer tool, host action channel and speech hold checks. The daemon selects private display operations and obtains a fresh token from the [display board](../../apps/desktop/infrastructure/computer/display.go). A model cannot specify a display, inject a private operation, use the token as an input target or attach a window caption to a display mark. A new turn retires previous IDs while preserving confirmed geometry. Screen settings must allow visual tools and the desktop must be connected.
- Reuse the ink scene validator and native renderer. Apply Arion's nonactivating overlay policy to a separate [display panel](../../apps/desktop/infrastructure/macos/computer_darwin.m). The board uses the main display ID and complete logical bounds, independent of app activation. Validate the display, revision and cancellation around each paint. A fresh draw pass and a visible, non-key panel of the expected size are required for a paint receipt. Only the test samples compositor pixels.
- Keep the close control small and separate from the click-through drawing. Dismissal, display changes, loss of the visual capability and ending control invalidate outstanding work. Window-relative marks still follow ADR 036.

## Consequences

Freehand ink works across apps without acquiring an image or starting computer control. A separate live sharing session can continue under its existing consent. The primary display is the only standalone canvas in this version. A model can still misinterpret a subject or supply inaccurate coordinates. Ink never authorizes input. Mixed and window-relative tasks retain their picture and review requirements. [ADR 038](038-display-targets.md) covers passive circles around named screen targets.

## Alternatives considered

Enlarging the window overlay would preserve the original observation dependency and invalidation on app switches. Acquiring a full-screen image for every sketch would expose unrelated content. Drawing a predefined heart would leave other requests broken.

## References

- [Skydive surfaces and evidence](../research/skydive-ink-live.md#display-and-window-targets)
- [Window input and review](035-front-window-control.md)
- [macOS verification](../quality/testing.md#front-window-control-on-macos)
