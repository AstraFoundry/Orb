# 056. Edit paint on a confirmed layer

## Status

Proposed. Extends [drawing commands](054-drawing-commands.md) and [retained shapes](055-retained-shapes.md).

## Context

A user may delegate the choice of a new palette, return after a side question or revise one color across a group. The old selector exposed recoloring only for uniform strokes. A replacement with the same grid dimensions and new colors could fail the construction contract, become ordinary conversation and then fail draft review. A selector caption could also name a color that never reached the display.

[Skydive's client](../research/skydive-ink-live.md#identified-paint) represents identity, geometry, style and command context separately. Orb follows this separation and reuses its own immutable layers, projection, validation and host receipt protocol. Static evidence leaves the service's selection and editing algorithm unknown.

## Decision

1. Cascade selects an operation and a layer from the confirmed catalog. Each layer advertises its current editable colors independently of the historical design. A specific member still uses the [object editor](053-object-edits.md). The runtime enforces capabilities and version checks without interpreting the utterance again.
2. Reuse a single named substitution on a uniform layer. A complete grid replacement may supply paint only when the selected layer, dimensions, pattern and reference dots match. Otherwise the palette planner receives the selected design, current colors in paint order, bounded dialogue and the requested change. Its only output is a simultaneous mapping from existing colors to supported colors. It has no host tools, geometry, labels or layer keys.
3. Reject duplicate or unknown sources, invalid destinations, unchanged proposals and lost patterns. The model separately names protected paint in `keep_colors` and forbidden results in `remove_colors`. Offer these lists only when there is a multicolor target. Restrict the source and destination schemas respectively. Protected paint outside the selected layer stays untouched by construction. Reject conflicts and check the entire resulting palette, including unchanged sources. A partial proposal that would retain excluded paint gets one isolated correction under the same constraints. If an entire two-role grid proposal collapses to one known color, reuse the isolated grid palette correction once. Keep the selected color in one role. The two corrections share one attempt. Keep unrelated colors outside the edit.
4. Change the retained paint fields, keeping the shape, stroke order, object IDs, width, focus and coordinate frame. Automatic contrast edges belong to projection. Revalidate one complete replacement through the existing host path. Publish only after the matching final receipt. Refresh the placement reference of attached children on that version while keeping their own marks and keys unchanged. Detached children stay independent.
5. Decline invalid edits before dispatch with a bounded, tool-free explanation or a localized status. Retain an unfinished planner request for explicit continuation on generation failure. A passive draft can use one isolated retry. A failed caption after confirmation cannot undo or replay a successful command. Derive multicolor edit captions from the confirmed palette. Keep cancellations, unconfirmed delivery and speech synthesis errors distinct.

## Consequences

A palette can be swapped or partially changed in one visible frame. The colors are limited to the existing ink vocabulary. One substitution affects every occurrence of the source on the selected layer. Splitting an indistinguishable part into new regions requires an object or structural edit. Automatic contrast, visual quality, model selection and the accuracy of spoken descriptions still need independent checks. A planner, correction or post-confirmation caption can add latency.

## Alternatives considered

Regenerating the geometry can move untouched marks. Inferring colors from a transcript in the runtime would create another intent classifier. Blindly accepting a replacement grid could change dimensions or target the wrong layer. Replaying a drawing after a reply failure could duplicate a confirmed command.

## References

- [Paint transformation](../../apps/orbd/infrastructure/realtime/cascade/style_geometry.go) and [palette planner](../../apps/orbd/infrastructure/realtime/cascade/style_plan.go)
- [Drawing feedback](../../apps/orbd/infrastructure/realtime/cascade/drawing_feedback.go) and [regression checks](../quality/testing.md#layer-paint)
