package speech

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"orb.local/core/application"
)

func TestDashScopeSSEStreamsPCM(t *testing.T) {
	pcm := make([]byte, 8)
	rawSamples := []int16{16384, -16384, 8192, -8192}
	for i, s := range rawSamples {
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(s))
	}
	b64 := base64.StdEncoding.EncodeToString(pcm)

	var gotAuth, gotSSE, gotModel, gotVoice string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotSSE = r.Header.Get("X-DashScope-SSE")
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		gotModel, _ = req["model"].(string)
		if in, ok := req["input"].(map[string]any); ok {
			gotVoice, _ = in["voice"].(string)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"output\":{\"audio\":{\"data\":\""+b64+"\",\"url\":\"\"}}}\n\n")
		_, _ = io.WriteString(w, "data: {\"output\":{\"audio\":{\"data\":\"\",\"url\":\"https://example.invalid/final.wav\"}}}\n\n")
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ch, err := DashScope{
		BaseURL: srv.URL,
		Model:   "qwen3-tts-flash",
		APIKey:  "sk-test-key",
		Client:  srv.Client(),
	}.Speak(ctx, "你好，我是 Orb", application.SimplifiedChinese, "Cherry")
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	var samples []float32
	for c := range ch {
		samples = append(samples, c...)
	}
	if len(samples) != 4 {
		t.Fatalf("got %d samples, want 4", len(samples))
	}
	if gotAuth != "Bearer sk-test-key" || gotSSE != "enable" || gotModel != "qwen3-tts-flash" || gotVoice != "Cherry" {
		t.Fatalf("unexpected request: auth=%q sse=%q model=%q voice=%q", gotAuth, gotSSE, gotModel, gotVoice)
	}
}

func TestOpenAITTSStreamsPCM(t *testing.T) {
	var raw bytes.Buffer
	for _, s := range []int16{16384, -16384, 8192, -8192} {
		_ = binary.Write(&raw, binary.LittleEndian, s)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/audio/speech" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(raw.Bytes())
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ch, err := OpenAITTS{BaseURL: srv.URL, Model: "gpt-4o-mini-tts", APIKey: "sk-openai", Client: srv.Client()}.
		Speak(ctx, "Hello", application.English, "alloy")
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	var samples []float32
	for c := range ch {
		samples = append(samples, c...)
	}
	if len(samples) != 4 {
		t.Fatalf("got %d samples, want 4", len(samples))
	}
}

func TestDeepSeekTTSStreamsPCM(t *testing.T) {
	var raw bytes.Buffer
	for _, s := range []int16{16384, -16384, 8192, -8192} {
		_ = binary.Write(&raw, binary.LittleEndian, s)
	}
	var gotVoice, gotFormat string
	var gotFilter bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/tools/tts" || r.Header.Get("Authorization") != "Bearer sk-ds" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		gotVoice, _ = req["voice_id"].(string)
		gotFormat, _ = req["format"].(string)
		gotFilter, _ = req["filter_markdown"].(bool)
		w.Header().Set("Content-Type", "audio/pcm")
		_, _ = w.Write(raw.Bytes())
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ch, err := DeepSeekTTS{BaseURL: srv.URL, APIKey: "sk-ds", Client: srv.Client()}.
		Speak(ctx, "你好 DeepSeek", application.SimplifiedChinese, "stella")
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	var samples []float32
	for c := range ch {
		samples = append(samples, c...)
	}
	if len(samples) != 4 || gotVoice != "stella" || gotFormat != "pcm" || !gotFilter {
		t.Fatalf("unexpected result: samples=%d voice=%q format=%q filter=%v", len(samples), gotVoice, gotFormat, gotFilter)
	}
}

func TestDeepSeekErrorCannotFallBackToLocal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }))
	defer srv.Close()
	for _, key := range []string{"", "test"} {
		router := Router{Resolve: func(context.Context) Target {
			return Target{DeepSeekOnly: true, Provider: "deepseek", APIKey: key, BaseURL: srv.URL}
		}}
		_, err := router.Speak(t.Context(), "Hello.", application.English, "tide")
		if err == nil || (err.Error() != "DeepSeek rate limit reached." && err.Error() != "DeepSeek API key is not configured.") {
			t.Fatalf("unexpected route %v", err)
		}
	}
}

func TestDeepSeekPartialPCMReportsFailureAfterPlaybackStarts(t *testing.T) {
	for _, tc := range []struct {
		name               string
		body               []byte
		incomplete, failed bool
	}{
		{"complete", []byte{1, 0, 2, 0}, false, false},
		{"short-http-body", []byte{1, 0, 2, 0}, true, true},
		{"half-sample", []byte{1, 0, 2}, false, true},
		{"no-pcm", nil, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "audio/pcm")
				if tc.incomplete {
					w.Header().Set("Content-Length", "48")
				}
				_, _ = w.Write(tc.body)
			}))
			defer srv.Close()
			router := Router{Resolve: func(context.Context) Target {
				return Target{Provider: "deepseek", DeepSeekOnly: true, BaseURL: srv.URL, APIKey: "test"}
			}, Client: srv.Client()}
			ctx := application.WithSpeechStatus(t.Context())
			ch, err := router.Speak(ctx, "Read this sentence.", application.English, "tide")
			if err != nil {
				t.Fatal(err)
			}
			var n int
			for pcm := range ch {
				n += len(pcm)
			}
			if n != len(tc.body)/2 || (application.SpeechError(ctx) != nil) != tc.failed {
				t.Fatalf("samples=%d status=%v", n, application.SpeechError(ctx))
			}
			if application.SpeechError(t.Context()) != nil {
				t.Fatal("failure escaped the clause")
			}
		})
	}
}
