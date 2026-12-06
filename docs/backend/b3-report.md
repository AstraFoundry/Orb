# B3 report — audio, hearing, speech

Checked 2026-12-06 on this Mac. Nothing under `apps/desktop/ui/` was edited. Not committed.

`cd apps/desktop && go vet ./infrastructure/{audio,hearing,speech}/... && go test ./infrastructure/{audio,hearing,speech}/...` passes. `go mod tidy` was run in `apps/desktop`. Integration tests are behind `ORB_IT=1` and were run the same day; numbers below are from that run.

`<data>` is `ORB_DATA_DIR`, or `~/Library/Application Support/Orb`. Model files live in `<data>/models`. `infrastructure/models` resolves them: `ORB_MODELS_DIR`, then `<data>/models`, then `.workspace/experiments/voice/models`, then Arion's model directory.

## What works

| Package | Port | Behavior |
| --- | --- | --- |
| `infrastructure/audio` | `application.AudioDuplex` | One `AVAudioEngine`. `inputNode.setVoiceProcessingEnabled(true)` while the engine is stopped, so the speaker is the echo reference. Automatic gain is turned off. On macOS 14+, other-audio ducking is minimum with advanced ducking off. Capture is resampled to 16 kHz mono float32 and handed off the audio thread in 20 ms chunks (lock-free ring plus a non-blocking pipe). Playback is 24 kHz mono on an `AVAudioPlayerNode` on the same engine. `Flush` stops the player and drops queued buffers. `Levels` is RMS plus 24 log-spaced bands from 80 Hz to 8 kHz, perceptually scaled, stored with atomics. `RequestPermission` / `Status` use `AVCaptureDevice`. A configuration-change notification restarts the engine and sets a plain-sentence `Problem` if it cannot. |
| `infrastructure/hearing` | `application.Hearing` | sherpa-onnx 2.0.3 (`github.com/k2-fsa/sherpa-onnx-go-macos/v2`): Silero VAD and streaming Paraformer bilingual zh-en int8. `SpeechStarted` after 120 ms of speech, `SpeechPartial` when the hypothesis changes, `SpeechFinal` after 500 ms of silence (900 ms when the text is short and has no sentence punctuation), `SpeechAbandoned` when there was speech and no words. The stream is reset after each final, with Paraformer `is_final` set so the tail is committed. `Check` reports whether the files are on disk and does not load them. |
| `infrastructure/speech` | `application.Speech` | One sherpa `OfflineTts` Kokoro pack, `kokoro-int8-multi-lang-v1_1`, kept warm per language and loaded on first use. Han characters select Chinese. English `af_sarah` (not in this pack) maps to speaker 0; Chinese defaults to speaker 3 (`zf_001`). Output is resampled to 24 kHz and sliced into ~100 ms chunks. Context cancellation is honored between chunks. If Kokoro is missing or fails, macOS `say` renders an AIFF and that file is decoded. |
| `scripts/models.sh` | — | Copies Silero, the Paraformer directory, and the Kokoro pack from `.workspace/experiments/voice/models` when those files are present, otherwise downloads the sherpa-onnx release archives. Verifies the sentinels. Idempotent. |

### Smart Turn

Smart Turn v3.2 is not run in-process. sherpa-onnx 2.0.3 has no generic ONNX session and no Smart Turn config. A second Go onnxruntime binding would load another `libonnxruntime` beside sherpa's, and the network wants an 8-second Whisper log-mel (`float32[1, 80, 800]`) that sherpa does not compute. End of turn is the silence rule above. The same note is in `infrastructure/hearing/doc.go`.

### Kokoro pack

sherpa's `OfflineTts` loads the multi-lang v1.1 int8 pack (model, voices, `lexicon-us-en` + `lexicon-zh`, and the zh phone/date/number FSTs). `kokoro-v1.0.int8.onnx` plus `voices-v1.0.bin` is the kokoro-onnx pack and has no tokens or lexicon, so it is not used. sherpa 2.0.3 prints that `--kokoro-data-dir` is ignored; English still synthesized correctly with the lexicons. `GenerateWithCallback`'s callback type is unexported, so a call cannot stream from inside the synthesizer. `Speak` synthesizes the utterance, then emits 100 ms slices, which is why time-to-first-audio is the full synthesis time.

### Echo reference

Voice processing requires the output node's input rate to match the microphone. Connecting the 24 kHz player was pulling the speaker side to 44100 Hz while the mic voice-processing rate is 48000 Hz, and `AVAudioEngine` start then failed with `com.apple.coreaudio.avfaudio` `-10875`. After voice processing is enabled, the mixer is reconnected to the output at the microphone rate (channel count left as the speaker's). Playback stays 24 kHz into the mixer, which converts.

`say` on this Mac writes AIFF-C, 16-bit big-endian (`twos`), at 22050 Hz (`40 0D AC 44` is 22050, not 44100). The decoder handles that and WAV PCM.

## Measured

Integration tests, `ORB_IT=1`, realtime 20 ms frames. Similarity is `1 - levenshtein / maxLen` after lowercasing and dropping punctuation and spaces.

| Check | Result |
| --- | --- |
| Hearing, `say -v Tingting` “你好，这是一段三秒的中文测试语音。” | final `你好这是一段三秒的中文测试语音`, similarity 1.000, 495 ms from the last sample to `SpeechFinal` |
| Hearing, `say -v Samantha` “Hello, this is a three second English test clip.” | final `hello this is a three second english test clip`, similarity 1.000, 427 ms |
| Speech warm, “你好，我在。” | first chunk at 983 ms, 1.98 s of audio, hearing round trip similarity 1.000 |
| Speech warm, “Hello, I am here.” (voice `af_sarah` → speaker 0) | first chunk at 996 ms, 2.20 s of audio, hearing round trip similarity 1.000 |
| Duplex, 2 s capture, 1 kHz tone amplitude 0.25 for 1.6 s | 35200 samples each way (2.20 s). Second-half mic RMS with voice processing on `0.00106`, off `0.00601`, ratio `0.176`. No `Problem`. |

The English hearing latency is under 500 ms because the trimmed clip already contained a little trailing quiet, and that quiet counts toward the silence rule. The Chinese clip landed on the 500 ms rule. Speech time-to-first-audio is the warm full-sentence synthesis; the Kokoro instances had already been loaded by a warmup call. The unprocessed echo on this machine is only just above the noise floor (RMS 0.006), and voice processing cut the second-half mic level to about 18% of that.

`scripts/models.sh` copied the three trees into `~/Library/Application Support/Orb/models` and a second run reported each sentinel already present.

## Reproduce

```text
bash scripts/models.sh
cd apps/desktop && go vet ./infrastructure/{audio,hearing,speech}/... && go test ./infrastructure/{audio,hearing,speech}/...
cd apps/desktop && ORB_IT=1 go test -count=1 -timeout 360s ./infrastructure/{audio,hearing,speech}/...
```

The audio integration test plays a tone through the speakers and needs microphone permission. Hearing and speech integration tests do not open the device; they feed PCM.
