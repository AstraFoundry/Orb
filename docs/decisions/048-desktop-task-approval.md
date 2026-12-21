# 048. Reuse browser approval within one request and recover from skipped input

## Status

Proposed for signed macOS acceptance. Extends [046](046-desktop-recovery.md) and [047](047-setup-navigation.md).

## Context

A dynamic page can invalidate multiple targets before a click. The previous two-miss cutoff ended the task even when no input had left the Mac. A single-step decision also expired whenever the agent had to find another target. Outside desktop control, ordinary translations could trigger an action-claim guard. An empty final model response after a tool call could leave the user without a reply.

## Decision

The host decides whether an input can be sent. The agent decides what remains after each fresh observation.

- Mint a private scope for a user turn in the daemon. Offer **Browse for this task** on an eligible browser step or a launch with follow-up work. Bind the local decision to that scope, browser bundle and three-minute maximum. Recheck every proposal, including replacements. Keep the existing single-step choice and standing preference independent.
- Limit the grant to routine navigation, verified search and eligible document links. Match search terms to words supplied by the user. Check native field identity, focus, previous value and the edited value before allowing Return. Resolve a link's destination locally and hit-test the bound control at dispatch. Keep destination URLs out of the model's control list. Require separate review for ordinary buttons, edits, ambiguous destinations and file creation.
- On a confirmed skip, retire the frame and any dependent plan. Reobserve only the eligible original window and request a fresh proposal within the turn budget. On delayed navigation, read the new results without resubmitting. On possible delivery, limit recovery to verification. Never infer permission from an accessibility label or reuse an uncertain input. A refusal, takeover or lost binding stops input.
- Use structured setup results to request an advertised read-only settings destination. An eligible unstarted request can survive a user-confirmed continuation, with fresh permission checks. Keep unavailable agents distinct from unknown names.
- Keep ordinary speech separate from desktop claims. Reject serialized tool records before display or synthesis. A missing readout can use the existing evidence in a tool-free turn. Report only matched local progress if that fails. Preserve a completed foreground caption on speech failure. A rejected rewrite can be revised and reviewed before any edit. A mark with a question can receive a separate explanation.

## Consequences

A routine search can span several actions and stale views under one local decision. A new request needs fresh authority. Real browser accessibility trees vary. A redirect, search suggestion or nonstandard field can still require review. A verified local dispatch cannot establish a remote account change.

## Alternatives considered

A persistent blanket grant would cover unrelated requests. Replaying the previous command could toggle an already changed control. A fixed retry count could terminate an otherwise recoverable search. The existing bounded loop and a new observation preserve both the intent and the host's ability to refuse.

## References

- Static local inspection of ChatGPT for Mac 26.1215.41732, bundled CUA helper in `targets/mac/computer-use-policy.js` and `click.js`. Orb adapts its scoped policy check to a shorter lifetime.
- Static local inspection of Skydive 26.1217.1002610, command and review result types and the stale-context dispatch path. See [Skydive client research](../research/skydive-ink-live.md). Neither client inspection establishes server-side behavior.
- Qwen Live Harness result-only narration and Orca native Accessibility target selection. Orb retains its existing Go tool protocol and local checks.
- [Regression and acceptance procedures](../quality/testing.md#browser-approval-and-result-delivery).
