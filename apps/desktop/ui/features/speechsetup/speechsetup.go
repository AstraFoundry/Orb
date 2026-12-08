// Package speechsetup connects and switches ASR, TTS, and Realtime sources
// using the same two-page flow as features/brain: a list of local models and
// connected/reusable cloud sources above, and a provider connection form below.
package speechsetup

import (
	"fmt"
	"strings"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// State holds UI state for one speech category tab (ASR, TTS, or Realtime).
type State struct {
	Provider string
	// Compact stacks secondary controls (voice and model pickers) onto a
	// second line inside a row so narrow surfaces such as onboarding never clip.
	Compact bool
	region  int // 0 = cn (Beijing), 1 = intl (Singapore) for DashScope
	key     string
	base    string
	models  map[string]*kit.SelectState
	voices  map[string]*kit.SelectState
	busy    bool
	problem string
}

func (st *State) reset(provider string) {
	*st = State{Provider: provider, Compact: st.Compact}
}

// Back leaves a provider's page; false when the list already shows.
func (st *State) Back() bool {
	if st.Provider == "" {
		return false
	}
	st.reset("")
	return true
}

// Providers returns the cloud providers connectable for kind, in display order.
func Providers(kind domain.ModelKind) []string {
	switch kind {
	case domain.ModelKindASR, domain.ModelKindTTS:
		return []string{"deepseek", "dashscope", "openai", "openai-compatible"}
	case domain.ModelKindRealtime:
		return []string{"dashscope", "openai", "gemini"}
	default:
		return nil
	}
}

// Render draws the list of sources or a provider's connection form.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store, kind domain.ModelKind, st *State) {
	cat := store.Copy()
	if st.Provider != "" {
		connectPage(c, t, store, cat, kind, st)
		return
	}
	sources := sourcesOf(store.State, kind)
	ui.Column(c).FillWidth().Gap(12).Children(func() {
		if len(sources) > 0 {
			kit.Rows(c, t, func() {
				for _, s := range sources {
					sourceRow(c.Key(s.ID), t, store, cat, kind, st, s)
				}
			})
		}
		providers := Providers(kind)
		if len(providers) > 0 {
			kit.SectionTitle(c, t, cat.Text(copy.ModelAddProvider)).PaddingStart(4)
			kit.Rows(c, t, func() {
				for _, p := range providers {
					p := p
					r := kit.Row(c.Key(p)).Cursor(ui.CursorPointer)
					r.Children(func() {
						ui.Box(c).Size(22, 22).Center().Children(func() { providerMark(c, t, p, 18) })
						ui.Text(c, providerName(cat, p)).FontSize(theme.Body).TextColor(t.Text).Grow(1)
						ui.Icon(c, icons.ChevronRight).Size(14, 14).TextColor(t.Faint)
					})
					if r.Hovered() {
						r.Background(t.FlatFace)
					}
					r.OnClick(func() { st.reset(p) })
				}
			})
		}
		if st.problem != "" {
			problemLine(c, t, st.problem)
		}
	})
}

func sourceRow(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, kind domain.ModelKind, st *State, s domain.SpeechSource) {
	showVoice := s.InUse && kind == domain.ModelKindTTS && len(s.Voices) > 0
	showModel := s.InUse && len(s.Models) > 1
	downloadable := s.Provider == "local" && (strings.HasPrefix(s.Model, "qwen3-asr") || strings.HasPrefix(s.Model, "qwen3-tts"))
	missingInUse := s.InUse && downloadable && (s.State == domain.SpeechModelMissing || s.State == domain.SpeechModelFailed)

	if st.Compact {
		ui.Column(c).FillWidth().MinHeight(56).Padding(10, 14).Gap(8).Justify(ui.Center).Children(func() {
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(22, 22).Center().Children(func() { sourceMark(c, t, s, 18) })
				sourceMeta(c, t, cat, s, true)
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					actionControl(c, t, store, cat, kind, st, s, true)
				})
			})
			if showVoice || showModel || missingInUse {
				ui.Row(c).FillWidth().PaddingStart(32).Gap(8).AlignItems(ui.Center).Children(func() {
					if showVoice {
						voiceControls(c, t, store, cat, st, s)
					}
					if showModel {
						modelSelect(c, t, store, cat, kind, st, s)
					}
					if missingInUse {
						ui.Spacer(c)
						inUseBadge(c, t, cat)
					}
				})
			}
		})
		return
	}

	kit.Row(c).Children(func() {
		ui.Box(c).Size(22, 22).Center().Children(func() { sourceMark(c, t, s, 18) })
		sourceMeta(c, t, cat, s, false)

		// Controls on the right: voice selector (for active TTS), model selector,
		// download button (for uninstalled local models), or Use / In use badge.
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if showVoice {
				voiceControls(c, t, store, cat, st, s)
			}
			if showModel {
				modelSelect(c, t, store, cat, kind, st, s)
			}
			actionControl(c, t, store, cat, kind, st, s, false)
		})
	})
}

func sourceMeta(c *ui.Context, t theme.Tokens, cat copy.Catalog, s domain.SpeechSource, compact bool) {
	pillOnSub := compact && s.Recommended && s.ID != "local:cascade"
	ui.Column(c).Grow(1).Gap(2).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, sourceTitle(cat, s)).FontSize(theme.Body).FontWeight(500).TextColor(t.Text).SingleLine().Ellipsis("…")
			if s.Recommended && !pillOnSub {
				recommendedPill(c, t, cat)
			}
		})
		sub := sourceSubtitle(cat, s, compact)
		if pillOnSub || sub != "" {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				if pillOnSub {
					recommendedPill(c, t, cat)
				}
				if sub != "" {
					ui.Text(c, sub).FontSize(theme.Caption).TextColor(t.Muted).SingleLine().Ellipsis("…")
				}
			})
		}
		if s.Problem != "" {
			ui.Text(c, s.Problem).FontSize(theme.Caption).TextColor(t.Warning).SingleLine().Ellipsis("…")
		}
	})
}

func recommendedPill(c *ui.Context, t theme.Tokens, cat copy.Catalog) {
	ui.Row(c).PaddingX(6).PaddingY(1).Radius(8).Background(t.FlatFace).Children(func() {
		ui.Text(c, cat.Text(copy.ModelRecommended)).FontSize(theme.Caption - 0.5).TextColor(t.Muted).SingleLine()
	})
}

func voiceControls(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, st *State, s domain.SpeechSource) {
	if st.voices == nil {
		st.voices = map[string]*kit.SelectState{}
	}
	sel := st.voices[s.ID]
	if sel == nil {
		sel = &kit.SelectState{}
		st.voices[s.ID] = sel
	}
	chosen := s.Voice
	if chosen == "" {
		chosen = s.Voices[0].ID
	}
	var opts []kit.Option
	found := false
	for _, v := range s.Voices {
		if strings.EqualFold(v.ID, chosen) {
			chosen = v.ID
			found = true
		}
		opts = append(opts, kit.Option{Value: v.ID, Label: v.Name, Mark: icons.Mark{SVG: icons.AudioLines}})
	}
	if !found && len(opts) > 0 {
		chosen = opts[0].Value
	}
	if kit.Select(c, t, sel, &chosen, opts).Label(cat.Text(copy.ModelVoiceField)).Changed() {
		v := chosen
		_ = store.Orb.UpdateSettings(func(x *application.Settings) { x.Voice = v })
		store.Orb.PreviewVoice(v)
	}
	kit.Ghost(c, t, icons.AudioLines, cat.Text(copy.VoicePlay)).OnClick(func() {
		store.Orb.PreviewVoice(chosen)
	})
}

func modelSelect(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, kind domain.ModelKind, st *State, s domain.SpeechSource) {
	if st.models == nil {
		st.models = map[string]*kit.SelectState{}
	}
	sel := st.models[s.ID]
	if sel == nil {
		sel = &kit.SelectState{}
		st.models[s.ID] = sel
	}
	chosen := s.Model
	var opts []kit.Option
	for _, m := range s.Models {
		mk, _ := icons.Model(m)
		opts = append(opts, kit.Option{Value: m, Label: m, Mark: mk})
	}
	if kit.Select(c, t, sel, &chosen, opts).Label(cat.Text(copy.BrainModelField)).Changed() {
		id, model := s.ID, chosen
		go func() {
			err := store.Orb.SelectSpeechModel(kind, id, model)
			store.Apply(func() {
				if err != nil {
					st.problem = err.Error()
				}
			})
		}()
	}
}

func actionControl(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, kind domain.ModelKind, st *State, s domain.SpeechSource, compact bool) {
	downloadable := s.Provider == "local" && (strings.HasPrefix(s.Model, "qwen3-asr") || strings.HasPrefix(s.Model, "qwen3-tts"))
	if downloadable {
		switch s.State {
		case domain.SpeechModelDownloading:
			ui.Text(c, cat.Format(copy.ModelDownloading, bytesText(s.Done), bytesText(s.Total))).FontSize(theme.Caption + 0.5).TextColor(t.Muted)
			return
		case domain.SpeechModelVerifying:
			ui.Text(c, cat.Text(copy.OnbHearVerifying)).FontSize(theme.Caption + 0.5).TextColor(t.Muted)
			return
		case domain.SpeechModelMissing, domain.SpeechModelFailed:
			label := cat.Format(copy.ModelDownload, bytesText(s.SizeBytes))
			if s.State == domain.SpeechModelFailed {
				label = cat.Text(copy.OnbHearRetry)
			}
			sunbeam.Button(c, label).Height(30).OnClick(func() {
				id := s.ID
				go func() {
					err := store.Orb.InstallModel(kind, id)
					store.Apply(func() {
						if err != nil {
							st.problem = err.Error()
						}
					})
				}()
			})
			if s.InUse && !compact {
				inUseBadge(c, t, cat)
			}
			return
		}
	}
	switch {
	case s.InUse:
		inUseBadge(c, t, cat)
	case st.busy:
		ui.Text(c, cat.Text(copy.BrainChecking)).FontSize(theme.Caption + 0.5).TextColor(t.Muted)
	default:
		sunbeam.Button(c, cat.Text(copy.BrainUse)).Height(30).OnClick(func() {
			st.busy, st.problem = true, ""
			id := s.ID
			go func() {
				err := store.Orb.UseSpeechSource(kind, id)
				store.Apply(func() {
					st.busy = false
					if err != nil {
						st.problem = err.Error()
					}
				})
			}()
		})
	}
}

func inUseBadge(c *ui.Context, t theme.Tokens, cat copy.Catalog) {
	ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, icons.Check).Size(13, 13).TextColor(t.Success)
		ui.Text(c, cat.Text(copy.BrainInUse)).FontSize(theme.Caption + 0.5).TextColor(t.Muted)
	})
}

func connectPage(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, kind domain.ModelKind, st *State) {
	p := st.Provider
	compatible := strings.HasSuffix(p, "-compatible")
	ui.Column(c).FillWidth().Gap(12).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			kit.Ghost(c, t, icons.ArrowLeft, cat.Text(copy.BrainBack)).OnClick(func() { st.Back() })
			providerMark(c, t, p, 20)
			ui.Text(c, providerName(cat, p)).FontSize(theme.Heading).FontWeight(600).TextColor(t.Text)
		})
		kit.Card(c, t).Padding(14).Gap(10).Children(func() {
			if p == "dashscope" {
				ui.Column(c).FillWidth().Gap(5).AlignItems(ui.Start).Children(func() {
					ui.Text(c, cat.Text(copy.ModelRegion)).FontSize(theme.Caption + 0.5).FontWeight(500).TextColor(t.Muted)
					kit.Segmented(c, &st.region, cat.Text(copy.ModelRegionCN), cat.Text(copy.ModelRegionIntl)).Label(cat.Text(copy.ModelRegion))
				})
			}
			if compatible {
				field(c, t, cat.Text(copy.BrainBaseURL), &st.base, "https://", false)
			}
			field(c, t, cat.Text(copy.BrainKey), &st.key, "", true)
		})
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			if st.problem != "" {
				problemLine(c, t, st.problem).Grow(1)
			} else {
				ui.Box(c).Grow(1)
			}
			label := cat.Text(copy.BrainConnect)
			if st.busy {
				label = cat.Text(copy.BrainChecking)
			}
			ready := strings.TrimSpace(st.key) != "" && (!compatible || strings.TrimSpace(st.base) != "")
			sunbeam.PrimaryButton(c, label).Disabled(st.busy || !ready).OnClick(func() {
				region := ""
				if p == "dashscope" {
					region = "cn"
					if st.region == 1 {
						region = "intl"
					}
				}
				req := application.SpeechConnect{
					Kind:     kind,
					Provider: p,
					BaseURL:  strings.TrimSpace(st.base),
					Region:   region,
					Key:      strings.TrimSpace(st.key),
				}
				st.busy, st.problem = true, ""
				go func() {
					err := store.Orb.ConnectSpeech(req)
					store.Apply(func() {
						st.busy = false
						if err != nil {
							st.problem = err.Error()
							return
						}
						st.reset("")
					})
				}()
			})
		})
	})
}

func sourcesOf(s application.State, kind domain.ModelKind) []domain.SpeechSource {
	switch kind {
	case domain.ModelKindASR:
		return s.ASRSources
	case domain.ModelKindTTS:
		return s.TTSSources
	case domain.ModelKindRealtime:
		return s.RealtimeSources
	default:
		return nil
	}
}

func sourceTitle(cat copy.Catalog, s domain.SpeechSource) string {
	if s.Provider == "local" {
		switch s.ID {
		case "local:qwen3-asr-1.7b":
			return "Qwen3-ASR 1.7B"
		case "local:qwen3-asr-0.6b":
			return "Qwen3-ASR 0.6B"
		case "local:qwen3-tts-0.6b":
			return "Qwen3-TTS 0.6B"
		case "local:qwen3-tts-1.7b":
			return "Qwen3-TTS 1.7B"
		case "local:kokoro":
			return cat.Text(copy.ModelKokoro)
		case "local:macos-say":
			return cat.Text(copy.ModelMacOSSay)
		case "local:cascade":
			return cat.Text(copy.ModelCascadeTitle)
		}
		return s.Model
	}
	return providerName(cat, s.Provider)
}

func sourceSubtitle(cat copy.Catalog, s domain.SpeechSource, compact bool) string {
	if s.ID == "local:cascade" {
		return cat.Text(copy.ModelCascadeSub)
	}
	var parts []string
	switch s.From {
	case "arion":
		parts = append(parts, cat.Text(copy.BrainFromArion))
	case "shared":
		parts = append(parts, cat.Text(copy.ModelFromShared))
	case "local", "orb":
		if s.Provider == "local" {
			parts = append(parts, cat.Text(copy.ModelLocalReady))
		}
	}
	// Avoid repeating the download size when the compact Download button already displays it.
	showSize := s.Provider == "local" && s.SizeBytes > 0 && !(compact && (s.State == domain.SpeechModelMissing || s.State == domain.SpeechModelFailed))
	if showSize {
		parts = append(parts, bytesText(s.SizeBytes))
	}
	if s.Provider != "local" {
		if s.Model != "" {
			parts = append(parts, s.Model)
		}
		if s.Region == "cn" {
			parts = append(parts, cat.Text(copy.ModelRegionCN))
		} else if s.Region == "intl" {
			parts = append(parts, cat.Text(copy.ModelRegionIntl))
		}
	}
	return strings.Join(parts, " · ")
}

func providerName(cat copy.Catalog, provider string) string {
	switch provider {
	case "deepseek":
		return cat.Text(copy.BrainDeepSeek)
	case "dashscope":
		return cat.Text(copy.BrainDashScope)
	case "openai":
		return cat.Text(copy.BrainOpenAI)
	case "gemini":
		return cat.Text(copy.BrainGoogle)
	case "openai-compatible":
		return cat.Text(copy.BrainCompatible)
	default:
		return provider
	}
}

func sourceMark(c *ui.Context, t theme.Tokens, s domain.SpeechSource, size float32) {
	if s.Provider == "local" {
		if strings.HasPrefix(s.Model, "qwen3-") {
			if m, ok := icons.For("qwen-model"); ok {
				m.Element(c, size, t.Text)
				return
			}
		}
		ui.Icon(c, icons.CPU).Size(size*0.85, size*0.85).TextColor(t.Muted)
		return
	}
	providerMark(c, t, s.Provider, size)
}

func providerMark(c *ui.Context, t theme.Tokens, provider string, size float32) {
	id := map[string]string{"deepseek": "deepseek", "dashscope": "qwen-model", "openai": "openai", "gemini": "gemini-model"}[provider]
	if m, ok := icons.For(id); ok && id != "" {
		m.Element(c, size, t.Text)
		return
	}
	ui.Icon(c, icons.Globe).Size(size*0.8, size*0.8).TextColor(t.Muted)
}

func field(c *ui.Context, t theme.Tokens, label string, value *string, hint string, secret bool) {
	ui.Column(c).FillWidth().Gap(5).Children(func() {
		ui.Text(c, label).FontSize(theme.Caption + 0.5).FontWeight(500).TextColor(t.Muted)
		in := ui.TextInput(c, value).Placeholder(hint).FillWidth().Height(34).FontSize(theme.Body).PlaceholderColor(t.Faint)
		sunbeam.Field(c, in)
		if secret {
			in.Password()
		}
	})
}

func problemLine(c *ui.Context, t theme.Tokens, text string) ui.Element {
	return ui.Row(c.Key("problem")).Gap(6).AlignItems(ui.Start).Children(func() {
		ui.Icon(c, icons.TriangleAlert).Size(14, 14).TextColor(t.Warning).Margin(2, 0, 0, 0)
		ui.Text(c, text).FontSize(theme.Caption + 0.5).TextColor(t.Text).LineHeight(1.4).Grow(1)
	})
}

func bytesText(n int64) string {
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.2f GB", float64(n)/1e9)
	case n >= 1_000_000:
		return fmt.Sprintf("%.0f MB", float64(n)/1e6)
	case n > 0:
		return fmt.Sprintf("%d KB", n/1000)
	default:
		return ""
	}
}
