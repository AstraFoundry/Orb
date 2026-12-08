package speechregistry

import (
	"context"
	"errors"
	"testing"

	"orb.local/core/application"
	"orb.local/core/domain"
)

type memKeys struct {
	items map[string]string
}

func (m *memKeys) Lookup(_ context.Context, ref string) (string, error) {
	v, ok := m.items[ref]
	if !ok {
		return "", errors.New("not found")
	}
	return v, nil
}

func (m *memKeys) Write(_ context.Context, ref, secret string) error {
	if m.items == nil {
		m.items = map[string]string{}
	}
	m.items[ref] = secret
	return nil
}

func TestConnectUseSwitchAndShareAcrossCapabilities(t *testing.T) {
	dir := t.TempDir()
	keys := &memKeys{items: map[string]string{}}
	settings := application.Settings{Language: application.SimplifiedChinese}
	published := map[domain.ModelKind][]domain.SpeechSource{}

	svc := &Service{
		Dir:      dir,
		Keys:     keys,
		Probe:    func(context.Context, domain.ModelKind, string, string, string) error { return nil },
		Settings: func() application.Settings { return settings },
		Apply: func(fn func(*application.Settings)) error {
			fn(&settings)
			return nil
		},
		Publish: func(kind domain.ModelKind, sources []domain.SpeechSource) {
			published[kind] = sources
		},
		kokoroOK: func() bool { return false },
		sayOK:    func() bool { return true },
	}
	ctx := context.Background()
	if err := svc.Boot(ctx); err != nil {
		t.Fatalf("Boot: %v", err)
	}

	// Default TTS is local:qwen3-tts-0.6b and marked recommended.
	var foundDefault bool
	for _, src := range published[domain.ModelKindTTS] {
		if src.ID == SourceLocalTTS06B && src.InUse && src.Recommended {
			foundDefault = true
		}
	}
	if !foundDefault {
		t.Fatalf("expected %s as recommended default TTS, got %+v", SourceLocalTTS06B, published[domain.ModelKindTTS])
	}

	// Connect DashScope cloud TTS (Beijing).
	if err := svc.Connect(ctx, application.SpeechConnect{
		Kind:     domain.ModelKindTTS,
		Provider: "dashscope",
		Region:   "cn",
		Key:      "sk-dash-123",
	}); err != nil {
		t.Fatalf("Connect TTS: %v", err)
	}
	if settings.TTSSource != "orb:dashscope" || settings.TTSModel != "qwen3-tts-flash" {
		t.Fatalf("unexpected settings after connect: %+v", settings)
	}
	if keys.items["tts/dashscope"] != "sk-dash-123" {
		t.Fatalf("key not stored in tts/dashscope")
	}

	// ASR and Realtime should now offer shared:dashscope.
	var hasSharedASR, hasSharedRT bool
	for _, src := range published[domain.ModelKindASR] {
		if src.ID == "shared:dashscope" && src.From == "shared" {
			hasSharedASR = true
		}
	}
	for _, src := range published[domain.ModelKindRealtime] {
		if src.ID == "shared:dashscope" && src.From == "shared" {
			hasSharedRT = true
		}
	}
	if !hasSharedASR || !hasSharedRT {
		t.Fatalf("expected shared:dashscope in ASR (%v) and Realtime (%v)", hasSharedASR, hasSharedRT)
	}

	// Adopting shared:dashscope in ASR copies the key and switches ASRSource.
	if err := svc.Use(ctx, domain.ModelKindASR, "shared:dashscope"); err != nil {
		t.Fatalf("Use shared ASR: %v", err)
	}
	if settings.ASRSource != "orb:dashscope" || keys.items["asr/dashscope"] != "sk-dash-123" {
		t.Fatalf("shared ASR adoption failed: settings=%+v keys=%+v", settings, keys.items)
	}

	// Switch TTS model to qwen3-tts-flash-realtime.
	if err := svc.SetModel(ctx, domain.ModelKindTTS, "orb:dashscope", "qwen3-tts-flash-realtime"); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	if settings.TTSModel != "qwen3-tts-flash-realtime" {
		t.Fatalf("TTSModel = %q", settings.TTSModel)
	}
}
