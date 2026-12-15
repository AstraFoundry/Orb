# Operations

See [Goal and reader upgrade](goal-reader-upgrade.md) for migration and rollback.

This section covers local development, environment variables, macOS permissions, speech models, and app packaging.

## Documents

- [`local-dev.md`](local-dev.md) — Go toolchain, preview and snapshot commands, microphone TCC rules, models setup, and environment variables.
- [`deployment.md`](deployment.md) — `mygo.json` bundle configuration, production builds, and planned code signing.

## Environment

- **OS:** macOS 14+ on Apple silicon (`arm64`)
- **Go:** 1.27.3 (`go.work` with `GOTOOLCHAIN=auto`)
- **UI toolkit:** MyGo `v0.8.3` (`go tool mygo` defined in `apps/desktop/go.mod`)
- **Data directory:** `~/Library/Application Support/Orb` (overridden by `ORB_DATA_DIR`)

## Standard commands

```sh
make run        # run Orb from source (falls back to preview until core is wired)
make preview    # run the native UI against the scripted preview Orb
make fresh      # run the preview starting from first-run onboarding
make app        # build and open the development .app bundle (for macOS microphone TCC)
make check      # run go vet and go test in both packages/core and apps/desktop
make snapshots  # render headless UI screenshots to .workspace/snap
make build      # build the production .app and .dmg via MyGo
```
