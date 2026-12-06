# API conventions

Orb's contracts are Go interfaces (`application.Orb` and `ports.go`), ACP JSON-RPC messages, and skill script envelopes.

## Go facade and port contracts

- **Non-blocking facade methods:** `Orb` methods return promptly. Long operations (probing agents, scanning borrowables, learning a skill, streaming a brain turn) run in goroutines and report progress through `State` updates.
- **Context cancellation:** Every port method that performs I/O or spawns work accepts `context.Context` as its first argument (`Start`, `Open`, `Speak`, `Stream`, `Warm`, `Check`, `Probe`, `Prompt`, `Learn`, `Run`, `Scan`, `Borrow`, `Fingerprint`).
- **Error wrapping:** Wrap internal errors with `fmt.Errorf("<pkg>: <op>: %w", err)` so callers can inspect causes with `errors.Is` / `errors.As`.
- **User-facing problems:** Never expose raw Go errors, HTTP status bodies, or JSON-RPC codes in the UI. Map them to short, plain sentences in domain `Problem` fields (see `infrastructure/acp/problem.go`).

## ACP wire conventions (`infrastructure/acp`)

- Speak stable **ACP protocol version 1** over newline-delimited JSON-RPC 2.0 on child stdin/stdout.
- Call only capabilities advertised by `initialize` (`loadSession`, `sessionCapabilities.resume`, `modes`, `configOptions`).
- Non-empty `authMethods` on `initialize` does not mean authentication failed; treat JSON-RPC `-32000` on `session/new` or `session/prompt` as `AgentNeedsAuth`.
- Permission responses return `{ "outcome": { "outcome": "selected", "optionId": "..." } }` or `{ "outcome": { "outcome": "cancelled" } }`.

## Skill script JSON envelope (`infrastructure/skills`)

Orb-authored skill scripts write one JSON envelope to stdout and diagnostics to stderr:

```json
{ "ok": true, "data": { } }
```

```json
{ "ok": false, "error": { "code": "auth_required", "message": "Sign in to continue.", "hint": "Open the site in Chrome." } }
```

Output is bounded (8 KiB cap in `infrastructure/skills`) so a verbose command cannot flood the brain context.
