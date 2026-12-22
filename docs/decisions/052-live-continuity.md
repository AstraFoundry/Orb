# 052. Keep desktop work across interruptions and side conversations

## Status

Proposed for signed Mac acceptance. Extends [ADR 049](049-desktop-dialogue.md), [ADR 050](050-turn-authority.md) and [ADR 051](051-layered-ink.md).

## Context

The [continuity audit](../research/skydive-continuity-audit.md) found lost correction constraints, a wrong-window submission, a stale drawing reference and continued preview motion during a speech hold. A successful tool reply alone cannot identify which pixels or field value survived.

## Decision

- Capture a bounded reference at admission. Publish resolved restrictions before awaiting a tool and record verified application and surface identity when accepting an observation. Use a generation when transferring between spoken and typed sessions. A retired response cannot publish into the current one.
- Keep one foreground desktop task and a separate catalog of confirmed drawing layers. Side conversations, drawings and read-only inspections may temporarily leave the desktop task idle. Preserve its original expiry, search literal, terminal condition and restrictions. Expire the open question and any proposed submission attached to it. Explicitly returning to the task requires distinct action and target evidence from the current turn and a fresh matching view. A bare acknowledgment cannot supply both. The conversational model sees previous exchanges as historical data while work is paused. Stop, cancellation and expiry retire the reference. A new independent control request can supersede it.
- Cascade owns semantic selection. Copy evidence from the current request for changes to the requested outcome and keep quoted field data separate from instructions. Only a currently applicable question can turn assent into a continuation. The host and Runtime enforce typed bounds, fresh observations, local review, receipt correlation and delivery rules. Deduplicate provider call IDs within their response. Native providers supply separate literal and restriction evidence. A field-only task can focus or edit the field but cannot activate a submit control. Generic web inputs without a native search role require an unambiguous focused text field and normal host review.
- No approval, input handle, screen image or executable command moves between turns. Treat a canceled physical dispatch as uncertain. A private fingerprint rejects replay even when accessibility IDs change. A new, different correction needs a new view of the original surface. Where an edit receipt is missing or inconsistent, count only an exact UTF-8 prefix visible in that same field. Do not type a missing suffix automatically.
- Both composers signal takeover locally. Cancel old work and the review grant on the first nonblank draft, including during drawing playback. Serialize typed text and interrupts in the daemon. An interrupt retires unsent queued text and precedes any immediate correction. Clearing the draft does not revive old work. If selection fails while control is active, end control and sharing locally and keep independent committed artwork. The shortcut and double Escape remain independent of inference.
- Speech onset can wake the existing authorized window sampler. Coalesce samples in one slot and recheck surface, input, lease, capture age and protection before use. Native image sessions send changed pictures within their rate budget, skipping a busy conversation lane. Cascade can attach one matching foreground picture to an eligible request for either input modality. The host's per-session image grant and the model adapter's destination checks still apply. No work starts from partial words.
- Check the dispatch gate before every visible interpolated frame. Pause the animation clock during a hold. Preserve a child's own coordinate projection, literal label and confirmed geometry for style changes. A stale display invalidates the drawing reference. Window marks may survive unrelated pixel drift if their own regions still match. Physical input continues to require its original proof.
- Use local monotonic offsets for review, dispatch and successful paints, including late receipts. Widen cross-process timestamps by the unaccounted round-trip time. A dispatch attempt does not prove a resulting change.

## Consequences

Extra model decisions and foreground rechecks can increase latency. An ambiguous selection can end sharing even for an ordinary message. A changed window can require the user to restate the target. An uncertain operation can block a legitimate repeat. The design supports one active desktop reference alongside independent artwork, without a persistent stack of arbitrary application tasks.

## Alternatives considered

Replaying tool history would reuse expired permissions and expose old window contents. Rebuilding the entire scene on every request would change unrelated layers. Sending unrestricted video would exceed the scope of the active-window grant.

## References

[Skydive local observations](../research/skydive-continuity-audit.md#local-skydive-evidence) informed the separation of revisions, composing, input checks, picture freshness, layer progress and timing. These fields do not establish the original scheduler. Orb keeps its own receipt protocol, the Qwen Live Harness distinction between reference and authority, and the LiveKit clarification pattern described in [ADR 049](049-desktop-dialogue.md#references). See [verification](../quality/testing.md#live-task-continuity).
