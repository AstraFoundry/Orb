# Infrastructure layer

Concrete implementations of `packages/core/application/ports.go` live under `apps/desktop/infrastructure/`. They import `orb.local/core/{domain,application}` and external Go libraries, never the UI.

## Adapters in the tree now

| Package | Implements | Key details |
| --- | --- | --- |
| `infrastructure/acp` | `application.Agents` | ACP v1 over stdio NDJSON (`github.com/coder/acp-go-sdk`). Fixed launch catalog (`cursor`, `agy`, `claude`, `codex`, `opencode`, `kimi`, `qwen`, `gemini`). One child process per session in its own process group. Scrubs `CLAUDECODE`, `CLAUDE_CODE_*`, and `ELECTRON_RUN_AS_NODE`. Augments `PATH` for Finder-launched GUI sessions (`~/.local/bin`, `~/.opencode/bin`, `~/.kimi-code/bin`, `~/.claude/local`, nvm bins). Maps `session/update` notifications onto `AgentEvent`. |
| `apps/orbd/infrastructure/brain` | `application.Brains` | Connects a language model through Republic, lists its chat models, stores the key at `brain/<provider>`, and swaps the live registry. See Language models below. |
| `infrastructure/store` | `application.Store` | Pure-Go SQLite (`modernc.org/sqlite`) at `<data>/orb.db` in WAL mode with embedded SQL migrations (`migrations/001_init.sql`). |
| `infrastructure/borrow` | `application.Borrowing` | Scans `~/.claude`, `~/.codex`, `~/.cursor`, `~/.gemini`, `~/.config/opencode`, `~/.kimi-code`, `~/.qwen`, and the shared skills folder `~/.agents/skills` for MCP servers, skills, and rules. Redacts secrets (including inline argv flags), writes secret values to `keychain.Store`, and stores redacted records in `<data>/borrowed.json`. `Connectors` reads those MCP rows back with the same redacted summary and no origin, and, when an `IconSource` is set, attaches the icons `mcpicon` checked. `RemoveConnector` deletes the row and its keychain items. One inheritance offer (`inherit:all`) and declined ids live in `<data>/inherit.json`. |
| `infrastructure/mcpicon` | connector icons | One MCP client reads `serverInfo.icons` from `initialize` (stdio, streamable HTTP, or SSE). A connector attached to the loader's registry is not spawned again. Icon bytes are fetched without credentials, checked against the spec's scheme, origin, redirect, size, magic-byte, and SVG rules, and cached as `data:` URIs under `<data>/connector-icons`. |
| `infrastructure/watch` | `application.Watcher` | Computes SHA-256 fingerprints for HTTP URLs (HTML stripped, 2 MiB cap) and local directory trees (default 2,000 files, depth 8). Persists previous observations in `<data>/watch-state.json` to emit short changed excerpts. |
| `infrastructure/skills` | `application.Skills` | Loads Orb-authored command skills from `<data>/skills/<id>/skill.json`, procedural `SKILL.md` skills from `<data>/skills/<category>/<name>/` ([ADR 020](../decisions/020-self-evolving-harness-skill.md)), and mounts borrowed `SKILL.md` directories from `<data>/borrowed.json` without copying them. A category directory is not a missing `skill.json`. Runs skill scripts with a timeout (default 20 s) and JSON envelope parsing. `Learn` delegates authoring to an injected `Author` callback backed by a mounted ACP agent. |
| `apps/orbd/infrastructure/keychain` | `SecretSource`, `SecretWriter` | Reads and writes macOS login keychain items via `/usr/bin/security` without logging values. `Delete` removes an Orb item; a missing item is success. Orb's service is `si.astrafoundry.orb`, accounts `brain/<provider>`. `Exists` and `Attributes` omit `-w` and `-g`, so a lookup does not reveal the password. A one-time migration copies service `codex-deepseek-api-key` (any account) into `brain/deepseek` when Orb has no brain yet. `Lookup` does not read that service. |
| `infrastructure/datapath` | helper | Resolves `<data>` to `ORB_DATA_DIR` or `~/Library/Application Support/Orb`. |

## Voice adapters

- `apps/desktop/infrastructure/audio` (`application.AudioDuplex`) — macOS VoiceProcessingIO for echo-cancelled 16 kHz capture and 24 kHz playback, immediate flush on barge-in, and per-frame level meters.
- `apps/orbd/infrastructure/hearing` (`application.Hearing`) — Silero VAD for end of turn, and Qwen3-ASR 1.7B through the speech.cpp worker for the words.
- `apps/orbd/infrastructure/speechmodel` (`application.SpeechModels`) — installs that GGUF, or reuses Arion's verified copy in place.
- `apps/orbd/infrastructure/speech` (`application.Speech`, `application.Voices`) — Kokoro TTS (`af_sarah` for English, sherpa multi-lang Kokoro per clause for Chinese) with macOS `say` fallback. The voice catalog is `zf_001` (小北, Chinese), `af_maple`, `af_sol`, and `bf_vale`. `Preview` speaks a fixed sample through the same playback path replies use, including when no voice session is open, and does not change `Settings.Voice`.

## Language models

`apps/orbd/infrastructure/brain` is `application.Brains`. `apps/orbd/infrastructure/llm` speaks through [Republic](https://github.com/AstraFoundry/republic) at the same pin Arion uses (`v0.0.0-20261105155216-01d51f6604f5`). `Connect` accepts `deepseek` (`https://api.deepseek.com`), `openai` (`https://api.openai.com/v1`), `anthropic`, `google`, `openrouter` (`https://openrouter.ai/api/v1`), `openai-compatible`, `anthropic-compatible`, and `local`. Named providers use Republic's provider of the same name. `openai` and `openrouter` use the Responses wire format; `deepseek` uses chat completions; `anthropic` uses Messages; `google` uses Gemini. A compatible server is a `ProviderSpec` on the user's base URL (chat completions, or Messages). `local` on port 11434 is Ollama; any other local URL is OpenAI-compatible chat. ChatGPT is not offered.

`Connect` checks the key with `Provider.ListModels` (15s, no chat). The list drops preview, exp, realtime, audio, tts, image, transcribe, embed, search, and vision names, and is published on `BrainSource.Models`. When the caller does not name a model, the default is Arion's fast tier: GPT Luna, then mini; Claude Haiku; DeepSeek Flash; Gemini Flash-Lite, then Flash; OpenRouter's prefixed equivalents. An undated alias wins over a dated snapshot. A provider with no list is checked with one tiny chat instead. A static name in `providers.go` is used only when that list is empty. `SetModel` accepts only a name from the list. Startup refreshes each stored key's list and, when the current model is absent, switches to the tier default. It does not spend the tiny chat.

On success the key is stored at `brain/<provider>` (local has no key) and passed as `ProviderConfig.APIKey`. Republic's `REPUBLIC_*` environment variables are not read. The profile, including the model list, is merged into `<data>/models.json`. `Settings.BrainProfile` is updated, and the engine's model slot is replaced without a restart. Errors are short sentences and never include the key.

The hand-written Chat Completions, Messages, and Gemini adapters, and `infrastructure/llm/internal/wire`, were removed once the Republic adapter passed their httptest round-trips (chat, streaming, tool calls, and a truncated stream that must fail before any tool call is dispatched). Not ported: ChatGPT and Codex, embeddings, images, and decisions, and Republic `output_schema` (Orb's `llm.Request` has no schema field; structured output stays a tool-call argument). An Ollama dialect does not replay `reasoning_content`. Gemini 2.5's dynamic thinking budget is sent as `extra_body`, not `reasoning_effort`.

Startup lists Arion's BYOK providers without reading secrets: `security find-generic-password -s Arion -a cloud-polish/<provider>` with no `-w`, plus `~/Library/Application Support/Arion/preferences.json` (`cloudModel`) and the `cloud-polish` pointer's attribute dump. Those sources are `arion:<provider>`. `Use("arion:<provider>")` reads that item once, copies the API key into Orb's own item, checks it against the model list, and from then on the source is `orb:<provider>`. A ChatGPT refresh token is never read.

`Health.Brain` is the slot's profile name (`DeepSeek · deepseek-flash`) or `NotReady` with an empty detail. `Health.Voice` is `Kokoro · 小北` (or the voice id), `macOS say`, or `NotReady` with an empty detail. `Health.Hearing` is `Qwen3-ASR 1.7B · on device` when the model and worker are ready, or an empty detail while it is missing, downloading, or failed. The speech model's `Problem` is a sentence in `Settings.Language`.

## Composition root (`apps/desktop/bootstrap`)

`apps/desktop/bootstrap` is the only package that knows both `infrastructure/*` and `ui/*`:

- `bootstrap/app.go` creates `runtime.Store`, builds `ui/app.App` or `ui/pages/onboarding.Page`, registers bundled fonts (`typography.Register()`), opens MyGo windows, installs the menu bar tray item, and registers the `Alt+Space` global shortcut.
- `bootstrap/core.go` is where real infrastructure adapters are wired into `application.Orb`. Currently it returns `"core not wired yet"`, causing `apps/desktop/main.go` to fall back to `ui/shared/runtime/preview` so the desktop app remains runnable while core wiring finishes.

## Daemon host actions

`apps/orbd/internal/server.Server.Action` is how the daemon asks the connected desktop to do something. `screen.snapshot` returns a JPEG the voice tool `look_at_screen` can read. `page.tool` (`protocol.ActionPageTool`) runs one tool on the open page: the argument is `domain.PageToolCall` and the result is `domain.PageToolResult`. Page-tool calls time out after 10 seconds. The voice tools `look_at_page` and `use_page` are registered while a desktop host is connected; with none connected they say the window is closed.
