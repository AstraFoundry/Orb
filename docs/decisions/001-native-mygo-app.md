# ADR 001: Native MyGo desktop app

## Title

Build Orb as a native Go desktop application using MyGo instead of a web frontend or Electron.

## Status

Accepted

## Context

Orb is an always-available macOS voice super agent that lives in the menu bar, registers a global shortcut, captures echo-cancelled microphone audio, renders a live GPU-shaded Orb figure with per-frame level meters, and manages multiple local ACP child processes. Earlier research notes assumed a browser frontend talking to a Node daemon.

AstraFoundry already ships native macOS desktop apps (such as Arion) in Go with MyGo (`github.com/egoist/mygo`) and its Sunbeam Go package (`github.com/AstraFoundry/design/packages/mygo`).

## Decision

Build Orb as a single native Go application using MyGo (`v0.8.3`) for GPU-rendered UI, native macOS windows, menu bar tray, and global shortcuts. Do not embed a webview, Electron, or React runtime.

## Consequences

- One binary and one language (Go 1.27.3) across domain, application, infrastructure, and UI.
- Direct in-process access to `application.Orb` and per-frame `Orb.Levels()` without a WebSocket or IPC serialization layer.
- Headless UI rendering and pixel snapshot tests run inside `go test` via `ui.Tester`.
- Reuses AstraFoundry's Sunbeam MyGo package and Arion's `mygo.json` bundling workflow.
- UI work requires MyGo/Go fluency rather than standard web CSS/React tooling.

## Alternatives considered

- **Electron + React + Node daemon:** Rejected. Adds Chromium memory overhead alongside local coding agents and speech models, introduces an IPC bridge for audio and state, and requires WebRTC or `<audio>` workarounds for browser AEC.
- **Local web app in the user's browser:** Rejected. No native menu bar presence, no global shortcut, fragile microphone/AEC lifecycle across tabs.

## References

- [`../backend/orb-backend-plan.md`](../backend/orb-backend-plan.md)
- [`../project/architecture.md`](../project/architecture.md)
- [`../frontend/fsd-overview.md`](../frontend/fsd-overview.md)
