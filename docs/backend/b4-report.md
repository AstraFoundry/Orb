# B4 report — brain, store, borrow, watch, skills, keychain

Checked 2026-12-06. Nothing under `apps/desktop/ui/` was edited. Not committed.

`cd apps/desktop && go vet ./infrastructure/... && go test ./infrastructure/{keychain,brain,store,borrow,watch,skills}/...` passes. `go mod tidy` was run in `apps/desktop`.

## What works

| Package | Port | Behavior |
| --- | --- | --- |
| `infrastructure/keychain` | — | `Read` runs `/usr/bin/security find-generic-password -s S -a A -w`. `Write` runs `add-generic-password -U` and always uses service `si.astrafoundry.orb`. Errors never include the secret. A real write/read/delete of account `b4-selftest` succeeded without a prompt; the item was deleted. |
| `infrastructure/brain` | `application.Brain` | DeepSeek chat completions at `https://api.deepseek.com/chat/completions`, model `deepseek-flash`, `thinking: {type: disabled}`. Streaming SSE accumulates `tool_calls` by `index` and emits text deltas plus one complete tool-call delta. `reasoning_content` is dropped. Cancelling the context aborts the HTTP body. The client is HTTP/2 with keep-alive (`ForceAttemptHTTP2`). `Warm` sends a 1-token request. `Check` returns `application.Dependency`. |
| `infrastructure/store` | `application.Store` | `modernc.org/sqlite` v1.64.0 (pure Go). Database `<data>/orb.db`, WAL, `busy_timeout` 5s, foreign keys on, `synchronous=NORMAL`. Migrations in `infrastructure/store/migrations`. Nested values (permissions, plans, tool calls, actions, commands) are JSON. |
| `infrastructure/borrow` | `application.Borrowing` | Scans the homes in research §5 (fixture-tested, not the live home). Writes `<data>/borrowed.json`. Skills are mounted by directory. Rules are referenced by file path. Env values go to the keychain; the JSON keeps key names. |
| `infrastructure/watch` | `application.Watcher` | `watch-url`: 20s timeout, `User-Agent: Orb/0.1`, tags/scripts stripped, sha256 of normalized text, excerpt is the changed region (280 runes). `watch-path`: sha256 of relative name, size, and mtime. Previous observations live in `<data>/watch-state.json`. |
| `infrastructure/skills` | `application.Skills` | Native skills in `<data>/skills/<id>/skill.json`. Borrowed `SKILL.md` dirs are mounted (`SkillBorrowed`); `Run` returns the markdown body. CLI templates expand `{arg}` and run as argv (no shell), timeout, output capped at 8 KB. Web/app scripts print `{ok,data}` or `{ok:false,error}`. `Learn` writes a skeleton plus `AUTHORING.md`, calls `Author`, validates `skill.json`, and runs each script's `--check`. |

`<data>` is `ORB_DATA_DIR`, or `~/Library/Application Support/Orb`.

### Brain wiring

`brain.New` with an empty provider is DeepSeek. The key is read from service `codex-deepseek-api-key`, account `steven`. `Config.APIKey` overrides that for tests.

`BrainOpenAICompatible` uses `Config.Model` and `Config.BaseURL`. The key is keychain service `si.astrafoundry.orb`, account `brain/openai-compatible`. If `BaseURL` is empty, account `brain/openai-compatible/base-url` is tried. A base URL that already ends in `/chat/completions` is not joined twice. The `thinking` field is sent only for DeepSeek (or a `deepseek.com` host).

`ToolChoice`, when set on `Config`, forces that function. The voice loop should leave it empty. The integration test sets it so the tool round trip does not depend on the model volunteering a call.

### Borrow record

`borrowed.json`:

- `mcp[]`: `id`, `name`, `transport` (`stdio` / `http` / `sse`), `command`, `args`, `url`, `env` (key names only), `headers` (names only), `enabled`, `origin`, `path`
- `skills[]`: `id`, `name`, `path` (directory, not a copy), `origin`
- `rules[]`: `id`, `name`, `path`, `origin`

Keychain accounts, all under `si.astrafoundry.orb`:

- env `mcp/<name>/<KEY>`
- header `mcp/<name>/header/<KEY>`
- secret-looking arg `mcp/<name>/arg/<index>`, and the stored arg is `<redacted>`

IDs are `kind:origin:name`, plus `@<project>` for a Claude project server. A repeated id gains a short hash of the path. `Conflict` names the other item's id when the same kind and name appear twice. `Borrowed` is set when that id is already in `borrowed.json`.

Scanned: `~/.claude.json` (`mcpServers` and `projects`), `~/.claude/skills`, non-empty `CLAUDE.md`, `~/.claude/rules`; Codex `config.toml` `[mcp_servers.*]`, `skills` (including `.system`), `AGENTS.md`; `~/.cursor/mcp.json`, every `skills*` directory, `rules`; `~/.gemini/settings.json`; Antigravity `~/.gemini/config/mcp_config.json` and `config/skills`; OpenCode `opencode.json` (`mcp`, command may be an argv array) and `AGENTS.md`; `~/.kimi-code/mcp.json` (`type`, `transport`, or a bare `url`); Qwen `settings.json` (JSONC `//` comments) and `skills`; `~/.agents/skills`. OAuth files, Cursor `cli-config.json`, and Antigravity tool-schema caches are not read.

### Skills contract

`skills.Author` is `func(ctx, instructions, dir string) error`. The composition root sets it to an ACP coding agent. `Learn` does not call the brain.

`AUTHORING.md` tells that agent: public pages can be a CLI fetch; signed-in pages use Chrome's DevTools port (`127.0.0.1:9222`); Electron apps launch with `--remote-debugging-port` and a Node script limited to built-ins or `ws`. Every command has a `script`. CLI commands also have a `template`.

### Port change

`application.Brain` gained `Warm(ctx) error` and `Check(ctx) Dependency`. `Stream` is unchanged. `packages/core` still imports only the standard library.

## Measured numbers

One live DeepSeek call after `Warm`, `ORB_IT=1`, key read from the keychain inside the process and not printed:

| Step | Time |
| --- | --- |
| `Warm` (1 token, thinking disabled) | 411 ms |
| Time to first content token | 310 ms |
| Text | `Hello there, how are you?` |
| Forced `echo` tool call, first tool delta | 584 ms |
| Arguments | `{"text":"Echo"}` |

The voice-harness median on this Mac was 244 ms to first token and 540 ms to warm. This sample is one call, not a median. The HTTP client is the one to keep for the life of the process; `Warm` is what makes the first turn reuse it.

`ORB_IT=1` skill authoring: `cursor-agent -p --force --trust --model grok-4.7-high --workspace <skill dir>` wrote a CLI skill for `https://news.ycombinator.com`. Learn plus a `top` run with `limit=3` took 55 s and printed:

```text
Owls in Towels
Joint statement from Anthropic and OpenAI on recent advances in cryptography
The bitter lesson for agent memory
```

`--trust` and `--workspace` are extra flags so the agent does not prompt and does not write outside the skill directory. The model flag is the one requested (`grok-4.7-high`).

## Gaps

- `security -w` puts the secret in the process arguments. It is not logged. A Security.framework call would keep it off `argv`.
- Two borrowed servers with the same name share `mcp/<name>/<KEY>`. The later borrow overwrites the keychain item. `borrowed.json` still records `origin`.
- Header and arg secrets use the extra account suffixes above. Only env matches `mcp/<name>/<KEY>` exactly. The runtime that launches MCP has to put those values back.
- `Feed()` returns unresolved items only, newest first. `Conversation(limit)` is the latest `limit` turns, oldest first. Sessions are most recently updated first.
- There are no foreign keys between tables, so a timeline entry can be saved before its session.
- Watch walks at most 2000 files, depth 8, and skips symlinks, `.git`, and `node_modules`. The first path observation is a baseline (empty excerpt). A page body is hashed only up to 2 MB. The first URL excerpt is the start of the page; later excerpts are the changed tail.
- Borrowed-skill frontmatter in `skills.Load` is a single-line `key: value` parse. The borrow scanner also accepts a folded `description: >`.
- There is no Go CDP client. Chrome and Electron driving is specified in `AUTHORING.md` for the authoring agent; the frozen skill is a script.
- `Learn` requires every command to have a `script` so `--check` can run, including CLI commands that also have a template.
- Context7 was not authenticated in this session. The chat-completions shape (models `deepseek-flash` / `deepseek-v4-pro`, `thinking.type`, streaming tool-call deltas, `finish_reason: tool_calls`) was taken from the DeepSeek API docs fetched the same day. SQLite DSN pragmas were taken from `modernc.org/sqlite` v1.64.0.
