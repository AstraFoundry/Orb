package speech

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
)

const (
	DeepSeekBaseURL         = "https://api.deepseek.com"
	DefaultDeepSeekTTSModel = "deepseek-tts"
)

// DeepSeekTTSModels lists DeepSeek's TTS tool API profile.
func DeepSeekTTSModels() []string {
	return []string{DefaultDeepSeekTTSModel}
}

// DeepSeekVoices lists the built-in voices of POST /v1/tools/tts.
func DeepSeekVoices() []domain.VoiceOption {
	return []domain.VoiceOption{
		{ID: "stella", Name: "Stella", Language: "zh-Hans"},
		{ID: "tide", Name: "Tide", Language: "en"},
	}
}

// DeepSeekTTS streams 24 kHz 16-bit mono PCM from POST /v1/tools/tts.
type DeepSeekTTS struct {
	BaseURL string
	APIKey  string
	Client  *http.Client
}

func (d DeepSeekTTS) Speak(ctx context.Context, text string, lang application.Language, voice string) (<-chan []float32, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("There is nothing to say.")
	}
	key := strings.TrimSpace(d.APIKey)
	if key == "" {
		return nil, errors.New("DeepSeek API key is not configured.")
	}
	base := strings.TrimRight(strings.TrimSpace(d.BaseURL), "/")
	if base == "" {
		base = DeepSeekBaseURL
	}
	payload := map[string]any{
		"text":            text,
		"voice_id":        canonicalDeepSeekVoice(voice),
		"format":          "pcm",
		"filter_markdown": true,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/tools/tts", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	client := d.Client
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("DeepSeek TTS request failed: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return nil, errors.New("DeepSeek rejected this API key.")
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			return nil, errors.New("DeepSeek rate limit reached.")
		}
		return nil, fmt.Errorf("DeepSeek TTS returned HTTP %d.", resp.StatusCode)
	}
	out := make(chan []float32, 8)
	go func() {
		defer close(out)
		defer resp.Body.Close()
		// 24 kHz * 0.1s * 2 bytes = 4800 bytes per chunk.
		buf := make([]byte, 4800)
		var carry []byte
		delivered := false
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
						delivered = true
					case <-ctx.Done():
						return
					}
				}
				carry = append([]byte(nil), chunk[even:]...)
			}
			if err != nil {
				if ctx.Err() == nil && (err != io.EOF || len(carry) != 0 || !delivered) {
					application.ReportSpeechError(ctx, errors.New("DeepSeek speech stream ended without complete PCM."))
				}
				return
			}
		}
	}()
	return out, nil
}

// ProbeDeepSeek validates a DeepSeek API key via GET /models (no synthesis charge).
func ProbeDeepSeek(ctx context.Context, baseURL, apiKey string, client *http.Client) error {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return errors.New("Enter an API key.")
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = DeepSeekBaseURL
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
		return errors.New("Orb could not reach DeepSeek.")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return errors.New("DeepSeek rejected this API key.")
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return fmt.Errorf("DeepSeek returned HTTP %d.", resp.StatusCode)
}

func canonicalDeepSeekVoice(voice string) string {
	v := strings.ToLower(strings.TrimSpace(voice))
	if v == "tide" {
		return "tide"
	}
	return "stella"
}
