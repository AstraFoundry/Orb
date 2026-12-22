# 051. Place new ink relative to a confirmed layer

## Status

Proposed. Implemented for Cascade display ink. Extends [ADR 042](042-canvas-targets.md).

## Context

A request to populate an earlier drawing could regenerate its background or start from a blank coordinate system. An overlay could be committed successfully and still be misplaced. A change of input modality could also lose the confirmed artwork.

## Decision

- The selector chooses a separate object, an addition on a numbered layer, or a replacement. Only confirmed non-text geometry is an anchor. The selector sees descriptions and relationships. The geometry request receives only the relevant validated shapes as reference data.
- An addition inherits its base projection even when the palette changes. The local host checks the private base key at display begin against the active scene, display and epoch. A separate key on an ink packet selects replacement. A later correction can replace the addition in place.
- Share confirmed layers between typed and spoken sessions through the local continuation for three minutes. Pending generation stays in its session. Dispatch invalidates shared references until the matching final result. Screen disablement, clear and stop prevent reuse. The board remains authoritative if the overlay is closed independently.
- A bounded two-color tiling expands to shared vertices. With one such surface the provider can place repeated outlines or single Unicode symbols by cell. Orb projects their coordinates. No subject catalog, game rules or transcript matching participates in placement. Existing point, mark and path limits still apply.
- Diagnostics distinguish addition, independent creation and replacement. A commit establishes delivery only. Check layout and visibility separately.

## Consequences

An addition neither requests a display capture nor manipulates the underlying app. Attached layers remain independent once committed. Editing the base does not move its descendants automatically. Ambiguous grids use canvas coordinates. Symbols depend on locally available outlines.

## Alternatives considered

Redrawing all layers can move unrelated parts. A new screenshot cannot recover ink excluded from screen captures. Saving a transcript across sessions cannot recover the exact projection or prove that a drawing still exists.

## References

[Skydive static observations](../research/skydive-ink-live.md#continuing-a-drawing-in-build-46709) informed the split between drawing context, surfaces and preview progress. Orb retains the existing tldraw-inspired layer catalog and local display leases. Its typed edit protocol and cell transforms are Orb decisions. [Verification](../quality/testing.md#layered-drawing) checks committed geometry separately from speech.
