package hearing

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"orb.local/orbd/infrastructure/asr"
)

const (
	DefaultDeepSeekASRModel  = "deepseek-asr"
	DefaultDashScopeASRModel = "qwen3-asr-flash"
	DefaultOpenAIASRModel    = "gpt-transcribe"
)

// DeepSeekASRModels lists DeepSeek's ASR tool API profile.
func DeepSeekASRModels() []string {
	return []string{DefaultDeepSeekASRModel}
}

// DashScopeASRModels lists supported DashScope ASR models.
func DashScopeASRModels() []string {
	return []string{"qwen3-asr-flash", "qwen3-asr-flash-realtime"}
}

// OpenAIASRModels lists supported OpenAI transcription models.
func OpenAIASRModels() []string {
	return []string{"gpt-transcribe", "gpt-4o-mini-transcribe", "whisper-1"}
}

// CloudTarget configures cloud utterance transcription (DashScope or OpenAI-compatible).
type CloudTarget struct {
	Provider string // "dashscope", "openai", "openai-compatible"
	Model    string
	BaseURL  string
	APIKey   string
}

type cloudDecoder struct {
	target CloudTarget
	client *http.Client
}

func (c *cloudDecoder) Decode(ctx context.Context, samples []float32, _ string, hotwords []string) (string, error) {
	speech, invalid := asr.Classify(samples)
	if invalid {
		return "", errors.New("The recording could not be read.")
	}
	if !speech {
		return "", nil
	}
	wav := encodeWAV16(samples, sampleRate)
	client := c.client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	switch c.target.Provider {
	case "deepseek":
		return decodeDeepSeekASR(ctx, client, c.target, wav)
	case "dashscope":
		return decodeDashScopeASR(ctx, client, c.target, wav)
	case "openai", "openai-compatible":
		return decodeOpenAIASR(ctx, client, c.target, wav, hotwords)
	default:
		return "", errors.New("Unsupported cloud recognition provider.")
	}
}

func decodeDeepSeekASR(ctx context.Context, client *http.Client, t CloudTarget, wav []byte) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(t.BaseURL), "/")
	if base == "" {
		base = "https://api.deepseek.com"
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", "turn.wav")
	if err != nil {
		return "", err
	}
	if _, err := fw.Write(wav); err != nil {
		return "", err
	}
	if err := mw.Close(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/tools/asr", &buf)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(t.APIKey))
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("DeepSeek ASR returned HTTP %d.", resp.StatusCode)
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&out); err != nil {
		return "", err
	}
	return strings.TrimSpace(out.Text), nil
}

func decodeDashScopeASR(ctx context.Context, client *http.Client, t CloudTarget, wav []byte) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(t.BaseURL), "/")
	if base == "" {
		base = "https://dashscope.aliyuncs.com"
	}
	model := strings.TrimSpace(t.Model)
	if model == "" {
		model = DefaultDashScopeASRModel
	}
	model = strings.TrimSuffix(model, "-realtime")
	dataURI := "data:audio/wav;base64," + base64.StdEncoding.EncodeToString(wav)
	payload := map[string]any{
		"model": model,
		"input": map[string]any{
			"messages": []map[string]any{
				{
					"role": "user",
					"content": []map[string]any{
						{"audio": dataURI},
					},
				},
			},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/services/aigc/multimodal-generation/generation", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(t.APIKey))
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("DashScope ASR returned HTTP %d.", resp.StatusCode)
	}
	var out struct {
		Output struct {
			Choices []struct {
				Message struct {
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		} `json:"output"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out); err != nil {
		return "", err
	}
	var parts []string
	for _, ch := range out.Output.Choices {
		for _, item := range ch.Message.Content {
			if s := strings.TrimSpace(item.Text); s != "" {
				parts = append(parts, s)
			}
		}
	}
	return strings.TrimSpace(strings.Join(parts, " ")), nil
}

func decodeOpenAIASR(ctx context.Context, client *http.Client, t CloudTarget, wav []byte, hotwords []string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(t.BaseURL), "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	model := strings.TrimSpace(t.Model)
	if model == "" {
		model = DefaultOpenAIASRModel
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", "turn.wav")
	if err != nil {
		return "", err
	}
	if _, err := fw.Write(wav); err != nil {
		return "", err
	}
	_ = mw.WriteField("model", model)
	if prompt, err := asr.Context(hotwords); err == nil && prompt != "" {
		_ = mw.WriteField("prompt", prompt)
	}
	if err := mw.Close(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/audio/transcriptions", &buf)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(t.APIKey))
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("speech transcription returned HTTP %d.", resp.StatusCode)
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&out); err != nil {
		return "", err
	}
	return strings.TrimSpace(out.Text), nil
}

func encodeWAV16(samples []float32, rate int) []byte {
	dataSize := len(samples) * 2
	buf := make([]byte, 44+dataSize)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataSize))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(buf[22:24], 1) // mono
	binary.LittleEndian.PutUint32(buf[24:28], uint32(rate))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(rate*2))
	binary.LittleEndian.PutUint16(buf[32:34], 2)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataSize))
	for i, s := range samples {
		s = max(-1, min(1, s))
		v := int16(max(-32768, min(32767, int(math.Round(float64(s)*32768)))))
		binary.LittleEndian.PutUint16(buf[44+i*2:], uint16(v))
	}
	return buf
}
