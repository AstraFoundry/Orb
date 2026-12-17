# 042. Select artwork by layer and ground feedback in the current concern

## Status

Proposed. Implemented for Cascade display drawings. Extends [ADR 041](041-drawing-repair.md).

## Context

The repair evaluation found three independent problems. Only the last sketch could be revised. A palette change could move a triangle. A drawing could have valid paths and many colors while leaving a gap between its parts or applying stripes to only the top of a shape. Replies to speech complaints sometimes repeated unrelated drawing history or guessed a technical cause.

## Decision

- Keep a session catalog in creation order, bounded by the board's 32 marks. The selector sees short descriptions and one-based numbers. Private keys and geometry stay out of that catalog projection. A replacement keeps the layer position and rotates its key. The desktop checks the exact target across preview and commit, display geometry and dismissal epoch. Cancellation restores the prior scene. A retry uses the original pending target. The provider cannot put a private key in an operation.
- Separate drawing parameters from the outer intent. A model may select an older layer, clarify ambiguity, or propose a whole-stroke color change on a monochrome drawing. Recoloring revalidates the stored points under a new style. Freeform revisions still use the model. Nested and legacy fields cannot be mixed.
- Model-identified connected assemblies allow short axial joins from a narrow support with a flat end or straight stroke to a nearby filled surface. Ray intersections use flattened geometry. Append only a validated suffix to preserve the streamed prefix. Independent components remain untouched when connectivity was not requested. A rounded opposite end is allowed. Decorative bands cannot initiate a join. A join can still hit an unintended overlapping object. Arbitrary curves and long gaps are outside this heuristic.
- An ordered palette on a single filled silhouette requests vertical or horizontal bands. Clip the same polygon against each parallel strip. Reject cuts that would connect disjoint pieces. A single record can expand to several paths under the existing point and byte budgets.
- The selector distinguishes listening, speech reports, interruptions and design criticism. These grant no tools. The reply receives the current question and evidence for that concern. A reported complaint is not proof of an exact spoken transcript. Generating a drawing and speaking its acknowledgement have separate outcomes.

## Alternatives considered

Regenerating the scene loses unaffected objects and coordinates. Nearest-neighbor snapping can connect deliberately separate shapes. Counting colors misses small patches and says nothing about coverage. Sending full tool traces into the reply model risks disclosure and irrelevant explanations.

## References

- [tldraw shapes](https://tldraw.dev/docs/shapes) informed the distinction between identity and ordering. The Go board already supports ordered marks, so it needs no JavaScript editor dependency.
- [Rasa conversation repair](https://learning.rasa.com/rasa-pro/deviations-from-happypath/) and [Fang et al., 2023](https://aclanthology.org/2023.findings-acl.351/) informed separation of the dialogue act and the facts available to the speaker. Orb uses its existing selector and the Qwen Live Harness pattern of private context. It does not implement constrained natural-language decoding.
- [Yin et al., 2022](https://doi.org/10.1145/3528223.3530097) motivate distinguishing intended connections from dangling endpoints. Orb uses a bounded geometric rule for a subset of those cases.
- [GeoSVG-RL](https://arxiv.org/abs/2605.25447) inspired separate checks for position and structure. [Sutherland and Hodgman, 1974](https://doi.org/10.1145/360767.360802) describe the half-plane clipping used for bands.
- [Regression tests](../quality/testing.md#drawing-repair)
