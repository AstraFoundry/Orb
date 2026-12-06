// Package dashscope adapts Qwen Omni and Qwen Audio Realtime over DashScope.
// Session formats and single-slot output follow qwen-audio-agent's
// voice/providers/dashscope.mjs and openai-compatible-protocol.mjs.
package dashscope

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"orb.local/core/realtime"
	"orb.local/orbd/infrastructure/realtime/internal/compatible"
)

type Provider struct {
	Endpoint string
	Model    string
	APIKey   string
}

func (Provider) ID() string { return "dashscope" }

func (p Provider) Capabilities() realtime.Capabilities {
	_, family := classify(p.Model)
	return realtime.Capabilities{
		ContextOnlyItems: true, Images: family == omni || family == omniV2,
		InputSampleRate: 16000, OutputSampleRate: 24000,
	}
}

func (p Provider) Configured() bool {
	return strings.TrimSpace(p.APIKey) != "" && strings.TrimSpace(p.Model) != ""
}

func (p Provider) Open(ctx context.Context, cfg realtime.Config) (realtime.Session, error) {
	if !p.Configured() {
		return nil, errors.New("DashScope Realtime is not configured")
	}
	if p.Endpoint == "" {
		p.Endpoint = "wss://dashscope.aliyuncs.com/api-ws/v1/realtime"
	}
	endpoint, err := url.Parse(p.Endpoint)
	if err != nil || endpoint.Host == "" {
		return nil, errors.New("the DashScope Realtime URL is invalid")
	}
	model, family := classify(p.Model)
	if family == unknown {
		return nil, errors.New("That DashScope Realtime model is not supported.")
	}
	if family == omniV2 && publicDashScope(endpoint.Hostname()) {
		return nil, errors.New("Qwen3.8 Omni Realtime needs a workspace WebSocket address.")
	}
	voice := strings.TrimSpace(cfg.Voice)
	if family == omni && strings.HasPrefix(model, "qwen3.5-omni") && strings.EqualFold(voice, "Cherry") {
		return nil, errors.New("Voice Cherry is not supported on this Qwen Omni model. Use Ethan, or leave the voice empty.")
	}
	query := endpoint.Query()
	query.Set("model", model)
	endpoint.RawQuery = query.Encode()
	setup := sessionSetup(cfg, model, family, voice)
	return compatible.Open(ctx, compatible.Options{
		Endpoint: endpoint.String(), Headers: http.Header{"Authorization": {"Bearer " + p.APIKey}},
		Setup: setup, AudioModel: family == audio, Image: family != audio,
	})
}

type modelFamily int

const (
	unknown modelFamily = iota
	audio
	omni
	omniV2
)

func classify(model string) (string, modelFamily) {
	model = strings.TrimSpace(model)
	switch {
	case strings.HasPrefix(model, "qwen-audio-"):
		return model, audio
	case strings.HasPrefix(model, "qwen3.8-omni"):
		return model, omniV2
	case strings.HasPrefix(model, "qwen3.5-omni"), strings.HasPrefix(model, "qwen3-omni"), strings.HasPrefix(model, "qwen-omni"):
		return model, omni
	default:
		return model, unknown
	}
}

func publicDashScope(host string) bool {
	switch host {
	case "dashscope.aliyuncs.com", "dashscope-intl.aliyuncs.com", "dashscope-us.aliyuncs.com":
		return true
	default:
		return false
	}
}

func defaultVoice(model string, family modelFamily) string {
	switch family {
	case audio:
		if strings.HasPrefix(model, "qwen-audio-3.1-") {
			return "longanqian_v3.1"
		}
	case omniV2:
		return "Tina"
	case omni:
		if strings.HasPrefix(model, "qwen3.5-omni") {
			return "Ethan"
		}
	}
	return ""
}

func turnDetection(model string, family modelFamily) map[string]any {
	switch family {
	case audio:
		if strings.HasPrefix(model, "qwen-audio-3.1-") {
			return map[string]any{"type": "smart_turn_v2"}
		}
		return map[string]any{"type": "smart_turn"}
	default:
		return map[string]any{"type": "semantic_vad"}
	}
}

func sessionSetup(cfg realtime.Config, model string, family modelFamily, voice string) map[string]any {
	if voice == "" {
		voice = defaultVoice(model, family)
	}
	tools := make([]map[string]any, 0, len(cfg.Tools))
	for _, tool := range cfg.Tools {
		tools = append(tools, map[string]any{"type": "function", "function": map[string]any{
			"name": tool.Name, "description": tool.Description, "parameters": tool.Parameters,
		}})
	}
	setup := map[string]any{
		"instructions": cfg.Instructions, "tools": tools, "modalities": []string{"text", "audio"},
		"turn_detection": turnDetection(model, family),
	}
	if family == omniV2 {
		output := map[string]any{"format": map[string]any{"type": "pcm", "sample_rate": 24000}}
		if voice != "" {
			output["voice"] = voice
		}
		setup["audio"] = map[string]any{
			"input":  map[string]any{"format": map[string]any{"type": "pcm", "sample_rate": 16000}},
			"output": output,
		}
		return setup
	}
	setup["input_audio_format"] = "pcm"
	setup["output_audio_format"] = "pcm"
	if voice != "" {
		setup["voice"] = voice
	}
	return setup
}
