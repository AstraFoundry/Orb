package dashscope

import (
	"testing"

	"orb.local/core/realtime"
)

func TestSessionShapesFollowModelFamily(t *testing.T) {
	audioSession := sessionSetup(realtimeConfig(), "qwen-audio-3.1-realtime-plus", audio, "")
	if audioSession["voice"] != "longanqian_v3.1" || audioSession["input_audio_format"] != "pcm" || audioSession["output_audio_format"] != "pcm" {
		t.Fatalf("audio session = %#v", audioSession)
	}
	if _, nested := audioSession["audio"]; nested {
		t.Fatal("audio models use flat PCM fields")
	}
	if audioSession["turn_detection"].(map[string]any)["type"] != "smart_turn_v2" {
		t.Fatalf("turn detection = %#v", audioSession["turn_detection"])
	}
	older := sessionSetup(realtimeConfig(), "qwen-audio-3.0-realtime-flash", audio, "")
	if older["turn_detection"].(map[string]any)["type"] != "smart_turn" || older["voice"] != nil {
		t.Fatalf("3.0 session = %#v", older)
	}

	omni35 := sessionSetup(realtimeConfig(), "qwen3.5-omni-flash-realtime", omni, "")
	if omni35["voice"] != "Ethan" || omni35["turn_detection"].(map[string]any)["type"] != "semantic_vad" {
		t.Fatalf("3.5 session = %#v", omni35)
	}
	if _, nested := omni35["audio"]; nested {
		t.Fatal("3.5 Omni uses flat PCM fields")
	}

	omni38 := sessionSetup(realtimeConfig(), "qwen3.8-omni-flash-realtime", omniV2, "Tina")
	nested, _ := omni38["audio"].(map[string]any)
	output, _ := nested["output"].(map[string]any)
	if output["voice"] != "Tina" || omni38["voice"] != nil || omni38["input_audio_format"] != nil {
		t.Fatalf("3.8 session = %#v", omni38)
	}
	if _, transcribed := omni38["input_audio_transcription"]; transcribed {
		t.Fatal("DashScope session invented a transcription model")
	}
}

func TestOpenRejectsUnsupportedSessionBeforeDialing(t *testing.T) {
	provider := Provider{APIKey: "test-key", Endpoint: "wss://dashscope.aliyuncs.com/api-ws/v1/realtime"}
	provider.Model = "not-a-realtime-model"
	if _, err := provider.Open(t.Context(), realtimeConfig()); err == nil {
		t.Fatal("accepted an unknown model")
	}
	provider.Model = "qwen3.8-omni-flash-realtime"
	if _, err := provider.Open(t.Context(), realtimeConfig()); err == nil {
		t.Fatal("accepted Qwen3.8 Omni on the public endpoint")
	}
	provider.Model = "qwen3.5-omni-plus-realtime"
	provider.Endpoint = "wss://dashscope.aliyuncs.com/api-ws/v1/realtime"
	if _, err := provider.Open(t.Context(), realtimeConfigVoice("Cherry")); err == nil {
		t.Fatal("accepted Cherry on Qwen3.5 Omni")
	}
}

func realtimeConfig() realtime.Config { return realtimeConfigVoice("") }

func realtimeConfigVoice(voice string) realtime.Config {
	return realtime.Config{Voice: voice, Instructions: "Be brief."}
}
