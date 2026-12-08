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
