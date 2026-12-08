package hearing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDashScopeCloudASR(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-asr" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req["model"] != "qwen3-asr-flash" {
			t.Errorf("model = %v", req["model"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"output":{"choices":[{"message":{"content":[{"text":"你好 Orb"}]}}]}}`)
	}))
	defer srv.Close()

	dec := &cloudDecoder{
		target: CloudTarget{Provider: "dashscope", Model: "qwen3-asr-flash", BaseURL: srv.URL, APIKey: "sk-asr"},
		client: srv.Client(),
	}
	pcm := make([]float32, 3200)
	for i := range pcm {
		pcm[i] = 0.2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := dec.Decode(ctx, pcm, "", nil)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if got != "你好 Orb" {
		t.Fatalf("got %q", got)
	}
}

func TestDeepSeekCloudASR(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/tools/asr" || r.Header.Get("Authorization") != "Bearer sk-ds" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			t.Errorf("missing file part: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = file.Close()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"request_id":"req-1","text":"今天天气不错","duration_ms":1200}`)
	}))
	defer srv.Close()

	dec := &cloudDecoder{
		target: CloudTarget{Provider: "deepseek", Model: "deepseek-asr", BaseURL: srv.URL, APIKey: "sk-ds"},
		client: srv.Client(),
	}
	pcm := make([]float32, 3200)
	for i := range pcm {
		pcm[i] = 0.2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := dec.Decode(ctx, pcm, "", nil)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if got != "今天天气不错" {
		t.Fatalf("got %q", got)
	}
}
