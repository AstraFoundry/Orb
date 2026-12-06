# ACP and mounting local coding agents

Date: 2026-12-06. Checked against the Agent Client Protocol repo (`main` commit `69b215b69a`, 2026-12-04), schema package changelog **1.22.0** (2026-11-23), npm, and a live stdio probe on this Mac. Lody source is `lodyai/lody` `main` (pushed 2026-12-05).

Orb mounts the user's existing coding agents over ACP. It keeps its own session ids and titles, routes follow-ups, and speaks the results. This note is the wire contract, how Lody already does that job, what the installed agents actually speak, and where their MCP servers, skills, and rules live.

## Sources

- Protocol: [agentclientprotocol.com](https://agentclientprotocol.com/protocol/v1/overview), schema in [agentclientprotocol/agent-client-protocol](https://github.com/agentclientprotocol/agent-client-protocol) `schema/v1/schema.json` and `schema/v1/meta.json`. v2 is Preview: [protocol/v2/overview](https://agentclientprotocol.com/protocol/v2/overview).
- TypeScript SDK: [`@agentclientprotocol/sdk`](https://www.npmjs.com/package/@agentclientprotocol/sdk) **2.12.1** (published 2026-12-03), repo [agentclientprotocol/typescript-sdk](https://github.com/agentclientprotocol/typescript-sdk). The default export is stable ACP **v1**, `PROTOCOL_VERSION === 1`.
- The old package `@zed-industries/agent-client-protocol` **0.4.5** is deprecated and renamed to `@agentclientprotocol/sdk`.
- Registry the editors consume: `https://cdn.agentclientprotocol.com/registry/v1/latest/registry.json` (last-modified 2026-12-05).
- Lody: [github.com/lodyai/lody](https://github.com/lodyai/lody). Installed app: `/Applications/Lody.app`.
- Probe: `.workspace/experiments/acp/probe.ts`, transcripts in `.workspace/experiments/acp/logs/`, summary in `logs/matrix.json`. SDK resolved at runtime was 2.12.1. Prompt: `Reply with exactly: pong`. Working directory: `.workspace/experiments/acp/sandbox`. Permission requests were rejected. `fs/write_text_file` and `terminal/*` were refused. No agent asked for either during this ping.

## 1. The protocol as of today

ACP is JSON-RPC 2.0. The editor is the **client**. The coding agent is the **agent**. The usual transport is newline-delimited JSON on the agent's stdin/stdout ([transports](https://agentclientprotocol.com/protocol/v1/transports)). One JSON value per line. Batches are rejected.

Stable v1 method names come from `schema/v1/meta.json` (protocol version **1**):

| Direction | Method | Kind |
| --- | --- | --- |
| client → agent | `initialize` | request |
| client → agent | `authenticate` | request |
| client → agent | `logout` | request |
| client → agent | `session/new` | request |
| client → agent | `session/load` | request |
| client → agent | `session/list` | request |
| client → agent | `session/delete` | request |
| client → agent | `session/resume` | request |
| client → agent | `session/close` | request |
| client → agent | `session/set_mode` | request |
| client → agent | `session/set_config_option` | request |
| client → agent | `session/prompt` | request |
| client → agent | `session/cancel` | notification |
| agent → client | `session/request_permission` | request |
| agent → client | `session/update` | notification |
| agent → client | `fs/read_text_file` | request |
| agent → client | `fs/write_text_file` | request |
| agent → client | `terminal/create` | request |
| agent → client | `terminal/output` | request |
| agent → client | `terminal/release` | request |
| agent → client | `terminal/wait_for_exit` | request |
| agent → client | `terminal/kill` | request |
| agent → client | `elicitation/create` | request |
| agent → client | `elicitation/complete` | request |
| either | `$/cancel_request` | notification |

There is **no `session/set_model` method** in v1 or v2 schema (`set_model` occurs zero times in `schema/v1/schema.json` and `schema/v2/schema.json`). Models are a session config option whose `category` is `"model"`, changed with `session/set_config_option`. Modes have both the older `session/set_mode` and a config option whose `category` is `"mode"`. Agents on this Mac expose one or the other, sometimes both (see the matrix).

### Capability negotiation

`initialize` is the first call. The client sends the newest protocol version it implements, plus the capabilities it will actually serve. The agent answers with that version when it supports it, otherwise with the newest version it supports, plus `agentCapabilities` and `authMethods`.

```json
{
  "jsonrpc": "2.0",
  "id": 0,
  "method": "initialize",
  "params": {
    "protocolVersion": 1,
    "clientInfo": { "name": "orb", "version": "0.0.1" },
    "clientCapabilities": {
      "fs": { "readTextFile": true, "writeTextFile": true },
      "terminal": true,
      "plan": {}
    }
  }
}
```

```json
{
  "jsonrpc": "2.0",
  "id": 0,
  "result": {
    "protocolVersion": 1,
    "agentCapabilities": {
      "loadSession": true,
      "promptCapabilities": { "image": true, "audio": false, "embeddedContext": true },
      "mcpCapabilities": { "http": true, "sse": false },
      "sessionCapabilities": { "list": {}, "resume": {}, "close": {} }
    },
    "agentInfo": { "name": "example", "version": "1.2.3" },
    "authMethods": [{ "id": "login", "name": "Log in" }]
  }
}
```

Rules that matter for a client:

- Omitted or `null` means "not advertised." An empty object (`{}`) means "supported, no extra options." The probe saw both: Cursor advertises `sessionCapabilities.list` as `{}`; Gemini CLI 0.57 leaves `sessionCapabilities` null and only sets the older `loadSession: true`.
- `clientCapabilities.fs.readTextFile` / `writeTextFile` gate `fs/read_text_file` and `fs/write_text_file`. `terminal: true` means the client implements every `terminal/*` method. The probe advertised both as off.
- `clientCapabilities.plan: {}` means the client accepts `plan_update` and `plan_removed`. The legacy `plan` session update is separate and was already stable.
- `agentCapabilities.loadSession` gates `session/load`. `sessionCapabilities.list`, `resume`, `close`, `delete`, `additionalDirectories`, and `systemPrompt` gate those fields and methods. Call only what was advertised.
- `promptCapabilities.image`, `audio`, and `embeddedContext` gate those content blocks inside `session/prompt`. Every agent must accept `text` and `resource_link`.
- `authMethods[].type` is `"terminal"` or omitted (`"agent"`). Terminal auth is a program the client spawns itself. The client does not pass that method id to `authenticate`. Agent auth is `authenticate` with `{ "methodId": "..." }` and an empty result object.

v2 (Preview, SDK import `@agentclientprotocol/sdk/experimental/v2`) is a different handshake: `initialize` with `protocolVersion: 2` expects `result.info.name` and `result.info.version`. Lody tries v2 first and, on a v1 body or JSON-RPC `-32022` / `-32602` / `-32600`, detaches the stream and continues as v1 (`apps/cli/src/agent/drivers/negotiate-connection.ts`). Every agent in the probe answered **protocol version 1**. v2 also drops `session/load`, `session/set_mode`, `authenticate`, and the client `fs/*` and `terminal/*` methods. Their replacements are `session/resume`, `session/set_config_option`, `auth/login`, and `auth/logout`. v2 adds `tool_call/cancel` and `terminal/cancel` as agent methods, because the agent owns the tools.

### Session lifecycle

`session/new` (required: `cwd` absolute, `mcpServers` array):

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "session/new",
  "params": {
    "cwd": "/Users/steven/code/orb",
    "mcpServers": [],
    "additionalDirectories": ["/Users/steven/code/other"],
    "systemPrompt": {
      "mode": "append",
      "content": [{ "type": "text", "text": "Prefer small diffs." }]
    }
  }
}
```

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "result": {
    "sessionId": "s1",
    "modes": {
      "currentModeId": "agent",
      "availableModes": [{ "id": "agent", "name": "Agent", "description": "Edits files" }]
    },
    "configOptions": [
      {
        "id": "model",
        "name": "Model",
        "category": "model",
        "type": "select",
        "currentValue": "gpt-6.2-sol",
        "options": [{ "value": "gpt-6.2-sol", "name": "gpt-6.2-sol" }]
      }
    ]
  }
}
```

`session/load` (required: `sessionId`, `cwd`, `mcpServers`) replays the session from the start and returns the same `modes` / `configOptions` shape, with both optional. `session/resume` reattaches without that replay. `session/list` takes optional `cwd` and `cursor` and returns `{ "sessions": [ { "sessionId", "cwd", "title", "updatedAt" } ], "nextCursor" }`. `session/close` and `session/delete` take `{ "sessionId" }`.

`session/prompt` (required: `sessionId`, `prompt` as `ContentBlock[]`):

```json
{
  "jsonrpc": "2.0",
  "id": 2,
  "method": "session/prompt",
  "params": {
    "sessionId": "s1",
    "prompt": [{ "type": "text", "text": "Reply with exactly: pong" }]
  }
}
```

```json
{
  "jsonrpc": "2.0",
  "id": 2,
  "result": { "stopReason": "end_turn" }
}
```

`stopReason` is one of `end_turn`, `max_tokens`, `max_turn_requests`, `refusal`, `cancelled`. `cancelled` is what the agent returns after a `session/cancel` notification:

```json
{ "jsonrpc": "2.0", "method": "session/cancel", "params": { "sessionId": "s1" } }
```

`session/set_mode`:

```json
{
  "jsonrpc": "2.0",
  "id": 3,
  "method": "session/set_mode",
  "params": { "sessionId": "s1", "modeId": "plan" }
}
```

`session/set_config_option` is how a model id is set. In SDK 2.12.1 the params are `{ sessionId, configId }` plus either `{ "type": "boolean", "value": false }` or `{ "value": "<option value>" }`. The schema crate's dispatch test sends the select form as `{ "sessionId": "s1", "configId": "mode", "type": "id", "value": "code" }` and the response as `{ "configOptions": [] }`. Config `category` is `mode`, `model`, `model_config`, `speed`, `thought_level`, or any other string. Clients must tolerate a missing or unknown category.

### Content blocks

A content block is a discriminated union on `type` ([content](https://agentclientprotocol.com/protocol/v1/content)):

| `type` | Required fields | Prompt gate |
| --- | --- | --- |
| `text` | `text` | always |
| `image` | `data` (base64), `mimeType` | `promptCapabilities.image` |
| `audio` | `data`, `mimeType` | `promptCapabilities.audio` |
| `resource_link` | `uri`, `name` | always |
| `resource` | `resource` (`text` or blob contents) | `promptCapabilities.embeddedContext` |

Clients should render `text` as Markdown.

### `session/update`

Notifications use `method: "session/update"` and `params: { sessionId, update }`. `update.sessionUpdate` is the variant. Stable variants in the schema:

| `sessionUpdate` | Payload |
| --- | --- |
| `user_message_chunk` | `{ content: ContentBlock, messageId? }` |
| `agent_message_chunk` | same |
| `agent_thought_chunk` | same |
| `tool_call` | a `ToolCall` (below) |
| `tool_call_update` | a `ToolCallUpdate` |
| `plan` | `{ entries: PlanEntry[] }` — replace the whole checklist |
| `plan_update` | `{ planId, plan }` where `plan.type` is `items` or `markdown`. Requires client `plan` capability |
| `plan_removed` | `{ planId }` |
| `available_commands_update` | `{ availableCommands: [...] }` |
| `current_mode_update` | `{ currentModeId }` |
| `config_option_update` | `{ configOptions: [...] }` full replacement |
| `session_info_update` | `{ title?, updatedAt? }` partial |
| `usage_update` | context window and cost |
| `notice` | user-visible text that is not transcript history |
| `compaction_update` | a compaction record |
| `compaction_summary_chunk` | one content block of the retained summary |
| `subagent_update` | a child session owned by this session |
| `session_message` | upsert of a transcript message |
| `session_message_chunk` | one block appended to a transcript message |

Exact tool-call shapes from the schema and the v1 dispatch tests:

```json
{
  "jsonrpc": "2.0",
  "method": "session/update",
  "params": {
    "sessionId": "s1",
    "update": {
      "sessionUpdate": "tool_call",
      "toolCallId": "t1",
      "title": "Run tests",
      "kind": "execute",
      "status": "pending"
    }
  }
}
```

```json
{
  "jsonrpc": "2.0",
  "method": "session/update",
  "params": {
    "sessionId": "s1",
    "update": {
      "sessionUpdate": "tool_call_update",
      "toolCallId": "t1",
      "status": "in_progress"
    }
  }
}
```

`ToolCall` requires `toolCallId` and `title`. Optional: `name`, `kind`, `status`, `content`, `locations`, `rawInput`, `rawOutput`. `ToolCallUpdate` requires only `toolCallId`; every other field replaces that part of the call. `kind` is `read`, `edit`, `delete`, `move`, `search`, `execute`, `think`, `fetch`, `switch_mode`, or `other`. `status` is `pending`, `in_progress`, `completed`, or `failed`. Tool-call content items are `{ "type": "content", "content": ContentBlock }`, `{ "type": "diff", ... }`, `{ "type": "terminal", "terminalId": "..." }`, or `{ "type": "session", ... }` for a subagent.

A plan entry requires `content`, `priority` (`high` | `medium` | `low`), and `status` (`pending` | `in_progress` | `completed`). The agent sends the full entry list on every `plan` update. The client replaces its checklist.

Cursor's live turn for the ping looked like this (abridged, from `logs/cursor-agent.ndjson.log`):

```json
{ "sessionUpdate": "session_info_update", "title": "Pong" }
{ "sessionUpdate": "available_commands_update", "availableCommands": [] }
{ "sessionUpdate": "agent_thought_chunk", "content": { "type": "text", "text": "The user wants me to reply with exactly \"pong\"." } }
{ "sessionUpdate": "agent_message_chunk", "content": { "type": "text", "text": "pong" } }
```

The thought arrived as three small chunks. The visible answer was one chunk. First update was 1.6s after the prompt; first answer text was 22.7s.

### Permissions, files, terminals

v1 `session/request_permission` requires `sessionId`, `toolCall` (a `ToolCallUpdate`), and `options`:

```json
{
  "jsonrpc": "2.0",
  "id": 4,
  "method": "session/request_permission",
  "params": {
    "sessionId": "s1",
    "toolCall": { "toolCallId": "t1", "title": "Run tests", "kind": "execute", "status": "pending" },
    "options": [
      { "optionId": "allow", "name": "Allow", "kind": "allow_once" },
      { "optionId": "deny", "name": "Reject", "kind": "reject_once" }
    ]
  }
}
```

`kind` is `allow_once`, `allow_always`, `reject_once`, or `reject_always`. The client returns one of:

```json
{ "outcome": { "outcome": "selected", "optionId": "deny" } }
```

```json
{ "outcome": { "outcome": "cancelled" } }
```

v2 replaces `toolCall` with `title`, optional `description`, and a `subject` (`tool_call` or `command`). The outcome object is the same idea. The probe selected `reject_once` when present, otherwise `cancelled`. None of the eight agents asked during this ping.

`fs/read_text_file` requires `sessionId` and absolute `path`, optional 1-based `line` and `limit`. Result is `{ "content": "..." }`. `fs/write_text_file` requires `sessionId`, `path`, and `content`, and returns `{}`.

`terminal/create` requires `sessionId` and `command`, optional `args`, `env` (`[{ "name", "value" }]`), `cwd`, `outputByteLimit`. Result is `{ "terminalId" }`. `terminal/output` returns `{ "output", "truncated", "exitStatus"? }`. `terminal/wait_for_exit` returns `{ "exitCode"?, "signal"? }`. `terminal/release` and `terminal/kill` return `{}`.

MCP servers passed on `session/new` / `session/load` are a union. Stdio has no `type` and requires `name`, `command` (absolute), `args`, `env`. HTTP is `{ "type": "http", "name", "url", "headers" }`. SSE is `{ "type": "sse", ... }`. Header and env values are secrets. The schema says a stdio `command` must be an absolute path; several agents on this Mac still accept a bare `npx`.

## 2. SDK

Install `npm install @agentclientprotocol/sdk@2.12.1`.

| Import | What it is |
| --- | --- |
| `@agentclientprotocol/sdk` | Stable v1. Use this. |
| `@agentclientprotocol/sdk/unstable` | v1 plus unstable methods |
| `@agentclientprotocol/sdk/experimental/v2` | v2 Preview |
| `@agentclientprotocol/sdk/experimental/v2/unstable` | v2 plus unstable |

The client pattern in `src/examples/client.ts` (and in the probe) is:

```ts
import * as acp from "@agentclientprotocol/sdk";

const stream = acp.ndJsonStream(writableToAgentStdin, readableFromAgentStdout);
await acp.client({ name: "orb" })
  .onRequest(acp.methods.client.session.requestPermission, handler)
  .onRequest(acp.methods.client.fs.readTextFile, handler)
  .onRequest(acp.methods.client.fs.writeTextFile, handler)
  .connectWith(stream, async (ctx) => {
    const init = await ctx.request(acp.methods.agent.initialize, {
      protocolVersion: acp.PROTOCOL_VERSION,
      clientCapabilities: { fs: { readTextFile: true, writeTextFile: true }, terminal: true },
    });
    const session = await ctx.buildSession({ cwd, mcpServers: [] }).start();
    const turn = session.prompt("Reply with exactly: pong");
    for (;;) {
      const message = await session.nextUpdate();
      if (message.kind === "stop") break; // message.stopReason, message.response
      // message.update is the SessionUpdate
    }
    await turn;
  });
```

`session.prompt` resolves with the `PromptResponse` and also enqueues a `kind: "stop"` update, so a reader loop and the prompt promise observe the same end. Method constants live on `acp.methods.agent` and `acp.methods.client` and match the table above, including `session.setConfigOption` → `session/set_config_option`. There is no `setModel` constant.

Related official adapters, newer than what this Mac has installed: `@agentclientprotocol/codex-acp` 2.13.0 and `@agentclientprotocol/claude-agent-acp` 0.115.0.

## 3. How Lody mounts agents

Lody is an Electron app plus a daemon. The ACP client lives in `apps/cli/src/agent/`. It does not scrape `PATH` for arbitrary binaries. It ships a catalog and resolves a launch for each catalog id.

### Discovery

`scripts/generate-acp-registry.mjs` downloads `https://cdn.agentclientprotocol.com/registry/v1/latest/registry.json` and writes `packages/shared/src/acp/registry-generated.ts`. A few ids are removed from discovery and re-added as builtins or local commands (`EXCLUDED_REMOTE_REGISTRY_AGENT_IDS`): `antigravity-acp`, `claude-acp`, `codex-acp`, `kimi`, `kimi-code`, `grok-build`, `pi-acp`, `devin`, `dimcode`, and others. Local PATH entries are hard-coded in that generator:

| Id | Command |
| --- | --- |
| `cursor` | `cursor-agent acp` |
| `opencode` | `opencode acp` |
| `gemini` | `npx @google/gemini-cli@<pin> --acp` |
| `qwen-code` | `npx @qwen-code/qwen-code@<pin> --acp --experimental-skills` (registry pin 0.28.4) |
| `goose` | `goose --acp=true` |

`apps/cli/src/agent/setting.ts` then overlays builtins. The launches Orb cares about:

| Lody agent | What it spawns |
| --- | --- |
| `antigravity` | Managed `agy acp --process-per-session --disable-telemetry`, env `AGY_CLI_DISABLE_AUTO_UPDATE=true`. Login is `agy acp --login`. |
| `kimi` | Managed `kimi acp`. Login appends `--login`. Env `KIMI_CODE_NO_AUTO_UPDATE=1`. A user `kimiPath` override is allowed. Registry ids `kimi` and `kimi-code` stay as `local: { command: "kimi", args: ["acp"] }` for already-stored sessions. |
| `claude` | Node plus the bundled `claude-acp` adapter, env `CLAUDE_CODE_EXECUTABLE` pointing at a managed Claude Code binary. Login is that binary's `auth login --claudeai`, not ACP. |
| `codex` | Node plus the bundled `codex-acp` adapter, with `-c shell_environment_policy.ignore_default_excludes=true` and `-c features.goals=true`. Env `CODEX_PATH`. Login is `codex login --device-auth`. |
| `cursor`, `opencode` | The local command above. PATH search also looks in `~/.local/bin`, `~/bin`, `~/.claude/local`, and for Kimi `~/.kimi-code/bin`. |

Availability is "the catalog entry resolves and the version probe (`--version` / `-v` / `-V`) succeeds," plus a capability cache keyed by agent identity and binary version (`acp-capabilities.ts`). A refresh the user asked for also calls `session/set_config_option` once per advertised model (60s cap each) so the UI can show per-model options. Slash commands are whatever `available_commands_update` arrives within 2s of `session/new`.

npx launches use `--prefer-offline`. A poisoned cache is deleted and retried. Lody's note on this is explicit: the previous `--prefer-online` made every cold start wait on the network.

### Spawn and the wire driver

`spawnAcpProcess` (`acp-runner.ts`) starts the command in its own process group with stdin/stdout/stderr pipes, `cwd` set to the session workdir. It strips `ELECTRON_RUN_AS_NODE` so a desktop launch does not turn the agent into an Electron-as-Node process. Shutdown ends stdin first (codex-acp stops its child when stdin closes), then SIGTERM to the process group, then SIGKILL.

`createAcpClient` builds an `AgentClient` and calls `startSession(stream, workdir, resumeSessionId)`. `negotiateWireDriverOnStream` tries v2 `initialize` through a detachable stream valve and falls back to v1 without losing bytes already read. The negotiated version is cached per `(agentIdentity, version)`.

`AgentClient.startSession` (`agent-client.ts`, around the `shouldLoad` / `shouldResume` block):

- v2 resume uses `session/resume` (reattach).
- v1 resume uses `session/load` (replay from the start) when `agentCapabilities.loadSession` is true.
- Kimi and Pi are the exception: `prefersV1ResumeOverLoad` in `drivers/v1/quirks/v1-provider-quirks.ts` forces `session/resume` so load does not replay the transcript into the UI.
- Codex mode switches call legacy `session/set_mode` (`usesLegacyV1ProtocolSetMode`) instead of `session/set_config_option`.
- If the stored id is set and the agent advertised neither load nor resume, Lody throws `ACP_RESUME_UNSUPPORTED` and does not silently start a blank session.
- Antigravity gets `fs.realpath` on the cwd, because agy compares edit paths against the raw cwd and a symlinked workdir looks out of bounds.
- Grok's client `terminal` capability defaults off so the adapter runs commands itself. Grok's always-approve policy auto-picks `allow_once`, never `allow_always`.

Each ACP process is tied to one Lody session. Antigravity is explicitly `--process-per-session`. Auxiliary processes (capability probe, title agent) are killed when they finish; they are not returned to a pool.

### Persistence, titles, many sessions

The id the UI uses is a Lody session id (`uuid` created in `createAcpClient` when the caller did not pass one). The agent's `sessionId` is stored beside it (`acpSessionId`). Titles are owned by that record. `session_info_update.title` and a small title-generator agent update it (`onSessionTitleUpdate`). The architecture note is `2026-09-08-acp-owned-session-titles`. History is written once, into Lody's local repo (Loro), from the `session/update` stream. ACP `session/list` is a capability Lody can read; it is not the sidebar.

The sidebar (`packages/components`, described in `.agents/docs/components-sidebar-session-tree.md`) is a tree of those Lody sessions: pinned, workspace, and updated groupings, plus an "opened by" edge when one session created another. Child tabs share a machine and workspace; opened-by sessions stay first-class rows. Desktop tabs live in `SessionTabBar`. A waiting permission outranks the working spinner on the tab's status slot, because a permission request is also "live."

Resume passes the stored `acpSessionId` back into `startSession` as `resumeSessionId`. Fork is a separate path and is rejected when both resume and fork are set.

### Permissions

`specs/permission-requests.md` is the product contract:

- One surface, in the composer, not a second dialog. The heading and the option labels are the agent's words.
- The subject shows the full command and cwd, or each file path once, or the tool title.
- The suggested button is the first `reject_once` when the provider marks `defaultToNo` or lists a refusal first. Otherwise it is the first `allow_once`. `allow_always` is never the suggestion.
- Escape picks `reject_once` and never `reject_always`. Enter on the composer itself does not answer, so a message the user was typing cannot approve the prompt that just replaced it.
- Several requests queue. The UI shows one and says which of how many.
- A failed delivery stays on screen and stays answerable.

The handler is `onRequestPermission` on `CreateAcpClientOptions`, wired to `session/request_permission`. Ask-user elicitation shares that queue.

## 4. Live probe

Command matrix and raw NDJSON: `.workspace/experiments/acp/logs/`. `exit 143` / `SIGTERM` on a finished turn is the probe killing the process group after `stopReason`, not the agent crashing. Success means `stopReason === "end_turn"` and the joined `agent_message_chunk` text trims to `pong`.

Installed versions, which lag the registry pins Lody generated (Gemini registry pin 0.71.1, OpenCode 2.4.1, Qwen Code 0.28.4, Kimi managed by Lody at 2.7.3):

| Agent | Spawn that worked | Binary | Version |
| --- | --- | --- | --- |
| Cursor | `cursor-agent acp` | `~/.local/share/cursor-agent/versions/2026.12.04-3564be9/cursor-agent` | 2026.12.04-3564be9 |
| Antigravity | `agy acp` | `~/.local/bin/agy` | 1.5.25 |
| Claude | `claude-code-acp` (no args) | `@zed-industries/claude-code-acp` on Node 22 | 0.16.2 |
| Codex | `codex-acp` (no args) | `@zed-industries/codex-acp` on Node 22 | 0.9.3 |
| Gemini | `gemini --acp` | `@google/gemini-cli` on Node 24 | 0.57.0 |
| OpenCode | `opencode acp` | `~/.opencode/bin/opencode` | 2.0.32 |
| Kimi | `kimi acp` | `~/.kimi-code/bin/kimi` | 0.39.1 |
| Qwen | `qwen --experimental-acp` | `@qwen-code/qwen-code` 0.0.7 on Node 22 | 0.0.7 |

Flag notes, from `--help` on this machine:

- Gemini: `--acp` is the current flag. `--experimental-acp` is still accepted and marked deprecated.
- Qwen 0.0.7 only has `--experimental-acp`. The ACP registry's 0.28.4 package uses `--acp`. This Mac is on the old flag.
- Kimi: `kimi acp`. `--login` runs device-code login and exits. Optional `--region mainland-cn|global`.
- agy: `agy acp`. Extra flags worth knowing later: `--process-per-session`, `--login`, `--dangerously-skip-permissions`, `--add-dir`.
- `claude-code-acp` and `codex-acp` are the servers themselves. `codex-acp -c key=value` overrides `~/.codex/config.toml`. The probe passed no `-c`.

### Capability matrix

Times are milliseconds from `session/prompt` to the first `session/update`, and to the first `agent_message_chunk`. "Auth advertised" means `initialize` returned a non-empty `authMethods`. "Auth blocked" means a later call returned JSON-RPC `-32000`.

| Agent | Proto | Auth advertised | Auth blocked the ping | loadSession | list | Modes | Models | First update | First text | Exact pong |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| cursor-agent | 1 | `cursor_login` (agent) | no | yes, and `session/load` of the new id succeeded | yes, 18 sessions, no cursor | `agent` / `plan` / `ask`, also a `mode` config option | config `model`, current `grok-4.6[effort=high,fast=true]`, 40+ choices | 1567 | 22737 | yes |
| agy | 1 | four Google methods (agent) | no | yes, load succeeded | yes, plus `resume`, `close`, `fork`, `additionalDirectories` | `default`, `accept-edits`, `auto`, `plan` | `gemini-4-neon` (8 choices) and `thought_level=high` | 142 | 2423 | no |
| claude-code-acp | 1 | `claude-login` (agent) | yes, on `session/prompt` | yes (advertised; load not reached) | yes, page size 50, `nextCursor` set | `default`, `acceptEdits`, `plan`, `dontAsk`, `bypassPermissions` on the `modes` object. `configOptions` was `[]` | none in the new-session body | 17 (commands only) | none | no |
| codex-acp | 1 | chatgpt / `CODEX_API_KEY` / `OPENAI_API_KEY` | no | yes (advertised; load not reached) | yes, 1 session | `read-only`, `auto` (current), `full-access`. Config id `mode` is labeled "Approval Preset" | `gpt-6.2-sol` plus 4 other ids | 8 | none | no |
| gemini | 1 | oauth, API key, Vertex, gateway | product block, `-32000` | yes | not advertised (`sessionCapabilities` null) | not reached | not reached | none | none | no |
| opencode | 1 | `opencode-login` (agent) | no | yes, load succeeded (`modes` null, 3 config options) | yes, 89 sessions, opaque `nextCursor` | config `mode`: `build` (current) / `plan`. No `modes` object | 498 select values, current `opencode/subq-savant-1.4-free`. `effort`: low / high / max / default | 3 | 3323 | yes |
| kimi | 1 | `login`, **type `terminal`** | yes, on `session/new` | yes | yes, 88 sessions, and this worked before auth | not reached | not reached | none | none | no |
| qwen | — | — | — | — | — | — | — | — | — | no |

### Per-agent quirks

**Cursor.** `agentInfo` was null. It still completed the turn, set the title to `Pong` with `session_info_update` before any text, and advertised 99 commands. `session/list` is global: the page included sessions whose `cwd` is `~/code/telo`, not the sandbox. `promptCapabilities.embeddedContext` is false; images are on. `mcpCapabilities` allows http and sse. Thought text is streamed in tiny chunks, and the answer can lag the first update by about twenty seconds. That is the backchannel window.

**agy.** Speaks a rich v1: load, list, resume, close, fork, additional directories, embedded context. `session/load` worked. The turn ended with `end_turn` and the text `FAILED_PRECONDITION (code 400): User location is not supported for the API use.` Protocol success, model failure. `mcpCapabilities` was null even though agy has MCP config on disk (section 5); this server did not advertise ACP-side MCP transports. Auth methods are listed while the user is already logged in, same as Cursor and OpenCode. Lody realpath's the cwd for this agent; the probe used a non-symlinked sandbox path.

**claude-code-acp.** Two runs.

1. With the parent environment left intact, `session/new` returned `-32603` and stderr said: "Claude Code cannot be launched inside another Claude Code session. Nested sessions share runtime resources and will crash all active sessions. To bypass this check, unset the CLAUDECODE environment variable." This process had `CLAUDECODE` set (the desktop host). Transcript: `logs/claude-code-acp.nested.ndjson.log`. `session/list` had already succeeded.
2. With `CLAUDECODE` removed, `session/new` succeeded (`sessionId` assigned, five modes, 78 commands). `session/prompt` then returned `-32000` `Authentication required`. The desktop session's credentials did not satisfy the adapter. `authenticate` with `claude-login` is the next step, and it is interactive (`claude /login`). Transcript: `logs/claude-code-acp.ndjson.log`.

Modes arrived on `result.modes`, and `configOptions` was empty. This build wants `session/set_mode`, which matches the shape Lody special-cases for Codex and which this Claude adapter shares. `sessionCapabilities` advertises `fork`, `list`, and `resume`, plus the legacy `loadSession: true`. List is paged (`nextCursor` decoded is `{"offset":50}`).

**codex-acp.** Handshake, list, and `session/new` worked. Current approval preset is `auto` (labeled Default). Prompt failed at 11s with `-32603` and `data.codex_error_info: "usage_limit_exceeded"` (ChatGPT usage limit, reset time in the message). The adapter wraps a product error as an internal JSON-RPC error. `mcpCapabilities.sse` is false; http is true. Images and embedded context are on.

**gemini.** `initialize` works and advertises `loadSession`, image, audio, and embedded context, http and sse MCP. The next call (`session/new`, JSON-RPC id 1) returns `-32000`: "This client is no longer supported for Gemini Code Assist for individuals. To continue using Gemini, please migrate to the Antigravity suite of products." `~/.gemini/settings.json` has `selectedAuthType: "oauth-personal"`, so this is an eligibility rejection of CLI 0.57, not a missing login. Treat `agy` as the Gemini-family agent on this Mac. Audio support is unique in the matrix.

**opencode.** Clean pong in 3.3s. The richest session capabilities in the set: list, load, resume, close, delete, fork, additional directories. `session/load` succeeded. Modes are a config option (`build` / `plan`), not the `modes` object. The model select has **498** values; the probe's saved summary keeps 40 names and the raw `session/new` result in the log has the full list. List pages with a base64 cursor. `agentInfo` is `{ name: "OpenCode", version: "2.0.32" }`.

**kimi.** `initialize` and `session/list` work without login (88 local sessions). `session/new` returns `-32000` `Authentication required` immediately. The only auth method has `"type": "terminal"`, id `login`, which means the client must spawn `kimi acp --login` as a side process and must not send `authenticate`. The probe did not advertise `clientCapabilities.auth.terminal`, and Kimi advertised the terminal method anyway. `loadSession` is true and `sessionCapabilities.resume` is also set, which is why Lody prefers resume for Kimi: load would replay history. This build is 0.39.1; Lody vendors a patched 2.7.3. Re-probe after upgrading before trusting resume-vs-load.

**qwen.** The process started and never wrote a JSON-RPC message. At 6s, stderr said `Error connecting to MCP server 'context7': Connection failed ... MCP error -32000: Connection closed`. At 25s the probe killed it. `~/.qwen/settings.json` lists several MCP servers (section 5), and this old ACP build appears to dial them during startup before it answers `initialize`. The file is also not strict JSON (a `//` comment), which a strict parser will reject. Upgrading toward registry 0.28.4 (`--acp`) is a prerequisite for a fair protocol test.

No agent issued `session/request_permission`, `fs/*`, or `terminal/*` for this prompt. The permission path is specified and implemented in Lody; it is not exercised by a one-line ping.

## 5. Config on this Mac, and a normalized import

Secrets below are described by key name only. Several files store live tokens in `env`, `headers`, or even inside a command argument string. An importer copies names and command shape, and puts secret values in the keychain. It does not write them into logs, prompts, or this document.

Shared skill layout, confirmed on disk: a directory of `<skill-name>/SKILL.md` with YAML frontmatter. Required keys seen everywhere: `name`, `description`. Often also `version` and `metadata`. Body is Markdown. Lody's table (`packages/shared/src/acp/skills.ts`) matches the directories below and adds project-level `.agents/skills` and `.claude/skills`.

### Claude Code

| Kind | Path | Format |
| --- | --- | --- |
| MCP, user | `~/.claude.json` key `mcpServers` | JSON object keyed by server name. Stdio: `command`, `args`, `env`, optional `type: "stdio"`. HTTP: `type: "http"`, `url`, `headers`. 7 servers on this machine (firecrawl, pencil, magic, context7, deepwiki, mobbin, rea). |
| MCP, per project | `~/.claude.json` `projects[<absolute path>].mcpServers` | Same object. 7 of 48 project entries have it. Also `enabledMcpjsonServers` / `disabledMcpjsonServers`. |
| Settings | `~/.claude/settings.json` | JSON. This file only has `theme` and `switchModelsOnFlag`. |
| Permission rules | `~/.claude/settings.local.json` | `{ "permissions": { "allow": ["Bash(npm install:*)", ...], "deny": [] } }`. |
| Alternate provider profile | `~/.claude/settings.deepseek.json` | JSON. `env` keys include `ANTHROPIC_BASE_URL`, `ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_MODEL`, and the opus/sonnet/haiku defaults. `providers` is a map whose values hold `apiKey`. `hooks` maps event names (`UserPromptSubmit`, `Stop`, `PostToolUse`, `PermissionRequest`, ...) to handlers. This file is not the default profile. |
| Skills | `~/.claude/skills/<name>/SKILL.md` | 74 skill directories. |
| Rules | `~/.claude/rules/*.md` | One file, `context7.md`, plain Markdown, no frontmatter. `~/.claude/CLAUDE.md` exists and is empty. `~/.claude/commands` and `~/.claude/agents` are empty. |
| Model | not a single user field | The running model is session state plus env (`ANTHROPIC_MODEL` in the deepseek profile). `~/.claude.json` also has caches (`modelAccessCache`, `additionalModelOptionsCache`) that are client bookkeeping. |

### Codex

| Kind | Path | Format |
| --- | --- | --- |
| MCP and model | `~/.codex/config.toml` | TOML. Top level: `model` (`gpt-6.2-sol`), `model_provider` (`custom`), `model_reasoning_effort` (`medium`). |
| MCP | `[mcp_servers.<name>]` | 13 servers. Stdio uses `command`, `args`, optional `cwd`, `enabled`, `env`, `env_vars`. HTTP uses `url`, optional `type = "http"`, `headers`, and a duplicate `http_headers` table. `enabled = false` is set on some. |
| Providers | `[model_providers.<id>]` | `kimi`, `deepseek`, `custom`. Fields: `name`, `model`, `base_url`, `wire_api`, `supports_websockets`. `auth` is a command table that runs `/usr/bin/security find-generic-password` against a keychain item. The API key is not in the file. |
| Instructions | `~/.codex/AGENTS.md` | Markdown. |
| Skills | `~/.codex/skills/<name>/SKILL.md` | User skills plus `~/.codex/skills/.system` for Codex's own. Frontmatter `name`, `description`. |
| Project trust | `[projects."<path>"]` | `trust_level` only, on the first entry inspected. |
| Hooks | `[hooks]` | Present; subtable `state`. |

### Cursor

| Kind | Path | Format |
| --- | --- | --- |
| MCP | `~/.cursor/mcp.json` | `{ "mcpServers": { "<name>": { "command", "args" } or { "type": "http", "url", "headers"? } } }`. 7 servers. |
| ACP model pin | `~/.cursor/acp-config.json` | `{ "selectedModelVariantId": "grok-4.6[effort=high,fast=true]" }`. The same string is the ACP config option value. |
| CLI model and policy | `~/.cursor/cli-config.json` | JSON. `model.modelId`, `selectedModel.modelId` plus `parameters[]` of `{ id, value }`, `modelParameters` keyed by model, `approvalMode`, `permissions.allow` / `deny`, `sandbox`. `authInfo` is credentials. |
| Rules | `~/.cursor/rules/*.mdc` | One file, `context7.mdc`, frontmatter `alwaysApply: true`, then Markdown. |
| Skills | `~/.cursor/skills/<name>/SKILL.md` | One skill, `context7-mcp`. |
| ACP sessions | `~/.cursor/acp-sessions/` | Cursor's own session store. Orb should keep its own ids and only store the ACP `sessionId` Cursor returns. |

### Gemini CLI

| Kind | Path | Format |
| --- | --- | --- |
| MCP, hooks, auth type | `~/.gemini/settings.json` | JSON. `mcpServers` (one stdio server, pencil, with `command`, `args`, `env`, `timeout`). `selectedAuthType`: `oauth-personal`. `hooks.BeforeAgent` / `AfterAgent` / `AfterTool` are lists of `{ hooks: [{ type: "command", command }] }`. |
| Skills | none at `~/.gemini/skills` | Lody also looks at `~/.agents/skills` and project `.gemini/skills`. |
| Instructions | `~/.gemini/GEMINI.md` | Not present. |
| Account | `~/.gemini/oauth_creds.json` | Credentials. Do not import. |
| Model | not in settings.json | ACP would have exposed it on `session/new`. This CLI never got that far. |

### Antigravity (`agy`)

| Kind | Path | Format |
| --- | --- | --- |
| MCP launch config | `~/.gemini/config/mcp_config.json` | `{ "mcpServers": { "plaud": { "url": "https://mcp.plaud.ai/mcp" } } }`. |
| Cached MCP tool schemas | `~/.gemini/antigravity/mcp/<server>/*.json` and `~/.gemini/antigravity-cli/mcp/<server>/*.json` | One JSON file per tool: `name`, `description`, `parameters` (JSON Schema). These are discovered tool descriptors, not server launch records. Names include migrated Cursor servers (context7, Mobbin, shipswift, beui, playwright, rea). |
| Settings | `~/.gemini/antigravity-cli/settings.json` | `{ "trustedWorkspaces": [ ... ] }`. |
| Skills | `~/.gemini/config/skills/<name>/SKILL.md` and `~/.gemini/antigravity-cli/builtin/skills` | User skill `blog-writing`. Builtins ship with the CLI. Lody also scans project `.agents/skills` and `.agent/skills`. |
| Model | ACP, not a static file | Probe: config option `model` = `gemini-4-neon`, plus `thought_level`. |
| Conversations | `~/.gemini/antigravity/conversations`, `~/.gemini/antigravity-cli/conversations` | agy's own store. Resume goes through ACP `session/load` or `session/resume`, not by reading these directories. |

### OpenCode

| Kind | Path | Format |
| --- | --- | --- |
| MCP | `~/.config/opencode/opencode.json` | JSON with `$schema`. Key `mcp`, map of servers. `type: "remote"` has `url`, `headers`, `enabled`. `type: "local"` has `command` as a **string array** (argv), `enabled`. 7 servers. |
| Instructions | `~/.config/opencode/AGENTS.md` | Markdown, same Context7 text as Codex. |
| Skills | no `~/.config/opencode/skills` | User skills that OpenCode shares are in `~/.agents/skills` (73 directories). Lody also registers `.opencode/skills`, `~/.config/opencode/skills`, and `~/.claude/skills` for this agent. |
| Recent models | `~/.local/state/opencode/model.json` | `{ "recent": [ { "providerID", "modelID" }, ... ] }`. The live catalog is the ACP model select (498 values). |
| Auth | `~/.local/share/opencode/auth.json` | Credentials. Do not import. |

The local Magic server stores its API key inside a `command` argument (`API_KEY="..."`), not under `env` or `headers`. A redactor that only walks those two keys will leak it. Scan argument strings.

### Kimi

| Kind | Path | Format |
| --- | --- | --- |
| Model and providers | `~/.kimi-code/config.toml` | TOML. `default_model` = `kimi-code/k3`. `default_plan_mode` = false. `[models."<id>"]` has `provider`, `model`, `max_context_size`, `capabilities`, `display_name`, `support_efforts`, `default_effort`. `[providers."managed:kimi-code"]` has `type`, `base_url`, `api_key`, `oauth`. `extra_skill_dirs` = `[]`. |
| MCP | `~/.kimi-code/mcp.json` | `{ "mcpServers": { ... } }`. Inconsistent discriminators: `type: "stdio"`, or `transport: "stdio"`, or a bare `url` with neither. 4 servers. |
| Legacy | `~/.kimi/config.toml` | Older TOML (`default_model`, `mcp.client`, hooks). `~/.kimi/.migrated-to-kimi-code` marks it migrated. Import the `~/.kimi-code` files once. |
| Skills | `~/.kimi-code/skills` does not exist | Lody's dirs are project `.agents/skills` and `.kimi-code/skills`, user `~/.kimi-code/skills` and `~/.agents/skills`. The shared set is `~/.agents/skills`. |
| Rules | none found | Instructions would be a project `AGENTS.md` / skill, not a user rules directory. |
| Sessions | `~/.kimi-code/sessions/`, `session_index.jsonl` | Kimi's store. The ACP `session/list` already returned 88 of them. |

### Qwen

| Kind | Path | Format |
| --- | --- | --- |
| MCP and auth type | `~/.qwen/settings.json` | JSONC, not strict JSON (a `// optional` comment inside `headers`). `selectedAuthType`: `qwen-oauth`. `mcpServers` mixes `url` + `headers` (jina) and stdio `command` + `args` (playwright, context7, supabase). The Supabase token is an argv element (`--access-token`). |
| Skills | `~/.qwen/skills/<name>/SKILL.md` | 35 directories. Same frontmatter as Claude. |
| Rules | none | No `QWEN.md`, `AGENTS.md`, `rules/`, or `commands/`. |
| Account | `~/.qwen/oauth_creds.json` | Credentials. Do not import. |
| Model | not in the settings file | ACP startup never answered, so no live model list. |

### Proposed import records

One record per source file entry, plus provenance so Orb can refresh and can prefer the user's newer copy when the same server appears in Claude, Cursor, and agy's migrated cache.

```ts
type OrbSecret = { keychain?: { service: string; account: string }; inline?: string };

type OrbMcpServer = {
  id: string;                 // `${source.agent}:${name}`
  name: string;
  transport: "stdio" | "http" | "sse";
  command?: string;           // stdio executable, as written (often `npx`, not absolute)
  args?: string[];            // secret-looking args replaced with OrbSecret refs
  url?: string;
  env: Array<{ name: string; value: OrbSecret }>;
  headers: Array<{ name: string; value: OrbSecret }>;
  enabled: boolean;
  source: { agent: "claude" | "codex" | "cursor" | "gemini" | "agy" | "opencode" | "kimi" | "qwen"; path: string };
};

type OrbSkill = {
  id: string;                 // `${scope}:${name}`
  name: string;               // frontmatter name, else directory name
  description: string;
  version?: string;
  metadata?: Record<string, string>;
  bodyPath: string;           // absolute path of SKILL.md; body stays on disk
  scope: "user" | "project" | "system";
  source: { agent: string; path: string };
};

type OrbRule = {
  id: string;
  name: string;               // file stem
  format: "markdown" | "mdc";
  alwaysApply: boolean;       // mdc frontmatter, default false
  bodyPath: string;
  source: { agent: string; path: string };
};
```

Import order that avoids double-counting on this machine:

1. MCP: read the eight launch files above. Dedupe on `(transport, url)` or `(command, args with secrets masked)`. Union `enabled: false` as disabled rather than dropping the row. Skip `~/.gemini/antigravity/**/mcp/*.json` tool schemas; those are caches.
2. Skills: walk `~/.claude/skills`, `~/.codex/skills` (mark `.system` as `scope: "system"`), `~/.cursor/skills`, `~/.qwen/skills`, `~/.gemini/config/skills`, `~/.gemini/antigravity-cli/builtin/skills` (`system`), and `~/.agents/skills`. Dedupe on frontmatter `name`. Keep every `source` so a later refresh can tell Claude's copy from Qwen's copy of the same skill.
3. Rules: `~/.claude/rules/*.md`, `~/.cursor/rules/*.mdc`, `~/.codex/AGENTS.md`, `~/.config/opencode/AGENTS.md`, and a non-empty `~/.claude/CLAUDE.md`. `AGENTS.md` is a rule whose `alwaysApply` is true.
4. Models: do not scrape caches in `~/.claude.json`. Take Codex `model` + `[model_providers]`, Kimi `[models]`, Cursor `selectedModelVariantId`, OpenCode `model.json` as a hint, and the live ACP `configOptions` entry with `category: "model"` as the authority once a session exists.
5. Never copy `api_key`, `env`, `headers`, `auth`, `oauth_creds.json`, `auth.json`, or `authInfo`. When the value is already a keychain command (Codex providers), store the service name. When the secret is inline (Qwen args, OpenCode local argv, Claude `env`), move it to the keychain and store a ref.

## 6. Recommendation for Orb

Build one `AgentConnector` in the backend infrastructure layer. The domain talks about sessions, turns, and permission questions. The connector is the only code that speaks ACP.

### Spawn

Keep a **launch catalog**, seeded from the commands in section 4, not a PATH scan. Each entry is `{ agentId, command, args, envScrub }`.

- One child process per Orb session, in its own process group, stdio NDJSON, `@agentclientprotocol/sdk` stable v1. Share nothing mutable across sessions. agy's `--process-per-session` and Claude's nested-session refusal are the same lesson: a shared process couples crashes and auth.
- A small warm pool is optional and must be per `agentId`, initialized, and idle (no `session/new` yet). Lody does not pool live sessions; it only caches the negotiated protocol version. Do the same. Version cache key: agent id + `agentInfo.version` or the binary's `--version`.
- Strip `ELECTRON_RUN_AS_NODE` if Orb is ever launched from Electron.
- Before spawning `claude-code-acp`, delete `CLAUDECODE` and the `CLAUDE_CODE_*` host-session variables (`CLAUDE_CODE_CHILD_SESSION`, `CLAUDE_CODE_SESSION_ID`, `CLAUDE_CODE_MESSAGING_SOCKET`, `CLAUDE_CODE_MESSAGING_TOKEN`). Leaving `CLAUDECODE` set makes `session/new` return `-32603`.
- When the user has chosen an explicit Claude provider (the deepseek profile's `ANTHROPIC_BASE_URL` / `ANTHROPIC_AUTH_TOKEN`), scrub the inherited routing variables Lody lists in `claude-env-conflict.ts` so a host shell cannot silently override that choice. Leave them in place for a normal Claude subscription login.
- Handshake: `initialize` with `protocolVersion: 1` and honest client capabilities. Advertise `fs` and `terminal` only for the session's permission policy (below). Advertise `plan: {}` so checklists arrive. Ignore v2 until an agent in the catalog answers it; the valve Lody uses is the right shape when that day comes.
- `authMethods` being non-empty does not mean "log in now." Cursor, OpenCode, and agy advertise methods and still run. `-32000` means log in now. If the method `type` is `terminal` (Kimi), spawn the documented side command (`kimi acp --login`) and wait for exit 0. If the type is agent, call `authenticate` with that `methodId` and surface the agent's own prompts. Gemini CLI 0.57 is a dead mount; point that catalog entry at `agy acp`.

### Session registry

Persist an Orb row that the voice layer addresses:

```ts
type OrbAgentSession = {
  id: string;              // Orb id, stable, what follow-ups name
  title: string;
  agentId: string;
  acpSessionId: string;    // the agent's sessionId
  cwd: string;
  protocolVersion: 1;
  createdAt: string;
  updatedAt: string;
  status: "idle" | "running" | "waiting_permission" | "closed";
  lastStopReason?: "end_turn" | "max_tokens" | "max_turn_requests" | "refusal" | "cancelled";
};
```

Title: take `session_info_update.title` when the agent sends one (Cursor did, unprompted). Otherwise the first line of the user's prompt, truncated.

Resume, in order:

1. `session/resume` when `sessionCapabilities.resume` is set **and** the agent is on the Kimi/Pi list (load replays the whole transcript). Lody's `prefersV1ResumeOverLoad` is the rule to copy.
2. `session/load` when `loadSession` is true (Cursor, agy, and OpenCode all accepted load of the id they had just minted).
3. When neither is advertised, `session/new` and Orb replays the stored user turns itself. Tell the user the agent could not resume, so the context is a replay.

Do not use `session/list` as the registry. Cursor's list is global across cwds, Claude and OpenCode page it, and Kimi lists sessions the user cannot prompt until they log in. Use list as a repair tool: find an `acpSessionId` whose `cwd` matches when the local row was lost.

Follow-ups: the active Orb session id is the route. "Tell Cursor to …" selects the open row with `agentId: "cursor-agent"`, or the most recently updated one, and sends `session/prompt` on that child. A new request with no live row spawns a child and calls `session/new`. Mode and model changes: if `result.modes` is present and `configOptions` is empty (this Claude adapter), call `session/set_mode`. If a config option has `category: "model"` or `"mode"` (Cursor, Codex, agy, OpenCode), call `session/set_config_option`. Codex's approval preset is the `mode` option even though `session/set_mode` also exists; prefer the config option when both exist, and keep Lody's Codex exception only if a future probe shows `set_config_option` failing.

`session/cancel` is the barge-in that stops a turn. The agent should then answer the in-flight `session/prompt` with `stopReason: "cancelled"`.

### Permission policy

Default is reject. The probe's client refused writes and terminals and selected `reject_once`.

On `session/request_permission`:

- Publish a permission question on the event bus with the agent's `toolCall.title`, `kind`, `rawInput` (command or paths), and the option list unchanged.
- Voice speaks the title and the suggested choice. The suggestion is `reject_once` when one exists, matching Lody. "Yes" / "go ahead" selects `allow_once`. "Always" is the only phrase that selects `allow_always`. "No", barge-in, and a timeout select `reject_once`, never `reject_always`. If the agent offered no reject option, return `{ "outcome": { "outcome": "cancelled" } }`.
- One question at a time per session. Queue the rest. The tab state is `waiting_permission`, which outranks "running" so the voice layer does not describe the agent as merely busy.
- `elicitation/create` is the same queue. Cancel it until the user answers the form.
- `fs/write_text_file` and `terminal/create` are allowed only after the same policy says so. A client that advertised `terminal: false` should respond with a JSON-RPC error (`RequestError`, code `-32603`) rather than run the command. That is what the probe does.

### Event bus

Map each `session/update` onto one domain event, in order, and keep the ACP `sessionId` on the envelope so a resumed session appends to the same transcript:

| `sessionUpdate` | Orb event |
| --- | --- |
| `agent_message_chunk` | `AgentText` (append `content.text`) |
| `agent_thought_chunk` | `AgentThought` (do not speak verbatim) |
| `tool_call` / `tool_call_update` | `ToolCall` with id, title, kind, status |
| `plan` / `plan_update` / `plan_removed` | `Plan` |
| `session_info_update` | `SessionRenamed` |
| `available_commands_update` | `CommandsChanged` |
| `current_mode_update` / `config_option_update` | `SessionConfigChanged` |
| `usage_update` | `Usage` |
| prompt result | `TurnStopped` with `stopReason` |

Voice: on the first update of a turn, backchannel ("Cursor's on it") even when the text is still a thought. Cursor's first update landed at 1.6s and the word `pong` at 22.7s. Speak tool titles as they go pending, and speak the joined answer when the turn stops. Do not speak every chunk.

Product errors that arrive as `end_turn` plus a warning string (agy's location error) or as `-32603` with a vendor `data` object (Codex usage limit) are `TurnStopped` with a failure reason. Surface the vendor message. They are not protocol bugs.

### Transport boundary

`AgentConnector` depends on an `AcpTransport` that yields the SDK `Stream`. The implementation today is a local child process. The session row, the permission policy, and the event mapping sit above that interface. A later cloud steward replaces the child-process transport with a socket to the Mac and keeps the same registry. JSON-RPC framing is already the boundary. Do not leak child PIDs or stdio handles into the domain.
