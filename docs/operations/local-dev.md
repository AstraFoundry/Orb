# Local development

## Toolchain

- **Rust 1.89 or newer** with Cargo, rustfmt and Clippy. Keep the checked-in `apps/orbd/Cargo.lock`. The native daemon also uses a C compiler for bundled SQLite.
- **Python 3.11 or newer** with `aiohttp` and `websockets` 15 or newer for the isolated process checks.
- **Go 1.27.3** with `cgo` enabled. `go.work` pins `go 1.27.3` and joins `packages/core`, `apps/desktop`, `apps/orbd` and `qta`.
- **macOS 14+ on Apple silicon** with Apple Command Line Tools (`xcode-select --install`).
- **MyGo CLI** is declared as a Go tool in `apps/desktop/go.mod` (`tool github.com/egoist/mygo/cmd/mygo`) and invoked via `go tool mygo`.

## Running Orb

### From source

The [Rust daemon](../backend/rust-orbd.md) is under development. A [scripted replay](../quality/page-action-replay.md) exposed a gap in page write authorization. Keep the daemon away from real tools and user data during review.

| Command | Effect |
| --- | --- |
| `make orbd-native` | Build `apps/orbd/target/release/orbd` with locked dependencies. Nothing starts or installs. |
| `make check-orbd` | Run formatting, lint, unit tests, Go interoperability checks and isolated process tests. |
| `make orbd` | Build the daemon and stage it for bundling on an Apple silicon Mac. |
| `make orbd-native ORBD_IMPL=go` | Build the previous daemon at `apps/orbd/target/rollback/orbd`. |

### Daemon selection

`make run` builds the selected daemon, sets `ORB_DAEMON_BINARY` and runs the desktop. A caller-supplied binary path takes precedence. The [desktop bootstrap](../../apps/desktop/bootstrap/core.go) reuses a running owner of the same profile, even after you switch builds. Use `make run ORBD_IMPL=go` for the previous implementation once that owner has closed.

For an isolated process review, use a temporary home with no credentials, no installed agents on its path, and a new private `ORB_DATA_DIR`. The [process fixture](../../apps/orbd/tests/loopback.py) configures an isolated home and local providers. Keep a backup of a closed profile before any migration trial. Include Markdown files, surface revisions and plugin generations alongside SQLite.

### Scripted preview

```sh
make preview
```

Runs `ORB_PREVIEW=1 go run .` inside `apps/desktop`, driving the real native UI with `ui/shared/runtime/preview`. Use `make fresh` (`ORB_PREVIEW=1 ORB_FRESH=1`) to start at the first-run onboarding window, or pass `ORB_PATH` to open a specific route directly:

```sh
cd apps/desktop && ORB_PREVIEW=1 ORB_PATH=/goals go run .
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

By default `make snapshots` writes PNGs to `.workspace/snap/`. To render a single main-window snapshot, set `ORB_SNAPSHOT_ONLY` (for example, `home`, `home-dark`, `home-zh`, `feed`, `goals`, `goal`, `plugins`, `plugins-connectors-zh`, `triggers`, `settings`).

To regenerate `apps/desktop/resources/icon.png` from the Orb shader:

```sh
make icon
```

## On-device speech

`make models` runs `./scripts/models.sh`. It installs Silero VAD (`silero_vad.onnx`, required for voice turn detection) and the multi-language Kokoro pack into `<data>/models` (`~/Library/Application Support/Orb/models`), copying from `.workspace/experiments/voice/models` when those files are already there.

Orb hears with **Qwen3-ASR 1.7B Q8_0** (2.18 GB, or optional **Qwen3-ASR 0.6B Q8_0**, 0.84 GB) and recommends **Qwen3-TTS 0.6B Q8_0** (1.21 GB, or optional **Qwen3-TTS 1.7B Q8_0**, 2.29 GB) for on-device speech synthesis, all run by the same pinned `speech.cpp 0.8.11` worker with Metal. Users download or switch between local and cloud models (including DashScope Qwen3-TTS / Qwen3-ASR) from the top-level **Models** section (`/models` → **LLM · ASR · TTS · Realtime**). Installing a local ASR model from the UI also fetches `silero_vad.onnx` automatically when missing. Until Qwen3-TTS is downloaded, synthesis falls back to Kokoro or macOS `say`. Typed chat works even when voice models are not installed.

If Arion is on this Mac, Orb reuses Arion's verified model in place when `~/Library/Application Support/Arion/models/qwen3-asr-1.7b-gguf-q8/.verified.json` names the same artifact and file digest and the file is the catalog size. The 2 GB file is hashed once; later starts remember that digest by path, size, and modification time under Orb's data directory. Orb does not copy it.

The worker is `speech` from speech.cpp **0.8.11**. Orb looks for its own bundle first (`Orb.app/Contents/Resources/asr/speech`, including the dev bundle), then `/Applications/Arion.app/Contents/Resources/asr/speech`.

To build Orb's own worker (this clones speech.cpp, so it needs a network connection, CMake, and the macOS 14 SDK):

```sh
make asr-runtime
```

That writes `apps/desktop/resources/darwin-arm64/asr/speech` plus license files. `mygo` copies `resources/darwin-arm64` into the app the same way it copies `orbd`, so the binary is bundled at `Contents/Resources/asr/speech`. `make check` does not run this target.

### Local voice protection

Recording a voiceprint downloads the bilingual CAM++ model (about 28 MB). Wake detection downloads a bilingual Zipformer archive (about 32 MB). Both use Silero. The desktop verifies SHA-256 pins and caches the required files in `<data>/models/voiceguard`. Later runs use the cache offline. The [model source and policy](../decisions/032-local-voice-protection.md) are independent of ASR selection.

`<data>/voiceprints.json` contains sensitive speaker embeddings and switches, with file mode 0600. No enrollment audio is saved. Settings can delete individual profiles. A configuration reset keeps voice protection, a data reset deletes it, and a models reset keeps profiles but requires the models again.

## Microphone permission and macOS TCC attribution

macOS attributes microphone access (TCC) to the responsible app bundle, not to an unbundled binary launched from a shell. Running `go run .` from a terminal inherits the terminal's TCC identity and can fail or trigger misleading prompts.

When testing microphone capture or onboarding's Microphone step, build and launch the development `.app` bundle instead:

```sh
make app
```

`make app` runs `cd apps/desktop && go tool mygo dev`, which packages a development `Orb.app` using `apps/desktop/mygo.json` (including `NSMicrophoneUsageDescription`) and opens it as its own bundle (`si.astrafoundry.orb`).

Opening the microphone asks macOS itself when Orb has never been granted or denied. The system prompt appears then; Orb does not send the user to System Settings first. A previous denial cannot show that prompt again. Reset it for testing, or use onboarding's retry button, which opens **System Settings › Privacy & Security › Microphone**.

## Stopping orbd

Run `make stop-orbd` from the repository root to stop the resident daemon and keep the data. Quit Orb first if it should stay stopped. An open client or LaunchAgent can start it again. Finish active voice sessions and tasks first because a manual stop can interrupt them.

The command uses `ORB_DATA_DIR` or the default Orb directory. It checks the recorded PID, startup executable identity, current user and open profile lock before sending SIGTERM. It waits up to ten seconds and never escalates to SIGKILL. An already stopped profile needs no cleanup.

## Resetting Orb

`scripts/reset.sh` resets Orb on this Mac at one level. It stops Orb's app and daemon first: an open app would start the daemon again. Every level except `config` asks you to type `reset`; `YES=1` skips the question. `ORB_DATA_DIR` resets another data folder, and then only that folder's daemon is stopped.

| Command | What it clears | What it keeps |
| --- | --- | --- |
| `make reset` | Settings, the onboarding flag, agent choices, model profiles (`models.json`), answered setup offers (`inherit.json`), `proactive.json`, window positions. Orb opens at onboarding again. | Conversations, goals, the Feed, memory, triggers, skills, connectors, speech models, Keychain items |
| `make reset-data` | Everything in the data folder except `models/` | Speech models, Keychain items |
| `make reset-models` | Orb's own `models/` (speech recognition and synthesis) | Arion's models, which Orb reuses again at onboarding |
| `make reset-secrets` | Keychain items of service `si.astrafoundry.orb`: API keys and connector secrets | All files |
| `make reset-all` | Data, models and Keychain items, plus the dev app's window state | Arion and its models |

## Environment variables

| Variable | Effect |
| --- | --- |
| `ORB_DATA_DIR` | Overrides Orb's data directory (default `~/Library/Application Support/Orb`). Useful for isolated test runs. |
| `ORB_DAEMON_BINARY` | Starts this `orbd` instead of the one beside the app. Set, the host treats itself as a development build and does not replace a daemon that is already running. |
| `ORB_LANG` | Sets initial UI language (`en` or `zh-Hans`, checked before `LC_ALL` and `LANG` in `bootstrap/app.go`). |
| `ORB_PREVIEW` | Set to `1` to run the UI against the scripted preview Orb (`ui/shared/runtime/preview`). |
| `ORB_FRESH` | Set to `1` (with `ORB_PREVIEW=1`) to start at first-run onboarding instead of the main window. |
| `ORB_PATH` | Initial route for the main window (for example, `/`, `/feed`, `/goals`, `/plugins`, `/triggers`, `/settings`). |
| `ORB_SNAPSHOT` | Output directory for headless UI snapshot PNGs during `go test ./ui/...`. |
| `ORB_SNAPSHOT_ONLY` | Filter a single snapshot name in `ui/app/app_test.go` (such as `home` or `home-dark`). |
| `ORB_ICON` | Output file path for `TestAppIcon` in `ui/widgets/orb/icon_test.go`. |
| `ORB_IT` | Set to `1` to enable live integration tests against real local ACP agents or APIs. |

### Desktop diagnostics

The daemon records redacted JSON lines in `~/Library/Application Support/Orb/computer.jsonl`, with one rotated file named `computer.jsonl.1`. Each file is limited to 2 MiB with mode 0600. The asynchronous writer reports queue overflow or write failures in the daemon log.

Join a saved Orb turn's `turns.id` to the `reply_id` of a reply record. Filter the other events by its `response`. A call ID links a step to its optional picture. Reply and routing events may arrive in either order. A missing picture event means there is no recorded acquisition attempt. An available picture means a local capture returned data. It cannot prove provider delivery or understanding.

For one daemon run, compare monotonic microsecond offsets in `steering`, `scope`, `reply`, `step`, `picture` and `host_timing` records. Use the previous response on steering to find the old work. Match the new reply by its response ID. The earliest available picture or observed step gives the first usable view. Compare the last old paint and the first new paint or dispatch with steering time. Steering records when the daemon handles speech onset or typed submission. It cannot measure physical microphone onset or the first keystroke.

In `host_timing`, `review_us` measures local review wait. Nonzero `dispatch_us`, `first_paint_us` and `last_paint_us` are lower bounds. Add `uncertainty_us` to obtain each upper bound. Intervals that overlap the steering event cannot establish ordering. `late` means the host replied after the waiter retired. It does not establish late execution. A dispatch measures a driver attempt. Paint times exclude failed frames and rollback. A missing record gives no proof of cancellation. `observed_bytes` counts a visible UTF-8 prefix in a matching plain field, with zero also used for unavailable evidence. No typed value is included.

A `stale_context` step means input was skipped. Look for a new `observe` and a separate proposal before counting another action. `window_pending` indicates that the window did not become ready within the retry budget. `read_failed` can include denied access. Check `manual_input` and `unexpected_app` separately. An app recorded as `other` may be absent from the result.

A rejected input proposal can have a host response without delivering input. Check `blocked_before_input`, `host`, `status` and `reason` together. In particular, `screen_changed` fails preflight and `unstable` marks a subsequent retry blocked by the daemon. A false flag alone does not prove delivery. Compare the normalized `scroll_y` of corresponding observed scroll areas. Treat a changed percentage as evidence about the viewport, never proof of who moved it. Native Settings navigation appears as a selectable row or menu command with `native_select`.

```sh
cd "$HOME/Library/Application Support/Orb"
reply=$(sqlite3 -readonly orb.db "SELECT id FROM turns WHERE speaker='orb' ORDER BY at DESC LIMIT 1")
python3 - "$reply" <<'PY'
import json, pathlib, sys
events = [json.loads(line) for name in ("computer.jsonl.1", "computer.jsonl")
          if (path := pathlib.Path(name)).is_file() for line in path.read_text().splitlines()]
ids = {e["response"] for e in events if e.get("reply_id") == sys.argv[1]}
for e in events:
    if e.get("response") in ids:
        print(json.dumps(e, ensure_ascii=False))
PY
```

A step includes the previous target, host status, duration, control count and projected roles, selection, focus and switch states. Only a fixed list of system labels can appear. Queries, free-form labels, values, speech, image bytes, tokens and paths stay outside this trace. A filtered observation can omit a control even when it exists in the full tree. A shared frame can be rejected during revalidation.

For desktop drawings, match a scope of `ink` with a `display_ink` step and an `ink_ready` host receipt. Its `binding` distinguishes an independent drawing (`independent`), a new layer anchored to existing content (`append`) and a revision of an existing layer (`replace`). A successful clear reports `cleared`. Preview packets, layer identifiers, paths and captions are omitted. A receipt confirms a commit but cannot establish visual alignment or whether the result matches the request. For older traces that recorded a drawing as `other` and `blocked`, compare the timestamp with the daemon's `voice annotation finished` record before diagnosing a denial.
