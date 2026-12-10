# Replace a stale daemon only once it is idle

## Status

Accepted

## Context

`orbd` is a resident daemon. Closing the Orb window does not stop it, so agents and the speech workers keep running and the next launch reconnects. That also means installing a new app bundle replaces the file on disk while the old process keeps the previous binary mapped. The new window finds the lock, logs that a daemon is already running, and talks to the old process.

Orca (stablyai/orca) keeps the same split: a normal quit, a crash, and an update relaunch leave the terminal daemon and its agents alive. After an update it compares the packaged version in the daemon's pid record with the app it just launched. An idle stale daemon is replaced. A stale daemon that still has a live terminal or agent is kept, and the host asks again every five minutes until the daemon is idle. `shutdownIfIdle` refuses while any session or client that counts as work is attached. A stamp the host cannot verify is not a reason to kill the process. Development builds never recycle. Lody does the opposite for its embedded CLI: app quit sends SIGTERM and then SIGKILL, so the next launch always starts the CLI from the new bundle, and running agents stop with the quit.

Orb's tasks are not terminals, and a local reinstall often keeps the same version string. The signal has to be the binary the daemon loaded, not only the marketing version.

## Decision

A packaged host compares the build stamp in `orbd.json` with the `orbd` inside its own bundle.

- The stamp is the path, device, inode, size, and modification time captured when the daemon starts, plus the release version `make orbd` burns in from `mygo.json`.
- The same file is current. A different file, or two real release versions on the same file, is stale. A discovery record with no stamp is stale once, so a daemon from before this rule can be replaced. A partial stamp, or a bundle the host could not stat, is unverified and is kept.
- An unpackaged host, including any start that sets `ORB_DAEMON_BINARY`, never replaces a running daemon.
- The host asks the daemon on `POST /lifecycle/shutdown-if-idle`. The daemon closes admission, then exits only when no voice session is open and every task is terminal. If work is live, admission opens again and the daemon stays. The host connects to it and asks again every five minutes.
- A daemon that does not offer the route, or that agrees to exit and does not, is kept. The host does not start a second process against the lock and does not signal the pid.
- Quitting the window still does not stop a current daemon, including one with nothing in flight. An idle current daemon is the resident process the next launch reconnects to. Only a stale daemon is retired, and only once it is idle.

`Task.Reattach` still resumes delegated work after a daemon actually restarts. This rule is what decides that the restart may happen.

## Consequences

- Reinstalling a packaged Orb picks up the new daemon without cutting off a voice session or a running task.
- The first launch against a daemon that predates the lifecycle route cannot prove the daemon is idle, so that process stays until it exits on its own.
- A development `go run` can sit beside a packaged daemon and will not retire it.

## Alternatives considered

- Stop `orbd` whenever the app quits, as Lody stops its embedded CLI. Rejected. Agents and speech workers are supposed to outlive the window.
- Retire an idle current daemon when the last host disconnects, as Orca retires an empty current-generation daemon. Rejected. Orb's daemon stays resident so the next open does not pay a cold start.
- Kill the pid whenever the file on disk differs, without asking the daemon. Rejected. A host that cannot see live work would cut off agents.
- Compare only the version string. Rejected. A rebuilt bundle often keeps `0.1.0`, which is the case that left the old process in place.

## References

- Orca: session restore, and the stale-bundle recycle (`resolveStaleDaemonRecycleVersion`, `shutdownIfIdle`, five-minute recheck).
- Lody: `shutdownForQuit` on the embedded CLI (`apps/electron/src/main/services/cli-service.ts`).
- [ADR 007](007-voice-first-superagent-harness.md). Product: the daemon stays up when the window closes.
