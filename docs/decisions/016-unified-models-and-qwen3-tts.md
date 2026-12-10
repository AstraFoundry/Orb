# ADR 016: Unified Models section (LLM, ASR, TTS, Realtime) and Qwen3-TTS

## Title

Orb exposes a top-level **Models** section with four secondary tabs — **LLM**, **ASR**, **TTS**, and **Realtime** — using one consistent source-list and provider-connection flow. Local speech synthesis recommends **Qwen3-TTS 0.6B** on the existing `speech.cpp 0.8.11` worker alongside cloud **DashScope Qwen3-TTS** (`qwen3-tts-flash` / `qwen3-tts-flash-realtime`), while typed chat no longer blocks on speech recognition models.

## Status

Accepted

## Context

- **Fragmented configuration.** LLM (`Brain`), TTS (`Voice`), and `Realtime` lived inside Settings with three different widgets, while ASR had no configuration UI beyond Onboarding.
- **On-device Qwen3-TTS is already supported by the pinned worker.** Orb already runs `speech.cpp 0.8.11` (MIT, Metal + Accelerate) for Qwen3-ASR 1.7B. The same binary ships native protocol-3 worker support for `qwen3-tts-0.6b` (1.21 GB Q8_0, Apache-2.0) and `qwen3-tts-1.7b` (2.29 GB Q8_0, Apache-2.0), plus `qwen3-asr-0.6b` (0.84 GB Q8_0).
- **Cloud Qwen3-TTS parity.** Users who prefer cloud synthesis (or lower local RAM usage) need Alibaba Cloud Model Studio (DashScope) `qwen3-tts-flash` / `qwen3-tts-flash-realtime` with regional endpoints (Beijing / Singapore) and the same connect/switch flow as cloud LLMs.
- **Typed chat regression.** Opening a `cascade` session unconditionally called `DiscardInput()` → `ear.Open()`, so a missing `silero_vad.onnx` blocked typed turns (`Say`) even when the microphone was off. `Ear.Check()` also omitted `models.Hearing()`, reporting Ready when Silero VAD was absent.

## Decision

1. **Top-level Models navigation (`/models`).**
   - Sidebar adds **Models** (`⌘4`), shifting Plugins (`⌘5`), Triggers (`⌘6`), and Settings (`⌘7`; `⌘,`).
   - `apps/desktop/ui/pages/models` renders four secondary tabs via `kit.Segmented`: **LLM**, **ASR**, **TTS**, and **Realtime**.
   - Settings removes the duplicated Brain, Voice, and Realtime blocks and keeps general preferences, agents, and dependency health.
2. **Unified two-page connection flow (`features/brain` + `features/speechsetup`).**
   - Every tab follows the same pattern: configured/local sources at the top (with Recommended badge, download/install progress for local models, model selector, and voice + Listen controls on active TTS), and connectable cloud providers below.
   - Onboarding (`apps/desktop/ui/pages/onboarding`) reuses `features/speechsetup` in compact mode right after Thinking, unifying speech setup into one Voice step with **ASR / TTS / Live** tabs instead of hardcoding on-device models; users can configure local or cloud speech providers immediately and refine them later in **Models**.
   - Cloud credentials live only in macOS Keychain (`brain/<provider>`, `asr/<provider>`, `tts/<provider>`, `realtime/<provider>`), never in `State` or disk JSON.
   - **Cross-capability key reuse:** when a provider key (e.g., DashScope, OpenAI, Gemini) is already saved for one tab, the other tabs surface a `shared:<provider>` entry that copies the key on explicit user selection (**Use**).
   - **LLM** adds `dashscope` (Qwen, Beijing / Singapore) alongside DeepSeek, OpenAI (with a secondary **API key / ChatGPT subscription (OAuth)** selector ported from Arion's PKCE loopback + Republic `codex` flow under `brain/chatgpt`, `originator: orb`, storing only `refresh_token`, `account_id`, and `email` in Keychain), Anthropic, Google Gemini, OpenRouter, and compatible endpoints through Republic ([ADR 015](015-model-providers-through-republic.md)).
   - **ASR & TTS** add **DeepSeek** (`POST https://api.deepseek.com/v1/tools/asr` for WAV/Opus transcription and `POST https://api.deepseek.com/v1/tools/tts` for 24 kHz PCM synthesis with `stella` / `tide` voices and `filter_markdown: true`), automatically reusing an existing `brain/deepseek` Keychain item via `shared:deepseek`.
3. **Recommended local TTS default and cloud TTS router.**
   - `local:qwen3-tts-0.6b` (`Qwen3-TTS-12Hz-0.6B-CustomVoice-Q8_0.gguf`, pinned commit `fd9df9364613a92a86b4137074bc281204823033`) is the recommended local default, driven by a resident `speech.cpp 0.8.11` worker (`apps/orbd/infrastructure/ttsworker`). `local:qwen3-tts-1.7b`, `local:kokoro`, and `local:macos-say` remain selectable alternatives.
   - `apps/orbd/infrastructure/speech/router.go` routes synthesis dynamically to local Qwen3-TTS, DeepSeek TTS (`POST /v1/tools/tts`, 24 kHz PCM), DashScope Qwen3-TTS (HTTP SSE 24 kHz PCM), OpenAI / OpenAI-compatible `/audio/speech`, Kokoro, or macOS `say`, with automatic fallback to Kokoro → macOS `say` when a local GGUF is not yet downloaded or a cloud call fails.
   - `apps/orbd/infrastructure/speechregistry` manages `<data>/speech.json`, Keychain refs, `speechmodel` download stores, and SQLite settings columns (`005_speech_sources.sql`: `asr_source`, `asr_model`, `tts_source`, `tts_model`).
4. **Decoupled typed chat and accurate VAD health.**
   - `realtime.Config.TextOnly` is set when `audio == false` (`Say` with microphone off); `cascade` skips `ear.Open()` and TTS synthesis in text-only mode so typed conversations work even before voice models are installed. A text-only session also has no playback receipt. It holds unheard results until the typed turn finishes, marks a completed announcement heard once, and drops an interrupted one for that session instead of retrying it. Stopping holds any remaining results until the next user turn. A voice session still waits for `playback.started` / `playback.completed`.
   - `Ear.ensure()` validates `models.Hearing()` (`silero_vad.onnx`) before spawning the 2 GB `speech` worker, `Ear.Check()` reports `NotReady` (`Silero VAD missing`) when Silero VAD is absent, and installing an ASR model through `speechregistry.Install` also downloads `silero_vad.onnx` when missing.

## Consequences

- **One mental model for all models.** Users manage LLM, ASR, TTS, and Realtime in one section with identical connect, switch, and model-picker flows.
- **No extra local runtime.** Qwen3-ASR and Qwen3-TTS share the same pinned `speech.cpp 0.8.11` binary and SHA-256 verified store (`speechmodel`), reusing Arion's copy or `~/Library/Caches/speech.cpp/models` when available.
- **Graceful out-of-the-box behavior.** Before `qwen3-tts-0.6b` is downloaded, TTS falls back to Kokoro or macOS `say`, and typed chat works immediately regardless of VAD/ASR state.

## References

- [ADR 015: Language models through Republic](015-model-providers-through-republic.md)
- [Speech providers research](../research/speech-providers.md)
- Code: `packages/core/domain/brain.go`, `packages/core/application/{state,facade,ports,page}.go`, `apps/orbd/infrastructure/{ttsworker,speech,speechregistry,speechmodel,hearing}/`, `apps/desktop/ui/{features/speechsetup,pages/models}/`
