# 055. Retain geometric shapes and their coordinate frames

## Status

[ADR 061](061-scene-activity.md) supersedes earlier restrictions on shared positions and updates the delegated movement and recovery protocol. The decisions below describe the earlier contract.

Proposed. Extends [object edits](053-object-edits.md) and [drawing commands](054-drawing-commands.md).

## Context

Freehand samples can distort geometric figures on a wide display. After adding a mark to a grid by absolute position, a subsequent one-unit move could travel one design unit instead of one crossing. A separate playback error temporarily hid most of a single filled shape during a color change. Matching receipts and the final color both missed this error.

The Skydive client identified in [ADR 054](054-drawing-commands.md) distinguishes geometric primitives, labels and sampled ink. Its circle and line descriptions at file offsets `0xe8ace0` and `0xe8ad30` include optional identity and style. The picture description at `0xe8c180` uses pixels. Reflection records for `DesktopDrawing` at `0xe3f264`, `DesktopSession` at `0xe30668` and `PromptMetadata` at `0xe2d68c` describe geometry, retained drawings, drawing context and recent commands. These observations establish client capabilities. The service schema, action selection and any automatic grid recognition remain unknown.

## Decision

1. Follow the reference distinction between sampled ink and identified shapes. Accept typed circles, rectangles, lines, arcs, polylines and simple polygons. Close polygons implicitly. A filled polyline requires an explicit closing vertex. Reject self-intersections, retraced edges and collapsed boundaries. Keep existing text and freehand paths. Orb also accepts a square with one side length. Project to the existing bounded path grammar. A new geometric drawing uses the centered square, with integer coordinates from 0 to 1000. Preserve a referenced drawing's frame for additions and changes.
2. Distinguish grid construction, placement and strokes spanning a grid. An explicit layout describes alternating cells or crossing lines with distinct colors. A missing layout for a new grid requires one isolated geometry proposal. If a new grid command explicitly supplies valid dimensions and repeats a known color in both roles, keep the construction private and request only a distinct color pair once. Preserve the original color in one role. Record this as a repair. Invalid replacements stop before dispatch. A color proposal has no access to desktop tools, operation, target or dimensions. A typed shape on an existing grid requires one or more explicit cell addresses. Use free paths for spans. The model chooses geometry and addresses. One local square of 1000 units spans the shorter grid interval. An address determines the center. The outline determines the size. For an addressed circle or square, the model can supply a diameter or side as an integer percentage of that interval. Convert it to local coordinates only once. Preserve the explicit local points representation for stored drawings. Never combine both forms. Only an occupant without a requested size uses the existing symbol margin as guidance. The projector rejects out-of-bounds geometry, fills that collapse after rounding and same-color fills hidden within a reference dot. Contrast outlines do not satisfy a request for multiple colors.
3. Prefer an explicit grid. For independently specified typed lines, require two axis-aligned families, at least five lines in total, matching endpoints, unique positions and exact agreement with every rounded crossing. Keep the original typed points of unchanged free shapes when editing a collection. A color change can then preserve the inferred frame. Moving or replacing an outline retires the old coordinates and requires fresh frame validation. Four sides alone cannot establish a grid. Never infer positions from freehand samples. A recovered grid defines a coordinate system and carries no game rules.
4. Retain a local member ID even for one figure. Preserve IDs and use the original projection across edits. An addressed addition or move cannot take a position reserved by a different confirmed layer on the same base and frame. Custom contours in one layer can share an address. Send occupied addresses and style to the planner without host keys. Feed the applied palette from a matching confirmed drawing to the draft reviewer. It supports a historical color answer only.
5. Stage every layer revision until the complete replacement is ready. Keep the old composition visible through validation and cancellation. Give a complete filled contour zero animation distance, retaining progressive travel for new pen strokes. Bind dispatch, confirmation and failure to the same command lifecycle as other ink.

## Consequences

A small requested shape can become unrepresentable after rounding. An addressed circle or square expressed as a percentage has one percentage point of precision. The grid palette correction can cost an additional provider call. Overlap with arbitrary strokes or other drawings can still obscure a mark. Irregular layouts may have no recoverable frame. An inferred lattice can be semantically incidental. The model can choose the wrong representation, address or color. Staging a revision can delay the first visible change. A rejected new layer may still lose its provisional preview. A successful receipt alone cannot establish visual fidelity or current visibility.

## Alternatives considered

Generating full redraws for small edits risks moving unrelated objects. Retrying unconfirmed deliveries can duplicate a mark. Deciding geometry from subject names would bind behavior to particular requests. A second desktop command interpreter would duplicate the existing validation and lease checks. Fitting all marks to one size erased requested differences. Asking the model to compute a local radius from the full canvas led to double scaling. A contrasting edge on an entirely hidden mark could erase the intended fill while still changing pixels. These observations motivated explicit dimensions and rejection before painting.

## References

- [Skydive client observations](../research/skydive-ink-live.md), [display playback](040-progressive-display-ink.md)
- [Shape projection](../../apps/orbd/infrastructure/realtime/cascade/shape.go), [line frames](../../apps/orbd/infrastructure/realtime/cascade/lattice.go), [grid membership](../../apps/orbd/infrastructure/realtime/cascade/grid_members.go)
- [Retained shape checks](../quality/testing.md#retained-shapes)
