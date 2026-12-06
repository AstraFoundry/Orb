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
