# Project overview

Orb is AstraFoundry's full-duplex voice super agent for macOS. A [MyGo](https://github.com/egoist/mygo) desktop host connects to a resident daemon on the same Mac.

## Documents

- [`product.md`](product.md) — who Orb is for, core loop, proactivity, feed, triggers, permissions, and Phase 1 scope.
- [`architecture.md`](architecture.md) — [process and module diagrams](../README.md#architecture-diagrams), daemon and desktop architecture, voice loop, barge-in, fast-talker/slow-thinker flow, data directory, and the Phase 2 boundary.
- [`handoff.md`](handoff.md) — session handoff log.

## Summary

- **Problem:** Developers run several local coding agents (Cursor, Claude Code, Codex, Antigravity, OpenCode, Kimi, Qwen), each with its own CLI, session history, skills, and MCP configuration. Switching between terminals and babysitting long turns breaks flow.
- **Solution:** Orb provides one voice interface that mounts those local coding agents over the Agent Client Protocol (ACP). Orb tracks which session is doing what, routes follow-ups to the right session, speaks results when idle, and pushes operational items to a feed.
- **Phase 1 scope:** Single Mac (Apple silicon, macOS 14+), single user, local only. No cloud VM, no team sync, no multi-persona roster.
- **Phase 2 direction (planned):** A cloud steward mounts the local Orb runtime over a remote transport boundary so the user can reach their Mac's agents from another device.

## Current implementation status

The desktop owns native windows, audio devices, voice protection and the two embedded web documents. It connects to `orbd` through `orbclient`. Scripted preview uses a separate implementation of the same UI contract.

The daemon owns conversation, agent orchestration, local persistence, background work and model adapters. Both processes share `packages/core`. The fourth module, `qta`, exercises these boundaries. See [the system context](architecture.md#context-diagram) and [test layers](../quality/README.md#test-boundaries).
