# API conventions

Orb's contracts are Go interfaces (`application.Orb` and `ports.go`), ACP JSON-RPC messages, and skill script envelopes.

## Go facade and port contracts

- **Non-blocking facade methods:** `Orb` methods return promptly. Long operations (probing agents, scanning borrowables, learning a skill, streaming a brain turn) run in goroutines and report progress through `State` updates.
- **Context cancellation:** Every port method that performs I/O or spawns work accepts `context.Context` as its first argument (`Start`, `Open`, `Speak`, `Stream`, `Warm`, `Check`, `Probe`, `Prompt`, `Learn`, `Run`, `Scan`, `Borrow`, `Fingerprint`).
- **Error wrapping:** Wrap internal errors with `fmt.Errorf("<pkg>: <op>: %w", err)` so callers can inspect causes with `errors.Is` / `errors.As`.
- **User-facing problems:** Never expose raw Go errors, HTTP status bodies, or JSON-RPC codes in the UI. Map them to short, plain sentences in domain `Problem` fields (see `infrastructure/acp/problem.go`).

## ACP wire conventions (`infrastructure/acp`)

The live [gateway adapter](../../apps/orbd/infrastructure/gateway/acp/) uses advertised capabilities. A backend session ID is distinct from Orb's branch ID.

**How does a new ACP connection handle a protected operation?** · [Sequence · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
sequenceDiagram
    autonumber
    participant M as Main Agent
    participant G as ACP adapter
    participant A as Agent process
    participant P as Permission owner
    M->>G: Dispatch branch work
    G->>A: initialize
    A-->>G: Capabilities and auth methods
    alt Fresh branch
        G->>A: session/new
    else Supported continuation
        G->>A: Load or resume saved session
    end
    G->>A: session/prompt
    loop During execution
        A-->>G: session/update
        opt Protected operation
            A->>G: session/request_permission
            G->>P: Resolve scoped request
            P-->>G: Option or cancellation
            G-->>A: Reply to original request
        end
    end
    A-->>G: Prompt result
    G-->>M: Outcome
```

Updates arrive during the prompt. The permission answer goes back to the requesting process before the protected operation can proceed.

[`acp/adapter.go`](../../apps/orbd/infrastructure/gateway/acp/adapter.go) · [`RequestPermission`](../../apps/orbd/infrastructure/gateway/acp/client.go#L109)

- Speak stable **ACP protocol version 1** over newline-delimited JSON-RPC 2.0 on child stdin/stdout.
- Call only capabilities advertised by `initialize` (`loadSession`, `sessionCapabilities.resume`, `modes`, `configOptions`).
- Non-empty `authMethods` on `initialize` does not mean authentication failed; treat JSON-RPC `-32000` on `session/new` or `session/prompt` as `AgentNeedsAuth`.
- Permission responses return `{ "outcome": { "outcome": "selected", "optionId": "..." } }` or `{ "outcome": { "outcome": "cancelled" } }`.

## Skill script JSON envelope (`infrastructure/skills`)

**What reaches the model after a command runs?** · [Runtime · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TD
    C["Selected command"] -->|command spec| S["Check script path"]
    S -->|Valid| A["Encode arguments as JSON"]
    A -->|JSON arguments| R["Run interpreter with deadline"]
    R -->|Bounded stdout| P["Parse envelope"]
    R -->|Process error| E["Report failure"]
    P -->|Success| D["Return data"]
    P -->|Invalid or failed| E
```

The service passes JSON arguments to a bounded process. Only a successful envelope produces result data.

[`runScript`](../../apps/orbd/infrastructure/skills/skills.go#L238)

This is the [command skill runner](../../apps/orbd/infrastructure/skills/skills.go). Procedural Markdown skills follow a separate loading path.

Orb-authored skill scripts write one JSON envelope to stdout and diagnostics to stderr:

```json
{ "ok": true, "data": { } }
```

```json
{ "ok": false, "error": { "code": "auth_required", "message": "Sign in to continue.", "hint": "Open the site in Chrome." } }
```

Output is bounded (8 KiB cap in `infrastructure/skills`) so a verbose command cannot flood the brain context.
