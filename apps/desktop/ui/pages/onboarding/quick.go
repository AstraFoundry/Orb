package onboarding

import (
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/runtime"
)

type voicePlan struct{ hear, read domain.SpeechSource }

// Use the speech registry's Arion/shared-key offers and local installation
// checks. Never infer speech access from a chat credential alone.
func (p *Page) quickVoice(store *runtime.Store) (voicePlan, bool) {
	s := store.State
	if p.typing || !micReady(store) || p.brain.Provider != "" || s.Health.Brain.State != application.Ready {
		return voicePlan{}, false
	}
	var provider string
	for _, b := range s.BrainSources {
		if b.InUse {
			provider = b.Provider
		}
	}
	if provider == "" {
		return voicePlan{}, false
	}
	for _, src := range s.RealtimeSources {
		if src.InUse && src.Provider != "local" {
			return voicePlan{}, false
		}
	}
	pick := func(list []domain.SpeechSource, allowCloud bool) domain.SpeechSource {
		var choice domain.SpeechSource
		for _, src := range list {
			if src.State != domain.SpeechModelReady || src.ID == "" {
				continue
			}
			if src.Provider != "local" && (!allowCloud || src.Provider != provider || src.BaseURL != "") {
				if src.InUse {
					return domain.SpeechSource{}
				}
				continue
			}
			if src.InUse {
				return src
			}
			if choice.ID == "" || choice.Provider != "local" && src.Provider == "local" {
				choice = src
			}
		}
		return choice
	}
	plan := voicePlan{pick(s.ASRSources, true), pick(s.TTSSources, false)}
	return plan, plan.hear.ID != "" && plan.read.ID != ""
}

// The daemon promotes a shared key to the capability's own profile on use.
func selected(list []domain.SpeechSource, requested domain.SpeechSource) bool {
	for _, src := range list {
		if src.InUse && src.State == domain.SpeechModelReady && src.Provider == requested.Provider && (src.ID == requested.ID || requested.ID == "shared:"+src.Provider && src.ID == "orb:"+src.Provider) {
			return true
		}
	}
	return false
}

func (p *Page) startVoice(store *runtime.Store, plan voicePlan) {
	if p.starting {
		return
	}
	p.starting = true
	go func() {
		// Configure local playback first. If it fails, leave cloud access untouched.
		var err error
		for _, src := range []domain.SpeechSource{plan.read, plan.hear} {
			if !src.InUse {
				if err = store.Orb.UseSpeechSource(src.Kind, src.ID); err != nil {
					break
				}
			}
		}
		store.Apply(func() {
			p.starting = false
			store.Refresh()
			h := store.State.Health
			confirmed := selected(store.State.ASRSources, plan.hear) && selected(store.State.TTSSources, plan.read)
			if err != nil || !confirmed || !micReady(store) || h.Hearing.State != application.Ready || h.Voice.State != application.Ready || h.Brain.State != application.Ready {
				p.setupFailed = true
				p.move(1)
				return
			}
			p.finish(store)
		})
	}()
}
