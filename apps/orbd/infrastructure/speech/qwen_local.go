package speech

import (
	"context"
	"errors"
	"strings"
	"sync"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/orbd/infrastructure/asr"
	"orb.local/orbd/infrastructure/ttsworker"
)

// QwenLocalVoices are the built-in CustomVoice presets of Qwen3-TTS 12Hz
// (0.6B and 1.7B) served by speech.cpp 0.8.11.
func QwenLocalVoices() []domain.VoiceOption {
	return []domain.VoiceOption{
		{ID: "vivian", Name: "Vivian", Language: "zh-Hans"},
		{ID: "serena", Name: "Serena", Language: "zh-Hans"},
		{ID: "ryan", Name: "Ryan", Language: "en"},
		{ID: "aiden", Name: "Aiden", Language: "en"},
		{ID: "uncle_fu", Name: "Uncle Fu", Language: "zh-Hans"},
		{ID: "dylan", Name: "Dylan", Language: "zh-Hans"},
		{ID: "eric", Name: "Eric", Language: "zh-Hans"},
	}
}

// QwenLocal runs Qwen3-TTS 0.6B or 1.7B locally through a resident speech.cpp
// 0.8.11 worker. Weights stay loaded until the model file changes or Close is
// called.
type QwenLocal struct {
	Locate func() string

	mu     sync.Mutex
	file   string
	engine *ttsworker.Engine
}

func (q *QwenLocal) SpeakFile(ctx context.Context, modelFile, text string, lang application.Language, voice string) (<-chan []float32, error) {
	if modelFile == "" {
		return nil, errors.New("Qwen3-TTS model is not installed.")
	}
	worker := q.workerPath()
	if worker == "" {
		return nil, errors.New("The speech synthesis worker is not installed.")
	}
	eng, err := q.ensure(ctx, worker, modelFile)
	if err != nil {
		return nil, err
	}
	lang = DetectLanguage(text, lang)
	langCode := "en"
	if lang == application.SimplifiedChinese {
		langCode = "zh"
	}
	v := canonicalQwenLocalVoice(voice, lang)
	return eng.Synthesize(ctx, text, langCode, v)
}

func (q *QwenLocal) ensure(ctx context.Context, worker, modelFile string) (*ttsworker.Engine, error) {
	q.mu.Lock()
	if q.engine != nil && q.file == modelFile {
		eng := q.engine
		q.mu.Unlock()
		return eng, nil
	}
	old := q.engine
	q.engine = nil
	q.file = ""
	q.mu.Unlock()
	if old != nil {
		old.Close()
	}
	eng, err := ttsworker.Start(ctx, worker, modelFile)
	if err != nil {
		return nil, err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.engine != nil {
		eng.Close()
		return q.engine, nil
	}
	q.engine = eng
	q.file = modelFile
	return eng, nil
}

func (q *QwenLocal) workerPath() string {
	if q.Locate != nil {
		return q.Locate()
	}
	return asr.Find()
}

func (q *QwenLocal) Close() {
	q.mu.Lock()
	eng := q.engine
	q.engine = nil
	q.file = ""
	q.mu.Unlock()
	if eng != nil {
		eng.Close()
	}
}

func canonicalQwenLocalVoice(voice string, lang application.Language) string {
	v := strings.ToLower(strings.TrimSpace(voice))
	for _, opt := range QwenLocalVoices() {
		if strings.EqualFold(opt.ID, v) {
			return opt.ID
		}
	}
	if lang == application.SimplifiedChinese {
		return "vivian"
	}
	return "ryan"
}
