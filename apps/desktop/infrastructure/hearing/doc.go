// Package hearing implements application.Hearing with Silero VAD and the
// streaming Paraformer bilingual zh-en int8 model, both through sherpa-onnx.
//
// Smart Turn v3.2 is not run in-process. sherpa-onnx 2.0.3 exposes neither a
// generic ONNX session nor a Smart Turn config, so the model cannot be
// executed through that binding. A separate onnxruntime package would link a
// second copy of libonnxruntime next to the one sherpa already ships, and the
// network still expects an 8-second Whisper log-mel (float32[1, 80, 800])
// that sherpa does not compute. End of turn is therefore Silero silence:
// 500 ms, extended to 900 ms when the hypothesis is short and does not end
// with sentence punctuation.
package hearing
