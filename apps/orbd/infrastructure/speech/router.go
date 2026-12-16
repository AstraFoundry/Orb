package speech

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"orb.local/core/application"
	"orb.local/core/domain"
)

// localSpeaker is the on-device fallback used when the selected engine cannot
// speak. *Speaker implements it.
type localSpeaker interface {
	Speak(ctx context.Context, text string, lang application.Language, voice string) (<-chan []float32, error)
	SpeakSystem(ctx context.Context, text string, lang application.Language) (<-chan []float32, error)
	Close()
}

// Target describes the currently active TTS route resolved from settings and
// configured sources.
type Target struct {
	DeepSeekOnly bool   // A paired DeepSeek session cannot use a local fallback.
	SourceID     string // e.g. "local:qwen3-tts-0.6b", "local:kokoro", "local:macos-say", "orb:dashscope"
	Provider     string // "local", "dashscope", "openai", "openai-compatible"
	Model        string // "qwen3-tts-0.6b", "qwen3-tts-flash", ...
	ModelFile    string // verified GGUF path when running local Qwen3-TTS
	BaseURL      string
	APIKey       string
}

// Router implements application.Speech by routing to the active local or cloud
// TTS engine, falling back gracefully to Kokoro / macOS say when an optional
// local GGUF is not yet downloaded or a cloud call fails.
type Router struct {
	Resolve func(ctx context.Context) Target
	Local   *QwenLocal
	Kokoro  localSpeaker
	Client  *http.Client
	Log     *slog.Logger

	mu     sync.Mutex
	closed bool
}

var _ application.Speech = (*Router)(nil)

// NewRouter creates a router backed by local Qwen3-TTS and Kokoro/say fallback.
func NewRouter(resolve func(ctx context.Context) Target, log *slog.Logger) *Router {
	return &Router{
		Resolve: resolve,
		Local:   &QwenLocal{},
		Kokoro:  New(),
		Log:     log,
	}
}

func (r *Router) Speak(ctx context.Context, text string, lang application.Language, voice string) (<-chan []float32, error) {
	var target Target
	if r.Resolve != nil {
		target = r.Resolve(ctx)
	}
	switch {
	case target.Provider == "deepseek" && (target.APIKey != "" || target.DeepSeekOnly):
		ch, err := DeepSeekTTS{
			BaseURL: target.BaseURL, APIKey: target.APIKey, Client: r.Client,
		}.Speak(ctx, text, lang, voice)
		if err == nil {
			return ch, nil
		}
		if target.DeepSeekOnly || !providerFailure(err) {
			return nil, err
		}
		if r.Log != nil {
			r.Log.Warn("DeepSeek TTS unavailable, falling back to local speech", "err", err)
		}
	case target.Provider == "dashscope" && target.APIKey != "":
		ch, err := DashScope{
			BaseURL: target.BaseURL, Model: target.Model, APIKey: target.APIKey, Client: r.Client,
		}.Speak(ctx, text, lang, voice)
		if err == nil {
			return ch, nil
		}
		if !providerFailure(err) {
			return nil, err
		}
		if r.Log != nil {
			r.Log.Warn("DashScope TTS unavailable, falling back to local speech", "err", err)
		}
	case (target.Provider == "openai" || target.Provider == "openai-compatible") && target.APIKey != "":
		ch, err := OpenAITTS{
			BaseURL: target.BaseURL, Model: target.Model, APIKey: target.APIKey, Client: r.Client,
		}.Speak(ctx, text, lang, voice)
		if err == nil {
			return ch, nil
		}
		if !providerFailure(err) {
			return nil, err
		}
		if r.Log != nil {
			r.Log.Warn("cloud TTS unavailable, falling back to local speech", "provider", target.Provider, "err", err)
		}
	case target.Provider == "local" && strings.HasPrefix(target.Model, "qwen3-tts") && target.ModelFile != "":
		if r.Local != nil {
			ch, err := r.Local.SpeakFile(ctx, target.ModelFile, text, lang, voice)
			if err == nil {
				return ch, nil
			}
			if !providerFailure(err) {
				return nil, err
			}
			if r.Log != nil {
				r.Log.Warn("Qwen3-TTS worker unavailable, falling back", "err", err)
			}
		}
	case target.SourceID == "local:macos-say":
		if r.Kokoro != nil {
			return r.Kokoro.SpeakSystem(ctx, text, lang)
		}
	}
	if r.Kokoro != nil {
		return r.Kokoro.Speak(ctx, text, lang, voice)
	}
	return New().Speak(ctx, text, lang, voice)
}

// providerFailure reports an engine error that may fall back to Kokoro.
// Cancellation is the caller stopping playback, not a broken provider.
func providerFailure(err error) bool {
	return err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded)
}

func (r *Router) Close() {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	r.mu.Unlock()
	if r.Local != nil {
		r.Local.Close()
	}
	if r.Kokoro != nil {
		r.Kokoro.Close()
	}
}

// MacOSVoices represents the built-in macOS system speech synthesizer.
func MacOSVoices() []domain.VoiceOption {
	return []domain.VoiceOption{
		{ID: "system-zh", Name: "Tingting (macOS)", Language: "zh-Hans"},
		{ID: "system-en", Name: "Samantha (macOS)", Language: "en"},
	}
}

// VoicesForProvider returns the available voices for a TTS provider or local source.
func VoicesForProvider(provider, sourceID string) []domain.VoiceOption {
	switch provider {
	case "deepseek":
		return DeepSeekVoices()
	case "dashscope":
		return DashScopeVoices()
	case "openai", "openai-compatible":
		return OpenAIVoices()
	default:
		switch {
		case strings.HasPrefix(sourceID, "local:qwen3-tts"):
			return QwenLocalVoices()
		case sourceID == "local:macos-say":
			return MacOSVoices()
		default:
			return Catalog()
		}
	}
}
