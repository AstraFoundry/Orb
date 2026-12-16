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

func TestDeepSeekSpeechUsesBothDirectionsWithoutSavingPreferences(t *testing.T) {
	st := application.Settings{ASRSource: SourceLocalASR06B, TTSSource: SourceLocalTTS17B, Realtime: "gemini", Voice: "vivian", Language: application.English}
	keys := &memKeys{items: map[string]string{"brain/deepseek": "selection-test"}}
	svc := &Service{DeepSeekOnly: true, Keys: keys, Settings: func() application.Settings { return st }}
	got := svc.VoiceSettings(st)
	if got.Realtime != "cascade" || got.Voice != "tide" || got.TTSModel != "deepseek-tts" || got.ASRModel != "deepseek-asr" {
		t.Fatal(got)
	}
	ear, ok := svc.ResolveCloudASR(t.Context())
	voice := svc.ResolveTTS(t.Context())
	if !ok || ear.Provider != "deepseek" || voice.Provider != "deepseek" || !voice.DeepSeekOnly || voice.APIKey != "selection-test" || ear.APIKey != voice.APIKey {
		t.Fatal("failed to resolve paired speech")
	}
	if len(keys.items) != 1 || st.Realtime != "gemini" {
		t.Fatal("wrote a persistent change")
	}
	keys.items = nil
	ear, ok = svc.ResolveCloudASR(t.Context())
	if !ok || ear.Provider != "deepseek" || ear.APIKey != "" || svc.CheckTTS(t.Context(), st).State != application.NotReady {
		t.Fatal("missing key should leave DeepSeek selected but unavailable")
	}
	svc.DeepSeekOnly = false
	if restored := svc.settings(); restored.ASRSource != st.ASRSource || restored.TTSSource != st.TTSSource || restored.Realtime != st.Realtime || restored.Voice != st.Voice {
		t.Fatal("stored selection did not survive")
	}
}

func TestPairSelectionActivatesCascadeInEitherOrder(t *testing.T) {
	for _, order := range [][]domain.ModelKind{{domain.ModelKindASR, domain.ModelKindTTS}, {domain.ModelKindTTS, domain.ModelKindASR}} {
		st := application.Settings{Realtime: "gemini", RealtimeModel: "original"}
		svc := Service{Apply: func(update func(*application.Settings)) error { update(&st); return nil }}
		selectSource := func(kind domain.ModelKind, provider string) {
			t.Helper()
			if err := svc.activate(t.Context(), kind, "orb:"+provider, provider, "test"); err != nil {
				t.Fatal(err)
			}
		}
		selectSource(order[0], "deepseek")
		if st.Realtime != "gemini" {
			t.Fatal("one adapter changed the realtime engine")
		}
		selectSource(order[1], "deepseek")
		if st.Realtime != "cascade" || st.RealtimeModel != "" {
			t.Fatal("native service bypassed paired speech")
		}
		selectSource(domain.ModelKindRealtime, "gemini")
		if svc.VoiceSettings(st).Realtime != "gemini" {
			t.Fatal("ignored explicit later choice")
		}
	}
}
