# Local development

## Toolchain

- **Go 1.27.3** with `cgo` enabled. `go.work` pins `go 1.27.3` and joins `packages/core` and `apps/desktop`.
- **macOS 14+ on Apple silicon** with Apple Command Line Tools (`xcode-select --install`).
- **MyGo CLI** is declared as a Go tool in `apps/desktop/go.mod` (`tool github.com/egoist/mygo/cmd/mygo`) and invoked via `go tool mygo`.

## Running Orb

### From source

```sh
make run
```

Runs `cd apps/desktop && go run .`. Until `apps/desktop/bootstrap/core.go` wires the full core, `main.go` logs a warning and falls back to the scripted preview Orb.

### Scripted preview

```sh
make preview
```

Runs `ORB_PREVIEW=1 go run .` inside `apps/desktop`, driving the real native UI with `ui/shared/runtime/preview`. Use `make fresh` (`ORB_PREVIEW=1 ORB_FRESH=1`) to start at the first-run onboarding window, or pass `ORB_PATH` to open a specific route directly:

```sh
cd apps/desktop && ORB_PREVIEW=1 ORB_PATH=/session/s-codex go run .
```

## Headless UI snapshots

Render every screen of the main window, onboarding steps, and Orb figure phases headlessly without opening a desktop window:

```sh
make snapshots
```

This runs:

```sh
cd apps/desktop && ORB_SNAPSHOT=<dir> go test ./ui/... -run 'Snapshot|Flow' -count=1
```

By default `make snapshots` writes PNGs to `.workspace/snap/`. To render a single main-window snapshot, set `ORB_SNAPSHOT_ONLY` (for example, `home`, `home-dark`, `home-zh`, `session`, `skills`, `triggers`, `memory`, `settings`).

To regenerate `apps/desktop/resources/icon.png` from the Orb shader:

```sh
make icon
```

## On-device speech models (planned)

`make models` points to `./scripts/models.sh` (planned; not yet in the repository).

Once implemented, models live in `<data>/models` (`~/Library/Application Support/Orb/models`), covering:

- Silero VAD ONNX (`silero_vad.onnx`)
- Streaming Paraformer bilingual zh-en int8 (`sherpa-onnx`)
- Smart Turn v3.2 CPU ONNX (`smart-turn-v3.2-cpu.onnx`, optional)
- Kokoro English int8 (`kokoro-v1.0.int8.onnx` + `voices-v1.0.bin`) and sherpa multi-lang Kokoro v1.1 for Chinese

During development, the voice packages fall back to reading cached models in `.workspace/experiments/voice/models` and Arion's read-only model directory (`~/Library/Application Support/Arion/models`).

## Microphone permission and macOS TCC attribution

macOS attributes microphone access (TCC) to the responsible app bundle, not to an unbundled binary launched from a shell. Running `go run .` from a terminal inherits the terminal's TCC identity and can fail or trigger misleading prompts.

When testing microphone capture or onboarding's Microphone step, build and launch the development `.app` bundle instead:

```sh
make app
```

`make app` runs `cd apps/desktop && go tool mygo dev`, which packages a development `Orb.app` using `apps/desktop/mygo.json` (including `NSMicrophoneUsageDescription`) and opens it as its own bundle (`si.astrafoundry.orb`).

If microphone permission was previously denied, reset it for testing or open **System Settings › Privacy & Security › Microphone** (onboarding's retry button opens that pane directly).

## Environment variables

| Variable | Effect |
| --- | --- |
| `ORB_DATA_DIR` | Overrides Orb's data directory (default `~/Library/Application Support/Orb`). Useful for isolated test runs. |
| `ORB_LANG` | Sets initial UI language (`en` or `zh-Hans`, checked before `LC_ALL` and `LANG` in `bootstrap/app.go`). |
| `ORB_PREVIEW` | Set to `1` to run the UI against the scripted preview Orb (`ui/shared/runtime/preview`). |
| `ORB_FRESH` | Set to `1` (with `ORB_PREVIEW=1`) to start at first-run onboarding instead of the main window. |
| `ORB_PATH` | Initial route for the main window (for example, `/`, `/session/s-codex`, `/skills`, `/triggers`, `/memory`, `/settings`). |
| `ORB_SNAPSHOT` | Output directory for headless UI snapshot PNGs during `go test ./ui/...`. |
| `ORB_SNAPSHOT_ONLY` | Filter a single snapshot name in `ui/app/app_test.go` (such as `home` or `home-dark`). |
| `ORB_ICON` | Output file path for `TestAppIcon` in `ui/widgets/orb/icon_test.go`. |
| `ORB_IT` | Set to `1` to enable live integration tests against real local ACP agents or APIs. |
