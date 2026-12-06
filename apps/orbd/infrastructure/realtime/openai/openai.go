// Package openai adapts the GA Realtime WebSocket protocol, following
// qwen-audio-agent's voice/providers/openai-realtime.mjs and ga-protocol.mjs.
package openai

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
	Endpoint           string
	Model              string
	APIKey             string
	TranscriptionModel string
}

func (Provider) ID() string { return "openai" }

func (Provider) Capabilities() realtime.Capabilities {
	return realtime.Capabilities{
		// interrupt_response is on, so speech onset already cancels generation.
		ConcurrentVoicePlayback: true, InterruptionPlaysOut: true, ContextOnlyItems: true,
		InputSampleRate: 24000, OutputSampleRate: 24000,
	}
}

func (p Provider) Configured() bool {
	return strings.TrimSpace(p.APIKey) != "" && strings.TrimSpace(p.Model) != ""
}

func (p Provider) Open(ctx context.Context, cfg realtime.Config) (realtime.Session, error) {
	if !p.Configured() {
		return nil, errors.New("OpenAI Realtime is not configured")
	}
	if p.Endpoint == "" {
		p.Endpoint = "wss://api.openai.com/v1/realtime"
	}
	endpoint, err := url.Parse(p.Endpoint)
	if err != nil {
		return nil, errors.New("the OpenAI Realtime URL is invalid")
	}
	query := endpoint.Query()
	query.Set("model", p.Model)
	endpoint.RawQuery = query.Encode()
	if p.TranscriptionModel == "" {
		p.TranscriptionModel = "gpt-4o-mini-transcribe"
	}
	audioFormat := map[string]any{"type": "audio/pcm", "rate": 24000}
	output := map[string]any{"format": audioFormat}
	if cfg.Voice != "" {
		output["voice"] = cfg.Voice
	}
	tools := make([]map[string]any, 0, len(cfg.Tools))
	for _, t := range cfg.Tools {
		tools = append(tools, map[string]any{"type": "function", "name": t.Name, "description": t.Description, "parameters": t.Parameters})
	}
	return compatible.Open(ctx, compatible.Options{
		Endpoint: endpoint.String(), Headers: http.Header{"Authorization": {"Bearer " + p.APIKey}}, GA: true,
		Setup: map[string]any{
			"type": "realtime", "instructions": cfg.Instructions, "tools": tools, "output_modalities": []string{"audio"},
			"audio": map[string]any{"input": map[string]any{
				"format": audioFormat, "transcription": map[string]any{"model": p.TranscriptionModel},
				"turn_detection": map[string]any{"type": "server_vad", "create_response": true, "interrupt_response": true},
			}, "output": output},
		},
	})
}
