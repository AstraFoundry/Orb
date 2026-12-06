# R3 report — Realtime

Checked 2026-12-06. Nothing under `apps/desktop/ui/` was edited. Not committed.

## Contract change

None. `packages/core/realtime` behavior was completed against the existing `Provider`, `Session`, `Event`, and `Delivery` types. `llm`, `gateway`, `task`, and `protocol` were not changed.

## What landed

| Path | Role |
| --- | --- |
| `packages/core/realtime` | One runtime per host connection: input arbitration, barge-in, frontend tools, delivery queue, playback receipts |
| `apps/orbd/infrastructure/realtime/cascade` | On-device ASR + fast `llm.Model` + Kokoro, one cancellable text completion |
| `apps/orbd/infrastructure/realtime/openai` | OpenAI GA Realtime |
| `apps/orbd/infrastructure/realtime/dashscope` | Qwen Audio and Qwen Omni Realtime |
| `apps/orbd/infrastructure/realtime/gemini` | Gemini Live |
| `apps/orbd/infrastructure/realtime/internal/compatible` | Shared OpenAI-compatible / GA event envelope |
| `apps/orbd/infrastructure/realtime/internal/socket` | JSON WebSocket setup, with local `ws` limited to loopback |
| `apps/orbd/infrastructure/{hearing,speech,models}` | sherpa-onnx hearing, Kokoro speech, and model paths, already moved onto the daemon and kept |

The previous run had the runtime, the four providers, and the moved hearing stack in the tree. This pass kept that structure, corrected the provider session shapes against the reference, and added the tests.

## What was ported

**Turn and tools — qwen-audio-agent `docs/architecture/deep-dive.md` §3 and `config/frontend-agent/PROMPT.md`.** The fixed prompt names only the core tools. `spawn_thinking` submits one self-contained objective plus up to 2,000 characters of dialogue. `update_agent_task` steers work or answers a pending input request. `respond_permission` accepts `task`, `always`, or `reject` only for a permission that was already pending when the user spoke, and a repeated call in that turn returns the same receipt. `get_current_time` is local.

**Input arbitration — `server/src/voice/input-arbitration.mjs`.** Suspension is per holder, idempotent, and expiring (default 15s, cap 5 minutes). The first hold discards buffered input. Audio that arrives while suspended is dropped.

**Safe window and receipts — `voice/announcement/announcement-window.mjs` and deep-dive §7.** A result, permission question, or input request is not spoken while the user is talking, a reply is in flight, or input is suspended. Non-urgent items also wait 800ms after speech. Playback that has started is not replayed after barge-in. A host `playback.started` receipt checkpoints delivery; only `playback.completed` for that same response acknowledges the result through `task.Manager`'s notification lease. Accepted, completed, and heard stay distinct. Announcement wording follows `server/src/frontend/frontend-tools.mjs` (permission, input, result, and plain speech).

**Providers.**

- Cascade follows the custom provider contract (`docs/voice-frontends/custom-provider.md`): the session can cancel one completion without closing recognition. Clauses go to Kokoro while the model is still streaming. Injected context is fenced as data on the next user turn. Announcements are not given tools.
- OpenAI follows `voice/providers/openai-realtime.mjs` and `ga-protocol.mjs`: GA `session.update`, 24 kHz PCM, `output_modalities`, metadata correlation, and `msg_` / `fco_` item ids capped at 32 characters. Images are not negotiated. `interrupt_response` is on, so the runtime does not send a second cancel when speech starts.
- DashScope follows `voice/providers/dashscope.mjs` and `openai-compatible-protocol.mjs`. Audio 3.1 uses flat PCM and `smart_turn_v2` with voice `longanqian_v3.1`; Audio 3.0 uses `smart_turn`. Omni 3.5 uses flat PCM, `semantic_vad`, and `Ethan`, and rejects `Cherry`. Omni 3.8 uses nested `session.audio`, voice `Tina`, and refuses the public DashScope hosts. Unknown models are rejected before dialing. Images are appended only after audio has started, and only for Omni.
- Gemini follows `voice/providers/google-live-protocol.mjs` and `docs/voice-frontends/google-live.md`, including Gemini 3.8 Live. Context uses `clientContent` with `turnComplete: false`. Cancel uses the same message. Tool results resume generation natively, so the runtime does not create a second reply. Empty tool arguments become `{}`.

Host capture stays 16 kHz. The runtime resamples to 24 kHz only for providers that declare that input rate, and it keeps resampler phase across packets.

## Where Orb differs

The Main Agent sits between voice and many mounted agents. The voice model does not choose an agent, a session, or an execution mode. `spawn_thinking` is an admission receipt on `task.Manager`.

Activity is not spoken. Deep-dive §6 says activity never enters the queue. The progress announcer in `progress-announcement-manager.mjs` was not ported.

`respond_permission` is listed whenever tasks are enabled. The reference shows it only while a request is pending. Execution still requires a current-turn user utterance and the permission id that was pending at the start of that turn, so a hidden tool is not required for the safety check. Gemini sessions are not mutable, so the tool list is fixed at open.

A foreground reply that never starts is interrupted after 30 seconds. The reference reconnects the socket for half-duplex providers. Reconnect belongs to the daemon's session ownership, not this runtime.

Qwen Audio Live (`qwen-audio-3.1-live`, duplex client delegation) is a different DashScope API. This provider is the Audio and Omni Realtime websocket, not Live.

OpenAI's turn detector in the reference comes from a model catalog that is not in the clone. This adapter sets `server_vad` with `create_response`, `interrupt_response`, and `gpt-4o-mini-transcribe` so transcripts and server-side barge-in actually arrive. That transcription model is what the permission gate needs; the reference runtime consumes those transcript events.

Discarding input sends `input_audio_buffer.clear` on the OpenAI-compatible providers. Gemini does not send `audioStreamEnd` on discard, because that commits the user's audio as a turn.

## Tests

```sh
cd packages/core && go vet ./realtime/ && go test -race -count=1 ./realtime/
cd apps/orbd && go vet ./infrastructure/realtime/... && go test -race -count=1 ./infrastructure/realtime/...
```

Both passed.

`realtime` covers the quiet window, matching playback receipts, barge-in that drops a started announcement, composed input suspension, permission receipts, `spawn_thinking` with the captured dialogue, leased result delivery, and 16 kHz to 24 kHz resampling.

Cascade tests use fake hearing, speech, and an `llm.Model`: tool continuation, announcements without tools, interrupt, context fencing, and a tool result that returns after cancel. Provider tests use `httptest` websockets for the GA envelope (namespaced item ids, audio deltas, tool results) and the OpenAI session body. Gemini event normalization and DashScope session shapes are table-checked without the network.

`ORB_IT=1` live opens are `openai/openai_it_test.go`, `dashscope/dashscope_it_test.go`, and `gemini/gemini_it_test.go`. They skip unless the matching key and model env vars are set. They were not run. On-device hearing and speech keep their existing `ORB_IT=1` tests under `apps/orbd/infrastructure/{hearing,speech}`.

## Gaps

- No socket reconnect after a stalled half-duplex reply.
- The tool list is not rewritten when a permission appears mid-session.
- Qwen Audio Live duplex is not a provider.
- Live cloud sessions were not executed in this run.
