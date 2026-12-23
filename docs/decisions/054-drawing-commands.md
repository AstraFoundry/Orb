# 054. Bind a drawing to one submission and one result

## Status

[ADR 061](061-scene-activity.md) supersedes earlier restrictions on shared positions and updates the delegated movement and recovery protocol. The decisions below describe the earlier contract.

Proposed. Verified with synthetic streams, the runtime and an in-memory DisplayBoard.

## Context

A successful clear leaves an empty confirmed scene. If a subsequent drawing produces a preview and then fails before submission, cleanup restores that empty scene. The incident log establishes that sequence but lacks the rejected geometry. In separate controlled runs, the previous byte comparison rejected a complete, unchanged proposal when its provider reserialized JSON. A separate shortcut for announcing success accepted some mismatched receipts.

The reference is the local arm64 Skydive client, version 26.1217.1002610, Mach-O UUID `E019DD73-15A3-34E9-A16D-E2254CE0B79A`. Static inspection identified the following behaviors at offsets from the image base.

- Batch progression at `0x26d384` and terminal ID insertion at `0x35b78c` precede completion. Consuming an ID alone cannot establish a successful result.
- The call at `0x3615c8` checks style and an ordered prefix of point strings at `0xb69788`. Playback at `0xac8d38` tracks previewed points separately and slices the remaining suffix. Cancellation at `0x35bf2c` checks the preview ID.
- Invalid commands and stale context take separate result branches at `0x361720` and `0x361660`. The client writes a correlated command result at `0x26a090` and checks pending input at `0x26d4d0`. These checks reveal neither remote prompts nor server retry behavior. Cleanup of active playback does not establish which pixels survived.

Qwen Live Harness separates task results and active generations in its live session orchestrator. Its task transport does not define a compatible display projection. Orb retains its existing scene validator, playback, display leases and bounded diagnostics. Only the observable client behavior informs the command protocol.

## Decision

1. Collect provider fragments by tool and call ID. Only the first part owns a preview. Seal a batch once, require an explicit end for streamed fragments and check every streamed part against the ordered terminal batch. A complete single tool call delivered without fragments may end at channel close. A missing fragment suffix cannot be inferred.
2. Compare complete typed values. JSON whitespace, equivalent escapes and object key order can change. A path can append points or whole contours while preserving its original ordered prefix. A label must match completely. Reject duplicate keys, mixed operations, changed identity, points, colors, fills, lifts or order. Compare an explicitly addressed single symbol in the canonical row encoding from [ADR 053](053-object-edits.md). A complete row must specify every column. Never infer a column from an abbreviated row. Compare all editable record fields even when two projections happen to look alike. Validate the projected cumulative stroke again in the scene. The host already plays only the unshown distance and commits the final scene atomically.
3. Allow at most one isolated geometry correction before dispatch. For malformed coordinates or freehand contours, bind the replacements to their invalid slots and retain valid siblings. A symbol record can group many items by row and color. For those records, constrain the correction by the number of remaining symbols and check unique occupancy. A malformed draft can require a different number of rows. Preserve every acknowledged position. A single-color fragment of a requested multicolor drawing can receive missing contours. Aggregate geometry failures can revise an unpreviewed suffix. Revalidate the whole result. Never repair an identity conflict, rejected preview or interrupted stream. No tools for observation or input are available to the correction. Never replay an uncertain submission.
4. Allocate a fresh local dispatch ID independent of the provider ID. Bind the response, ink ID, expected sequence and layer version before dispatch. A synchronous desktop reply contains status and optional timing. The runtime adds the ink ID and sequence from the pending request. Cascade accepts only the matching status, ID, sequence and finish flag. Clear has a separate status-only receipt. Both the layer catalog and the spoken reveal consume the same terminal result.
5. Keep one private result for the next selection in this session. Confirmed, failed, skipped, cancelled and unknown have different implications. A failed pre-dispatch drawing may be explicitly resumed. A stale target retires old references. Unconfirmed submissions do not grant replay authority. A fresh correction to a still-valid version remains subject to host revalidation. Voice interruption cannot change an already known result. Log only bounded result categories, counts and hashed correlation IDs.

## Consequences

A formatting-only change costs no extra model call. Invalid proposals can still lose the provisional strokes. Retaining them as confirmed art would grant edit authority for work the host never committed. [Retained replacements](055-retained-shapes.md) are staged without painting a preview, including a change to one shape. A receipt provides no proof of visual quality, intended subject, perceptible colors, or continued visibility.

## Alternatives considered

Raw argument equality caused avoidable rollbacks. Comparing only the rendered endpoints would miss a changed order or object boundary. Automatically retrying after a missing receipt could draw twice. A subject-specific template would leave other requests exposed to the same failures.

## References

- [Progressive display ink](040-progressive-display-ink.md) and [layered ink](051-layered-ink.md)
- [Skydive playback research](../research/skydive-ink-live.md)
- [Command validation](../../apps/orbd/infrastructure/realtime/cascade/drawing_command.go), [results](../../apps/orbd/infrastructure/realtime/cascade/drawing_result.go) and [display playback](../../apps/desktop/infrastructure/computer/display_playback.go)
- [Offline drawing checks](../quality/testing.md#drawing-command-lifecycle)
