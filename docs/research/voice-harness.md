# Voice harnesses for Orb

Checked 2026-12-06. Orb needs a full-duplex voice loop on one Apple silicon Mac: the user can barge in, the agent can keep talking while ACP sessions and other tools run, and the loop has to work with a DeepSeek key and no OpenAI or Gemini key.

This note is from GitHub (`gh api`), official docs, and a local benchmark. Context7 was not usable: its MCP server requires an interactive login in the Cursor desktop app, which this session cannot complete. DeepWiki was not the source of the numbers below; primary docs and repos were.

Machine the benchmark ran on: Apple M4, 10 cores, 32 GB, macOS 26.6.2, arm64. Python 3.12.9 in `/Users/steven/code/orb/.workspace/experiments/voice/.venv` (uv, not a global install). Script: `.workspace/experiments/voice/src/bench.py`. Raw numbers: `.workspace/experiments/voice/results/bench.json`.

## The shape that fits Orb

Orb's brain is a text model (DeepSeek) plus long-lived ACP sessions. A speech-to-speech model that is the whole agent cannot mount those sessions, stream progress back into a conversation, or be swapped when a better text model shows up. The voice loop should be a cascade:

mic → AEC → VAD → streaming ASR → end-of-turn → streaming text LLM → streaming TTS → speaker

Full-duplex behavior (barge-in, not talking over a backchannel, speaking while a tool runs) is a property of the harness around that cascade. Moshi, PersonaPlex, and MiniCPM-o 4.5 get duplex from the model itself. They are the wrong process to own Orb's tools.

## Harness survey

Stars and push dates are from the GitHub API on 2026-12-06. "Activity" is `pushed_at`, not a guarantee that the latest commit is a release.

| Project | Stars | Last push | Release checked | License | Languages | Architecture |
| --- | ---: | --- | --- | --- | --- | --- |
| [Pipecat](https://github.com/pipecat-ai/pipecat) | 17,625 | 2026-12-05 | v1.18.0 (2026-12-05) | BSD-2-Clause | Python | Cascade pipeline. Frames through processors. Transport is a plugin (WebSocket, WebRTC, Daily, LiveKit). |
| [pipecat smart-turn](https://github.com/pipecat-ai/smart-turn) | 1,699 | 2026-11-09 | model v3.2 in-tree | BSD-2-Clause | ONNX, 23 languages claimed | End-of-turn classifier, not a harness. |
| [pipecat-flows](https://github.com/pipecat-ai/pipecat-flows) | 628 | 2026-07-05 | v1.4.0, then archived | BSD-2-Clause | Python | Folded into `pipecat.flows` in pipecat 1.5.0 (2026-07-04). |
| [LiveKit Agents](https://github.com/livekit/agents) | 15,486 | 2026-12-05 | livekit-agents 1.9.1 (2026-12-02) | Apache-2.0 | Python | Agent is a participant in a WebRTC room. |
| [LiveKit Agents JS](https://github.com/livekit/agents-js) | 980 | 2026-12-04 | npm `@livekit/agents` 1.11.1 | Apache-2.0 | TypeScript | Same idea, Node. |
| [TEN Framework](https://github.com/TEN-framework/ten-framework) | 11,252 | 2026-12-05 | 0.11.77 (2026-11-24) | Apache-2.0 plus Agora restrictions | C/C++, Go, Python, JS | Graph of extension nodes. Ships VAD and a turn model. |
| [Kyutai Moshi](https://github.com/kyutai-labs/moshi) | 11,646 | 2026-09-09 | weights CC-BY-4.0 | Code: MIT (Python) / Apache-2.0 (Rust) | Mostly the released voices; not a zh product | Speech-to-speech, full duplex. MLX build exists. |
| [Kyutai Unmute](https://github.com/kyutai-labs/unmute) | 1,567 | 2026-09-09 | — | MIT | LLM-dependent; STT models are en/fr or en | Cascade: Kyutai STT + any text LLM + Kyutai TTS. |
| [Delayed Streams Modeling](https://github.com/kyutai-labs/delayed-streams-modeling) | 3,060 | 2026-01-26 | — | Apache-2.0 code, CC-BY-4.0 weights | STT 1B is en+fr; 2.6B is en | Streaming STT/TTS used by Unmute. MLX path exists. |
| [OpenAI Agents Python](https://github.com/openai/openai-agents-python) | 31,062 | 2026-12-05 | v0.26.2 (2026-12-01) | MIT | SDK is language-agnostic; speech is the Realtime API | Cascade or server speech model, over OpenAI Realtime. |
| [OpenAI Agents JS](https://github.com/openai/openai-agents-js) | 4,067 | 2026-12-05 | `@openai/agents-extensions` 0.23.1 | MIT | TypeScript | Same, and the repo description calls out voice agents. |
| [FireRedChat](https://github.com/FireRedTeam/FireRedChat) | 610 | 2025-09-28 | — | Apache-2.0 | zh + en turn detector | Cascade on a fork of LiveKit Agents. |
| [Freeze-Omni](https://github.com/VITA-MLLM/Freeze-Omni) | 402 | 2025-05-27 | — | SPDX not set | zh/en speech, Qwen2-7B text | Speech-to-speech with a frozen LLM. |
| [MiniCPM-o 4.5](https://github.com/OpenBMB/MiniCPM-V) | 27,221 (MiniCPM-V repo) | 2026-11-27 | weights 2026-02 | Apache-2.0 | zh + en speech | Full-duplex omni model, 9B. Demo repo [MiniCPM-o-Demo](https://github.com/OpenBMB/MiniCPM-o-Demo) has 441 stars, pushed 2026-09-15. |
| [Qwen3-Omni](https://github.com/QwenLM/Qwen3-Omni) | 4,128 | 2026-04-23 | — | Apache-2.0 | strong zh + en | Thinker–Talker. Streaming, turn-based. |
| [Qwen2.5-Omni](https://github.com/QwenLM/Qwen2.5-Omni) | 4,105 | 2025-06-12 | — | Apache-2.0 | zh + en | Previous Thinker–Talker. |
| [Step-Audio 2](https://github.com/stepfun-ai/Step-Audio2) | 1,530 | 2026-03-16 | mini weights 2025-08/09 | Apache-2.0 | strong zh, plus en and dialects | End-to-end speech LM with tool calling. CUDA. |
| [Step-Audio](https://github.com/stepfun-ai/Step-Audio) | 49 | 2026-03-16 | — | Apache-2.0 | — | Superseded by Step-Audio 2. |
| [Sesame CSM](https://github.com/SesameAILabs/csm) | 14,765 | 2025-05-27 | — | Apache-2.0 | English; other languages are incidental | TTS / conversational speech decoder, not an agent. |
| [NVIDIA PersonaPlex](https://github.com/NVIDIA/personaplex) | 12,419 | 2026-11-30 | HF 2026-01-15 | MIT code; NVIDIA Open Model License on weights | English speech in and out, per the model card | Full-duplex Moshi finetune, 7B, voice + role prompts. |
| [Ultravox](https://github.com/fixie-ai/ultravox) | 4,588 | 2025-12-12 | v0.6 | MIT | multilingual speech in, text out | Speech-to-text LLM. Half of a cascade. |
| [Bolna](https://github.com/bolna-ai/bolna) | 841 | 2026-12-05 | 0.11.79 (2026-12-05) | MIT | Python | Phone-call product around a cascade. |
| [Vocode](https://github.com/vocodedev/vocode-core) | 3,812 | 2024-11-15 | v0.1.113 | MIT | Python | Early cascade. No 2026 release. |

### Pipecat

Cascade. A pipeline of frame processors. VAD, turn detection, the LLM, and TTS are separate stages. Current release v1.18.0 (2026-12-05). BSD-2-Clause.

Barge-in is on by default. When a user-turn start strategy fires, the user aggregator broadcasts an `InterruptionFrame` upstream and downstream. Processors cancel in-flight work immediately because that frame is a system frame. The LLM stream is cancelled. TTS buffers are cleared. The output transport drops audio that was synthesized but not played. The assistant context keeps only the words that were actually spoken: the transport emits `TTSTextFrame`s in sync with playback, and on interrupt the aggregator commits that partial text. Docs: [Interruptions](https://docs.pipecat.ai/pipecat/fundamentals/interruptions).

Turn-taking is separate from barge-in. Silero VAD detects speech versus silence. Since Pipecat v0.0.102 the default user-turn stop strategy is `LocalSmartTurnAnalyzerV3` ([Smart Turn overview](https://docs.pipecat.ai/api-reference/server/utilities/turn-detection/smart-turn-overview)). Smart Turn v3 is a Whisper-Tiny encoder plus a linear classifier, about 8M parameters, ONNX, int8 or fp32. The project says it can run in about 10 ms on some CPUs, and that v3 covers 23 languages. On a VAD pause it classifies the last 8 seconds of the user's turn. If the model says the turn is incomplete and silence still exceeds `stop_secs` (default 3.0 s), the turn ends anyway. Our CPU timing of `smart-turn-v3.2-cpu.onnx` is in the experiment section.

Echo cancellation is not a Pipecat model. It is whatever the transport does. WebRTC transports get the browser's AEC. A raw WebSocket transport does not.

Tool calls: synchronous by default (`cancel_on_interruption=True`), so the LLM waits and a barge-in cancels the call. `cancel_on_interruption=False` makes the call asynchronous: the conversation continues, a fast result still lands as a normal tool result, and a late result is injected as a developer message that starts a new LLM turn. Intermediate updates use `FunctionCallResultProperties(is_final=False)`. A filler line is spoken from `on_function_calls_started` via `TTSSpeakFrame(..., append_to_context=False)`. See the fast-talker section.

`pipecat-flows` was archived on 2026-07-05. From pipecat-ai 1.5.0, flows import from `pipecat.flows`. [Migration note](https://docs.pipecat.ai/pipecat/migration/flows).

Pipecat is the best reference for the frame protocol. It is a poor runtime for Orb: the framework is Python-only, and adopting it would put the voice loop in a second language beside a TypeScript backend that also has to speak ACP.

### LiveKit Agents

Cascade, unless you plug in a realtime speech model. The agent is a participant in a LiveKit room. Media is WebRTC, so AEC, jitter, and congestion control come from the browser and the LiveKit server. Python package 1.9.1 (2026-12-02). Node package `@livekit/agents` 1.11.1. Apache-2.0 for the code.

Turn detection: the current default is a multimodal turn detector. `v1` is served by LiveKit Inference (self-hosted use past a dev allowance is billed). `v1-mini` runs locally on CPU, and the docs say it is free to use in any context. The docs also say each loaded copy is about 310–340 MB, and that on macOS each job process loads its own copy. `v1` reads the agent's last message plus the user's audio. `v1-mini` is audio-only. Supported languages include English and Chinese (14 for the multimodal model). With the detector, default endpointing shrinks to `min_delay` 0.3 s and `max_delay` 2.5 s. There is still a text turn detector (`MultilingualModel`) that needs live STT and also lists Chinese. Docs: [turn detector](https://docs.livekit.io/agents/logic/turns/turn-detector/), [turns overview](https://docs.livekit.io/agents/logic/turns/).

Interruptions: `mode: "adaptive"` (the cloud/dev default) uses an audio model to tell a real barge-in from a backchannel ("mm", "uh-huh") and gates VAD at the start of the agent's utterance. `mode: "vad"` fires on any speech. `min_duration` and `min_words` filter both modes. Preemptive generation is on by default: the LLM starts when a final transcript arrives, before the turn is confirmed; TTS waits unless `preemptive_tts` is set. Docs: [turn handling options](https://docs.livekit.io/reference/agents/turn-handling-options/).

Backchannel, in LiveKit's sense, is something the user does that should not stop the agent. The framework does not synthesize agent backchannels ("嗯") in the cascade. Those come from duplex speech models.

Tool calls are the clearest "fast talker / slow thinker" API available in 2026. Covered below.

LiveKit is the right design if Orb were a multi-party call product. For one person on localhost it adds a media server, UDP ports, and a turn model whose full version is a hosted API. The Node SDK is real, and the interruption and async-tool behavior is what Orb should copy.

### TEN Framework

A polyglot graph runtime (Agora). Release 0.11.77. The README describes a voice agent built from extensions, including their own VAD and turn detection, aimed at full-duplex dialogue. Stars are high and the repo moved on 2026-12-05.

The license is Apache-2.0 with extra conditions in the repo `LICENSE`. Those conditions forbid hosting the framework on end-user devices, including mobile terminals, and forbid deploying it in a way that competes with Agora. Orb runs on the user's Mac. That clause is enough to leave TEN out.

### Kyutai: Moshi, Unmute, Delayed Streams Modeling

Moshi is a real full-duplex speech model. Two audio streams (user and Moshi) plus a text "inner monologue." Mimi codec, 12.5 Hz, 80 ms frame. The README states a theoretical latency of 160 ms (80 ms frame + 80 ms acoustic delay) and about 200 ms practical latency on an L4. There is a PyTorch, an MLX, and a Rust stack. The MLX CLI is explicit that it does no echo cancellation. The web UI is the client that does. Weights are CC-BY-4.0. Code is MIT (Python) and Apache-2.0 (Rust). [README](https://github.com/kyutai-labs/moshi/blob/main/README.md).

Moshi does not call tools. PersonaPlex (below) is the 2026 model that keeps this duplex loop and adds a role prompt. Neither can drive ACP.

Unmute is the cascade Kyutai built around the same codec family: browser ↔ Rust/Python backend ↔ STT websocket, any OpenAI-compatible LLM, TTS websocket. The README requires an NVIDIA GPU, x86_64, and at least 16 GB VRAM, and says Mac is unsupported ([issue #74](https://github.com/kyutai-labs/unmute/issues/74)). On unmute.sh, TTS latency drops from about 750 ms (everything on one L40S) to about 450 ms (one GPU per service). Tool calling is an open request, not a feature. The browser protocol is a subset of the OpenAI Realtime event set, documented in [browser_backend_communication.md](https://github.com/kyutai-labs/unmute/blob/main/docs/browser_backend_communication.md): JSON over WebSocket, Opus audio base64'd inside `input_audio_buffer.append` and `response.audio.delta`. That packaging is a useful reference and a bad fit for localhost PCM, because base64 Opus costs a codec and a 33% payload tax for no network gain on the same machine.

Delayed Streams Modeling is the STT/TTS pair Unmute uses. `kyutai/stt-1b-en_fr` has a 0.5 s delay and a semantic VAD. `kyutai/stt-2.6b-en` has a 2.5 s delay and is English-only. Neither is a Chinese model. MLX inference exists. Useful later for English streaming STT; not the zh/en model for this Mac.

### OpenAI Agents SDK and the Realtime API

The SDK (Python v0.26.2, JS extensions 0.23.1, both MIT, both pushed 2026-12-05) keeps a long-lived Realtime session: audio in, audio out, tools, interruptions. The [realtime guide](https://openai.github.io/openai-agents-python/realtime/guide/) shows `turn_detection: { type: "semantic_vad", interrupt_response: true }`, transcription via `gpt-live-transcribe`, and `session.interrupt()` to cancel the active response. `async_tool_calls` defaults to true: a tool keeps running in the background, the model may speak again before the result arrives, and interrupting playback does not cancel the tool or undo it. `RealtimePlaybackTracker` exists so the truncated assistant text matches what was actually heard, which matters on a delayed link.

This is the right event vocabulary. It needs an OpenAI key, which this project does not have. Treat it as a protocol to learn from, not a dependency.

### Gemini Live

Google's Live API is a server speech session. [WebSocket reference](https://ai.google.dev/api/live). Automatic activity detection is on by default. `activityHandling` defaults to `START_OF_ACTIVITY_INTERRUPTS` (barge-in). `NO_INTERRUPTION` keeps the model talking. Audio, video, and text are concurrent streams, and the server starts working before end of turn. Tool calls are supported, but production reports through March 2026 say the socket closes with 1008 if the client keeps sending `realtimeInput` audio while a tool call is unanswered. That is the opposite of the fast-talker pattern Orb needs: the voice loop must stay up while a tool runs.

Gemini Live needs a Google key. Out of scope for the phase-1 loop.

### FireRedChat

A self-hosted cascade from late 2025: LiveKit RTC, a fork of LiveKit Agents, FireRedASR, FireRedTTS, a personalized VAD, and a small zh/en end-of-turn detector. Apache-2.0. Last push 2025-09-28, 610 stars. The README still says the audio LLM is "coming soon." Upstream LiveKit Agents has moved a long way since that fork (async tools, adaptive interruption, multimodal turn detector). Read it for the pVAD idea (barge-in that knows the enrolled user). Do not fork it.

### Freeze-Omni

Speech-to-speech on a frozen Qwen2-7B, so the text LLM is not finetuned away. Chunked streaming input, an autoregressive speech decoder, and a classification head that predicts whether the user is interrupting. The interactive demo is a CUDA server. Last push 2025-05-27, 402 stars, no SPDX license in the GitHub API. Interesting historically. Not a 2026 harness, and not runnable as the always-on loop here.

### MiniCPM-o 4.5

OpenBMB, February 2026, Apache-2.0. The code and weights live with [MiniCPM-V](https://github.com/OpenBMB/MiniCPM-V) / [`openbmb/MiniCPM-o-4_5`](https://huggingface.co/openbmb/MiniCPM-o-4_5). 9B, built from SigLip2, Whisper-medium, CosyVoice2, and Qwen3-8B. Full duplex: it ingests audio (and video) on a 1-second clock and can speak at the same time. The duplex WebSocket is `/ws/duplex/{session_id}`; the client sends `audio_chunk` once a second, and the model decides whether to speak. The paper claims real-time duplex under 12 GB RAM. The official demo is PyTorch + CUDA ([MiniCPM-o-Demo](https://github.com/OpenBMB/MiniCPM-o-Demo), [duplex architecture](https://openbmb.github.io/MiniCPM-o-Demo/site/en/architecture/duplex.html)).

This is the strongest open full-duplex model that speaks Chinese. It is still a speech model, not a tool harness. A 9B model resident next to the user's coding agents is the wrong phase-1 default on a 32 GB laptop. Revisit it when Orb wants agent-side backchannels ("嗯") that a cascade cannot fake.

### Qwen-Omni

Qwen2.5-Omni (March 2025) and Qwen3-Omni (September 2025, repo pushed 2026-04-23) are Thinker–Talker models: one stack understands audio (and vision) and a talker generates speech. Apache-2.0. The Qwen3-Omni README describes low-latency streaming and turn-taking, and it tells you to disable the talker when you only want text. That is still a turn-based speech model: it streams a reply, it does not keep a second audio stream of itself while it listens the way Moshi does. A March 2026 survey of speech-to-speech models describes Qwen3.5-Omni as a closed, API-only successor ([fullduplex.ai landscape](https://www.fullduplex.ai/blog/sts-model-landscape/md)). Do not plan Orb on that API.

Qwen3-ASR, the ASR sibling, is covered with the local stack.

### Step-Audio 2

Apache-2.0. Step-Audio 2 mini (and a Think variant) are end-to-end speech LMs with real tool-calling evals (StepEval-Audio-Toolcall) and a vLLM server. CUDA, Python 3.10, last meaningful model drop in September 2025, repo pushed 2026-03-16. Strong Chinese. It is a model you serve, not a duplex harness, and it does not run on this Mac's MLX stack without a port we did not attempt.

### Sesame CSM

A conversational TTS: text plus audio context in, Mimi codes out. Apache-2.0. The README says it is not a dialogue model, it does not emit text, and non-English is weak. Last push 2025-05-27. Ignore it for Orb's loop.

### PersonaPlex (the 2026 full-duplex model)

NVIDIA, January 2026, [repo](https://github.com/NVIDIA/personaplex) (12,419 stars, MIT code, pushed 2026-11-30) and [weights](https://huggingface.co/nvidia/personaplex-7b-v1) (NVIDIA Open Model License, plus CC-BY-4.0 on the Moshi base). Full duplex on the Moshi architecture, 7B, conditioned on a voice prompt and a text role prompt. The model card says it generates English speech for English speech. The server pins the system prompt and keeps a sliding window of about 2.5 minutes. The project page describes backchannels, interruptions, and overlaps as behavior the model learned, and quotes about 170 ms to first response on a full-duplex bench. The README's run path is PyTorch/CUDA, with CPU offload as an escape hatch. There is a vLLM-Omni example aimed at a datacenter GPU.

PersonaPlex is what "open full duplex" means in 2026, for English, on a GPU. It is not Orb's phase-1 loop: English only, no ACP, no DeepSeek, and a 7B resident model.

### Ultravox, Bolna, Vocode

Ultravox is speech-in, text-out (MIT). Pipecat's current async-tool example is written against the Ultravox realtime service, which is a hosted dependency. Bolna is an active phone-agent app (MIT, release the same day this was checked). Vocode has not been pushed since 2024. None of them replace a local cascade.

## Fast talker, slow thinker

The voice loop has to stay live while an ACP session runs for minutes. Three codebases say how, in the same shape: do not block the turn on the tool, speak a short acknowledgement immediately, and inject the real result later as a new turn.

### LiveKit: two lanes

`RunContext.update` puts a progress string into the chat context. The first update releases the LLM, which speaks something natural. Later updates are coalesced into a deferred reply. `RunContext.with_filler` is the other lane: it calls `session.say` directly, only after the session has been idle for `delay` seconds, and it does not write the filler into the LLM context. A state change (user starts speaking, agent starts speaking) resets the dwell, so fillers do not pile up on top of real speech.

From [`livekit-agents/livekit/agents/voice/events.py`](https://github.com/livekit/agents/blob/main/livekit-agents/livekit/agents/voice/events.py) on main, December 2026:

```python
async def update(self, message, *, template=None, silent=False) -> None:
    """Push a progress update into the conversation.

    The first update releases control to the LLM with ``message`` as the tool's
    synthetic return; subsequent updates are coalesced into a deferred reply.
    """
    for s in self._filler_schedulers:
        s.reset_dwell()
    ...
    if not self._first_update_fut.done():
        self._suppress_reply = silent
        self._reply_tool_choice = "none"
        self._first_update_fut.set_result(message)
        self._function_call.extra["__livekit_agents_tool_non_blocking"] = True
```

The filler scheduler waits for idle, then speaks, and aborts the wait if anyone starts talking ([`filler_scheduler.py`](https://github.com/livekit/agents/blob/main/livekit-agents/livekit/agents/voice/filler_scheduler.py)). The example tool in [`examples/voice_agents/filler_agent.py`](https://github.com/livekit/agents/blob/main/examples/voice_agents/filler_agent.py) does both:

```python
await ctx.update(
    f"Searching flights from {origin} to {destination} on {date}. "
    "This will take a couple of minutes."
)
async with ctx.with_filler("Still searching, hang on a sec.", delay=5):
    await asyncio.sleep(20)
async with ctx.with_filler(
    lambda step: followups[step], delay=5, interval=10, max_steps=len(followups)
):
    await asyncio.sleep(40)
return f"Booked! ..."
```

`ctx.update` is the line Orb wants for ACP phase changes ("Codex is editing the router"). `with_filler` is the line for the gaps, and it must lose to barge-in. Docs: [Async tools](https://docs.livekit.io/agents/logic/tools/async/). The Node SDK has the same split (`ctx.update`, `ctx.filler`).

### Pipecat: async tool results come back as a new turn

A tool registered with `@tool_options(cancel_on_interruption=False)` does not hold the conversation. If the result arrives before the user has moved on, it is an ordinary tool result. If the conversation has moved on, Pipecat inserts it as a developer message and runs the LLM again. Progress updates use `is_final=False` and do not close the call. Docs: [Function calling](https://docs.pipecat.ai/pipecat/learn/function-calling).

The maintained example [`examples/realtime/realtime-ultravox-async-tool.py`](https://github.com/pipecat-ai/pipecat/blob/main/examples/realtime/realtime-ultravox-async-tool.py) sleeps 10 seconds inside the tool. The comment says Ultravox freezes the conversation between tool invocation and tool result, so the service sends a placeholder result immediately and, when the real result arrives, injects it as user-side text. The system prompt tells the model to keep chatting while it waits. That placeholder-then-inject pattern is exactly what a speech model with a frozen tool slot forces you to do. A text LLM with a normal chat completions API does not need the placeholder: you just start another streamed completion when the ACP event arrives.

Fillers are spoken before the tool runs, from the `on_function_calls_started` handler, with `TTSSpeakFrame("Let me check on that.", append_to_context=False)`, so the acknowledgement is heard and is not stored as something the model "said" as content. [Issue #4492](https://github.com/pipecat-ai/pipecat/issues/4492), closed September 2026, confirms that hook is the supported place.

`cancel_on_interruption=True` (the default) cancels the tool when the user barges in. For ACP that default is wrong. A barge-in cancels the voice, not the coding session. Register those tools as non-cancellable, and let the user say "stop that session" as an explicit second tool.

### OpenAI Realtime

`async_tool_calls=True` by default. The guide says interrupting a response does not cancel a running function tool. The app is told to acknowledge a "stop" immediately and then check the side effect by id, because the tool may still commit. Same rule for Orb: voice cancel and task cancel are different messages.

### What Orb should copy

1. The voice loop never awaits ACP. Starting a session returns immediately with a `task_id`.
2. The first progress line is spoken from a template or a short LLM turn, within one TTS latency of the tool call.
3. Later progress is spoken only when the agent is idle, and is dropped if the user is speaking.
4. The final ACP result is appended to the conversation as a developer message and a new LLM turn speaks it, even if several user turns happened in between.
5. Barge-in aborts TTS and the in-flight DeepSeek stream. It does not abort the ACP session.
6. The assistant transcript stored for the next turn is the audio the user actually heard (`played_ms`), which is what Pipecat and OpenAI's playback tracker both do.

## Local stack on this Mac

Constraint: the loop runs with DeepSeek (OpenAI-compatible chat, key in the keychain under `codex-deepseek-api-key` / `steven`) and no OpenAI or Gemini key. HF cache already has `mlx-community/whisper-large-v3-turbo`. Arion's model dir has Qwen3-ASR 1.7B (MLX 8-bit and GGUF Q8), a 2023 bilingual streaming Zipformer, and a June 2026 streaming transducer named `x-asr-zh-en-480ms-streaming-punct-int8`.

### ASR

| Engine | How it runs here | zh/en | Streaming | Measured role |
| --- | --- | --- | --- | --- |
| mlx-whisper 0.4.3 + MLX 0.32.5, Whisper large-v3-turbo | Metal, weights already cached | both, and this clip was exact | batch | Quality check and optional rescore. Too slow to sit on the critical path after the user stops. |
| sherpa-onnx 2.0.3 Zipformer bilingual zh-en int8 (2023-02-20) | CPU, files already in Arion | both, rough | yes | Fast. English comes out shouted and drops "Hello". A duplicated "测" on the Chinese clip. |
| Arion `x-asr-...-480ms-streaming-punct` | CPU, sherpa transducer API, files already in Arion | both, with punctuation | yes | Best streaming text on these clips. Needs the most trailing audio before the last word (about 0.6–1.0 s). Not a published model card. |
| sherpa streaming Paraformer bilingual zh-en int8 | CPU, public FunASR/sherpa model | both | yes | Same speed class as Zipformer, cleaner Chinese, lowercase English. Public weights. |
| Qwen3-ASR 1.7B | MLX and GGUF weights are on disk. sherpa's `OfflineQwen3ASRModelConfig` wants a different ONNX split (`conv_frontend`, `encoder`, `decoder`). Upstream streaming is vLLM. | 30 languages + 22 Chinese dialects, per the [README](https://github.com/QwenLM/Qwen3-ASR) | streaming only via vLLM | Not timed. Apache-2.0, 3,984 stars, repo pushed 2026-06-26. |
| SenseVoice | [QwenAudio/SenseVoice](https://github.com/QwenAudio/SenseVoice), MIT, 9,874 stars, pushed 2026-12-02. sherpa exposes it as an offline recognizer. | zh, en, ja, ko, yue | no | Not timed. An offline model waits for the whole utterance, which stacks on top of endpointing. |
| FunASR | [modelscope/FunASR](https://github.com/modelscope/FunASR), MIT, 21,224 stars, v1.4.29 (2026-11-23) | zh + en streaming Paraformer is the one we ran, via sherpa-onnx rather than the Python package | yes, for Paraformer | The Python package was not installed. |

Kyutai STT is streaming and has an MLX build, and its published checkpoints are English or English+French. Leave it out of the zh/en loop.

### VAD and turn detection

Silero, through sherpa-onnx's `VoiceActivityDetector` and the small ONNX from the sherpa model release (644 KB, loaded in 5 ms). This is that ONNX, not a claim that we ran the PyTorch Silero v6.3 package (the [silero-vad](https://github.com/snakers4/silero-vad) repo is at v6.3, MIT, 10,832 stars, pushed 2026-11-26). On the English clip, scoring the whole 2.92 s took 8.1 ms median (RTF 0.0028). A 32 ms window is effectively free. The delay that matters is the minimum speech duration we choose before calling it a barge-in.

TEN also ships a VAD (`TenVadModelConfig` is in sherpa-onnx 2.0.3). We did not time it. TEN's own framework license is the reason not to depend on TEN as a product, and Silero is already fast enough.

Smart Turn v3.2: `smart-turn-v3.2-cpu.onnx`, 8.3 MB, input `float32[batch, 80, 800]`. Ten CPU runs on a zero tensor, this M4: median 15.3 ms (range 13–18 ms). That matches Pipecat's "about 10 ms" claim closely enough to put it on the turn-end path. We did not measure classification accuracy. BSD-2-Clause weights and code.

LiveKit's `v1-mini` turn detector also runs locally and understands Chinese, at a few hundred megabytes per process and with a hosted big sibling. Smart Turn is the one that stays inside an 8 MB ONNX file we can ship next to sherpa.

### TTS

| Engine | Sentence | Time to first playable audio | Intelligibility check |
| --- | --- | --- | --- |
| macOS `say`, Tingting, zh "你好，我在。" | file AIFF | median 559 ms to the sample burst, 597 ms until the process exits | The 3.5 s Tingting clip used for ASR was transcribed exactly by Whisper. `say` writes a 4 KB header early and the samples in one burst at the end, so a long sentence cannot start playback early. |
| macOS `say`, Samantha, en "Hello, I am here." | file AIFF | 591 ms / 627 ms total | Same voice produced the English ASR clip, which Whisper transcribed exactly. |
| kokoro-onnx 0.6.1, `kokoro-v1.0.int8.onnx`, voice `af_sarah`, lang `en-us` | one streamed chunk, 24 kHz | median 298 ms after a warmup (runs 265, 302, 298). Load 502 ms. | Whisper heard "Hello I am here." |
| kokoro-onnx 0.6.1, `kokoro-v1.1-zh.int8.onnx`, voice `zf_001`, lang `cmn` (espeak) | one chunk | median 207 ms after warmup (warmup itself was 758 ms) | Whisper heard "你都我在" for "你好，我在。". The espeak frontend is the wrong Chinese front for this model. Do not use this path. |
| sherpa-onnx 2.0.3 Kokoro int8 multi-lang v1.1, lexicon-zh + phone/date/number FSTs, sid 0 | `OfflineTts.generate` returns the whole line | zh median 997 ms for 1.03 s of audio (load ~660 ms). en median 1,173 ms for 1.29 s of audio | Whisper heard "你好我在" and "Hello, I am here." This is the Chinese Kokoro path that actually says the sentence. It does not yield a chunk before the line is finished. |

CosyVoice ([QwenAudio/CosyVoice](https://github.com/QwenAudio/CosyVoice), Apache-2.0, 24,645 stars, pushed 2026-05-25) is the usual high-quality Chinese TTS. It was not cached, it is a PyTorch/CUDA-shaped model, and it was not timed. sherpa's Kokoro build is the local Chinese TTS that we could run and check. mlx-audio 0.6.9 ([Neywa-Labs/mlx-audio](https://github.com/Neywa-Labs/mlx-audio), MIT, 8,385 stars, release 2026-11-30) was not installed; Kokoro was run through kokoro-onnx and through sherpa instead.

### Echo cancellation

Duplex on speakers dies if the mic hears the agent. `getUserMedia` `echoCancellation: true` asks the browser to remove "the sound being played" ([W3C mediacapture issue 577](https://github.com/w3c/mediacapture-main/issues/577)). Chrome's historical behavior is to cancel WebRTC remote audio and to ignore an `AudioContext` that is playing local buffers. A 2026 write-up of the same trap recommends playing agent audio through an `<audio>` element whose `srcObject` is a `MediaStreamAudioDestinationNode`, and leaving `echoCancellation` on while turning `noiseSuppression` and `autoGainControl` off so the ASR sees a stable signal ([browser voice AEC traps](https://karya-semi.vercel.app/blog/browser-voice-ai-aec-getusermedia-traps), August 2026). macOS also has a system voice-processing AEC that Chrome can select; that path can see the process's output, and it is not something to assume without a listen test on this machine.

WebRTC gives you that reference for free, which is LiveKit's argument. On localhost the jitter buffer and the congestion controller buy nothing, and a LiveKit server is a lot of machinery for one user. The phase-1 transport should stay a WebSocket, and the page should play TTS through an `<audio>` media element with `echoCancellation: true`. Headphones make AEC irrelevant. If a listen test on this Mac still hears the agent in the transcript, the next step is a single localhost `RTCPeerConnection` used only as an AEC reference, still with our JSON control protocol, not a move to LiveKit.

### DeepSeek

The chat API's model ids, as of the docs fetched 2026-12-06, are `deepseek-flash` and `deepseek-v4-pro`. Thinking is on unless you send `thinking: { type: "disabled" }` or `reasoning_effort: "none"`. Voice should use `deepseek-flash` with thinking disabled. `deepseek-chat` is no longer in the documented enum.

## Experiment

Clips were synthesized with `say` and resampled with ffmpeg to 16 kHz mono PCM:

- zh, Tingting, 3.524 s: "你好，这是一段三秒的中文测试语音。"
- en, Samantha, 2.922 s: "Hello, this is a three second English test clip."

ASR procedure: one warmup, then three timed runs. Streaming models were fed in 100 ms chunks. "Fast wall" is decode time when the file is already on disk and chunks are pushed as fast as the model will take them. "Paced tail" is the extra time after the last sample when chunks are delivered in real time. Trailing-silence figures are the shortest pad at which the hypothesis contained the last word of the prompt ("语音" / "clip"). TTS figures are medians after one warmup. DeepSeek figures are four calls after one warmup; the key was read from the keychain inside the process and was not printed or written.

### ASR

| Model | Lang | Steady-state wall, median | RTF | Realtime tail after last sample | Trailing silence before the last word | Text after that much silence |
| --- | --- | ---: | ---: | ---: | ---: | --- |
| Zipformer int8 | zh | 110 ms | 0.031 | 0.07 ms | 0.2 s | 你好这是一段三秒的中文测测试 |
| Zipformer int8 | en | 93 ms | 0.032 | 0.14 ms | 0.8 s | THIS IS A THREE SECOND ENGLISH TEST CLIP |
| x-asr 480 ms int8 | zh | 99 ms | 0.028 | 0.09 ms | 1.0 s | 你好， 这是一段三秒的中文测试语音 |
| x-asr 480 ms int8 | en | 72 ms | 0.025 | 0.13 ms | 0.6 s | Hello, this is a three second English test clip. |
| Paraformer int8 | zh | 89 ms | 0.025 | 0.08 ms | 0.2 s | 你好这是一段三秒的中文测试语音 |
| Paraformer int8 | en | 70 ms | 0.024 | 0.08 ms | 0.8 s | hello this is a three second english test clip |
| Whisper turbo, MLX | zh | 1,018 ms | 0.29 | n/a, batch | n/a | 你好,这是一段三秒的中文测试语音。 |
| Whisper turbo, MLX | en | 1,435 ms | 0.49 | n/a, batch | n/a | Hello, this is a 3 second English test clip. |

Partials exist early. At one second of audio the streaming models had already emitted "你好" / "Hello," / "THIS IS". CPU decode is not the wait. The wait is the model's right context, which showed up as 200–1,000 ms of trailing audio before the last word was committed. A cold Whisper process on the first run of the day was about 2.3–2.8 s; the table is the warm process.

Whisper is the only engine that matched both clips exactly, and it costs a full second after the user has already stopped. Use it as a rescore if a streaming hypothesis looks unstable, not as the live recognizer.

### TTS time to first audio

| Engine | Lang | Median | What it is |
| --- | --- | ---: | --- |
| kokoro-onnx int8, `af_sarah` | en | 298 ms | First (and only) chunk of a short sentence. Whisper round-trip matched. |
| kokoro-onnx int8, `zf_001`, espeak `cmn` | zh | 207 ms | Fast and wrong. Whisper heard "你都我在". |
| `say` Tingting | zh | 559 ms | Whole file. Samples appear at the end of synthesis. |
| `say` Samantha | en | 591 ms | Whole file. |
| sherpa Kokoro int8, lexicon, sid 0 | zh | 997 ms | Whole line, 1.03 s of audio. Whisper round-trip matched the words. |
| sherpa Kokoro int8, lexicon, sid 0 | en | 1,173 ms | Whole line, 1.29 s of audio. Whisper round-trip matched. |

### VAD, turn model, LLM

| Piece | Result |
| --- | --- |
| Silero VAD via sherpa, English clip | 8.1 ms median to score 2.92 s. RTF 0.0028. Load 5 ms. |
| Smart Turn v3.2 CPU, dummy `[1, 80, 800]` | 15.3 ms median. Load 23 ms. Accuracy not measured. |
| DeepSeek `deepseek-flash`, thinking disabled, streamed | Time to first content token, median 244 ms (209, 213, 275, 278). First response byte median 152 ms. Warmup call 540 ms. Sample completion: "Hello! I'm here and ready to help." Endpoint `https://api.deepseek.com/chat/completions`. |

## Recommendation for Orb

Run a cascade on localhost. Node 24 owns the browser socket, DeepSeek, and ACP. A Python sidecar, the uv env already used for the benchmark, owns the audio models. sherpa-onnx has a Node addon at the same 2.0.3 version, so the sidecar can move in-process later without a protocol change. Phase 1 should not start there: the timed path is the Python one.

### Transport

WebSocket to the Node process. One connection per voice session. Text frames are JSON. Binary frames are PCM16 little-endian mono, with no header of their own. A JSON message names the stream the following binary frames belong to.

Do not put LiveKit, Daily, or a WebRTC media server in the phase-1 path. There is one user, on the same machine, and the control protocol has to carry ACP progress that those servers do not know about. Revisit a WebRTC hop only if speaker echo survives the playback routing below.

### Where each stage lives

| Stage | Where | Why |
| --- | --- | --- |
| AEC | Browser | The reference signal is the audio the page is playing. The server never hears the speaker. |
| Instant barge-in | Browser, then confirmed by the server | Stop local playback in the same turn as the mic energy / VAD rising edge. Tell the server so it can cancel TTS and the LLM. Localhost RTT is about a millisecond; the thing that must not wait is the audio already queued in the page. |
| Streaming ASR | Python sidecar, sherpa-onnx 2.0.3 | Public streaming Paraformer bilingual zh-en int8. RTF about 0.025. Partials from the first second. |
| Server VAD | Same sidecar, Silero ONNX via sherpa | 8 ms for a whole utterance. Use it to confirm barge-in and to know when a pause has started. |
| End of turn | Same sidecar, `smart-turn-v3.2-cpu.onnx` via onnxruntime 1.32.0 | 15 ms. Run it when Silero reports a pause. If it says "not done" and silence reaches 2.5 s, end the turn anyway (LiveKit's max delay, tighter than Pipecat's 3 s default). |
| LLM | Node, DeepSeek `deepseek-flash`, thinking disabled | Median 244 ms to first token once the connection is warm. |
| TTS, English | Sidecar, kokoro-onnx 0.6.1, `kokoro-v1.0.int8.onnx`, voice `af_sarah` | 298 ms to first audio, and the round-trip was intelligible. |
| TTS, Chinese | Sidecar, sherpa-onnx Kokoro int8 multi-lang v1.1 with `lexicon-zh.txt` and the zh FSTs | About 1.0 s for a short line, intelligible. Call it per clause so a paragraph does not wait on the last clause. `say -v Tingting` is the macOS fallback when that voice is not good enough in the ear; it was faster (559 ms) and the ASR clip proved the voice, and it is not portable. |
| Whisper turbo | Not on the live path | 1.0–1.4 s after the audio is finished. Optional rescore of a finished turn. |
| ACP and other tools | Node, never inside the sidecar | A tool is a task with progress events. Barge-in does not cancel it. |

Browser capture constraints:

```js
audio: {
  echoCancellation: true,
  noiseSuppression: false,
  autoGainControl: false,
  channelCount: 1,
  sampleRate: 16000,
}
```

Play TTS through an `<audio>` element fed by a `MediaStreamAudioDestinationNode`, with the worklet also holding the samples for exact `played_ms` accounting. Verify on this Mac with speakers before calling duplex done. Until that listen test, headphones are the known-good output.

Ignore user backchannels during agent speech: a VAD blip under 200 ms, or a partial that is only "嗯" / "mm" / "uh-huh", does not cancel TTS. LiveKit's adaptive mode is the behavior to copy; we do not need their model to enforce a duration floor.

### Libraries and versions to pin

| Piece | Pin |
| --- | --- |
| Node | 24, as already on this machine |
| Python sidecar | 3.12, uv, package versions from the benchmark env |
| sherpa-onnx | 2.0.3 (PyPI `sherpa-onnx` / `sherpa-onnx-core`; npm `sherpa-onnx` is the same version if it moves in-process) |
| Streaming ASR weights | sherpa-onnx streaming Paraformer bilingual zh-en, int8 encoder and decoder |
| Silero | the ONNX sherpa ships, via `SileroVadModelConfig` |
| Smart Turn | `smart-turn-v3.2-cpu.onnx` from Pipecat, BSD-2-Clause |
| onnxruntime | 1.32.0 |
| kokoro-onnx | 0.6.1, English int8 model `kokoro-v1.0.int8.onnx`, voices `voices-v1.0.bin` |
| Chinese TTS weights | sherpa `kokoro-int8-multi-lang-v1_1` (model, voices, tokens, `lexicon-us-en.txt`, `lexicon-zh.txt`, `espeak-ng-data`, `phone-zh.fst`, `date-zh.fst`, `number-zh.fst`) |
| LLM | `deepseek-flash`, `thinking.type = "disabled"`, `https://api.deepseek.com/chat/completions` |
| mlx-whisper | 0.4.3, only if a rescore path is added |

Leave TEN, Moshi/PersonaPlex, MiniCPM-o, Qwen-Omni, Step-Audio, CSM, FireRedChat, and Freeze-Omni out of the phase-1 process. TEN's license forbids this deployment. The speech-to-speech models do not host ACP. FireRedChat is a stale LiveKit fork.

### Latency budget

Times are milliseconds. "Measured" is the warm median on this M4. The budget is what the loop should be built to.

| Stage | Budget | Measured |
| --- | ---: | --- |
| Mic frame | 20 | design, 20 ms frames |
| Browser AEC | inside the frame | not measured; listen test still required |
| Barge-in speech floor | 200 | Silero itself is 8 ms per 3 s of audio |
| End-of-turn silence | 300, cap 800 | streaming ASR still needed 200–800 ms of trailing audio for the last word on these clips; Smart Turn adds 15 ms |
| ASR compute once audio is in | hidden by streaming | Paraformer 70–89 ms for the whole clip, RTF ~0.025 |
| LLM first token | 300 | DeepSeek flash 244 ms (warmup 540 ms, so keep the HTTP connection hot) |
| TTS first audio | 350 en / 1,100 zh | kokoro-onnx en 298 ms; sherpa Kokoro zh 997 ms; `say` zh 559 ms if used |
| Playback buffer | 40 | design |
| After the user stops, LLM started at the pause | ~700 en / ~1,400 zh | endpoint + TTS, LLM overlapped |
| After the user stops, nothing precomputed | ~950 en / ~1,650 zh | 300 + 244 + TTS + 40 |
| Whisper on the critical path | do not | would add ~1,000–1,400 ms |

Start the DeepSeek stream when Smart Turn first says the turn is finished, and cancel it if the user resumes and the transcript changes. That is LiveKit's preemptive generation, and on these numbers it hides the 244 ms.

### Browser ↔ Node protocol

WebSocket. JSON text frames, UTF-8. Binary frames are raw PCM16. Client mic is 16 kHz, 20 ms, 640 bytes. Server TTS is 24 kHz, 20 ms, 960 bytes, and only after a `tts.start` for that `utterance_id`.

Client → server:

```json
{ "type": "session.start", "sample_rate": 16000, "langs": ["zh", "en"] }
{ "type": "client.vad", "state": "speech_start", "t_ms": 12040 }
{ "type": "client.vad", "state": "speech_end", "t_ms": 14110 }
{ "type": "barge_in", "t_ms": 14110, "played_ms": 860, "utterance_id": "utt_17" }
{ "type": "playback.done", "utterance_id": "utt_17", "played_ms": 2100 }
{ "type": "playback.interrupted", "utterance_id": "utt_17", "played_ms": 860 }
```

`barge_in` means the page has already stopped its own playback. `played_ms` is how much of that utterance left the speaker. The server truncates the stored assistant text to that prefix.

Server → client:

```json
{ "type": "transcript.partial", "turn_id": "turn_4", "text": "你好", "lang": "zh" }
{ "type": "transcript.final", "turn_id": "turn_4", "text": "你好，看一下刚才那个 PR", "lang": "zh" }
{ "type": "agent.state", "state": "thinking" }
{ "type": "llm.started", "turn_id": "turn_4" }
{ "type": "llm.delta", "turn_id": "turn_4", "text": "我先看一下。" }
{ "type": "llm.cancelled", "turn_id": "turn_4" }
{ "type": "tts.start", "utterance_id": "utt_17", "turn_id": "turn_4", "text": "我先看一下。", "sample_rate": 24000, "lang": "zh" }
{ "type": "tts.end", "utterance_id": "utt_17", "interrupted": false }
{ "type": "tts.cancel", "utterance_id": "utt_17" }
{ "type": "task.started", "task_id": "acp_9", "title": "Codex session" }
{ "type": "task.progress", "task_id": "acp_9", "text": "Editing the router", "speak": true }
{ "type": "task.done", "task_id": "acp_9", "summary": "Router patch is ready", "speak": true }
{ "type": "error", "message": "asr sidecar down" }
```

`agent.state` is `idle`, `listening`, `thinking`, or `speaking`. The page uses it for the orb animation. It is a reflection of server state, not a command.

Barge-in sequence:

1. Browser VAD rises while `agent.state` is `speaking` or audio is queued. If the blip is still under 200 ms, keep playing.
2. Page stops the audio element and drops queued PCM. It sends `barge_in` with `utterance_id` and `played_ms`.
3. Node aborts the DeepSeek HTTP stream (`llm.cancelled`) and tells the sidecar `tts.cancel`. It does not send anything to the ACP session.
4. Node stores the assistant message truncated to `played_ms`.
5. Sidecar keeps the ASR stream open. The new words become `transcript.partial` and then, on Smart Turn, `transcript.final`.
6. Node starts a new DeepSeek turn with the interrupted assistant prefix in context.

Task progress while the voice loop is free:

1. ACP events become `task.progress` / `task.done` on the socket immediately, with `speak: false` if the client only needs the feed UI.
2. If `speak` is true and the agent is idle and the user is not speaking, Node asks DeepSeek for one short sentence (the `update` lane) or, if the last spoken filler was more than 8 s ago and the event is low value, sends a canned clause straight to TTS (the filler lane: "还在看。", "Still working.").
3. Filler audio is a normal `tts.start` with a flag the client can ignore: `{ "type": "tts.start", "utterance_id": "utt_18", "kind": "filler", "text": "还在看。", "sample_rate": 24000, "lang": "zh" }`.
4. A filler is cancelled by the same `barge_in` path. The ACP task keeps running.
5. `task.done` with `speak: true` always becomes a real LLM turn, even if the user has talked about something else since. The developer message is the summary. That is Pipecat's late tool result.

Node ↔ sidecar, on `ws://127.0.0.1` only, same JSON types plus:

```json
{ "type": "sidecar.tts", "utterance_id": "utt_17", "text": "我先看一下。", "lang": "zh" }
{ "type": "sidecar.cancel_tts", "utterance_id": "utt_17" }
{ "type": "sidecar.turn", "turn_id": "turn_4", "complete": true, "text": "你好，看一下刚才那个 PR" }
```

Binary frames from the sidecar after `tts.start` are the 24 kHz PCM Node forwards to the browser unchanged. Node does not resample.

### What this leaves unverified

Speaker echo on this Mac was not listened to. Chinese Kokoro was checked by running the wav back through Whisper, not by ear. Smart Turn accuracy was not scored, only its CPU time. Qwen3-ASR, SenseVoice, FunASR's Python package, CosyVoice, mlx-audio, and Kyutai MLX STT/TTS were not timed. The recommendation does not depend on them for phase 1.
