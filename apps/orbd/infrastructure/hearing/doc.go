// Package hearing implements application.Hearing with Silero VAD for end of
// turn and Qwen3-ASR 1.7B, run by the pinned speech.cpp worker, for the words.
//
// Previews are batch decodes after about a second of new audio, not a causal
// streaming model. The final decode runs on the whole utterance when Silero
// ends the turn, and receives the latest preview as its draft. A segment is
// bounded at 20 seconds.
package hearing
