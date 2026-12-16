//go:build linux && orbbench && orbqta

package runtime

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"orb.local/core/application"
	"orb.local/orbd/infrastructure/hearing"
	"orb.local/orbd/infrastructure/speech"
)

// Run every live suite on the production DeepSeek adapters. The local
// fixture only identifies speech boundaries. It never receives an API key.
func (l *lane) setupAudio(t *testing.T, ctx context.Context, key string) {
	t.Helper()
	l.ctx = ctx
	switch os.Getenv("ORB_BENCH_VOICE") {
	case "", "deepseek":
		key = strings.TrimSpace(key)
		if key == "" {
			t.Fatal("DeepSeek test key required on stdin")
		}
		l.remote = &speech.DeepSeekTTS{APIKey: key}
		target := hearing.CloudTarget{Provider: "deepseek", Model: hearing.DefaultDeepSeekASRModel, APIKey: key}
		l.workerEar = hearing.QTACloudEar(target, func() hearing.QTAActivity {
			v := &nativeActivity{rpc: helper(ctx, "audio.py", "vad")}
			v.Reset()
			return v
		})
		t.Cleanup(l.workerEar.Close)
		fmt.Println("ASR deepseek-asr | TTS deepseek-tts | input deepseek-tts")
	case "legacy":
		l.tts = helper(ctx, "audio.py", "speak")
		t.Cleanup(l.tts.close)
		if path := os.Getenv("ORB_ASR_GGUF"); path != "" {
			l.workerEar = nativeWorkerEar(t, ctx, path)
			t.Cleanup(l.workerEar.Close)
		} else {
			l.ear = helper(ctx, "audio.py", "hear")
			t.Cleanup(l.ear.close)
		}
		l.setupReplyVoice(t)
		if l.voice != nil {
			t.Cleanup(l.voice.Close)
		}
	default:
		t.Fatal("unknown audio route")
	}
}

func (e *exercise) recognizer() application.Hearing {
	if e.workerEar != nil {
		return e.workerEar
	}
	return e
}

func (l *lane) voiceNames(rec object) {
	if l.remote != nil {
		rec["recognizer"] = hearing.DefaultDeepSeekASRModel
		rec["speaker"] = speech.DefaultDeepSeekTTSModel
		rec["input_voice"] = speech.DefaultDeepSeekTTSModel
	} else {
		if l.workerEar != nil {
			rec["recognizer"] = "speech.cpp"
		}
		if l.voice != nil {
			rec["speaker"] = "speech.cpp"
		}
	}
}

func (l *lane) remoteClip(text string, speaker int) ([]float32, error) {
	voice := "stella"
	if speaker != 0 {
		voice = "tide"
	}
	stream := application.WithSpeechStatus(l.ctx)
	chunks, err := l.remote.Speak(stream, text, application.English, voice)
	if err != nil {
		return nil, err
	}
	var pcm []float32
	for chunk := range chunks {
		pcm = append(pcm, chunk...)
	}
	if err := application.SpeechError(stream); err != nil {
		return nil, err
	}
	if len(pcm) == 0 {
		return nil, errors.New("DeepSeek returned empty speech")
	}
	return pcm, nil
}

// Preserve streaming. Measure each clause's first returned buffer and
// sample count, then reconcile them against the runtime's audio events.
func (e *exercise) remoteSpeech(ctx context.Context, text string, lang application.Language) (<-chan []float32, error) {
	started := e.elapsed()
	ch, err := e.remote.Speak(ctx, text, lang, "stella")
	if err != nil || !e.overlap {
		return ch, err
	}
	out := make(chan []float32)
	go func() {
		defer close(out)
		var samples int
		var first int64
		for chunk := range ch {
			if len(chunk) == 0 {
				continue
			}
			if samples == 0 {
				first = e.elapsed()
			}
			select {
			case <-ctx.Done():
				return
			case out <- chunk:
				samples += len(chunk)
			}
		}
		if samples > 0 && application.SpeechError(ctx) == nil {
			e.mu.Lock()
			e.synthesis = append(e.synthesis, object{"at": started, "pcm": first, "text": text, "audio_ms": samples / 24})
			e.mu.Unlock()
		}
	}()
	return out, nil
}

func TestShortSyntheticInputRegeneratedAtMostOnceBeforeCaching(t *testing.T) {
	for _, second := range []int{520, 2000} {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ms := 532
			if calls.Add(1) > 1 {
				ms = second
			}
			pcm := make([]byte, 48*ms)
			for i := 1; i < len(pcm); i += 2 {
				pcm[i] = 64
			}
			_, _ = w.Write(pcm)
		}))
		l := lane{ctx: t.Context(), remote: &speech.DeepSeekTTS{APIKey: "test", BaseURL: srv.URL, Client: srv.Client()}, clips: map[string][]float32{}}
		samples := l.clip(instruction)
		cached := l.clip(instruction)
		srv.Close()
		if calls.Load() != 2 || l.shortInputs[instruction] != 532 || len(samples)/16 != second || len(cached) != len(samples) {
			t.Fatalf("calls=%d short=%d ms=%d", calls.Load(), l.shortInputs[instruction], len(samples)/16)
		}
	}
}
