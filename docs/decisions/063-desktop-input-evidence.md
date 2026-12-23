# 063. Separate desktop input delivery from its effects

## Status

Proposed. Extends [035](035-front-window-control.md), [048](048-desktop-task-approval.md) and [058](058-task-evidence.md).

## Context

A focused macOS text area can expose a read-only accessibility value while accepting keyboard input. The value represents the transcript. Treating its mutability as proof of keyboard support blocked input before review. In the other direction, blindly typing into every focused text area could submit a pre-existing line. A later click, a regenerated answer or a changed screen cannot resolve which operations reached the app.

## Decision

Use the native focus and insertion point as a separate capability. Orb follows the distinction between input and observable effects in Skydive LiveTyping and keeps the window binding in the local host. An eligible keyboard surface keeps the read-only flag and hides its transcript in structured controls. The host checks the caret, field bounds, protection, front window and input generation. It holds the current line privately for the local review. The model cannot recreate that binding from JSON. A reviewed single-line insertion must match the full local echo. Return on this surface requires a second review bound to the verified line. Any loss of the binding invalidates submission. No application name grants this capability.

Use Codex-style pairing of action IDs and outputs. Each failed step carries a closed cause, delivery state and allowed recovery. The host can narrow recovery to a stop. Cascade can request a new proposal for unsent input, or refresh a still-bound window before asking the model to choose again. A failed filter can only trigger a read of the same window. A possibly dispatched input or a submission with hidden output permits a bound readback only. A veto or takeover ends the attempt. Retry budgets, scope and permission checks still apply. A new turn never inherits approval.

The model selects the scope. For example, preventing text entry can coexist with navigation. The tool schema and dispatcher enforce the same limit on typing and replacement. This limit alone does not forbid other operations or establish that any operation is authorized. Runtime checks protocol fields and current authority without classifying the utterance.

Adapt Qwen Live Harness's result-only turn for the explanation. Pass ordered operation facts, including earlier failures and verified progress, to a tool-free narrator and a separate reviewer. Filter evidence to avoid exposing raw controls, screenshots, submitted arguments or local identifiers in the activity record. A shortened answer gets a separate check before release. When a guarded answer cannot fit the speaking surface, use the existing revision budget to retain its qualifications. A rejected or missing report cannot authorize input or an unreviewed substitute. A terminal readout failure is a turn problem. It creates no synthetic assistant message. Keep explicit host safety notices and verified local status announcements distinct from model-generated explanations.

The bounded in-memory history preserves attempted operations, failed or unknown delivery and subsequent observations. It provides no live view, control identifier, or executable command. Observing a window after delivering a key cannot establish the effect of a hidden submission.

## Consequences

False refusals from conflating value mutation with keyboard input can be tested without an application exception. A transcript that cannot expose a usable insertion point remains unavailable. A later task may require a new user turn. The agent cannot verify an external program's output from an echo. Model selection, review and narration can still fail independently. Count each failure and keep missing turns in the planned denominator.

## Alternatives considered

Application allowlists would treat different windows of the same app alike. Replaying after an unknown dispatch could repeat a side effect. Using an earlier verified step as the final answer could conceal the last failure. Reading a hidden transcript to resolve uncertainty would extend the disclosure boundary.

## References

- [Desktop task approval](048-desktop-task-approval.md)
- [Live continuity](052-live-continuity.md)
- [Desktop input and evidence checks](../quality/testing.md#desktop-input-and-evidence-checks)
