# 053. Edit a member of a confirmed drawing

## Status

[ADR 061](061-scene-activity.md) supersedes earlier restrictions on shared positions and updates the delegated movement and recovery protocol. The decisions below describe the earlier contract.

Proposed. Extends [layered ink](051-layered-ink.md) and [live continuity](052-live-continuity.md).

## Context

A layer can contain many objects. Regenerating every item to change one let unrelated items move or disappear. A color change could draw a second glyph over the first. Rendering only a prefix of a replacement could temporarily erase unchanged siblings.

## Decision

- Keep a private immutable catalog per confirmed layer. Number each [geometric shape](055-retained-shapes.md), independent contour, disconnected pen line, repeated cell path and occupied symbol locally, even when the catalog has one member. A new arrangement creates a new catalog. A delta retains member IDs through movement, replacement, style changes and deletion. A current host layer key guards each revision. Neither the selector nor the object planner receives this key.
- The selector sees layer descriptions, relationships, dimensions and object counts. It chooses the layer. The object planner receives its member descriptions, the current request, the resolved change, the last edited ID and a bounded prior exchange for clarifications. The Unicode name distinguishes symbol identity from applied paint.
- A centered alternating grid can be specified by dimensions and two colors. Project it into ordinary tiles before painting. Keep custom geometry available for other layouts. When adding to a confirmed grid without an explicit symbol count, ask the model for a bounded count or custom paths before preview. This proposal has no display access. Check the resulting symbol count and unique symbol positions within the proposed layer. Check addresses against other confirmed layers that share the base and projection.
- For an independent addition alongside existing layers, send the resolved design alone when available. A user request can also name objects to leave untouched. For an in-place replacement, supply the selected layer's measured center and size only in a matching projection. A redesign can keep this placement after retiring the old silhouette. These bounds guide the model and do not enforce a clipping rectangle.
- Represent each change as one typed delta. Resolve named cells, numerical positions, offsets, placement relative to a second item and edge gaps in local geometry. Named coordinates use alphabetic columns from the left and number rows from the bottom. Numeric display indices start at the top left. Verify literal addresses against proposals. Do not infer an action from matching text. Preserve the original projection and all unselected members. Reject collisions between glyphs, stale targets, out-of-bounds positions and inconsistent coordinate frames before dispatch.
- Project the resulting catalog through the existing bounded ink protocol. A local edit cannot fall back to unrestricted regeneration. The host retains the prior composition while validating any replacement and paints the complete result at its original stacking position. Confirmation publishes the new immutable version. Discard retires only its own frame. Keep pre-dispatch work resumable in the same session. Late or lost receipts cannot authorize replay.
- Preserve independent outcome checks. Measure rendered cells, colors, shapes, ordering and every transition. Keep the original failures, mirrored inputs and fresh evaluation cases separate from scripted protocol tests.

## Consequences

One proposal edits one member of one layer. A multi-contour illustration has no inferred semantic grouping. A patterned base, label, or a shape without separable members can still require whole-layer editing. A single remaining member cannot be deleted by an object patch. A catalog holds at most 128 members and the existing path and stroke budgets still apply. An ambiguous edit can require clarification. Model output can still choose the wrong item or initial layout.

## Alternatives considered

Delegating the full redraw to a model made unrelated changes hard to prevent. A specialized catalog for each subject would limit reuse. A new executable host protocol would duplicate existing display version, preview and permission checks.

## References

The [Skydive observation](../research/skydive-ink-live.md#freehand-vocabulary) distinguishes typed ink from identified geometric drawings. The tldraw-style identity and version model already used in Orb's [layer catalog](051-layered-ink.md) applies to individual members here. The local delta format and the transactional renderer are Orb decisions. See [verification](../quality/testing.md#object-edits).
