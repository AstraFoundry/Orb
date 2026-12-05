# Orb — shared brief for research and implementation agents

Orb is an AstraFoundry project: a **full-duplex, real-time voice super agent** that runs on the user's Mac.

## What Orb is

- **One agent, many hands.** Orb is a single conversational agent the user talks to. It does not replace the
  user's coding agents (Claude Code, Codex, Cursor Agent, Gemini CLI, Antigravity `agy`, opencode, Kimi, Qwen …);
  it **mounts** them. Orb opens and drives sessions on those local agents over the
  **Agent Client Protocol (ACP)**, so the user never has to juggle sessions across agents again. Orb remembers
  which session is doing what, routes follow-ups to the right one, and reports back by voice.
- **Full duplex.** The user can talk over Orb at any time (barge-in), Orb can backchannel, and Orb keeps talking
  while slow work (an ACP session, a browser task) runs in the background — "fast talker, slow thinker".
- **Skill-ifies apps.** Orb can turn a website or an Electron app into a reusable skill / CLI command
  (ideas from Hermes Agent's self-authored skills and jackwener/OpenCLI), then call it later.
- **Proactive.** Like Muse, Orb pushes a feed of things worth the user's attention (session finished, PR
  review needed, a page it watches changed, a daily brief). It **configures its own triggers** (cron, file
  watch, session-finished, webhook) and **borrows configuration from the user's other agents** (MCP servers,
  skills, rules from `~/.claude`, `~/.codex`, `~/.cursor`, `~/.gemini`, …) and registers them for itself.
- **Not** a Grok-Bot-style chat persona with its own isolated tools. Orb's identity is "the single place you
  talk to, which drives the agents you already use".

## Phase 1 scope (now)

Local only, single Mac, single user. Cross-device is a later phase: a cloud "steward" agent will mount the
on-device agents, like Cursor projects. Design so that the local agent runtime could later be mounted remotely
(clean transport boundary), but do not build the cloud part.

## Repository conventions

- Repo: `/Users/steven/code/orb` (AstraFoundry agentic-coding template). Read `AGENTS.md` and `docs/`.
- **Orb is a native on-device macOS app written in Go with MyGo** (`github.com/egoist/mygo`, native `ui`
  package drawn on the GPU — no webview, no React), structured like `~/code/Arion` (read its
  `apps/desktop` and `packages/core`). UI uses Sunbeam's MyGo package
  `github.com/AstraFoundry/design/packages/mygo/sunbeam`.
- Layout: `packages/core` (Go module `orb.local/core`: DDD `domain`, `application`, `contracts`) and
  `apps/desktop` (Go module `orb.local/desktop`: `bootstrap` composition root, `infrastructure/*` adapters,
  `ui/*` Feature-Sliced Design).
- **Research and backend agents must never edit anything under `apps/desktop/ui/`** (the native frontend,
  owned by the lead). Backend work lives in `packages/core`, `apps/desktop/infrastructure`, and only the
  wiring parts of `apps/desktop/bootstrap` they are told to touch.
- Research output goes to `docs/research/<topic>.md`, written in English, with links to sources and a clear
  "Recommendation for Orb" section. Facts must be checked against the real repos/docs (use `gh`, web, deepwiki,
  context7, REA for closed binaries) — do not answer from memory. Date today: 2026-12-06.

## Machine facts

- macOS on Apple silicon, Go toolchain 1.27.3 (GOTOOLCHAIN=auto, cached), Node 24, pnpm, bun, uv,
  Python 3, ffmpeg, `say`.
- Arion's on-device models (reusable by Orb, read-only) in `~/Library/Application Support/Arion/models`:
  sherpa-onnx streaming `zipformer-bilingual-zh-en-streaming-int8-2023-02-20`,
  `x-asr-zh-en-480ms-streaming-punct-int8-2026-06-05`, `x-asr-zh-en-offline-punct-int8-2026-06-03`,
  `qwen3-asr-1.7b-gguf-q8` (speech.cpp), `qwen3-asr-1.7b-mlx-8bit`, `qwen3.5-2b-q4-k-m-metal` (llama.cpp).
  Arion's `apps/desktop/infrastructure/{audio,asr,modelruntime,llm}` show how it captures audio (malgo)
  and runs these.
- Local ACP-capable agents on PATH: `cursor-agent acp`, `agy acp`, `claude-code-acp`, `codex-acp`,
  `gemini` (ACP flag), `opencode`, `kimi`, `qwen`, `claude`, `grok`.
- Installed closed apps worth reverse engineering with REA: `/Applications/Grok Bot.app`, `/Applications/Lody.app`
  (both Electron).
- No OpenAI / Gemini API key in the environment. A DeepSeek API key exists in the macOS keychain
  (service `codex-deepseek-api-key`, account `steven`). HF cache has `mlx-community/whisper-large-v3-turbo`.
  Arion (`~/code/Arion`) ships on-device Qwen3-ASR via speech.cpp; its models live in
  `~/Library/Application Support/Arion/models`.
