# 046. Refresh a skipped desktop command without replaying input

## Status

Proposed for signed macOS acceptance. Extends [043](043-computer-targets.md) and [044](044-computer-continuation.md).

## Context

A foreground activation can precede a usable Accessibility window. A focused window can also disappear briefly after one successful read. A combined takeover and screen-change result lost this distinction. In a separate case, reusing a button ID after a layout change could press the wrong button.

## Decision

Adapt the [Skydive client findings](../research/skydive-ink-live.md) to Orb's local Accessibility controls. The Mac decides what evidence is current and what input it may deliver. Cascade gives the model a fresh view to decide what remains.

- After a verified launch, read immediately. For a pending focused window or empty controls, check the expected foreground owner, input generation, display revision and cancellation around each new read. Bind the native lookup to the same owner before walking its tree. Schedule waits of 40, 80, 160 and then at most 240 ms within a 1.5 second budget per read sequence. Calls in progress can add time. Use the same checks for ordinary input preflight. Keep full target comparison after waiting.
- Only a known pre-dispatch miss in the same eligible window can return `stale_context`. Retire the frame, discard the dependent edit plan, expire earlier targets and acquire a fresh observation within the existing step budget. The tool runtime counts consecutive misses. A second miss without intervening progress stops input. A delivered step resets that count, so a later target can independently require re-observation. Cascade has no separate per-response refresh limit. Check the app, window ID, dialog and usable controls. Ask the model to verify prior effects and propose a new step. Require the usual review for every new proposal.
- Stop on a conflicting user intervention, cancellation, refusal, lost owner, or uncertain delivery. Keep protected views, dialogs, visual proof failures and file captures outside automatic stale-command recovery. A bound observation cannot start a stopped session.
- Distinguish pointer motion from key and modifier input and from click, drag and scroll events. Additional quiet periods for previously observed activity are 120 ms before pointer presses and drag starts, 160 ms after keys for keyboard and pointer presses or drag starts, and 240 ms after clicks, drags or scrolling for physical actions. Use the largest applicable remaining wait. These are Orb defaults. Fresh conflicting activity still revokes pending input. Double Escape still ends control.

## Consequences and alternatives

A fixed launch delay would penalize a ready window and leave identity unchecked. Replaying the old action might reverse an earlier toggle. Re-observation preserves the user's request but costs one read and may require another decision and review. Continuous changes can still stop the turn. See [the comparison and limitations](../quality/duplex/recovery/README.md).
