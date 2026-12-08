package application

import (
	"fmt"

	"orb.local/core/domain"
)

// SetPage records what the user has open in the window (ADR 013). The voice
// agent reads it from State; the page's tools run in the window.
func (a *App) SetPage(page domain.Page) {
	a.hub.update(func(st *State) { st.Page = page })
}

// InstallSpeechModel starts installing the speech model through the
// SpeechModels port, when the host wired one.
func (a *App) InstallSpeechModel() {
	if a.deps.SpeechModels != nil {
		a.deps.SpeechModels.Install()
	}
}

// ConnectBrain connects a language model through the Brains port.
func (a *App) ConnectBrain(req BrainConnect) error {
	if a.deps.Brains == nil {
		return fmt.Errorf("%s", Phrase(a.Snapshot().Settings.Language, "Language models cannot be set up here.", "这里还不能设置语言模型。"))
	}
	return a.deps.Brains.Connect(a.ctx(), req)
}

// UseBrainSource thinks with a listed source through the Brains port.
func (a *App) UseBrainSource(id string) error {
	if a.deps.Brains == nil {
		return fmt.Errorf("%s", Phrase(a.Snapshot().Settings.Language, "Language models cannot be set up here.", "这里还不能设置语言模型。"))
	}
	return a.deps.Brains.Use(a.ctx(), id)
}

// SetBrainModel switches a source's model through the Brains port.
func (a *App) SetBrainModel(sourceID, model string) error {
	if a.deps.Brains == nil {
		return fmt.Errorf("Language models cannot be set up here.")
	}
	return a.deps.Brains.SetModel(a.ctx(), sourceID, model)
}

// PreviewVoice speaks a sample through the Voices port.
func (a *App) PreviewVoice(voice string) {
	if a.deps.Voices != nil {
		a.deps.Voices.Preview(voice)
	}
}

// SetBrainSources and SetVoices publish what the host found.
func (a *App) SetBrainSources(s []domain.BrainSource) {
	a.hub.update(func(st *State) { st.BrainSources = s })
}

func (a *App) SetVoices(v []domain.VoiceOption) {
	a.hub.update(func(st *State) { st.Voices = v })
}

// SetSpeechModel publishes where the speech model's install stands; the
// host's installer calls it as it goes.
func (a *App) SetSpeechModel(m domain.SpeechModel) {
	a.hub.update(func(st *State) { st.SpeechModel = m })
}

// ConnectSpeech connects a cloud ASR, TTS, or Realtime provider through the
// SpeechSources port.
func (a *App) ConnectSpeech(req SpeechConnect) error {
	if a.deps.SpeechSources == nil {
		return fmt.Errorf("%s", Phrase(a.Snapshot().Settings.Language, "Speech models cannot be set up here.", "这里还不能设置语音模型。"))
	}
	return a.deps.SpeechSources.Connect(a.ctx(), req)
}

// UseSpeechSource switches the active ASR, TTS, or Realtime source.
func (a *App) UseSpeechSource(kind domain.ModelKind, id string) error {
	if a.deps.SpeechSources == nil {
		return fmt.Errorf("%s", Phrase(a.Snapshot().Settings.Language, "Speech models cannot be set up here.", "这里还不能设置语音模型。"))
	}
	return a.deps.SpeechSources.Use(a.ctx(), kind, id)
}

// SelectSpeechModel switches a connected ASR, TTS, or Realtime source's model.
func (a *App) SelectSpeechModel(kind domain.ModelKind, sourceID, model string) error {
	if a.deps.SpeechSources == nil {
		return fmt.Errorf("%s", Phrase(a.Snapshot().Settings.Language, "Speech models cannot be set up here.", "这里还不能设置语音模型。"))
	}
	return a.deps.SpeechSources.SetModel(a.ctx(), kind, sourceID, model)
}

// InstallModel installs an on-device ASR or TTS model in the background.
func (a *App) InstallModel(kind domain.ModelKind, id string) error {
	if a.deps.SpeechSources == nil {
		return fmt.Errorf("%s", Phrase(a.Snapshot().Settings.Language, "Speech models cannot be set up here.", "这里还不能设置语音模型。"))
	}
	return a.deps.SpeechSources.Install(kind, id)
}

// SetSpeechSources publishes the ASR, TTS, or Realtime sources in State.
func (a *App) SetSpeechSources(kind domain.ModelKind, sources []domain.SpeechSource) {
	a.hub.update(func(st *State) {
		switch kind {
		case domain.ModelKindASR:
			st.ASRSources = sources
		case domain.ModelKindTTS:
			st.TTSSources = sources
		case domain.ModelKindRealtime:
			st.RealtimeSources = sources
		}
	})
}
