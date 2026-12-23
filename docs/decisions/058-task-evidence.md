# ADR 058 · Carry attempts alongside confirmed changes

## Status

[ADR 061](061-scene-activity.md) supersedes earlier restrictions on shared positions and updates the delegated movement and recovery protocol. The decisions below describe the earlier contract.

Proposed

## Context

An edit that never reaches the display leaves no new canvas receipt. The next question may concern the rejection, the last successful change, or a decision to do nothing. A model reviewing or rewriting the first answer used to receive fewer facts than the selector. A rewrite could confidently describe an older success and lose the question. Separately, registered recall tools became unreachable when the selector offered only general conversation or an unrelated capability.

## Decision

Adapt the call and result pairing in [Codex](https://openai.com/index/unrolling-the-codex-agent-loop/) and the separation of progress from new instructions in [Anthropic's long-running harness](https://www.anthropic.com/research/effective-harnesses-for-long-running-agents). Keep Orb's in-process continuation and local receipts. A persisted replay of macOS input would cross authority and observation boundaries.

1. Keep a bounded attempt history alongside the confirmed scene. Each response generation owns at most one latest recorded outcome. Capture drawing validation and delivery, desktop observations and input status, delegation acceptance, posted notes and memory operations. Retain a short drawing request or eligible task reference where needed. Omit executable arguments, worker IDs, raw host errors, retrieved records, screenshots and app handles. Expire each attempt independently after three minutes and keep at most eight. Stop clears the history. A confirmed canvas clear retires drawing attempts. Superseded writers cannot publish.
2. Record local validation constraints and distinguish them from a model veto. An independent model call evaluates the proposed member changes against the catalog, request and activity before submission. Its closed verdict cannot choose a replacement or dispatch a tool. A single replan is allowed within the existing authority. Mechanical checks still enforce identity, placement, occupancy, permissions, and receipt pairing. The model can misjudge a convention. For a veto on a single resolved movement, retain the proposed origin and destination under an explicit non-execution label. This is evidence about a proposal, never proof the user's task was impossible.
3. Keep the immediately preceding tool-free exchange alongside active history. A decision to leave the scene alone can be the subject of a follow-up without producing any host event. Selection, answer, review and tool-free rewrite must share that reference. The passive projection omits successful command text, retains failure evidence and separates the last acknowledged members from reported claims. A retry of speech grants no edit authority. An unknown delivery cannot justify a blind retry.
4. Use model-selected, scoped retrieval for older evidence. Reuse Orb's Obelisk-style local search and selected Markdown library. Search, saved reads and explicit writes have distinct scopes. Runtime checks the issued scope, current-turn binding and arguments. It does not infer a new intent from the utterance. Memory never confers permission. No external index or replay of private tools is needed.
5. Evaluate every attempted run. Separate the installed executable, input delivery, measured effects, reported facts, and answer relevance. Archive failures even when a later attempt passes. A repeat count is part of the protocol, not a retry budget.

### Delegation and repair

An already populated arrangement may support a fresh step even if the last drawing completed. When exactly one confirmed collection is available, the selector may choose a delegated step with a resolved subject. Its planner receives the member catalog and vacancies. It can propose only an existing member ID and destination cell, with the same literal reference checks as an explicit edit. It cannot add, delete, recolor, reverse or replace an item. A speech transcript stays verbatim. Only the drawing proposal and verifier receive its interpretation as a hypothesis.

An occupied target ends that attempt. A narrowly scoped exception allows removal of a known unintended duplicate while moving the same original to that exact address. A different vacant cell requires another request. The reviewer cannot grant this exception.

For a single confirmed translation the speaker receives the displayed glyph and paint separately from Unicode registry names. A rejected description may be regenerated from verified endpoints alone. The speaker and verifier share a reduced description of a single translation, including a single reversal. Both receive the glyph, paint and measured motion without registry names or unrelated members. A compound correction cannot be reduced to one pair of addresses.

## Consequences

Short references survive a digression or input-mode switch within the lifetime. Older work requires fresh observation or a new, bounded lookup. The history is neither a complete event log nor a durable executable plan. The last outcome in a generation can supersede intermediate outcomes. A restart loses the active attempt state. [ADR 059](059-movement-history.md) preserves one non-executable historical outcome. Review costs model latency, and shared model biases can survive a second sample. Independent checks remain necessary.

## Alternatives considered

- Index every proposed change for replay. Stale proposals, private content and unauthorised actions would outlive their initiating turn.
- Rely solely on dialogue or the last receipt. Speech can be wrong and a refusal can have no receipt.
- Classify corrections with domain-specific phrases or implement an activity engine in Runtime. This couples authority to wording and fails on other activities and speech recognition errors.

## References

- [Task continuity research](../research/task-harness.md) and [Orb recall boundaries](../research/orb-memory-recall.md)
- [Live continuity](052-live-continuity.md), [drawing commands](054-drawing-commands.md), [confirmed motion](057-confirmed-motion.md)
- [Evaluation protocol](../quality/testing.md#installed-task-continuity-trials)
