# R1 report — Runtime

Checked 2026-12-06. Nothing under `apps/desktop/ui/` was edited. Not committed.

## Contract changes

`application.Deps` gained `SkipAgentProbe bool`. `Start` skips the Phase 1 ACP catalog probe when it is set. `facade.go` and `state.go` are unchanged. orbd sets the flag so startup probes each agent once, through `gateway.Registry`.

`protocol.Publish` writes `orbd.json` as mode `0600` before the rename. The function signature is unchanged.

No type in `packages/core/{llm,gateway,task,realtime}` was changed by this workstream. `protocol` message types are unchanged. `state.patch` is still defined and still unused; the daemon sends full `state.snapshot` values.

## What landed

| Path | Role |
| --- | --- |
| `apps/orbd` (`orb.local/orbd`, in `go.work`) | Resident daemon: flock single instance, discovery file, LaunchAgent install/uninstall, protocol server, composition root |
| `packages/core/protocol` | Handshake, commands, PCM frames, playback receipts, discovery record |
| `packages/core/application/projection.go` | `State` assembled from the legacy snapshot plus voice, tasks, and model profiles |
| `apps/desktop/infrastructure/orbclient` | `application.Orb` over the socket, including host audio and actions |
| `apps/desktop/bootstrap`, `apps/desktop/main.go` | Start orbd if it is not running, reconnect, and keep it alive when the window closes |

The composition root is `apps/orbd/internal/runtime`. It opens the Phase 1 application for persisted settings, skills, borrow, and direct sessions, then overlays the modules from the other reports: gateway catalog, `task.Manager` with the Main Agent worker, `realtime.OpenRuntime` and the cascade provider, memory libraries, perception, and the proactive scheduler. `Snapshot` calls `application.ProjectRuntime` and replaces agent rows with the gateway probe (availability, problem, version, modes). An explicit agent preference still wins; otherwise an agent is enabled when its availability is ready. Legacy rows are not hidden just because their own probe never ran.

`apps/desktop/bootstrap/e2emic.go` moved to `apps/orbd/internal/runtime/e2emic.go`. With `ORB_IT=1` and `ORB_E2E_SPEECH` set, the daemon plays those clips and writes reply WAVs under `ORB_E2E_OUT`. Speech stays on the daemon, so closing the window does not cut it off. `ORB_E2E_LEAD` is the silence before the first clip (default 2s). `ORB_E2E_CLOSE_WINDOW=<agent id>` closes only the main window once a session for that agent is working or a non-terminal task lists that agent. The host process stays connected.

The host finds orbd via `ORB_DAEMON_BINARY`, else a sibling of the desktop executable, else `PATH`. It starts it with `Setsid` and `-data-dir` set to the same directory the host uses (`ORB_DATA_DIR` or `~/Library/Application Support/Orb`). A second start that finds the lock logs `Orb daemon is already running` and exits 0. Quit calls `Disconnect` and does not signal orbd. `OnWindowAllClosed` is empty. The client reconnects with backoff from 100ms to 2s and restores the last `Listen` choice. `screen.snapshot` returns `protocol.ScreenSnapshot` so `perception.Screen` can check the JPEG.

`playClause` in the Phase 1 voice path marks a turn heard when playback starts and advances `Spoken` only after the speaker drains. A barge-in during the clause interrupts the turn instead of deleting it. The daemon's live voice path is the realtime runtime, not this function.

## Ported from

| Behavior | Source |
| --- | --- |
| One resident daemon, discovery file, host starts it and reconnects, closing the UI does not stop it | Qwen-Live-Harness `daemon.ts`, `daemon-connection.ts`, `daemon-lifecycle.ts` |
| Local WebSocket, token greeting, JSON commands, binary PCM, playback receipts, one controlling host | qwen-audio-agent Gateway Client Protocol |
| Recorded-speech stand-in for the microphone | Phase 1 `apps/desktop/bootstrap/e2emic.go`, now on the daemon |

## Where Orb differs

- The daemon is a Go process (`orbd`), locked with `flock` on `<data>/orbd.lock`. The LaunchAgent label is `si.astrafoundry.orbd` (`RunAtLoad`, `KeepAlive` only when the exit was not successful). The host can also spawn it; a new session is what keeps that child alive after the window and the host exit.
- Discovery is `<data>/orbd.json`: port, 64 hex-character token, pid. The socket path is `/orb`.
- State is a full snapshot. The reference patches fields.
- The Main Agent sits between the voice runtime and the gateway. That split belongs to R3 and R4; this composition only wires it.
- Phase 1 still owns settings, skills, borrow, and direct `OpenSession`. Those commands are not reimplemented here. Its ACP connector is not probed at startup.
- Host capture is 16 kHz, 320 samples (20 ms). The server closes a connection that sends another size. Playback is 24 kHz. One host holds the lease.

## Verification

```sh
cd packages/core && go vet ./protocol/ ./application/ && go test ./protocol/ ./application/
cd apps/orbd && go vet ./internal/... . && go test ./internal/... .
cd apps/desktop && go vet ./bootstrap/ ./infrastructure/orbclient/ && go test ./bootstrap/ ./infrastructure/orbclient/
```

All of those passed on 2026-12-06. `make check` does not build or test `apps/orbd`. `infrastructure/orbclient` has no tests of its own; the server tests cover handshake, reconnect, listen restore, audio drain, and a disconnect that leaves the discovery file in place. The lock test re-executes the daemon binary and expects the second process to exit 0 while the parent holds the lock.

## End to end

Built `/tmp/orbd-r1` and `/tmp/orb-r1`. Fresh data dir `/tmp/orb-r1-data`. Clip: `say -v Samantha` “Ask Cursor to list the files in the orb repository.” Environment: `ORB_IT=1`, onboarding skipped, listen on, `ORB_E2E_SPEECH` that clip, `ORB_E2E_LEAD=18s`, `ORB_E2E_CLOSE_WINDOW=cursor`, `ORB_DAEMON_BINARY=/tmp/orbd-r1`. A typed follow-up of the same request, with the absolute path, was scheduled at 40s (`ORB_DEMO_SAY` / `ORB_DEMO_SAY_DELAY`) because earlier spoken transcripts did not make the voice model call `spawn_thinking`.

| Time (+08) | What happened |
| --- | --- |
| 22:55:33 | Daemon ready, pid 1625. Host logged one missing-discovery warning, then connected. |
| 22:55:48 | One probe line per agent. Cursor, Antigravity, Claude, Codex, and OpenCode ready. Gemini and Qwen broken. Kimi needs auth. |
| 22:55:59 | Spoken user turn: `as curcer tilithe files in the ory`. Orb asked which directory. `reply-01.wav`. No task. |
| 22:56:13 | Typed turn: “Ask Cursor to list the files in /Users/steven/code/orb. Only list them.” Orb said it had asked Cursor. Task `TUFNW4C43IQOZ6XIGGRNGL36D2`, origin typed, state delegated, agents `cursor`, session `2QEESLA3VYHBXQFRB55XOCGGA3`. |
| 22:56:27 | Host log: `recorded speech test main window closed`. orbd still pid 1625. `cursor-agent … acp` pid 3288 was its child. |
| after the window closed | Host process killed. orbd's parent became pid 1. Cursor stayed a child of 1625 and finished. |
| 22:57:11 | Result turn stored and spoken (480 bytes of the original text marked spoken). The listing names `.git`, `apps`, `docs`, `packages`, and the other top-level entries. Nothing in the repo was written by the agent. |
| 22:57:36 | Task completed. `Heard` true, `Notified` true. `reply-04.wav` (961244 bytes) is the spoken listing. `orbd.json` still mode `0600`, pid 1625, 64-character token. |

Both processes were then stopped, including the Cursor child. Nothing was left running.

The spoken clip did reach the cascade and was answered out loud. It did not dispatch Cursor. The dispatch, the window close during that work, and the spoken result after the host had exited are the typed follow-up. That is the same request the clip was meant to carry, after the recognizer had mangled it.

## Gaps

- Paraformer still misses “orb repository”. This run heard `as curcer tilithe files in the ory`. A clearer earlier transcript (`ask cursor to list the files in the orbreposit`) still got a clarification instead of `spawn_thinking`.
- Kokoro skips paths, backticks, arrows, and the em dash as OOV. The stored turn keeps the original text.
- Settings, skills, borrow, and direct sessions still go through the Phase 1 application and the desktop ACP package. Replacing those routes means dropping `openLegacy`.
- `state.patch` is unused.
- `make check` does not include the orbd module. Use the commands above.
