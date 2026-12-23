# ADR 059 · Retain a movement outcome across restarts

## Status

[ADR 061](061-scene-activity.md) supersedes earlier restrictions on shared positions and updates the delegated movement and recovery protocol. The decisions below describe the earlier contract.

Proposed

## Context

The last completed drawing and the latest requested movement can describe different things. A failed change has no paint receipt. After a restart, searching conversation history can recover what was requested without establishing what happened. A pending command, host key or live grant would be unsafe to replay.

## Decision

Extend [ADR 058](058-task-evidence.md) with one bounded record per memory library. Follow the progress handoff in [Anthropic's long-running harness](https://www.anthropic.com/research/effective-harnesses-for-long-running-agents) and the separation of evidence from navigation in [Obelisk](https://github.com/tommy0103/obelisk/blob/main/packages/dsh-plugin/skill/references/retrieval-semantics.md). Reuse Orb's local SQLite metadata table. A preference document would turn a transient failure into a user fact. An executable plan would require live authority which a saved result cannot carry.

- Cascade records the timestamp and endpoints of a confirmed single translation, or a known rejection category and any measured rejected endpoints. Only cell addresses in the supported range and recognized rejection categories survive. No user request, glyph, picture, member ID, executable argument, host receipt or approval is serialized.
- The local provider receives the result as historical evidence. It can explain the earlier state but cannot target it. Discard malformed, future and expired data. Ignore the record after 24 hours and retire it on the next access. A new dispatch invalidates the previous record before waiting for acknowledgement. Other drawing outcomes, stop and an undecidable selection supersede it. Storage failures are logged without exposing content.
- Scope the in-memory continuation to the selected library. A retired publisher cannot overwrite the next library's continuation. Carry confirmed artwork between input modes for up to 30 minutes after a confirmed change. This supersedes the three-minute drawing handoff in [ADR 051](051-layered-ink.md). The lifetime of control grants, pending desktop actions and raw conversational context is unchanged. A daemon restart restores no editable artwork.
- Reject stale references. Repeating a completed correction requires an immediately preceding matching receipt and an unchanged member that was actually corrected. A failed edit cannot expose the earlier displacement as its own undo. An uncertain delivery never justifies a repeat.

## Local references and speech

Carry the last mover’s coordinate frame only if the same member still exists on the selected layer at that position. Neighbor positions describe geometry and confer no authority. A model can report a blocked cell directly. Validate a distinct source and occupant on that layer, check the named coordinates and record only a rejected proposal. Do not offer a substitute destination. The preceding delivered refusal can resolve a follow-up for one turn.

When a delegated proposal is malformed, use the existing single revision. Use the same source and destination schema on revision. Retain every actual paint value independently of symbol role. A previous displacement by another member cannot constrain the allowed direction, distance or participant. Check the resulting proposal with the same occupancy and semantic validators before dispatch. The Runtime has no new decision to make.

Compute the latest translation’s change in distance to the grid center and edge neighbors on the committed layer for spoken explanations. No tactical conclusions follow from those facts alone. An unsupported caption for a single reversal can be rewritten once with measured endpoints and both restoration flags. A compound change must retain every effect. Rewriting cannot repeat the command.

### Progress and spatial review

Selection, delegated planning, repair and review use the same confirmed commands for the current layer generation. The model resolves whether the new request continues a sequence, edits one participant directly or leaves the drawing still. A resolved goal remains a proposal. It cannot replace the original request or promote a failed operation to a successful one.

For a direct translation, give the reviewer the proposed endpoint and measured relationships to stationary landmarks. Travel from the source and distance from a stationary landmark are different quantities. A member moving again cannot serve as its own stationary reference. A model-selected board boundary is an additional postcondition, independent of travel direction. Preserve a bound reference across repair and reject repeated geometry. Check the chosen relation against actual coordinates, alignment and occupancy. The reviewer retains its veto over the participant and other constraints. Runtime neither selects a meaning nor supplies another destination.

### Inference and repair

Only the initial unbound selection may retry stream setup. Limit setup to half the existing decision budget on that attempt. An open stream can use the full remaining time. A second serial inference has no extra time and no further authority. A selection failure still pauses active control. An undispatched operation supplies no evidence of missing capability, permissions or history.

For a single strict empty placement object, an existing grid, authorized population count, sealed call and absence of preview or prior repair permit one fresh geometry proposal. Unknown or duplicate fields are ineligible. The ordinary geometry, occupancy, authorization and delivery checks still apply.

## Consequences

A single historical outcome cannot reconstruct a workspace or account for every past turn. Repeated history reads do not extend retention. The record is independent of the eight live attempts and the full-text history. Clearing an expired record on access is logical expiry, not guaranteed erasure from storage media. The installed restart test checks the persisted record, actual no-op on the fresh host and the historical answer separately.

## Verification

[Checkpoint and selection tests](../../apps/orbd/infrastructure/realtime/cascade/movement_checkpoint_test.go) exercise stale publication, scope, lifetime and malformed records. [Store ownership](../../apps/orbd/internal/runtime/continuation_store_test.go) covers library changes. The [installed relay test](../../apps/orbd/integration/checkpoint_test.go) requires two real processes for each trial.
