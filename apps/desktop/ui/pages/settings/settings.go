// Package settings is Orb's settings page: language, how freely it speaks
// up, how agent permissions are handled, what it thinks with, its hands,
// and the state of what it needs to hear, think and speak.
package settings

import (
	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/entities/agent"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// State is the page's own state.
type State struct {
	workspace string
	editing   bool
	brainSel  sunbeam.SelectState
	libSel    sunbeam.SelectState
}

// Render draws the page.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store, st *State) {
	cat := store.Copy()
	s := store.State.Settings
	set := func(f func(*application.Settings)) { _ = store.Orb.UpdateSettings(f) }

	kit.Page(c, t, cat.Text(copy.SettingsTitle), "", nil, func() {
		kit.Rows(c, t, func() {
			kit.Row(c).Children(func() {
				label(c, t, cat.Text(copy.SettingsLanguage))
				i := 0
				if s.Language == application.SimplifiedChinese {
					i = 1
				}
				if kit.Segmented(c, &i, cat.Text(copy.LangEnglish), cat.Text(copy.LangChinese)).Label(cat.Text(copy.SettingsLanguage)).Changed() {
					set(func(x *application.Settings) {
						x.Language = []application.Language{application.English, application.SimplifiedChinese}[i]
					})
				}
			})
			ui.Column(c).FillWidth().Padding(12, 16).Gap(10).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
					label(c, t, cat.Text(copy.SettingsProactivity))
					levels := []application.Proactivity{application.Quiet, application.Balanced, application.Eager}
					i := index(levels, s.Proactivity, 1)
					if kit.Segmented(c, &i, cat.Text(copy.ProactivityQuiet), cat.Text(copy.ProactivityBalanced), cat.Text(copy.ProactivityEager)).Label(cat.Text(copy.SettingsProactivity)).Changed() {
						set(func(x *application.Settings) { x.Proactivity = levels[i] })
					}
				})
				desc := []copy.Key{copy.ProactivityQuietD, copy.ProactivityBalD, copy.ProactivityEagerD}[index([]application.Proactivity{application.Quiet, application.Balanced, application.Eager}, s.Proactivity, 1)]
				ui.Text(c.Key(desc), cat.Text(desc)).FontSize(theme.Body).TextColor(t.Muted).LineHeight(1.45).Transition(ui.ElementTransition{Enter: &ui.Motion{Opacity: 0}, Exit: &ui.Motion{Opacity: 0, Collapse: true}})
			})
			kit.Row(c).Children(func() {
				label(c, t, cat.Text(copy.SettingsApproval))
				policies := []application.ApprovalPolicy{application.AskAlways, application.AllowReads}
				i := index(policies, s.Approval, 1)
				if kit.Segmented(c, &i, cat.Text(copy.ApprovalAsk), cat.Text(copy.ApprovalReads)).Label(cat.Text(copy.SettingsApproval)).Changed() {
					set(func(x *application.Settings) { x.Approval = policies[i] })
				}
			})
			kit.Row(c).Children(func() {
				label(c, t, cat.Text(copy.SettingsWorkspace))
				if !st.editing {
					st.workspace = s.Workspace
				}
				in := ui.TextInput(c, &st.workspace).Width(280).Font(theme.MonoFont).FontSize(theme.Body)
				st.editing = in.Focused()
				in.OnSubmit(func() { v := st.workspace; set(func(x *application.Settings) { x.Workspace = v }) })
				sunbeam.Field(c, in)
			})
			kit.Row(c).Children(func() {
				label(c, t, cat.Text(copy.SettingsRealtime))
				engines := []string{"cascade", "openai", "dashscope", "gemini"}
				i := index(engines, s.Realtime, 0)
				if kit.Segmented(c, &i, cat.Text(copy.RealtimeCascade), cat.Text(copy.RealtimeOpenAI), cat.Text(copy.RealtimeQwen), cat.Text(copy.RealtimeGemini)).Label(cat.Text(copy.SettingsRealtime)).Changed() {
					set(func(x *application.Settings) { x.Realtime = engines[i] })
				}
			})
			if profiles := store.State.BrainProfiles; len(profiles) > 0 {
				kit.Row(c).Children(func() {
					label(c, t, cat.Text(copy.SettingsBrain))
					chosen := s.BrainProfile
					if chosen == "" {
						chosen = profiles[0]
					}
					if sunbeam.Select(c, &st.brainSel, &chosen, profiles).Width(240).Changed() {
						set(func(x *application.Settings) { x.BrainProfile = chosen })
					}
				})
			}
			ui.Column(c).FillWidth().Padding(12, 16).Gap(10).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
					label(c, t, cat.Text(copy.SettingsVisual))
					modes := []string{"off", "on-demand", "live"}
					i := index(modes, s.Visual, 1)
					if kit.Segmented(c, &i, cat.Text(copy.VisualOff), cat.Text(copy.VisualOnDemand), cat.Text(copy.VisualLive)).Label(cat.Text(copy.SettingsVisual)).Changed() {
						set(func(x *application.Settings) { x.Visual = modes[i] })
					}
				})
				switch s.Visual {
				case "live":
					ui.Text(c.Key("vl"), cat.Text(copy.VisualLiveD)).FontSize(theme.Body).TextColor(t.Muted)
				case "off":
				default:
					ui.Text(c.Key("vd"), cat.Text(copy.VisualOnDemandD)).FontSize(theme.Body).TextColor(t.Muted)
				}
			})
			if libs := store.State.Libraries; len(libs) > 1 {
				kit.Row(c).Children(func() {
					label(c, t, cat.Text(copy.SettingsLibrary))
					chosen := s.MemoryLibrary
					if chosen == "" {
						chosen = libs[0]
					}
					if sunbeam.Select(c, &st.libSel, &chosen, libs).Width(240).Changed() {
						set(func(x *application.Settings) { x.MemoryLibrary = chosen })
					}
				})
			}
		})

		kit.Group(c, t, cat.Text(copy.SettingsAgents), func() {
			kit.Rows(c, t, func() {
				for _, a := range store.State.Agents {
					hand(c.Key(a.ID), t, store, cat, a)
				}
			})
			ui.Row(c).PaddingX(4).Children(func() {
				ui.ButtonBase(c).Gap(6).AlignItems(ui.Center).Cursor(ui.CursorPointer).OnClick(store.Orb.ProbeAgents).Children(func() {
					ui.Icon(c, icons.RefreshCw).Size(13, 13).TextColor(t.Muted)
					ui.Text(c, cat.Text(copy.AgentRescan)).FontSize(theme.Body).TextColor(t.Muted)
				})
			})
		})

		h := store.State.Health
		kit.Group(c, t, cat.Text(copy.SettingsHealth), func() {
			kit.Rows(c, t, func() {
				dep(c, t, cat, icons.Mic, cat.Text(copy.HealthMic), h.Microphone)
				dep(c, t, cat, icons.AudioLines, cat.Text(copy.HealthHearing), h.Hearing)
				dep(c, t, cat, icons.Brain, cat.Text(copy.HealthBrain), h.Brain)
				dep(c, t, cat, icons.Sparkles, cat.Text(copy.HealthVoice), h.Voice)
			})
		})
	})
}

func label(c *ui.Context, t theme.Tokens, text string) {
	ui.Text(c, text).FontSize(theme.Body + 1).TextColor(t.Text).Grow(1)
}

func index[T comparable](list []T, v T, fallback int) int {
	for i, x := range list {
		if x == v {
			return i
		}
	}
	return fallback
}

func hand(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, a domain.Agent) {
	kit.Row(c).Children(func() {
		agent.Tile(c, t, a.ID, 28)
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, a.Name).FontSize(theme.Body + 1).TextColor(t.Text)
			key, color := agent.Availability(t, a.Availability)
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				kit.Dot(c, color, 6)
				detail := cat.Text(key)
				if a.Problem != "" {
					detail = a.Problem
				} else if a.Version != "" && a.Availability == domain.AgentReady {
					detail += " · " + a.Version
				}
				ui.Text(c, detail).FontSize(theme.Caption + 0.5).TextColor(t.Muted)
			})
		})
		if a.Availability == domain.AgentReady {
			on := a.Enabled
			if sunbeam.Switch(c, &on).Label(a.Name).Changed() {
				_ = store.Orb.EnableAgent(a.ID, on)
			}
		}
	})
}

func dep(c *ui.Context, t theme.Tokens, cat copy.Catalog, icon *ui.SVG, name string, d application.Dependency) {
	kit.Row(c).Children(func() {
		ui.Icon(c, icon).Size(16, 16).TextColor(t.Muted)
		ui.Text(c, name).FontSize(theme.Body + 1).TextColor(t.Text).Grow(1)
		if d.Detail != "" {
			ui.Text(c, d.Detail).FontSize(theme.Body).TextColor(t.Muted).SingleLine()
		}
		var key copy.Key
		var color ui.Color
		switch d.State {
		case application.Ready:
			key, color = copy.HealthReady, t.Success
		case application.Preparing:
			key, color = copy.HealthPreparing, t.Faint
		case application.Unavailable:
			key, color = copy.HealthUnavailable, t.Danger
		default:
			key, color = copy.HealthNotReady, t.Warning
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			kit.Dot(c, color, 7)
			ui.Text(c, cat.Text(key)).FontSize(theme.Body).TextColor(t.Text)
		})
	})
}
