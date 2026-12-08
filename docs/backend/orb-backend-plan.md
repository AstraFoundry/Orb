# Orb backend plan (Phase 1)

Read first: `AGENTS.md`, `docs/research/_brief.md`, and the three reports in `docs/research/`
(`voice-harness.md`, `acp-and-local-agents.md`, `reference-teardown.md`). The research assumed a web
frontend; Orb is a **native Go app (MyGo)**, so everything below runs **in one Go process**, no browser,
no Node, no Python sidecar.

## Layout and ownership

| Path | What | Owner |
| --- | --- | --- |
| `packages/core/domain` | Vocabulary (agents, sessions, turns, feed, triggers, skills, facts, borrowables) | lead; extend only additively |
| `packages/core/application/{state,facade}.go` | **The UI contract.** `State` snapshot + `Orb` facade | lead; do not change signatures. Additive fields are allowed if you need them — note them in your report |
| `packages/core/application/ports.go` | Ports the application needs | backend may refine |
| `packages/core/application/*` (everything else) | Use cases and the facade implementation | **B1** |
| `apps/desktop/infrastructure/acp` | ACP connector (`application.Agents`) | **B2** |
| `apps/desktop/infrastructure/{audio,hearing,speech}` | Duplex audio with AEC, ASR/VAD/turn, TTS | **B3** |
| `apps/desktop/infrastructure/{brain,store,borrow,watch,skills,keychain}` | DeepSeek brain, SQLite store, config borrowing, watchers, skills | **B4** |
| `apps/desktop/bootstrap`, `apps/desktop/main.go` | Composition root | lead |
| `apps/desktop/ui/**` | Native UI | **lead only — never edit** |

Every backend package has unit tests with fakes and, where it touches the real world, an integration test
behind an env flag (`ORB_IT=1`) that runs against the real thing on this Mac.

## Rules

- Go 1.27.3 workspace (`go.work`). Module paths `orb.local/core`, `orb.local/desktop`.
  `packages/core` imports only the standard library. Infrastructure imports core, never the reverse.
- Errors: wrap with `%w`; user-facing problems become short, plain sentences in domain `Problem` fields
  (no codes, no stack traces).
- Concurrency: facade methods return fast; long work in goroutines with `context` cancellation. State
  changes go through one hub that coalesces notifications to subscribers.
- Logging: `log/slog`, structured, never log secrets, audio or transcripts at info level.
- Secrets live in the macOS keychain. Orb's service is `si.astrafoundry.orb`, accounts
  `brain/<provider>`. A one-time migration copies service `codex-deepseek-api-key` (any account) into
  `brain/deepseek` when Orb has no brain yet. Listing another app's item omits `-w`.
- Data dir: `~/Library/Application Support/Orb` (override `ORB_DATA_DIR` for tests). Models:
  `<data>/models` (fall back to reading `~/code/orb/.workspace/experiments/voice/models` and Arion's model dir
  during development).
- `go vet ./...` and `go test ./...` must pass in both modules before you finish. Run `gofmt`.
- Concurrent agents share this working tree. Touch only your packages; when you add a dependency, run
  `go mod tidy` in `apps/desktop` at the end. Do not commit — the lead reviews and commits.

## Key decisions (from research)

- **Voice cascade**: AEC'd mic (macOS voice-processing I/O) → Silero VAD + streaming Paraformer bilingual
  zh-en (sherpa-onnx Go bindings `github.com/k2-fsa/sherpa-onnx-go-macos` v2.0.3) → end of turn on VAD
  pause 300–800 ms (+ Smart Turn v3.2 if onnx is runnable in-process; otherwise a punctuation/length
  heuristic) → DeepSeek `deepseek-flash`, thinking disabled, streamed, connection kept warm, preemptive
  start at the pause and cancel if the user resumes → sentence/clause chunker → TTS (Kokoro en
  `af_sarah`; sherpa Kokoro multi-lang for zh, per clause; `say` fallback) → speaker.
- **Barge-in**: VAD speech onset ≥ 200 ms (and not a backchannel like 嗯/mm/uh-huh) while speaking →
  flush playback immediately, cancel LLM + TTS, keep `Turn.Spoken` as the spoken prefix, mark
  `Interrupted`. ACP sessions are never cancelled by barge-in.
- **Fast talker / slow thinker**: tool calls that open/prompt ACP sessions return immediately ("Cursor's
  on it"); ACP progress flows to the session timeline and feed; when a turn ends and Orb is idle and the
  user is not talking, Orb speaks a one-sentence report (Balanced proactivity) as a new Orb turn.
- **ACP**: one child process per session, process group, env scrub (CLAUDECODE, CLAUDE_CODE_*), protocol
  v1, resume via `session/load` when advertised, permission questions queued one per session, default
  reject on timeout/barge-in. Catalog from `acp-and-local-agents.md` §4. Gemini CLI is a dead mount (agy).
- **Feed** (P0): operational items only — needs-you (permission), session finished, session failed, watch
  fired, learned/borrowed. Needs-you and suggestion items are Feed posts with a deterministic ask;
  answering that ask runs the same action as `Act`. Inheritance replaces the onboarding borrow step:
  Orb posts one offer per origin and borrows only after the user chooses `bring`. Speak only results,
  decisions and failures.
- **Triggers** (P1): schedule (cron, local zone), session event, watch-url, watch-path; unchanged-content
  suppression via fingerprints; triggers Orb creates itself start **disabled** ("observe") and appear as a
  feed suggestion the user accepts.
- **Skills**: borrowed `SKILL.md` dirs are mounted, not copied; Orb's own skills live in `<data>/skills`.
  Learning a web/app skill delegates authoring to a mounted coding agent over ACP (Orb's hands build its
  skills), producing a runnable script with a JSON envelope.
