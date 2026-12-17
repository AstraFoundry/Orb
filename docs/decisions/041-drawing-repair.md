# 041. Track drawing revisions independently of speech

## Status

Proposed. Implemented for Cascade's primary display annotations.

## Context

The [conversation repair study](../research/conversation-repair.md) reproduced identical next-turn inputs after a failed drawing attempt and a successful drawing with failed speech. The correct next actions differ. Storing private receipts as assistant dialogue also made them candidates for spoken replies.

## Decision

- Extend [visual context selection](039-model-visual-context.md) with a design, drawing relationship and optional spoken caption. The model understands additions, revisions, continuations and criticism. The host checks the effective scope. Adapt Rasa CALM's separation of correction and resumption and Qwen Live Harness's silent backend context to the existing session.
- Keep one unfinished request and the latest confirmed design in memory. Bind revisions to a private mark ID outside provider arguments. The desktop checks the display epoch and current mark. Hide the target during a replacement preview and restore it on cancellation. A new independent drawing must leave the old one alone.
- For single-tool selection and geometry requests, the Republic adapter sets required tool choice and lower sampling temperature on non-reasoning DeepSeek chat at its first-party endpoint. The [provider contract](https://api-docs.deepseek.com/api/create-chat-completion/) still requires argument validation. Conversation and other providers retain their sampling defaults.
- Treat final submission as uncertain until the matching host response. Update the committed state at receipt delivery. A synthesis failure cannot reopen the edit. A continuation cannot resume a submitted operation whose outcome remains unknown.
- Retain only the latest validated multicolor design geometry in the session for subsequent revisions. Send it only to the restricted geometry call for the same artwork. Keep it out of dialogue, the intent selector, speech and durable history. Drawing generation has no screen, window or input tools.
- Extend [progressive drawing](040-progressive-display-ink.md) with absolute elliptical arcs following [SVG 2 appendix B](https://www.w3.org/TR/SVG/implnote.html#ArcConversionEndpointToCenter). Bound each illustration to 64 colored records, 2,048 points and a 20 KiB path. Compatible geometry calls with unique IDs can describe parts of one illustration. Mixed operations fail together.
- For an invalid contour draft, allow one bounded model correction of the unpainted suffix before dispatch. A redundant closing brace can identify a draft for correction, never a valid action. Require strict schema validation and an unchanged scene prefix. Only confirmed output can release a drawing caption.
- Only public conversation enters assistant history. The stage of a voice failure can be logged without a transcript, raw model output or drawing data.

## Consequences

A revision or resumption may incur model cost. Visual fidelity still depends on generation. Replacement covers the latest whole illustration. Independent editing of arbitrary older parts remains outside this design. Native realtime providers keep their existing behavior.

## Alternatives considered

Adding matching phrases to the legacy drawing detector cannot recover missing state. Retrying after speech failure can duplicate an already committed operation. Always recapturing the desktop would add unrelated data to a freehand request.

## References

- [Implementation](../../apps/orbd/infrastructure/realtime/cascade/repair.go)
- [Verification](../quality/testing.md#drawing-repair)
