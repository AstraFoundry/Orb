# Project overview

Orb is AstraFoundry's full-duplex voice super agent for macOS. It is a single native Go application built with [MyGo](https://github.com/egoist/mygo).

## Documents

- [`product.md`](product.md) — who Orb is for, core loop, proactivity, feed, triggers, permissions, and Phase 1 scope.
- [`architecture.md`](architecture.md) — single-process Go architecture, voice loop, barge-in, fast-talker/slow-thinker flow, data directory, and the Phase 2 boundary.
- [`handoff.md`](handoff.md) — session handoff log.

## Summary

- **Problem:** Developers run several local coding agents (Cursor, Claude Code, Codex, Antigravity, OpenCode, Kimi, Qwen), each with its own CLI, session history, skills, and MCP configuration. Switching between terminals and babysitting long turns breaks flow.
- **Solution:** Orb provides one voice interface that mounts those local coding agents over the Agent Client Protocol (ACP). Orb tracks which session is doing what, routes follow-ups to the right session, speaks results when idle, and pushes operational items to a feed.
- **Phase 1 scope:** Single Mac (Apple silicon, macOS 14+), single user, local only. No cloud VM, no team sync, no multi-persona roster.
- **Phase 2 direction (planned):** A cloud steward mounts the local Orb runtime over a remote transport boundary so the user can reach their Mac's agents from another device.

## Current implementation status

- **In tree now:**
  - `packages/core/domain` vocabulary and `packages/core/application` contract (`State`, `Orb` facade, `ports.go`).
  - `apps/desktop/ui` native MyGo UI in FSD (home stage, Orb shader and moons, captions, composer, feed, session timeline, skills, triggers, memory, settings, onboarding, scripted preview runtime).
  - `apps/desktop/bootstrap` window shell, menu bar item, and `Alt+Space` global shortcut.
  - `apps/desktop/infrastructure` adapters for `acp`, `brain` (DeepSeek / OpenAI-compatible), `store` (SQLite), `borrow`, `watch`, `skills`, `keychain`, and `datapath`.
- **In progress / planned:**
  - `packages/core/application` concrete use-case implementation.
  - `apps/desktop/infrastructure/{audio,hearing,speech}` duplex voice cascade (macOS VoiceProcessingIO AEC, sherpa-onnx streaming ASR + Silero VAD, Kokoro TTS + `say` fallback).
  - `apps/desktop/bootstrap/core.go` wiring all adapters into the application facade (`main.go` currently falls back to `ORB_PREVIEW=1`).
  - `scripts/models.sh` for downloading on-device speech models.
