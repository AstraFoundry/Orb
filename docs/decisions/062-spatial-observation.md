# 062. Preserve the authored frame during observation and repair

## Status

Proposed. Extends [061](061-scene-activity.md).

## Context

An absolute contour attached to a grid used to have no measured address. It could occupy a position listed as vacant, lose its contrast on the backing paint and fail an addressed edit. Giving it an address without retaining its coordinate system introduces a second failure. A resize can turn a short shift into a grid translation. Top-left design coordinates, ascending cell numbers and draw order can also yield conflicting descriptions when a model has to reconstruct the relationships itself.

## Decision

- Keep source paths in their authoring frame. Derive a second, named address only on a bound grid and only when the whole sampled bounding rectangle is inside one unambiguous rounded cell. Preserve the offset and dimensions when explicitly moving to another cell. Recheck containment in the destination. Shifts, scaling and gaps on absolute paths keep using design units through a change of address. Relative placement requires compatible units.
- Measure the space between each free contour and all four canvas edges. These margins describe the sampled outline before any change. A curve's control points can narrow the space available for rigid translation. On a failed position check, report the affected free member IDs from the unchanged catalog. For a batch, check each proposed position on a copy. Never replay the rejected commands, adjust distances to fit, or select an alternative in the geometry code.
- Share measured spatial observations between the acting model, independent preflight and speech. A layer's grouped ordinals refer to its ordered members, starting at one. Free paths with known bounds retain exact comparisons even inside one cell. A grid comparison of mixed geometry uses cell centers only. Keep shared positions in paint order. A previous ordering is comparable only for corresponding members of the same layer and frame. It describes an earlier observation and grants no replay.
- For an addressed translation, include signed displacement, destination occupants and intermediate lattice points. A free path retains both design-space bounding boxes so two different positions inside the destination cell remain distinguishable to review. Observed occupancy includes members of attached layers. These are observations. The agent interprets the activity. A reported failed precondition, incomplete authorization judgment or terminal veto ends the proposal. For a revisable veto, measure the rejected candidate and allow one revision within the same authority before submission. Preserve all permission, target, generation and receipt checks.
- Require the reviewing model to assess authority against the state before the proposed object change. Check the proposal separately within the same call. Both judgments must permit the edit. Denied authority ends revision, and missing or uncertain authority cannot approve a change. The runtime does not infer the user's intent. A shared provider can still issue two consistent but mistaken judgments. This check supplements host authorization and generation checks.
- Separate the subject of the current question from a diagnostic about an earlier proposal. A passive review may return a bounded issue category to the existing tool-free rewrite. Never pass rejected prose as instructions. The diagnostic stream contains bounded categories and a response digest, excluding drafts and user content.
- Use the native canvas's existing contrast color for an indistinguishable path edge over Orb's earlier opaque vector paint. Apply an inset edge on closed fills and underpaint on open strokes. Preserve explicit outlines. Keep authored points, paint, host receipts, stacking and the overlay's privacy boundary unchanged. Index vector coverage by position to limit work on dense scenes.

## References and alternatives

Reuse the [Skydive observation model](../research/skydive-ink-live.md) and the [task harness comparisons](../research/task-harness.md) from ADR 061. A stable target plus command evidence supports bounded repair. Orb needs local projection of absolute paths because the observation stream excludes the overlay. Extending the existing AppKit glyph contrast logic keeps the original mark available for editing. Rewriting colors or flattening the drawing would destroy useful evidence. Arbitrary route restrictions in geometry would remove legitimate compositions.

## Verification and limits

See [installed spatial transfer trials](../quality/testing.md#scene-activity-and-overlay-transfer). Compare the native renderer from each build using that build's saved scenes. A synthetic replay with identical inputs can isolate rendering differences. A change to both model context and geometry cannot by itself prove which caused a live result. Exterior sampling is approximate. It does not cover arbitrary desktop pixels, all partial intersections or legibility. Cell centers do not describe subcell geometry. The same provider can make correlated planning and review errors. A new proposal is unsafe after an unconfirmed submission.
