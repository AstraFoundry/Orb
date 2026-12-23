# 060. Edit a set of members in one confirmed drawing

## Status

Proposed. Extends [object edits](053-object-edits.md) and [layer paint](056-layer-paint.md).

## Context

Several members can share a color or a symbol. A palette substitution cannot recolor a strict subset of those members. Sequential single-member calls can expose partial work or reject swaps because an intermediate cell is occupied. A location mentioned in a correction can refer to a landmark, a previous destination or a protected neighbor.

## Decision

- Reuse the versioned layer and stable member model from [ADR 053](053-object-edits.md). Keep authored paint separate from shape and projected contrast, following the observable [Skydive client vocabulary](../research/skydive-ink-live.md#identified-paint). The collection protocol and validation are local design choices.
- Give the model the request, current catalog and applicable confirmed history. Generate the tool schema from the available capabilities. A member patch accepts one ID or an explicit set of IDs. Disjoint patches can be submitted together. The planner chooses the targets. The runtime receives a typed command and never parses a user sentence for targets.
- Resolve each patch against the same input version. Reject unknown or repeated IDs, conflicting coordinates, invalid shapes and no-ops before dispatch. [ADR 061](061-scene-activity.md) allows shared positions and preserves stable paint order. Keep withdrawal, recovery and delegated movement under their narrower capabilities. A model check can inspect the proposed change before dispatch. It has no host tools.
- Publish one validated revision after the matching final receipt. An interrupted or rejected plan grants no new authority. An explicit structural replacement can change the dimensions and design. A recolor leaves the geometry intact. An operation on one set does not authorize edits across layers.
- Keep machine checks, reply review, speech completion and actual native pixel measurements separate. Record all attempts, including absent turns. Apply the same review to successful and failed changes. A visible component has measurable influence on the final bitmap. Its identity, correctness, legibility and requested color still need separate evidence.

## Consequences

A single confirmed layer supports shared translations, independent edits, simultaneous swaps and selective paint. Geometry references read the prior version. A request involving multiple layers may need another operation. This does not implement arbitrary grouping across layers or image segmentation. The AppKit projection can use a contrasting edge without changing authored paint.

## Alternatives considered

Serial calls expose intermediate states to subsequent edits. Filtering selections by words or addresses would let an incidental reference constrain the operation. A screenshot alone loses member identity. A receipt alone cannot identify an invisible glyph.

## References

- [Collection patches](../../apps/orbd/infrastructure/realtime/cascade/collection.go)
- [Installed trials](../quality/testing.md#collection-edits) and [native replay](../../scripts/inkcheck/visibility.py)
