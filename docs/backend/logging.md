# Logging

Orb uses Go's standard structured logger (`log/slog`).

## Configuration

- `apps/desktop/bootstrap/app.go` defaults to `slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})` when `Options.Log` is nil.
- Pass `*slog.Logger` into infrastructure adapters (`brain.Config.Log`, etc.) rather than printing with `fmt.Println` or `log.Printf` inside library packages.

## Levels

| Level | Use |
| --- | --- |
| `Debug` | Verbose wire traces, SSE chunk diagnostics, local development debugging |
| `Info` | Lifecycle milestones (startup, core ready, agent probe finished, session started/closed) |
| `Warn` | Recoverable degradation (fallback to preview mode, global shortcut unavailable, menu bar unavailable) |
| `Error` | Unhandled or failed operations with structured context (`"err", err`) |

## Privacy and secret redaction rules

1. **Never log secrets.** API keys, keychain outputs, OAuth tokens, Authorization headers, and secret-bearing CLI arguments must never appear in logs at any level. `infrastructure/keychain` scrubs stderr before returning errors; `infrastructure/borrow` redacts secret values before writing `borrowed.json`.
2. **Never log raw audio or user transcripts at `Info` level.** Voice buffers and spoken text stay out of default logs.
3. **Never log full ACP prompts or file contents at `Info` level.** Log session IDs, agent IDs, event kinds, and stop reasons instead.

## Drawing results

Cascade logs a rejected streamed drawing at the geometry validation stage with a local reason, representation, call count and number of acknowledged previews. A repaired draft produces no rejection warning. Arguments and geometry stay private.

In `computer.jsonl`, `preview_discard` identifies the original response and begin call by their trace hashes. The delivery flag records whether the discard reached the host without a transport error. A stale frame may have no effect. Check the separate final step for a confirmed drawing or explicit clear. Neither a preview timing nor a discard proves the final pixels.

The [drawing command](../decisions/054-drawing-commands.md) records a single `drawing_result` in the same trace for a resolved drawing or clear. Join on the response hash and, after final dispatch, the call hash. Preview calls have separate IDs. The operation, status and reason use closed vocabularies. `preview_acks` counts accepted preview updates and `repair_attempted` indicates an isolated geometry or palette correction before dispatch. An acknowledged preview may have been staged without a visible paint. A failed draft can have a completed spoken explanation. A confirmed drawing remains confirmed if speech later fails. No provider arguments, labels, paths, raw errors or unencoded IDs belong in these events.

For display ink steps, `translated` and `retired` identify a requested continuous move and withdrawal of an extra layer. Interpret these flags only alongside an accepted final step and its matched drawing result. They do not reveal positions, identities or speech. The host must acknowledge both requested effects. An older host missing the flags cannot confirm that change. A pre-dispatch correction can also repair a rejected member proposal. The structured warning at stage `canvas_report` records when a confirmed effect could not be described reliably. Its `unsupported` flag distinguishes a rejected report from other failures. It carries no draft text.

[Layer paint](../decisions/056-layer-paint.md) can fail before a host call. The drawing result distinguishes an invalid selection (`invalid_selection`), unavailable target or operation (`unavailable_edit`), a palette proposal that could not be applied (`unresolved_style`) and interrupted or failed palette generation (`style_generation`). No layer key, palette or transcript is required to trace these outcomes.

Grid placement failures distinguish an out-of-range address (`placement_bounds`), wrong row width (`placement_width`), invalid symbol length (`placement_symbol`), duplicate symbol positions within one proposal (`placement_conflict`), an address held by another confirmed layer (`placement_occupied`), a mismatch in the requested total (`placement_count`) and other invalid records (`placement_format`). These local reasons describe the rejected proposal. They do not include coordinates, symbol values or evidence of a particular model failure.

## Attempt and memory diagnostics

When computer tracing is enabled, `task_review` correlates a hashed response ID, first and last validation categories and the number of passive answer retries. It is emitted on an issue or retry. A category of `none` means no retained issue for that stage. Consult the matching scope and drawing result before inferring that any tool ran. A semantic veto is a model judgment. An absent receipt is not a negative acknowledgment.

`memory_search` records kind and counts of terms, matches and returned records. `memory_result` records the bounded operation and outcome with hashed correlation IDs. Never include lookup terms, retrieved content, drafts, raw proposals, user text, model credentials or actual tool IDs. Synthetic integration artifacts belong in the private, untracked trial directory.

When an undecidable selection triggers a safety pause before dispatch, `selection_failed` identifies the missing scope. The pause receipt, including uncertainty, is kept separately from the rejected request. History diagnostics include the number of eligible hits, returned user turns, saturation and the presence of source, subject or ordering constraints. No query, raw response or remembered text is required. [Historical movement results](../decisions/059-movement-history.md) belong to the local store, outside the trace.
