// Package models is Orb's top-level Models section, organized into four
// secondary tabs: LLM, ASR, TTS, and Realtime (ADR 016).
package models

import (
	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/features/brain"
	"orb.local/desktop/ui/features/speechsetup"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// Tabs of the Models page.
const (
	TabLLM = iota
	TabASR
	TabTTS
	TabRealtime
)

// State is the page's own state.
type State struct {
	Tab      int
	llm      brain.State
	asr      speechsetup.State
	tts      speechsetup.State
	realtime speechsetup.State
}

// Render draws the Models page.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store, st *State) {
	cat := store.Copy()
	kit.Page(c, t, cat.Text(copy.NavModels), "", func() {
		kit.Segmented(c, &st.Tab,
			cat.Text(copy.ModelsTabLLM),
			cat.Text(copy.ModelsTabASR),
			cat.Text(copy.ModelsTabTTS),
			cat.Text(copy.ModelsTabRealtime),
		)
	}, func() {
		ui.Column(c.Key(st.Tab)).FillWidth().Gap(theme.GapGroup).Children(func() {
			switch st.Tab {
			case TabASR:
				speechsetup.Render(c, t, store, domain.ModelKindASR, &st.asr)
			case TabTTS:
				speechsetup.Render(c, t, store, domain.ModelKindTTS, &st.tts)
			case TabRealtime:
				speechsetup.Render(c, t, store, domain.ModelKindRealtime, &st.realtime)
			default:
				brain.Render(c, t, store, &st.llm)
			}
		})
	})
}
