# 050. Separate semantic selection from tool enforcement

## Status

Proposed for signed macOS acceptance. Extends [desktop dialogue](049-desktop-dialogue.md).

## Context

A search term can look like a command, a prohibition, a question or a request to create a file. Independent phrase lists in the provider, runtime and delivery layer disagreed on these cases. A fixed question could also leave the next turn with no pending decision.

## Decision

- Cascade selects a tool family and restrictions before planning. A user-requested save, snapshot or recording requires verbatim, bounded evidence in this turn. The runtime validates the source, schema, tool family, operation, app binding and consistency across calls. It does not classify the transcript. Evidence establishes provenance only. Actual review, protected fields, host permissions, fresh targets and delivery checks remain mandatory.
- A provider without the selector supplies a structured mode, current request span and nested action for scoped operations. Computer steps carry keyboard restrictions and file operation evidence from the initial observation onward. Invalid proposals have no action authority. These envelopes are private to dispatch. Ordinary adapters still receive their original argument objects.
- A correction or clarification can carry a restriction forward. It cannot recover an earlier file operation or approval. A failed guidance target can produce a tool-free question bound to the same app and guidance scope. A prerequisite has a separate resume decision. A paused save has no automatic retry.
- A separate, non-executing readback decision evaluates a draft against categories of matched receipts, including current label numbers that occur in the draft. When only a changed navigation preview is available, classify the isolated draft and allow only static labels or page details. This decision cannot add a tool, retry an action, or reinterpret user authority. Invalid verdicts withhold the draft. A withheld question cannot become a pending task.
- Overlap classification is independent of tool routing. Cascade may classify a final transcript while playback is ducked. Uncertainty gives the floor to the user. Awaiting an answer or action takes priority. Proactive updates preserve the start of the source text and may quote a grounded follow-up.

## Consequences

Classification and readback add model latency and can err. A model can misclassify even a correctly copied span. Keep authorization and outcome verification independent. Older native providers that ignore the new required fields will lose access to scoped operations. No prior action is replayed to compensate for a failed response.

## Alternatives and references

[Qwen Live Harness and LiveKit](049-desktop-dialogue.md#references) separate available actions from candidate-bound answers. Orb adopts those boundaries with its own transient Go turn state and host receipts. Extending phrase lists would leave the same ambiguity in quotations, names and multilingual requests. See the [verification commands](../quality/testing.md#desktop-dialogue-and-browser-navigation).
