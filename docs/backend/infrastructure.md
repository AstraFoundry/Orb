# Infrastructure layer

Concrete implementations of `packages/core/application/ports.go` live under `apps/desktop/infrastructure/`. They import `orb.local/core/{domain,application}` and external Go libraries, never the UI.

## Adapters in the tree now

| Package | Implements | Key details |
| --- | --- | --- |
| `infrastructure/acp` | `application.Agents` | ACP v1 over stdio NDJSON (`github.com/coder/acp-go-sdk`). Fixed launch catalog (`cursor`, `agy`, `claude`, `codex`, `opencode`, `kimi`, `qwen`, `gemini`). One child process per session in its own process group. Scrubs `CLAUDECODE`, `CLAUDE_CODE_*`, and `ELECTRON_RUN_AS_NODE`. Augments `PATH` for Finder-launched GUI sessions (`~/.local/bin`, `~/.opencode/bin`, `~/.kimi-code/bin`, `~/.claude/local`, nvm bins). Maps `session/update` notifications onto `AgentEvent`. |
| `infrastructure/brain` | `application.Brain` | OpenAI-compatible SSE streaming client. Default: DeepSeek (`https://api.deepseek.com`, model `deepseek-flash`, thinking disabled) with a keep-alive HTTP/2 client and `Warm()`. Reads keys via `SecretSource` (`keychain.Store`). |
| `infrastructure/store` | `application.Store` | Pure-Go SQLite (`modernc.org/sqlite`) at `<data>/orb.db` in WAL mode with embedded SQL migrations (`migrations/001_init.sql`). |
| `infrastructure/borrow` | `application.Borrowing` | Scans `~/.claude`, `~/.codex`, `~/.cursor`, `~/.gemini`, `~/.config/opencode`, `~/.kimi-code`, and `~/.qwen` for MCP servers, skills, and rules. Redacts secrets (including inline argv flags), writes secret values to `keychain.Store`, and stores redacted records in `<data>/borrowed.json`. |
| `infrastructure/watch` | `application.Watcher` | Computes SHA-256 fingerprints for HTTP URLs (HTML stripped, 2 MiB cap) and local directory trees (default 2,000 files, depth 8). Persists previous observations in `<data>/watch-state.json` to emit short changed excerpts. |
| `infrastructure/skills` | `application.Skills` | Loads Orb-authored skills from `<data>/skills/<id>/skill.json` and mounts borrowed `SKILL.md` directories from `<data>/borrowed.json` without copying them. Runs skill scripts with a timeout (default 20 s) and JSON envelope parsing. `Learn` delegates authoring to an injected `Author` callback backed by a mounted ACP agent. |
| `infrastructure/keychain` | `SecretSource`, `SecretWriter` | Reads and writes macOS login keychain items via `/usr/bin/security` without logging values. Service `si.astrafoundry.orb` for Orb secrets; reads shared DeepSeek key from `codex-deepseek-api-key` / `steven`. |
| `infrastructure/datapath` | helper | Resolves `<data>` to `ORB_DATA_DIR` or `~/Library/Application Support/Orb`. |

## Planned voice adapters

As specified in [`orb-backend-plan.md`](orb-backend-plan.md), the duplex voice packages are planned under `apps/desktop/infrastructure/`:

- `infrastructure/audio` (`application.AudioDuplex`) — macOS VoiceProcessingIO for echo-cancelled 16 kHz capture and 24 kHz playback, immediate flush on barge-in, and per-frame level meters.
- `infrastructure/hearing` (`application.Hearing`) — Silero VAD + streaming Paraformer bilingual zh-en via `sherpa-onnx-go-macos`, plus end-of-turn detection.
- `infrastructure/speech` (`application.Speech`) — Kokoro TTS (`af_sarah` for English, sherpa multi-lang Kokoro per clause for Chinese) with macOS `say` fallback.

## Composition root (`apps/desktop/bootstrap`)

`apps/desktop/bootstrap` is the only package that knows both `infrastructure/*` and `ui/*`:

- `bootstrap/app.go` creates `runtime.Store`, builds `ui/app.App` or `ui/pages/onboarding.Page`, registers bundled fonts (`typography.Register()`), opens MyGo windows, installs the menu bar tray item, and registers the `Alt+Space` global shortcut.
- `bootstrap/core.go` is where real infrastructure adapters are wired into `application.Orb`. Currently it returns `"core not wired yet"`, causing `apps/desktop/main.go` to fall back to `ui/shared/runtime/preview` so the desktop app remains runnable while core wiring finishes.
