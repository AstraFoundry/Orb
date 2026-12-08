package speech

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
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
	"orb.local/desktop/infrastructure/audio"
)

const (
	DashScopeBaseCN   = "https://dashscope.aliyuncs.com"
	DashScopeBaseIntl = "https://dashscope-intl.aliyuncs.com"

	DefaultDashScopeTTSModel = "qwen3-tts-flash"
)

// DashScopeTTSModels lists the supported Qwen3-TTS cloud models on Model Studio.
func DashScopeTTSModels() []string {
	return []string{
		"qwen3-tts-flash",
		"qwen3-tts-flash-realtime",
		"qwen-tts",
	}
}

// DashScopeVoices lists the standard Qwen3-TTS preset voices.
func DashScopeVoices() []domain.VoiceOption {
	return []domain.VoiceOption{
		{ID: "Cherry", Name: "Cherry", Language: "zh-Hans"},
		{ID: "Serena", Name: "Serena", Language: "zh-Hans"},
		{ID: "Ethan", Name: "Ethan", Language: "en"},
		{ID: "Chelsie", Name: "Chelsie", Language: "en"},
		{ID: "Vivian", Name: "Vivian", Language: "zh-Hans"},
		{ID: "Ryan", Name: "Ryan", Language: "en"},
	}
}

// DashScopeBaseURL resolves the regional DashScope host.
func DashScopeBaseURL(region, custom string) string {
	if u := strings.TrimRight(strings.TrimSpace(custom), "/"); u != "" {
		return u
	}
	if strings.EqualFold(strings.TrimSpace(region), "intl") {
		return DashScopeBaseIntl
	}
	return DashScopeBaseCN
}

// DashScope synthesizes speech through Alibaba Cloud Model Studio (DashScope)
// Qwen3-TTS over HTTP SSE streaming.
type DashScope struct {
	BaseURL string
	Model   string
	APIKey  string
	Client  *http.Client
}

func (d DashScope) Speak(ctx context.Context, text string, lang application.Language, voice string) (<-chan []float32, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("There is nothing to say.")
	}
	key := strings.TrimSpace(d.APIKey)
	if key == "" {
		return nil, errors.New("DashScope API key is not configured.")
	}
	model := strings.TrimSpace(d.Model)
	if model == "" {
		model = DefaultDashScopeTTSModel
	}
	// Realtime model ids share the HTTP flash family when invoked via SSE.
	httpModel := strings.TrimSuffix(model, "-realtime")
	if httpModel == "" {
		httpModel = DefaultDashScopeTTSModel
	}
	base := DashScopeBaseURL("", d.BaseURL)
	endpoint := base + "/api/v1/services/aigc/multimodal-generation/generation"

	lang = DetectLanguage(text, lang)
	langType := "English"
	if lang == application.SimplifiedChinese {
		langType = "Chinese"
	}
	v := canonicalDashScopeVoice(voice, lang)
	payload := map[string]any{
		"model": httpModel,
		"input": map[string]any{
			"text":          text,
			"voice":         v,
			"language_type": langType,
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-DashScope-SSE", "enable")

	client := d.Client
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("DashScope TTS request failed: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		msg := readErrorSnippet(resp.Body)
		_ = resp.Body.Close()
		return nil, dashScopeHTTPError(resp.StatusCode, msg)
	}

	out := make(chan []float32, 8)
	go func() {
		defer close(out)
		defer resp.Body.Close()
		ct := strings.ToLower(resp.Header.Get("Content-Type"))
		if strings.Contains(ct, "text/event-stream") {
			streamDashScopeSSE(ctx, resp.Body, out)
			return
		}
		// Non-SSE JSON fallback.
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		if err != nil || len(raw) == 0 {
			return
		}
		if samples := decodeDashScopeJSONAudio(raw); len(samples) > 0 {
			emitChunks(ctx, samples, out)
		}
	}()
	return out, nil
}

// ProbeDashScope checks an API key against DashScope's compatible-mode models
// endpoint (no synthesis charge), falling back to a minimal check if needed.
func ProbeDashScope(ctx context.Context, baseURL, apiKey string, client *http.Client) error {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return errors.New("Enter an API key.")
	}
	if client == nil {
		client = &http.Client{Timeout: 12 * time.Second}
	}
	base := DashScopeBaseURL("", baseURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/compatible-mode/v1/models", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("Orb could not reach DashScope. Check your network or region.")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return errors.New("DashScope rejected this API key. Check the key and region.")
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return fmt.Errorf("DashScope returned HTTP %d.", resp.StatusCode)
}

type dashScopeEvent struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Output  struct {
		Audio struct {
			Data string `json:"data"`
			URL  string `json:"url"`
		} `json:"audio"`
	} `json:"output"`
}

func streamDashScopeSSE(ctx context.Context, r io.Reader, out chan<- []float32) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	for sc.Scan() {
		if ctx.Err() != nil {
			return
		}
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		samples := decodeDashScopeJSONAudio([]byte(data))
		if len(samples) == 0 {
			continue
		}
		emitChunks(ctx, samples, out)
	}
}

func decodeDashScopeJSONAudio(raw []byte) []float32 {
	var ev dashScopeEvent
	if json.Unmarshal(raw, &ev) != nil || ev.Output.Audio.Data == "" {
		return nil
	}
	decoded, err := base64.StdEncoding.DecodeString(ev.Output.Audio.Data)
	if err != nil || len(decoded) == 0 {
		return nil
	}
	return decodePCMOrWAV(decoded, 24000)
}

// decodePCMOrWAV decodes either a RIFF/WAVE container or raw 16-bit LE mono PCM
// and resamples to Orb's 24 kHz playback rate.
func decodePCMOrWAV(data []byte, defaultRate int) []float32 {
	rate := defaultRate
	pcm := data
	if len(data) >= 44 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WAVE" {
		rate, pcm = parseWAVBody(data, defaultRate)
	}
	if len(pcm) < 2 {
		return nil
	}
	n := len(pcm) / 2
	samples := make([]float32, n)
	for i := 0; i < n; i++ {
		samples[i] = float32(int16(binary.LittleEndian.Uint16(pcm[i*2:]))) / 32768
	}
	if rate > 0 && rate != playbackRate {
		return audio.Resample(samples, rate, playbackRate)
	}
	return samples
}

func parseWAVBody(data []byte, defaultRate int) (int, []byte) {
	rate := defaultRate
	offset := 12
	for offset+8 <= len(data) {
		chunkID := string(data[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		start := offset + 8
		if size < 0 || start+size > len(data) {
			if chunkID == "data" && start < len(data) {
				return rate, data[start:]
			}
			break
		}
		switch chunkID {
		case "fmt ":
			if size >= 16 {
				if r := int(binary.LittleEndian.Uint32(data[start+4 : start+8])); r > 0 {
					rate = r
				}
			}
		case "data":
			return rate, data[start : start+size]
		}
		offset = start + size
		if size%2 == 1 {
			offset++
		}
	}
	if len(data) > 44 {
		return rate, data[44:]
	}
	return rate, nil
}

func canonicalDashScopeVoice(voice string, lang application.Language) string {
	v := strings.TrimSpace(voice)
	for _, opt := range DashScopeVoices() {
		if strings.EqualFold(opt.ID, v) {
			return opt.ID
		}
	}
	if lang == application.English {
		return "Ethan"
	}
	return "Cherry"
}

func readErrorSnippet(r io.Reader) string {
	b, _ := io.ReadAll(io.LimitReader(r, 1024))
	return strings.TrimSpace(string(b))
}

func dashScopeHTTPError(status int, snippet string) error {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return errors.New("DashScope rejected this API key.")
	case http.StatusTooManyRequests:
		return errors.New("DashScope rate limit reached.")
	default:
		if snippet != "" {
			return fmt.Errorf("DashScope TTS failed (HTTP %d).", status)
		}
		return fmt.Errorf("DashScope TTS returned HTTP %d.", status)
	}
}
