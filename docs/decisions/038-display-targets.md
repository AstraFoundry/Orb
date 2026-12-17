# 038. Locate named screen targets locally for passive circles

## Status

Proposed. [ADR 039](039-model-visual-context.md) supersedes the original request parsing and limits this lookup to literal text and named windows. The macOS fixture covers the main display. Live speech and multi-display trials remain open.

## Context

Describing the main screen does not establish a location in the foreground window. A user can ask for the outline of a different visible application, or for a name on the desktop. A failed mark previously shared an uncertain input receipt with mouse and keyboard actions. The resulting request to verify the last action was misleading.

## Decision

- Reuse the display board from [ADR 037](037-display-ink.md), the existing window caption reader from [ADR 036](036-window-ink.md) and the authenticated computer action channel. The Skydive analysis supports distinct display and window surfaces. Orb's local target matching is a separate decision.
- Restrict the model to one circle with a name from the current request. The host checks the display and permissions. The daemon chooses the private operation. The model gets no coordinates, window list, screenshot, controls or reusable token from this lookup.
- For a named window, check visible bounds, window identity, title and declared application names. For text, use local Vision on two captures of the primary display. Ignore matching text under Orb's own windows. Require one literal match at stable bounds. Preserve characters and digits across languages. A passive outline can accept a repeated exact match at confidence 0.5. Input and ordinary window caption checks keep their existing thresholds.
- Paint only after the conversation gate allows dispatch. Keep the ring separate from confirmed freehand strokes. Restore those strokes after ten seconds or at the next canvas request. Only a confirmed paint earns a success cue. Report missing, ambiguous or unavailable targets separately from an uncertain input.

## Consequences

Searching for a visible name cannot launch the app, grant input, delegate a search or send a new picture to a provider. A hidden or moving window, a clipped label, homophones and disagreement between speech and OCR can still prevent a match. A screen snapshot can become outdated after painting. The ring is temporary and does not track movement.

## Alternatives considered

Using the active window alone misses other visible apps. Sending full screenshots to a model solely for coordinates would expose more information. Fuzzy matching can silently select the wrong numbered entry.

## References

- [Request limits](../../packages/core/realtime/routing.go)
- [Local target selection](../../apps/desktop/infrastructure/computer/display_target.go)
- [Native session verification](../quality/testing.md#front-window-control-on-macos)
