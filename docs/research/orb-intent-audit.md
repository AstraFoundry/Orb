# Orb intent audit, 2026-12-17

## What failed

A user asked for a tower in a picture, then referred to it without naming it again. The previous code treated a named circle request as a literal caption or window name. A tower can be clearly visible with no matching text. A generic follow-up could lose the subject and reach a foreground window operation. Orb excludes its own controls from that external window path. This explains why keeping Orb in front could prevent a read even when main-display access worked.

Source inspection and replay establish these failure paths with high confidence. The saved conversation lacks a complete set of per-action receipts. The original picture was unavailable. The exact operation in every historical turn and the identity of the object in that picture remain unresolved.

## Skydive evidence ledger

The installed ChatGPT 26.1212.42035 build 42895 contains Skydive 26.1214.1002552. The arm64 helper under `Contents/Resources/Skydive.app/Contents/MacOS/Skydive` has SHA-256 `1d88c39b3933e46e785f795099e91bcd0ac0dd39a18489d3a60d681844266493`. It matches the [existing research index](skydive-ink-live.json).

- E1 is REA Mach-O inspection `ev_f90d229444d297e1d31bdfd3f84806d540c60d030b2323dc1aaf9915ed8e935d`.
- E2 is REA native dispatch metadata `ev_4bd2eacfd5a14070a65d73035ba9f5959ffac43322c5494b18fd4b4fd93cbf2e`. The Objective-C sample was limited to 64 entries. Deep string search was unavailable.
- E3 is a separate read of Swift field descriptors on that same image. Offsets below are file offsets. They can be checked against the descriptor names and relative field records. The local investigation directory holds the evidence export and descriptor listing.

| Question | Evidence and status | Boundary |
| --- | --- | --- |
| Does the client represent display and window targets separately? | Answered, high confidence. E1 and E3. `DesktopDrawingOverlay` at `0xe87098` has target, panel and tracking. `Target` at `0xe87150` has display and window. | The fields alone do not determine the default surface. |
| Can the client associate commands, images and prior context? | Answered for the data structures, high confidence. E3. `PromptMetadata` at `0xe7476c` includes recentCommands and drawingContext. `Picture` at `0xe75cc4` contains ntp, observation and inspection. `Update` at `0xe8aa08` contains command and inputVideoCaptureNTPMilliseconds. `InkPreview` at `0xe77f80` includes picture, progress and ink. | The field relationships support separating context from a fresh frame. Runtime retention and matching logic remain unknown. |
| What prompt or classifier selects those paths? | Unresolved. E1–E3 and the [command path](skydive-ink-live.md#the-command-path) establish client representations only. | No server prompt or proof that Skydive has zero language heuristics was recovered. |

[ADR 039](../decisions/039-model-visual-context.md) documents Orb's implementation choices. The context tool, image rectangle protocol and local tile verification are Orb decisions.

## Repository findings

The search covered production Go code in the desktop, daemon and core, QTA support, native host code and embedded scripts. It included regexes, substring tests, literal reply tables, speech boundaries and tool routing. The table follows the consequential matches to their callers. It excludes presentation copy, identifiers, generated assets, third-party dependencies and ordinary protocol parsing.

| Area | Previous risk | Change and verification |
| --- | --- | --- |
| [Visual scope](../../apps/orbd/infrastructure/realtime/cascade/context.go) | Words about a screen could trigger window priming or preselect a read. Complaints could block a new request in the same turn. | Select from the current request and separate recent dialogue before acquiring pixels. Conceptual questions and feedback get no tools. The current request determines the action. Test with both a scripted provider and a live model. |
| [Display annotation](../../apps/orbd/internal/runtime/annotation.go) | Named objects were treated as labels. Short follow-ups could lose the target. | Separate pictured objects, exact text, named windows, standalone ink and clear. Retain a short receipt and subject, publish history before completion and require a fresh frame for a new mark. Test actual pixels and reject stale or ambiguous evidence. |
| [Worker selection](../../apps/orbd/infrastructure/realtime/cascade/cascade.go) | A verb plus four matching bytes of a worker name could trigger a canned reply before inference. | Remove the prefix shortcut. Let the model use the catalog. Validate the worker against registered names and require a final instruction for handoff, updates and cancellation. |
| [Interruption](../../apps/orbd/infrastructure/realtime/cascade/desktop.go) | A generic continuation could renew an interrupted Save. | Require a fresh Save request. The host still checks the current edit and local review. Tests cover cancellation and continuation. |
| [Decision replies](../../packages/core/task/words.go) | Normalization could convert a quoted or interrogative approval into a grant. | Preserve ambiguous punctuation and reject these forms. The direct reply helper is an optional path. This finding does not establish a historical grant. |
| [Memory](../../packages/core/memory/extract.go) | A matching phrase in one turn could unlock unrelated preference edits across the session. Other languages were missed. | Require each proposed change to cite a complete retained user turn. Validate kind, document, sensitive data and edit bounds independently. A genuine quote can still be misunderstood. |
| [Feed](../../apps/desktop/ui/shared/runtime/feed_preferences.go) | A parallel raw-text parser guessed verbs and durations despite an existing structured tool. | Accept only typed changes, validate limits and expiry, then require the reader to apply the preview. Exercise the page tool and QTA preference cases. |
| [Signals](../../apps/orbd/infrastructure/plugins/signals.go) | A mention of an error in a shortened result counted as failure. A keyword in speech counted as correction. | Evaluate the original top-level result. Record a model-supplied correction only when available. Neither metric dispatches work. |

## Boundaries retained

- [Realtime limits](../../packages/core/realtime/routing.go) enforce explicit revocation and single-window scope. Providers without the separate selector retain conservative handoff restrictions. Native realtime models choose tools directly. Scope heuristics can still be too restrictive.
- [Desktop guards](../../packages/core/realtime/guidance.go) narrow guidance, keyboard, recording, capture and Save. Short stop commands must work without waiting for inference. Local approval, input review, ownership, exact request IDs and operation receipts remain authoritative. Paired Undo continuation requires a fresh partial-undo receipt. Switch acknowledgments require verified state.
- Voice activity, echo correction and brief acknowledgments during playback influence which speech reaches a turn. These remain timing or recognition heuristics. Return briefings still filter some no-change phrases and use the first eligible fact in balanced mode. These filters affect presentation and cannot start a task.
- Existing source grants, topic filters, recall ranking, plugin declarations and deduplication use literal comparisons. They enforce configured rules or rank content. They do not interpret a new voice instruction as authority.

## Reproduction and limits

See the [macOS test commands](../quality/testing.md#front-window-control-on-macos). A real model run initially chose another display read when the requested outcome changed back to a mark. After separating current input from history and publishing the settled turn before completion, three consecutive live fixture runs produced two verified rings, a fresh intervening read and no capture for a conceptual question. Synthetic tests do not establish recognition accuracy on the missing historical scene, an arbitrary desktop, other providers, multiple monitors or real microphone input.
