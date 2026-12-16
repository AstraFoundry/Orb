// Package hearing implements application.Hearing with Silero VAD and
// local Qwen3-ASR or a configured cloud decoder.
//
// Previews decode about once per second of new audio. The local worker can
// start a final decode during a pause. The configured endpoint still gates
// submission, and resumed speech cancels any outstanding candidate. Cloud
// requests keep the regular endpoint schedule. While DeepSeek completes
// a final request, renewed speech cancels that request and extends the
// utterance. Segments span up to 20 s.
package hearing
