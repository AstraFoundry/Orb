# 061. Separate compositing from activity rules

## Status

Proposed. Updates the occupancy and delegation decisions in [053](053-object-edits.md), [054](054-drawing-commands.md), [055](055-retained-shapes.md), [058](058-task-evidence.md), [059](059-movement-history.md) and [060](060-collection-edits.md).

## Context

Two members can occupy the same place and have the same paint while remaining independently editable. A cell address alone cannot select one of them. Conversely a user may delegate an activity in which the next step depends on the other objects, the preceding action and a rule. Banning overlap in geometry prevents legitimate compositions and cannot establish a legal choice.

## Decision

1. Use the latest confirmed ordered layers and member catalog as the observation of the transparent overlay. The desktop observation path excludes the overlay. Treat earlier design descriptions as context. Keep binding tokens, executable plans and unacknowledged geometry private. The model sees the role, authored paint, position, layer order, prior attempts and measured changes. An uncertain overlay supplies no new editing authority.
2. Permit repeated positions, identical shapes, overlapping independent paths and cross-layer covers. Count each occurrence against the usual budgets. Keep IDs local to a layer version and preserve order during replacement. Bind a unique origin by address or an explicit ID. A shared origin requires an ID. An unmentioned object remains in the catalog even when its visible contribution is zero. Keep path validity, bounds, lease, target, interruption and permission checks.
3. Resolve representation once when the model supplies a primitive and design, or an explicit population. Retain the design for geometry generation. For underspecified placement the separate representation proposal remains available. Use one named frame for addressed paths, primitives, sparse symbols, occupancy and member edits. Supply free-object bounds with respect to the top left. The boundary can still decode legacy numerical display indices. Free coordinates increase to the right and down.
4. The agent reasons about the activity before dispatch. Distinguish a prescribed change from an authorized choice. A choice can use any address. Simultaneous changes can represent linked movements and an explicitly selected removal at an arrival position on the same layer. A tool-free model review can veto the measured transition. It cannot propose an action. The agent can revise once within the original authority, using the measured mismatch or known source and neighbors. An explicit no-action result terminates planning. A conditional refusal takes precedence over other mismatches. A bound relation stays in force on a revision. The runtime never derives a goal, participant or activity rule from wording.
5. For a final ink packet the desktop returns a digest of the committed target stroke after the paint callback. It covers ordered subpaths, coordinates, symbols, fill, paint and projection mode. Delivery IDs, sequence and translation evidence are checked separately. Both the runtime adapter and the receiving session check the evidence. A mismatched or missing attestation cannot establish success. An uncertain dispatch cannot be retried automatically. Keep the host and daemon on the same protocol version. A successful callback verifies submission to the display model. Physical visibility, screen contents and semantic correctness need separate evidence.
6. Report the confirmed change or the absence of a change. Keep a rejected travel and the source and destination occupants measured on that version separate from confirmed history. Neither an activity review nor mere contact establishes the reason a request was infeasible. A speech retry cannot resubmit ink. If the generation provider fails before display dispatch, keep the failed attempt and its unfinished request. Complete the reply with a safe failure caption and preserve the generation diagnostic. An error on a matching captioned turn can leave the voice session active. Cancellation and uncertain delivery retain their separate terminal paths.

## References and alternatives

Reuse Orb's immutable catalog and batched edits following the tldraw comparison in [053](053-object-edits.md). The [Skydive notes](../research/skydive-ink-live.md) motivate identified objects and recent commands. Reuse the separation of narration and dispatch from [Qwen Live Harness](../research/task-harness.md). The attestation and overlay protocol are local to Orb. The references do not establish access to a private planner.

A vacancy filter would embed task semantics in the renderer. A screenshot alone loses covered content. Replaying an unacknowledged edit could move an object twice. Allowing unreviewed deletion during delegation would expand authority.

## Verification and limits

Use the [installed activity trials](../quality/testing.md#scene-activity-and-overlay-transfer) and independent native replay. Record all attempts. A valid composition can still be the wrong action. A legal choice in one activity does not prove general rule reasoning. Model proposals and reviews can share a mistake. The protocol does not supply arbitrary cross-layer transactions, a task-specific simulator or continuous physical pixel observation.
