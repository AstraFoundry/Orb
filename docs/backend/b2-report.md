# B2 report — ACP client

Checked 2026-12-06. Nothing under `apps/desktop/ui/` was edited. Not committed.

`infrastructure/acp.Connector` implements `application.Agents`. The client is `github.com/coder/acp-go-sdk` v0.20.0 (latest tag). Protocol version is 1.

`cd apps/desktop && go vet ./infrastructure/acp/... && go test ./infrastructure/acp/...` passes. `ORB_IT=1 go test -run TestLiveMatrix` passed in 71s. `go mod tidy` was run in `apps/desktop`.

## Live matrix

`TestLiveMatrix` probes every catalog agent (initialize 20s, whole probe 45s), then prompts Cursor and OpenCode in a temp directory with `Reply with exactly: pong`.

```text
AGENT	AVAILABILITY	VERSION	LOAD	MODES	MODELS	PROBLEM
cursor	ready	-	yes	agent,plan,ask	56, current grok-4.6[effort=high,fast=true]
agy	ready	1.5.25	yes	default,accept-edits,auto,plan	8, current gemini-4-neon
claude	ready	0.16.2	yes	default,acceptEdits,plan,dontAsk,bypassPermissions	-
codex	ready	0.9.3	yes	read-only,auto,full-access	5, current gpt-6.2-sol
opencode	ready	2.0.32	yes	build,plan	491, current opencode-go/subq-savant-1.4-free
kimi	needs-auth	0.39.1	yes		-	Sign in to Kimi first: kimi acp --login
qwen	broken	-	no		-	Didn't answer
gemini	broken	0.57.0	yes		-	Gemini CLI now runs through Antigravity
PING cursor stop=end_turn text="pong"
PING opencode stop=end_turn text="pong"
```

`MODELS` is the number of ids and the current one. Cursor's `agentInfo` is null, so its version stays empty. That matches the research probe.

## What works

| Agent | This run |
| --- | --- |
| Cursor | Probe ready. `session/load` advertised. Modes `agent`, `plan`, `ask`. 56 models. Prompt returned `end_turn` and the text `pong`. |
| OpenCode | Probe ready. Modes come from the `mode` config option (`build`, `plan`). 491 models. Prompt returned `end_turn` and the text `pong`. |
| Antigravity | Probe ready (`agy` 1.5.25). Load advertised. Modes and 8 models, current `gemini-4-neon`. This run did not prompt it. |
| Claude Code | Probe ready (0.16.2). `session/new` succeeded, which means the `CLAUDECODE` / `CLAUDE_CODE_*` scrub worked. Five modes, no model list on `session/new`. This run did not prompt it. |
| Codex | Probe ready (0.9.3). Load advertised. Modes `read-only`, `auto`, `full-access`. Five models, current `gpt-6.2-sol`. This run did not prompt it. |

Commands are resolved through `PATH` plus `~/.local/bin`, `~/bin`, `~/.opencode/bin`, `~/.kimi-code/bin`, `~/.claude/local`, and `~/.nvm/versions/node/*/bin` (newest Node first). The child `PATH` is that same list, so a Finder-launched app can still exec a Node shebang. Each child is its own process group. `Close` and `Shutdown` kill the group. A `/usr/bin/perl` watcher on an inherited pipe does the same if the Orb process dies without `Close`.

## What does not

**Kimi** (`needs-auth`). `initialize` works and `loadSession` is advertised. `session/new` returns JSON-RPC `-32000`. The auth method is terminal, so the problem is `Sign in to Kimi first: kimi acp --login`. Orb does not send `authenticate` for that method. A later `Start` with a remote id uses `session/resume` when Kimi advertises it, because `session/load` would replay the transcript.

**Qwen** (`broken`, `Didn't answer`). `qwen --experimental-acp` (0.0.7) never answers `initialize`. The research probe saw it dial MCP servers, including context7, before any JSON-RPC message, and stderr reported a closed connection. The 20s initialize timeout becomes `AgentBroken`. The catalog comment marks this build broken-prone. The registry's newer package uses `--acp`; this Mac is still on the old flag.

**Gemini CLI** (`broken`). Version 0.57.0 answers `initialize` and advertises `loadSession`, then `session/new` returns `-32000` telling the user to move to Antigravity. That product block is `AgentBroken` with `Gemini CLI now runs through Antigravity`, not a sign-in prompt. Antigravity (`agy acp`) is the Gemini-family agent that actually opens a session.

**Claude on prompt, not on probe.** The same-day research probe, after the same env scrub, got `Authentication required` (`-32000`) from `session/prompt`. `session/new` is not the check. This run stopped at the probe, so the matrix says `ready`. A prompt that does fail that way becomes `AgentFailed`.

**Codex on prompt, not on probe.** Research: `session/prompt` returned `-32603` with `data.codex_error_info: "usage_limit_exceeded"` and a human sentence in the JSON-RPC message (usage limit, reset time). `readable` keeps that sentence, so `AgentFailed`'s `Error()` is the vendor text. This run did not prompt Codex, so the matrix stays `ready`.

**Antigravity's location error is a finished turn.** Research: the turn ended `end_turn` and the assistant text was `FAILED_PRECONDITION (code 400): User location is not supported for the API use.` That is not a JSON-RPC error, so Orb emits `AgentTurnEnded` and the warning arrives as agent text. A JSON-RPC error that carries the same sentence in `data.message` still becomes `AgentFailed`.

## Contract the rest of the app can rely on

- One ACP process per Orb session. `Start` uses `session/new`, or `session/load` when `remoteID` is set and `loadSession` is true. Kimi with `remoteID` prefers `session/resume`.
- `Prompt` returns once the turn is handed off. Progress is on `Events()`. `Entry.Text` for agent, thought, and user chunks is the accumulated text of the current message (replace the in-progress entry). A new `messageId`, or a new `Prompt`, starts a fresh string.
- `tool_call` and `tool_call_update` merge by `toolCallId`. Content text and diff bodies are clipped at 4 KB. `plan` is `EntryPlan`. A `session_info_update` title is `AgentRenamed` (added on `AgentEventKind`; `Entry.Text` is the title). A prompt result is `AgentTurnEnded` with `stopReason`. A JSON-RPC error is `AgentFailed`.
- `session/request_permission` is `AgentPermission` and blocks the agent until `Answer` or `Cancel`. One request is open at a time; the rest wait. `Cancel` answers `{outcome: cancelled}` and then sends `session/cancel`.
- `fs/read_text_file` is allowed inside the session cwd. `fs/write_text_file` and `terminal/*` run only after a permission for that tool call was granted. If the agent did not ask, the call is refused.
- `Events()` is one buffered channel and is never closed. Text chunks are dropped oldest-first past 1000 queued events. Permission, turn-ended, failure, and rename events are kept.
- `Shutdown()` is on `*Connector`, not on the `Agents` interface. The first `New` also re-raises `SIGINT` / `SIGTERM` / `SIGHUP` after killing every child.

`packages/core` gained only `AgentRenamed`. It still imports only the standard library.
