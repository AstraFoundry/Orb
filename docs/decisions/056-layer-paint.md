# 056. Edit paint on a confirmed layer

## Status

Proposed. Extends [drawing commands](054-drawing-commands.md) and [retained shapes](055-retained-shapes.md).

## Context

A user may delegate the choice of a new palette, return after a side question or revise one color across a group. The old selector exposed recoloring only for uniform strokes. A replacement with the same grid dimensions and new colors could fail the construction contract, become ordinary conversation and then fail draft review. A selector caption could also name a color that never reached the display.

[Skydive's client](../research/skydive-ink-live.md#identified-paint) represents identity, geometry, style and command context separately. Orb follows this separation and reuses its own immutable layers, projection, validation and host receipt protocol. Static evidence leaves the service's selection and editing algorithm unknown.

## Decision

1. Cascade selects an operation and a layer from the confirmed catalog. Each layer advertises its current editable colors independently of the historical design. One or more specific members use the [collection editor](060-collection-edits.md). The runtime enforces capabilities and version checks without interpreting the utterance again.
2. Reuse a single named substitution on a uniform layer. In a recolor operation a grid can supply paint only when the selected layer, dimensions, pattern and reference dots match. An explicit structural replacement can change layout or dimensions within its own contract. Otherwise the palette planner receives the selected design, current colors in paint order, bounded dialogue and the requested change. It can either propose a simultaneous mapping from existing colors to supported colors or explicitly decline. It has no host tools, geometry, labels or layer keys.
3. Reject duplicate or unknown sources, invalid destinations, unchanged proposals and lost patterns. The model separately names protected paint in `keep_colors` and forbidden results in `remove_colors`. Offer these lists only when there is a multicolor target. Restrict the source and destination schemas respectively. Protected paint outside the selected layer stays untouched by construction. Reject conflicts and check the entire resulting palette, including unchanged sources. An empty mapping, ineffective change or invalid substitution under a typed goal can receive one isolated correction under the same constraints. The legacy grid repair and palette correction share a single budget. A malformed envelope, explicit decline or cancellation ends the attempt without dispatch. Keep unrelated colors outside the edit.
4. Change the retained paint fields, keeping the shape, stroke order, object IDs, width, focus and coordinate frame. Automatic contrast edges belong to projection. Revalidate one complete replacement through the existing host path. Publish only after the matching final receipt. Refresh the placement reference of attached children on that version while keeping their own marks and keys unchanged. Detached children stay independent.
5. Decline invalid edits before dispatch with a bounded, tool-free explanation or a localized status. Retain an unfinished planner request for explicit continuation on generation failure. A passive draft can use one isolated retry. A failed caption after confirmation cannot undo or replay a successful command. Derive multicolor edit captions from the confirmed palette. Keep cancellations, unconfirmed delivery and speech synthesis errors distinct.

## Scope and evidence

The model interprets the whole utterance once, including corrections, conditions and withdrawn requests. The original utterance remains available for authorization. Questions about the current state grant no edit. The palette tool cannot select another layer or perform an action. Like the existing LiveKit argument feedback path, a repair identifies the failed invariant without reflecting untrusted tool output.

| Selector goal | Checked property |
| --- | --- |
| `specified` | Use the requested substitution. Any named target must occur in the result. |
| `choose` | Delegate color and grouping choices subject to protected paint and structural limits. |
| `contrast` | Preserve distinct paint groups. A permutation can change contrast against a background. Measure the rendered result independently. |
| `permute` | Rearrange existing paint without introducing or losing a color. |
| `simplify` | Consolidate the palette while preserving structural constraints. |

The planner distinguishes the selected layer's source colors, the tool vocabulary, allowed destinations and any attached background. A detached frame is a placement reference only. Protected paint remains unchanged. Symbols identify variants independently of their applied colors. An omitted goal on an older envelope does not grant a new delegated repair.

A matching receipt lets Cascade compare the original and committed paint. Repeated objects can share a spoken substitution summary with their actual shapes or symbol variants. The retained history preserves member identity. Patterns expose paint order and cell counts. Readback shares the tile projector and includes complete rows within a total budget of 128 cells. Line intersections have no cell paint. A failed local plan carries a closed diagnostic and its palette constraints into the next question. It cannot establish a host limitation. Delivery checks the lead against the active stage length before release. A withheld summary can spend the existing rewrite allowance without dispatching again. For a confirmed member recolor the second attempt and reviewer can use only the measured substitutions, without names, ordinals or positions.

## Consequences

A palette can be swapped or partially changed in one visible frame. The colors are limited to the existing ink vocabulary. One substitution affects every occurrence of the source on the selected layer. Splitting an indistinguishable part into new regions requires an object or structural edit. Automatic contrast, visual quality, model selection and the accuracy of spoken descriptions still need independent checks. A planner, correction or post-confirmation caption can add latency.

## Alternatives considered

Regenerating the geometry can move untouched marks. Inferring colors from a transcript in the runtime would create another intent classifier. Blindly accepting a replacement grid could change dimensions or target the wrong layer. Replaying a drawing after a reply failure could duplicate a confirmed command.

## References

- [Paint transformation](../../apps/orbd/infrastructure/realtime/cascade/style_geometry.go), [palette planner](../../apps/orbd/infrastructure/realtime/cascade/style_plan.go) and [bounded correction](../../apps/orbd/infrastructure/realtime/cascade/palette_repair.go)
- [Drawing feedback](../../apps/orbd/infrastructure/realtime/cascade/drawing_feedback.go) and [regression checks](../quality/testing.md#layer-paint)
