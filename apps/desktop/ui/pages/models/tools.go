package models

import (
	"encoding/json"
	"fmt"

	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
)

// Tools is what the Models page tells Orb (ADR 013): the active tab and
// non-secret summaries of configured LLM, ASR, TTS, and Realtime sources.
func Tools(store *runtime.Store, st *State) runtime.PageDecl {
	s := store.State
	tabs := []string{"llm", "asr", "tts", "realtime"}
	tab := "llm"
	if st.Tab >= 0 && st.Tab < len(tabs) {
		tab = tabs[st.Tab]
	}
	summarize := func(list []domain.SpeechSource) []map[string]any {
		out := make([]map[string]any, 0, len(list))
		for _, src := range list {
			out = append(out, map[string]any{
				"id": src.ID, "provider": src.Provider, "model": src.Model,
				"in_use": src.InUse, "state": src.State,
			})
		}
		return out
	}
	return runtime.PageDecl{
		Title: store.Copy().Text(copy.NavModels),
		Context: map[string]any{
			"tab":      tab,
			"brain":    s.Settings.BrainModel,
			"asr":      summarize(s.ASRSources),
			"tts":      summarize(s.TTSSources),
			"realtime": summarize(s.RealtimeSources),
		},
		Actions: []runtime.PageAction{
			{
				Tool: domain.PageTool{
					Name:        "switch_tab",
					Risk:        domain.PageRead,
					Description: "Show the LLM, ASR, TTS, or Realtime tab on the Models page.",
					Parameters:  runtime.Schema([]string{"tab"}, map[string]any{"tab": runtime.Str("The tab.", "llm", "asr", "tts", "realtime")}),
				},
				Run: func(raw json.RawMessage) (string, error) {
					var a struct{ Tab string }
					if err := runtime.Args(raw, &a); err != nil {
						return "", err
					}
					switch a.Tab {
					case "llm":
						st.Tab = TabLLM
					case "asr":
						st.Tab = TabASR
					case "tts":
						st.Tab = TabTTS
					case "realtime":
						st.Tab = TabRealtime
					default:
						return "", fmt.Errorf("no tab %q", a.Tab)
					}
					return "Showing " + a.Tab + ".", nil
				},
			},
		},
	}
}
