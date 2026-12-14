# ADR 032 — Verify voices and wake phrases on the microphone host

## Status

Accepted

## Context

A voice onset can duck playback, and some native realtime providers handle interruption before a transcript exists. A level threshold cannot tell two speakers apart. See the [interference review](../research/voice-interference.md).

## Decision

The desktop places `infrastructure/voiceguard` after echo cancellation and before the authenticated audio connection. The bootstrap binds the optional `application.VoiceGuard` to the UI store. The daemon, plugins and voice tools get no enrollment controls. The existing microphone switch still stops capture.

Reuse the pinned sherpa-onnx Go runtime, Orb's Silero configuration with a longer silence hangover, the [speaker identification example](https://github.com/k2-fsa/sherpa-onnx/blob/master/go-api-examples/vad-speaker-identification/main.go) and the bilingual Zipformer keyword model. The desktop follows qwen-audio-agent's separation of wake audio from normal conversation in `web/src/realtime/useRealtimeVoice.js`. Detection stays on the Mac so it can precede all providers. Neither Arion's speech.cpp worker nor Qwen Live Harness supplied an equivalent multi-speaker admission policy.

- An exclusive recording collects five seconds of detected speech in at most fifteen seconds. The two halves must match. Save the full sample's 192-dimensional CAM++ embedding, profile number, trust flag, model identity and policy switches in an atomically replaced, owner-only `voiceprints.json`. Keep audio in memory only.
- A bounded delay holds each 20 ms frame until a decision. The host emits silence for rejected audio. A 200 ms pre-roll protects onset consonants. Recheck the speaker every 1.2 seconds and use context from the last verified window for a short tail. A match needs cosine similarity of at least 0.45 to any trusted profile. This is an engineering threshold, with no measured accuracy guarantee.
- Wake mode checks the first two seconds of each utterance. A phrase with a command passes together. A standalone phrase opens a six-second window for one request, which must independently pass the voice check. Changing policy, stopping capture or reconnecting discards pending audio and wake state.
- With both options off, capture passes through immediately. While preparing a policy or recovering unreadable settings, audio stays muted. A failed edit keeps the prior policy. An enabled restriction with no trusted profiles admits nobody.

## Consequences

Voice verification adds about 1.2 seconds of input buffering, or about two seconds with wake detection. Short interruptions may be missed. Overlapping speakers, changed microphones and replayed audio can cause mistakes. Use this feature to reduce interruptions. It provides no authentication guarantee and never grants permissions. Typed input and manual stop remain available.

## Alternatives considered

Filtering ASR text or intercepting only cascade hearing would leave native providers able to interrupt early. Background listening after the mic is switched off would change the existing privacy contract.
