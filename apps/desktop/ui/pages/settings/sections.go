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

func generalSection(c *ui.Context, t theme.Tokens, store *runtime.Store, st *State) {
	cat := store.Copy()
	s := store.State.Settings
	set := func(f func(*application.Settings)) { _ = store.Orb.UpdateSettings(f) }

	kit.Rows(c, t, func() {
		langRow := kit.Row(c.Key("row-language"))
		st.applyAnchor(c, t, langRow, "language", true)
		langRow.Children(func() {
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
		wsRow := kit.Row(c.Key("row-workspace"))
		st.applyAnchor(c, t, wsRow, "workspace", true)
		wsRow.Children(func() {
			label(c, t, cat.Text(copy.SettingsWorkspace))
			if !st.editing {
				st.workspace = s.Workspace
			}
			in := sunbeam.TextInput(c, &st.workspace, "").Width(280).Font(theme.MonoFont).FontSize(theme.Body).Label(cat.Text(copy.SettingsWorkspace))
			st.editing = in.Focused()
			in.OnSubmit(func() { v := st.workspace; set(func(x *application.Settings) { x.Workspace = v }) })
		})
	})

	kit.Group(c, t, cat.Text(copy.SettingsShortcuts), func() {
		card := kit.Rows(c.Key("card-shortcuts"), t, func() {
			rows := []struct {
				label copy.Key
				keys  []string
			}{
				{copy.ShortcutSettings, []string{"⌘", ","}},
				{copy.ShortcutSearch, []string{"⌘", "F"}},
				{copy.ShortcutBack, []string{"⌘", "["}},
				{copy.ShortcutSwitchSection, []string{"⌘", "1–7"}},
				{copy.ShortcutNewPrompt, []string{"⌘", "N"}},
				{copy.ShortcutVoiceHold, []string{"⌥", "Space"}},
				{copy.ShortcutStopClose, []string{"Esc"}},
			}
			for _, r := range rows {
				kit.Row(c.Key(string(r.label))).MinHeight(46).Children(func() {
					label(c, t, cat.Text(r.label))
					kit.Keys(c, r.keys...)
				})
			}
		})
		st.applyAnchor(c, t, card, "shortcuts", false)
	})
}

func behaviorSection(c *ui.Context, t theme.Tokens, store *runtime.Store, st *State) {
	cat := store.Copy()
	s := store.State.Settings
	set := func(f func(*application.Settings)) { _ = store.Orb.UpdateSettings(f) }

	kit.Rows(c, t, func() {
		proRow := kit.Row(c.Key("row-proactivity"))
		st.applyAnchor(c, t, proRow, "proactivity", true)
		proRow.Children(func() {
			desc := map[application.Proactivity]copy.Key{
				application.Quiet:    copy.ProactivityQuietD,
				application.Balanced: copy.ProactivityBalD,
				application.Eager:    copy.ProactivityEagerD,
			}[s.Proactivity]
			if desc == "" {
				desc = copy.ProactivityBalD
			}
			ui.Column(c).Grow(1).Gap(3).Children(func() {
				ui.Text(c, cat.Text(copy.SettingsProactivity)).FontSize(theme.Body + 1).TextColor(t.Text)
				ui.Text(c, cat.Text(desc)).FontSize(theme.Caption).TextColor(t.Muted)
			})
			v := string(s.Proactivity)
			opts := []kit.Option{
				{Value: string(application.Quiet), Label: cat.Text(copy.ProactivityQuiet)},
				{Value: string(application.Balanced), Label: cat.Text(copy.ProactivityBalanced)},
				{Value: string(application.Eager), Label: cat.Text(copy.ProactivityEager)},
			}
			if kit.Select(c, t, &st.proSel, &v, opts).Label(cat.Text(copy.SettingsProactivity)).Changed() {
				set(func(x *application.Settings) { x.Proactivity = application.Proactivity(v) })
			}
		})
		// Increasing autonomy requires a local user action (ADR 031).
		selfRow := kit.Row(c.Key("row-self-improve"))
		st.applyAnchor(c, t, selfRow, "self_improve", true)
		selfRow.Children(func() {
			kit.Label(c, t, cat.Text(copy.SelfImprove), cat.Text(copy.SelfImproveD))
			v := string(s.SelfImprove)
			if v == "" {
				v = string(domain.SelfImproveAsk)
			}
			opts := []kit.Option{
				{Value: string(domain.SelfImproveOff), Label: cat.Text(copy.SelfImproveOff)},
				{Value: string(domain.SelfImproveAsk), Label: cat.Text(copy.SelfImproveAsk)},
				{Value: string(domain.SelfImproveAuto), Label: cat.Text(copy.SelfImproveAuto)},
			}
			if kit.Select(c, t, &st.selfSel, &v, opts).Label(cat.Text(copy.SelfImprove)).Changed() {
				set(func(x *application.Settings) { x.SelfImprove = domain.SelfImprove(v) })
			}
		})
	})

	card := suggestions(c, t, store, &st.suggestions)
	st.applyAnchor(c, t, card, "suggestions", false)
}

func voiceSection(c *ui.Context, t theme.Tokens, store *runtime.Store, st *State) {
	cat := store.Copy()
	card := protection(c, t, store)
	st.applyAnchor(c, t, card, "voice_protection", false)

	if st.navigate != nil {
		kit.Rows(c.Key("voice-links"), t, func() {
			linkRow(c.Key("link-models"), t, icons.CPU, cat.Text(copy.SettingsLinkModels), ui.Color{}, "", func() {
				st.goTo("/models")
			})
		})
	}
}

func computerSection(c *ui.Context, t theme.Tokens, store *runtime.Store, st *State) {
	card := computerAccess(c, t, store)
	st.applyAnchor(c, t, card, "computer_use", false)
}

func permissionsSection(c *ui.Context, t theme.Tokens, store *runtime.Store, st *State) {
	cat := store.Copy()
	s := store.State.Settings
	set := func(f func(*application.Settings)) { _ = store.Orb.UpdateSettings(f) }

	approvalCard := kit.Rows(c.Key("card-approval"), t, func() {
		kit.Row(c).Children(func() {
			kit.Label(c, t, cat.Text(copy.SettingsApproval), cat.Text(copy.ApprovalD))
			policies := []application.ApprovalPolicy{application.AskAlways, application.AllowReads}
			i := index(policies, s.Approval, 1)
			if kit.Segmented(c, &i, cat.Text(copy.ApprovalAsk), cat.Text(copy.ApprovalReads)).Label(cat.Text(copy.SettingsApproval)).Changed() {
				set(func(x *application.Settings) { x.Approval = policies[i] })
			}
		})
	})
	st.applyAnchor(c, t, approvalCard, "approval", false)

	if st.navigate != nil {
		kit.Rows(c.Key("permissions-links"), t, func() {
			// Compute live computer access status without polling every frame.
			compDot := ui.Color{}
			compStatus := ""
			if store.ReadAccess != nil {
				type accessSnap struct {
					access runtime.ComputerAccess
					loaded bool
					active bool
				}
				row := ui.Column(c.Key("perm-computer-wrap")).FillWidth()
				sn := ui.Local(row, "access", func() accessSnap { return accessSnap{} })
				active := c.WindowActive()
				if !sn.loaded || active && !sn.active {
					sn.access, sn.loaded = store.ReadAccess(), true
				}
				sn.active = active
				if !sn.access.Unbundled {
					if sn.access.ScreenRecording && sn.access.Accessibility {
						compDot, compStatus = t.Success, cat.Text(copy.ComputerGranted)
					} else {
						compDot, compStatus = t.Warning, cat.Text(copy.HealthNotReady)
					}
				}
				row.Children(func() {
					linkRow(c.Key("link-computer"), t, icons.Hand, cat.Text(copy.SettingsLinkComputer), compDot, compStatus, func() {
						st.goTo("/settings/computer")
					})
				})
			} else {
				linkRow(c.Key("link-computer"), t, icons.Hand, cat.Text(copy.SettingsLinkComputer), ui.Color{}, "", func() {
					st.goTo("/settings/computer")
				})
			}

			voiceDot := ui.Color{}
			voiceStatus := ""
			if store.Guard != nil {
				gs := store.Guard.Status()
				anyTrusted := false
				for _, p := range gs.Profiles {
					if p.Trusted {
						anyTrusted = true
						break
					}
				}
				switch {
				case gs.Problem != "" || (gs.Restricted && !anyTrusted):
					voiceDot, voiceStatus = t.Warning, cat.Text(copy.HealthNotReady)
				case anyTrusted:
					voiceDot, voiceStatus = t.Success, cat.Text(copy.HealthReady)
				}
			}
			linkRow(c.Key("link-voice"), t, icons.Mic, cat.Text(copy.SettingsLinkVoiceGuard), voiceDot, voiceStatus, func() {
				st.goTo("/settings/voice")
			})

			linkRow(c.Key("link-plugins"), t, icons.Puzzle, cat.Text(copy.SettingsLinkPlugins), ui.Color{}, "", func() {
				st.goTo("/plugins")
			})
		})
	}
}

func agentsSection(c *ui.Context, t theme.Tokens, store *runtime.Store, st *State) {
	cat := store.Copy()
	card := kit.Rows(c.Key("card-agents"), t, func() {
		for _, a := range store.State.Agents {
			hand(c.Key(a.ID), t, store, cat, a)
		}
	})
	st.applyAnchor(c, t, card, "agents", false)

	ui.Row(c).PaddingX(4).Children(func() {
		ui.ButtonBase(c).Gap(6).AlignItems(ui.Center).Cursor(ui.CursorPointer).OnClick(store.Orb.ProbeAgents).Children(func() {
			ui.Icon(c, icons.RefreshCw).Size(13, 13).TextColor(t.Muted)
			ui.Text(c, cat.Text(copy.AgentRescan)).FontSize(theme.Body).TextColor(t.Muted)
		})
	})
}

func statusSection(c *ui.Context, t theme.Tokens, store *runtime.Store, st *State) {
	cat := store.Copy()
	h := store.State.Health
	card := kit.Rows(c.Key("card-health"), t, func() {
		dep(c.Key("health-mic"), t, cat, icons.Mic, cat.Text(copy.HealthMic), h.Microphone, "/settings/voice", copy.SettingsLinkVoiceGuard, st)
		dep(c.Key("health-hearing"), t, cat, icons.AudioLines, cat.Text(copy.HealthHearing), h.Hearing, "/models", copy.SettingsLinkModels, st)
		dep(c.Key("health-brain"), t, cat, icons.Brain, cat.Text(copy.HealthBrain), h.Brain, "/models", copy.SettingsLinkModels, st)
		dep(c.Key("health-voice"), t, cat, icons.Sparkles, cat.Text(copy.HealthVoice), h.Voice, "/models", copy.SettingsLinkModels, st)
	})
	st.applyAnchor(c, t, card, "health", false)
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

func dep(c *ui.Context, t theme.Tokens, cat copy.Catalog, icon *ui.SVG, name string, d application.Dependency, fixPath string, fixLabel copy.Key, st *State) {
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
	content := func(clickable bool, hovered bool) {
		ui.Icon(c, icon).Size(16, 16).TextColor(t.Muted)
		ui.Text(c, name).FontSize(theme.Body + 1).TextColor(t.Text).Grow(1)
		if d.Detail != "" {
			ui.Text(c, d.Detail).FontSize(theme.Body).TextColor(t.Muted).SingleLine()
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			kit.Dot(c, color, 7)
			ui.Text(c, cat.Text(key)).FontSize(theme.Body).TextColor(t.Text)
		})
		if clickable {
			chevron := t.Faint
			if hovered {
				chevron = t.Muted
			}
			ui.Icon(c, icons.ChevronRight).Size(15, 15).TextColor(chevron)
		}
	}
	if d.State != application.Ready && st.navigate != nil && fixPath != "" {
		tip := cat.Text(fixLabel)
		e := ui.ButtonBase(c).FillWidth().MinHeight(56).Padding(12, 16).Gap(12).AlignItems(ui.Center).
			Cursor(ui.CursorPointer).Label(name + " · " + tip).Tooltip(tip).
			OnClick(func() { st.goTo(fixPath) })
		if e.Hovered() {
			e.Background(t.FlatFace)
		}
		e.Children(func() { content(true, e.Hovered()) })
		return
	}
	kit.Row(c).Children(func() { content(false, false) })
}
