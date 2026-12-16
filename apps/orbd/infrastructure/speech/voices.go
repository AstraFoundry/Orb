package speech

import (
	"context"
	"log/slog"
	"os/exec"
	"strings"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/orbd/infrastructure/models"
)

const (
	previewZH = "你好，我是 Orb。有什么我可以帮你的？"
	previewEN = "Hi, I'm Orb. What can I do for you?"
)

// Catalog is the Kokoro voices Orb offers. zf_001 is 小北, the Chinese
// voice in the multi-lang pack. The English ids are the pack's own labels.
func Catalog() []domain.VoiceOption {
	return []domain.VoiceOption{
		{ID: "zf_001", Name: "小北", Language: "zh-Hans"},
		{ID: "af_maple", Name: "af_maple", Language: "en"},
		{ID: "af_sol", Name: "af_sol", Language: "en"},
		{ID: "bf_vale", Name: "bf_vale", Language: "en"},
	}
}

// VoiceDependency is the speech-synthesis health line. Detail is a name
// ("Kokoro · 小北", "Kokoro · af_maple", "macOS say") or empty when nothing
// can speak.
func VoiceDependency(voice string, lang application.Language, kokoro, say bool) application.Dependency {
	if kokoro {
		return application.Dependency{State: application.Ready, Detail: "Kokoro · " + voiceLabel(voice, lang), Progress: -1}
	}
	if say {
		return application.Dependency{State: application.Ready, Detail: "macOS say", Progress: -1}
	}
	return application.Dependency{State: application.NotReady, Progress: -1}
}

// InstalledVoice reports the synthesis the machine can actually run.
func InstalledVoice(voice string, lang application.Language) application.Dependency {
	_, kokoroErr := models.Kokoro()
	_, sayErr := exec.LookPath("say")
	return VoiceDependency(voice, lang, kokoroErr == nil, sayErr == nil)
}

func voiceLabel(voice string, lang application.Language) string {
	id := canonicalVoice(voice, lang)
	for _, opt := range Catalog() {
		if opt.ID == id {
			if opt.ID == "zf_001" {
				return opt.Name
			}
			return opt.ID
		}
	}
	if id == "" {
		return "af_maple"
	}
	return id
}

func canonicalVoice(voice string, lang application.Language) string {
	switch strings.ToLower(strings.TrimSpace(voice)) {
	case "zf_001":
		return "zf_001"
	case "af_maple", "af_sol", "bf_vale":
		return strings.ToLower(strings.TrimSpace(voice))
	case "", "af_sarah", "default":
		if lang == application.SimplifiedChinese {
			return "zf_001"
		}
		return "af_maple"
	default:
		return strings.ToLower(strings.TrimSpace(voice))
	}
}

func findVoice(id string) (domain.VoiceOption, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return domain.VoiceOption{}, false
	}
	for _, list := range [][]domain.VoiceOption{
		QwenLocalVoices(),
		DeepSeekVoices(),
		DashScopeVoices(),
		OpenAIVoices(),
		Catalog(),
		MacOSVoices(),
	} {
		for _, opt := range list {
			if strings.EqualFold(opt.ID, id) {
				return opt, true
			}
		}
	}
	return domain.VoiceOption{}, false
}

// Preview speaks a short sample through the host playback path. It does not
// change the selected voice.
type Preview struct {
	Speaker application.Speech
	Audio   interface{ Play([]float32) }
	Log     *slog.Logger
	// Sync runs the sample on the caller. Tests set it.
	Sync bool
}

var _ application.Voices = (*Preview)(nil)

func (p *Preview) Preview(voice string) {
	if p == nil || p.Speaker == nil || p.Audio == nil {
		return
	}
	opt, ok := findVoice(voice)
	if !ok {
		return
	}
	run := func() { p.speak(opt) }
	if p.Sync {
		run()
		return
	}
	go run()
}

func (p *Preview) speak(opt domain.VoiceOption) {
	text := previewEN
	lang := application.English
	if opt.Language == string(application.SimplifiedChinese) {
		text = previewZH
		lang = application.SimplifiedChinese
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	stream := application.WithSpeechStatus(ctx)
	ch, err := p.Speaker.Speak(stream, text, lang, opt.ID)
	if err != nil {
		if p.Log != nil {
			p.Log.Warn("voice preview", "err", err.Error())
		}
		return
	}
	for chunk := range ch {
		if len(chunk) == 0 {
			continue
		}
		buf := make([]float32, len(chunk))
		copy(buf, chunk)
		p.Audio.Play(buf)
	}
	if err := application.SpeechError(stream); err != nil && ctx.Err() == nil && p.Log != nil {
		p.Log.Warn("voice preview", "err", err.Error())
	}
	type sealer interface {
		SealPlayback() func(context.Context) error
	}
	if seal, ok := p.Audio.(sealer); ok {
		_ = seal.SealPlayback()(ctx)
	}
}
