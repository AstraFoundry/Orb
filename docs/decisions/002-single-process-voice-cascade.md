# ADR 002: Single Go process with an in-process voice cascade

## Title

Run Orb's full-duplex voice pipeline as an in-process cascade inside the single Go binary rather than a Python sidecar or a speech-to-speech model.

## Status

Accepted

## Context

Orb needs low-latency, full-duplex English and Simplified Chinese voice interaction on an Apple silicon Mac with a DeepSeek API key and no OpenAI or Gemini API key. The voice loop must support barge-in (stopping speech without cancelling running ACP tasks) and fast-talker/slow-thinker tool calling.

The voice harness research benchmarked streaming ASR, Silero VAD, Smart Turn v3.2, Kokoro TTS, macOS `say`, and DeepSeek `deepseek-flash`, and evaluated speech-to-speech models (Moshi, PersonaPlex, MiniCPM-o 4.5, Qwen-Omni, Step-Audio 2).

## Decision

Run a modular cascade in-process inside the Go binary:

1. Echo-cancelled 16 kHz capture and 24 kHz playback via macOS VoiceProcessingIO (`infrastructure/audio`).
2. Silero VAD and streaming bilingual zh-en Paraformer via `sherpa-onnx-go-macos` (`infrastructure/hearing`), with end-of-turn on a 300–800 ms VAD pause plus a turn classifier or punctuation heuristic.
3. Streamed DeepSeek `deepseek-flash` with thinking disabled and a warm HTTP/2 connection (`infrastructure/brain`), started preemptively at the pause and cancelled if the user resumes.
4. Sentence/clause-chunked Kokoro TTS (English `af_sarah`, sherpa multi-lang Kokoro for Chinese) with macOS `say` fallback (`infrastructure/speech`).

## Consequences

- No Python environment, uv virtualenv, or localhost WebSocket sidecar to manage, package, or keep in sync.
- Acoustic echo cancellation runs directly at the OS audio unit level where capture and playback share the same reference.
- The text LLM (`Brain` port) stays swappable (`deepseek`, `openai-compatible`, or local `llama.cpp`) and keeps full tool-calling control over ACP sessions.
- Native cgo bindings (`sherpa-onnx-go-macos`, VoiceProcessingIO) tie Phase 1 voice builds to macOS Apple silicon.

## Alternatives considered

- **Python sidecar (Pipecat / uv + sherpa-onnx):** Rejected for the native app. Adds a second runtime, packaging complexity, and a localhost audio transport for no benefit once Go bindings exist.
- **Speech-to-speech models (Moshi, PersonaPlex, MiniCPM-o 4.5, Qwen-Omni):** Rejected for Phase 1. They cannot cleanly host long-lived ACP sessions, consume large RAM alongside coding agents, or lack bilingual zh/en + tool-calling support on Apple silicon.
- **LiveKit Agents / WebRTC server:** Rejected. Multi-party media server machinery is unnecessary for one user on one Mac.
- **TEN Framework:** Rejected. Its license prohibits deploying on end-user devices.

## References

- [`../research/voice-harness.md`](../research/voice-harness.md)
- [`../backend/orb-backend-plan.md`](../backend/orb-backend-plan.md)
- [`../project/architecture.md`](../project/architecture.md)
