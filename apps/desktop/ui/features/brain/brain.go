// Package brain connects the language model Orb thinks with, in two pages
// as Arion's cloud setup: the list (the model in use, others Orb can use,
// including ones already set up in Arion, then the providers to connect)
// and a provider's page with its API key. Opening a page never changes the
// model in use; connecting or Use does. The key is typed into a password
// field and sent to Orb, which keeps it in the Keychain; the page forgets it
// once connected or left, and keeps it after a failed check so the user can
// fix the model or endpoint without pasting it again.
package brain

import (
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

// Providers Orb can connect, in list order.
var Providers = []string{"deepseek", "dashscope", "openai", "anthropic", "google", "openrouter", "openai-compatible", "anthropic-compatible"}

// State is the pages' own state, kept by the page that shows them.
type State struct {
	// Provider is the provider's page shown; empty for the list.
	Provider string
	region   int // 0 = cn (Beijing), 1 = intl (Singapore) for DashScope
	authMode int // 0 = API key, 1 = ChatGPT OAuth subscription for OpenAI
	key      string
	base     string
	models   map[string]*kit.SelectState
	busy     bool
	problem  string
}

// Back leaves a provider's page; false when the list already shows.
func (st *State) Back() bool {
	if st.Provider == "" {
		return false
	}
	*st = State{}
	return true
}

// Name is a provider's name in the user's language.
func Name(cat copy.Catalog, provider string) string {
	switch provider {
	case "deepseek":
		return cat.Text(copy.BrainDeepSeek)
	case "dashscope":
		return cat.Text(copy.BrainDashScope)
	case "openai":
		return cat.Text(copy.BrainOpenAI)
	case "chatgpt":
		return cat.Text(copy.BrainChatGPT)
	case "anthropic":
		return cat.Text(copy.BrainAnthropic)
	case "google":
		return cat.Text(copy.BrainGoogle)
	case "openrouter":
		return cat.Text(copy.BrainOpenRouter)
	case "openai-compatible":
		return cat.Text(copy.BrainCompatible)
	case "anthropic-compatible":
		return cat.Text(copy.BrainAnthropicLike)
	case "local":
		return cat.Text(copy.BrainLocal)
	}
	return provider
}

func mark(c *ui.Context, t theme.Tokens, provider string, size float32) {
	id := map[string]string{"deepseek": "deepseek", "dashscope": "qwen-model", "openai": "openai", "chatgpt": "openai", "anthropic": "anthropic", "google": "gemini-model", "openrouter": "openrouter"}[provider]
	if m, ok := icons.For(id); ok && id != "" {
		m.Element(c, size, t.Text)
		return
	}
	ui.Icon(c, icons.Globe).Size(size*0.8, size*0.8).TextColor(t.Muted)
}

// Render draws the list or a provider's page.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store, st *State) {
	cat := store.Copy()
	if st.Provider != "" {
		page(c, t, store, cat, st)
		return
	}
	sources := store.State.BrainSources
	ui.Column(c).FillWidth().Gap(12).Children(func() {
		if len(sources) > 0 {
			kit.Rows(c, t, func() {
				for _, s := range sources {
					source(c.Key(s.ID), t, store, cat, st, s)
				}
			})
		}
		kit.SectionTitle(c, t, cat.Text(copy.BrainAdd)).PaddingStart(4)
		kit.Rows(c, t, func() {
			for _, p := range Providers {
				r := kit.Row(c.Key(p)).Cursor(ui.CursorPointer)
				r.Children(func() {
					ui.Box(c).Size(22, 22).Center().Children(func() { mark(c, t, p, 18) })
					ui.Text(c, Name(cat, p)).FontSize(theme.Body).TextColor(t.Text).Grow(1)
					ui.Icon(c, icons.ChevronRight).Size(14, 14).TextColor(t.Faint)
				})
				if r.Hovered() {
					r.Background(t.FlatFace)
				}
				r.OnClick(func() { *st = State{Provider: p} })
			}
		})
		if st.problem != "" {
			problemLine(c, t, st.problem)
		}
	})
}

// source is a model Orb can think with: in use, or one tap from it.
func source(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, st *State, s domain.BrainSource) {
	kit.Row(c).Children(func() {
		ui.Box(c).Size(22, 22).Center().Children(func() { mark(c, t, s.Provider, 18) })
		ui.Column(c).Grow(1).Gap(1).Children(func() {
			ui.Text(c, Name(cat, s.Provider)).FontSize(theme.Body).FontWeight(500).TextColor(t.Text).SingleLine()
			sub := s.Model
			if s.From == "arion" {
				sub = cat.Text(copy.BrainFromArion) + " · " + s.Model
			}
			ui.Text(c, sub).FontSize(theme.Caption).TextColor(t.Muted).SingleLine().Ellipsis("…")
		})
		switch {
		case s.InUse && len(s.Models) > 1:
			// The model in use, chosen from what the provider lists.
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
					err := store.Orb.SetBrainModel(id, model)
					store.Apply(func() {
						if err != nil {
							st.problem = err.Error()
						}
					})
				}()
			}
		case s.InUse:
			ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.Check).Size(13, 13).TextColor(t.Success)
				ui.Text(c, cat.Text(copy.BrainInUse)).FontSize(theme.Caption + 0.5).TextColor(t.Muted)
			})
		case st.busy:
			ui.Text(c, cat.Text(copy.BrainChecking)).FontSize(theme.Caption + 0.5).TextColor(t.Muted)
		default:
			sunbeam.Button(c, cat.Text(copy.BrainUse)).Height(30).OnClick(func() {
				st.busy, st.problem = true, ""
				id := s.ID
				go func() {
					err := store.Orb.UseBrainSource(id)
					store.Apply(func() {
						st.busy = false
						if err != nil {
							st.problem = err.Error()
						}
					})
				}()
			})
		}
	})
}

// page is a provider's page: its auth mode (for OpenAI), key, endpoint, and Connect.
func page(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, st *State) {
	p := st.Provider
	compatible := strings.HasSuffix(p, "-compatible")
	oauth := p == "openai" && st.authMode == 1
	ui.Column(c).FillWidth().Gap(12).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			kit.Ghost(c, t, icons.ArrowLeft, cat.Text(copy.BrainBack)).OnClick(func() { st.Back() })
			mark(c, t, p, 20)
			ui.Text(c, Name(cat, p)).FontSize(theme.Heading).FontWeight(600).TextColor(t.Text)
		})
		kit.Card(c, t).Padding(14).Gap(10).Children(func() {
			if p == "openai" {
				ui.Column(c).FillWidth().Gap(5).Children(func() {
					ui.Text(c, cat.Text(copy.BrainOpenAIAuth)).FontSize(theme.Caption + 0.5).FontWeight(500).TextColor(t.Muted)
					kit.Segmented(c, &st.authMode, cat.Text(copy.BrainOpenAIAPI), cat.Text(copy.BrainOpenAIOAuth)).Label(cat.Text(copy.BrainOpenAIAuth))
				})
			}
			if p == "dashscope" {
				ui.Column(c).FillWidth().Gap(5).Children(func() {
					ui.Text(c, cat.Text(copy.ModelRegion)).FontSize(theme.Caption + 0.5).FontWeight(500).TextColor(t.Muted)
					kit.Segmented(c, &st.region, cat.Text(copy.ModelRegionCN), cat.Text(copy.ModelRegionIntl)).Label(cat.Text(copy.ModelRegion))
				})
			}
			if oauth {
				ui.Text(c, cat.Text(copy.BrainOAuthLead)).FontSize(theme.Body).TextColor(t.Muted).LineHeight(1.45)
			} else {
				if compatible {
					field(c, t, cat.Text(copy.BrainBaseURL), &st.base, "https://", false)
				}
				field(c, t, cat.Text(copy.BrainKey), &st.key, "", true)
			}
		})
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			if st.problem != "" {
				problemLine(c, t, st.problem).Grow(1)
			} else {
				ui.Box(c).Grow(1)
			}
			label := cat.Text(copy.BrainConnect)
			if oauth {
				label = cat.Text(copy.BrainOAuthSignIn)
			}
			if st.busy {
				label = cat.Text(copy.BrainChecking)
				if oauth {
					label = cat.Text(copy.BrainOAuthWaiting)
				}
			}
			ready := oauth || (strings.TrimSpace(st.key) != "" && (!compatible || strings.TrimSpace(st.base) != ""))
			sunbeam.PrimaryButton(c, label).Disabled(st.busy || !ready).OnClick(func() {
				var req application.BrainConnect
				if oauth {
					req = application.BrainConnect{Provider: "chatgpt"}
				} else {
					base := strings.TrimSpace(st.base)
					if p == "dashscope" && st.region == 1 {
						base = "https://dashscope-intl.aliyuncs.com/compatible-mode/v1"
					}
					req = application.BrainConnect{Provider: p, BaseURL: base, Key: strings.TrimSpace(st.key)}
				}
				st.busy, st.problem = true, ""
				go func() {
					err := store.Orb.ConnectBrain(req)
					store.Apply(func() {
						st.busy = false
						if err != nil {
							st.problem = err.Error()
							return
						}
						*st = State{}
					})
				}()
			})
		})
	})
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
