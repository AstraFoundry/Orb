# Handoff (2026-12-06, session 1)

## Decided
- Orb is a native MyGo (Go) macOS app, structured like ~/code/Arion: `packages/core` (DDD, backend agents) +
  `apps/desktop` (`bootstrap`, `infrastructure/*` by backend agents; `ui/*` FSD by the lead only).
- UI contract: `packages/core/application/{state,facade}.go` (State snapshot + `Orb` facade). Ports in `ports.go`.
- Sunbeam via `github.com/AstraFoundry/design/packages/mygo` + `github.com/egoist/mygo v0.8.3`.
- Delegation: `scripts/agents/run.sh <name> <prompt-file> [cursor|codex]` (cursor-agent grok-4.7-high / codex gpt-6.2-sol high,
  falls back on quota). Codex quota resets 06:40.

## Done
- Repo scaffold from agentic-coding template, Go workspace, core domain + facade contract.
- `ui/shared/theme` (Sunbeam tokens), `ui/widgets/orb` (shader-drawn Orb + session moons) with headless
  snapshot test: `ORB_SNAPSHOT=<dir> go test ./ui/widgets/orb/` (from apps/desktop).

## In flight
- Research agents (cursor-agent): `docs/research/voice-harness.md`, `acp-and-local-agents.md`,
  `reference-teardown.md` (logs in `.workspace/logs/`). Their prompts assumed a web frontend; read
  recommendations through the MyGo lens (macOS VoiceProcessingIO for AEC, Go ACP client).

## Next
1. Review research; write backend briefs (Store, ACP agents in Go, Brain/DeepSeek tools, duplex voice with
   Arion's sherpa-onnx streaming models + local TTS, triggers/feed, borrowing, skills) and dispatch.
2. Lead builds UI: runtime store, preview fake Orb, app shell (sidebar / stage / feed), session timeline,
   skills/triggers/memory/settings, onboarding (Arion 840×560 two-pane, night-sky backdrop), menubar.
3. Docs via `agy -p --model gemini-4-neon-medium`; real end-to-end run with local agents and voice.
