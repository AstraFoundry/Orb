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

The [drawing command](../decisions/054-drawing-commands.md) records a single `drawing_result` in the same trace for a resolved drawing or clear. Join on the response hash and, after final dispatch, the call hash. Preview calls have separate IDs. The operation, status and reason use closed vocabularies. `preview_acks` counts accepted preview updates and `repair_attempted` indicates an isolated geometry correction or a grid palette correction before dispatch. An acknowledged preview may have been staged without a visible paint. A failed draft can have a completed spoken explanation. A confirmed drawing remains confirmed if speech later fails. No provider arguments, labels, paths, raw errors or unencoded IDs belong in these events.

Grid placement failures distinguish an out-of-range address (`placement_bounds`), wrong row width (`placement_width`), invalid symbol length (`placement_symbol`), duplicate symbol positions within one proposal (`placement_conflict`), an address held by another confirmed layer (`placement_occupied`), a mismatch in the requested total (`placement_count`) and other invalid records (`placement_format`). These local reasons describe the rejected proposal. They do not include coordinates, symbol values or evidence of a particular model failure.
