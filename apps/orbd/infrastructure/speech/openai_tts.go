package speech

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
)

const (
	OpenAIBaseURL         = "https://api.openai.com/v1"
	DefaultOpenAITTSModel = "gpt-4o-mini-tts"
)

// OpenAITTSModels lists the OpenAI speech endpoint models.
func OpenAITTSModels() []string {
	return []string{"gpt-4o-mini-tts", "tts-1", "tts-1-hd"}
}

// OpenAIVoices lists the standard OpenAI TTS voices.
func OpenAIVoices() []domain.VoiceOption {
	return []domain.VoiceOption{
		{ID: "alloy", Name: "Alloy", Language: "en"},
		{ID: "coral", Name: "Coral", Language: "en"},
		{ID: "nova", Name: "Nova", Language: "en"},
		{ID: "sage", Name: "Sage", Language: "en"},
		{ID: "shimmer", Name: "Shimmer", Language: "en"},
	}
}

// OpenAITTS streams 24 kHz mono PCM from an OpenAI or OpenAI-compatible
// /audio/speech endpoint.
type OpenAITTS struct {
	BaseURL string
	Model   string
	APIKey  string
	Client  *http.Client
}

func (o OpenAITTS) Speak(ctx context.Context, text string, lang application.Language, voice string) (<-chan []float32, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("There is nothing to say.")
	}
	key := strings.TrimSpace(o.APIKey)
	if key == "" {
		return nil, errors.New("API key is not configured.")
	}
	model := strings.TrimSpace(o.Model)
	if model == "" {
		model = DefaultOpenAITTSModel
	}
	base := strings.TrimRight(strings.TrimSpace(o.BaseURL), "/")
	if base == "" {
		base = OpenAIBaseURL
	}
	v := canonicalOpenAIVoice(voice)
	payload := map[string]any{
		"model":           model,
		"input":           text,
		"voice":           v,
		"response_format": "pcm",
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/audio/speech", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	client := o.Client
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("speech synthesis request failed: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return nil, errors.New("The provider rejected this API key.")
		}
		return nil, fmt.Errorf("speech synthesis returned HTTP %d.", resp.StatusCode)
	}
	out := make(chan []float32, 8)
	go func() {
		defer close(out)
		defer resp.Body.Close()
		// 24 kHz * 0.1s * 2 bytes = 4800 bytes per chunk.
		buf := make([]byte, 4800)
		var carry []byte
		for {
			if ctx.Err() != nil {
				return
			}
			n, err := resp.Body.Read(buf)
			if n > 0 {
				chunk := append(carry, buf[:n]...)
				even := len(chunk) &^ 1
				if even > 0 {
					samples := make([]float32, even/2)
					for i := range samples {
						samples[i] = float32(int16(binary.LittleEndian.Uint16(chunk[i*2:]))) / 32768
					}
					select {
					case out <- samples:
					case <-ctx.Done():
						return
					}
				}
				carry = append([]byte(nil), chunk[even:]...)
			}
			if err != nil {
				return
			}
		}
	}()
	return out, nil
}

// ProbeOpenAICompatible checks an API key via GET <baseURL>/models.
func ProbeOpenAICompatible(ctx context.Context, baseURL, apiKey string, client *http.Client) error {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return errors.New("Enter an API key.")
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = OpenAIBaseURL
	}
	if client == nil {
		client = &http.Client{Timeout: 12 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/models", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("Orb could not reach the endpoint.")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return errors.New("The provider rejected this API key.")
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return fmt.Errorf("Provider returned HTTP %d.", resp.StatusCode)
}

func canonicalOpenAIVoice(voice string) string {
	v := strings.ToLower(strings.TrimSpace(voice))
	for _, opt := range OpenAIVoices() {
		if opt.ID == v {
			return opt.ID
		}
	}
	return "alloy"
}
