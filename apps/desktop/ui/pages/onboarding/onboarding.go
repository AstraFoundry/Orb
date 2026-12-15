// Package onboarding is Orb's first run, in a window of its own: the Orb on
// a night-sky photograph beside the steps. Granting microphone access alone
// never starts a live conversation.
package onboarding

import (
	"context"
	"os/exec"
	"time"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/entities/agent"
	"orb.local/desktop/ui/features/brain"
	"orb.local/desktop/ui/features/speechsetup"
	"orb.local/desktop/ui/shared/assets"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
	"orb.local/desktop/ui/widgets/orb"
)

// Window geometry, as Arion's onboarding.
const (
	Width   = 840
	Height  = 560
	Pane    = 320
	Inset   = 44
	Content = 420
)

// Step is one step of the flow.
type Step int

const (
	Welcome Step = iota
	Microphone
	Thinking
	Voice
	Hands
	Speaking
	Hello
	steps
)

// Page is the flow's own state.
type Page struct {
	Store *runtime.Store
	// Done runs once the user finishes: the main window takes over.
	Done func()

	step        Step
	direction   int
	probed      bool
	typing      bool
	asking      bool
	starting    bool
	setupFailed bool
	micErr      error
	brain       brain.State
	voiceTab    int // 0 = ASR, 1 = TTS, 2 = Live (Realtime)
	asr         speechsetup.State
	tts         speechsetup.State
	realtime    speechsetup.State
}

// New makes the flow.
func New(store *runtime.Store, done func()) *Page {
	return &Page{
		Store:    store,
		Done:     done,
		asr:      speechsetup.State{Compact: true},
		tts:      speechsetup.State{Compact: true},
		realtime: speechsetup.State{Compact: true},
	}
}

// View builds the onboarding window.
func (p *Page) View(c *ui.Context) {
	t := theme.Apply(c)
	store := p.Store
	cat := store.Copy()
	p.arrive(store)
	bar := c.TitleBar()
	top := max(bar.Height, 28) + 16
	if bar.Right > 0 {
		top += bar.Height
	}
	ui.Row(c).Lang(string(cat.Lang)).Fill().AlignItems(ui.Stretch).Background(t.Canvas).Children(func() {
		p.art(c, t, store, cat)
		ui.Column(c).Grow(1).Children(func() {
			ui.Row(c).Height(top).Padding(0, Inset).AlignItems(ui.End).DragWindow().Children(func() {
				stepper(c, t, int(p.step), int(steps))
				ui.Spacer(c)
				language(c, store, cat)
			})
			ui.Column(c).Grow(1).ClipX().Children(func() {
				enter := &ui.Motion{X: 28 * float32(p.direction), Opacity: 0}
				ui.Column(c.Key(p.step)).Fill().Padding(8, Inset).Gap(22).Justify(ui.Center).AlignItems(ui.Start).
					Transition(ui.ElementTransition{Animation: &theme.Page, Enter: enter, Exit: &ui.Motion{Opacity: 0}, ExitDuration: 120 * time.Millisecond}).
					Children(func() { p.content(c, t, store, cat) })
			})
			ui.Row(c).Padding(16, Inset, 24, Inset).Gap(8).AlignItems(ui.Center).Children(func() {
				if p.step > Welcome {
					sunbeam.GhostButton(c, cat.Text(copy.OnbBack)).Disabled(p.starting).OnClick(func() {
						// A provider's page goes back to the list first.
						if p.step == Thinking && p.brain.Back() {
							return
						}
						if p.step == Voice && p.voiceState().Back() {
							return
						}
						if p.step == Thinking && p.typing {
							p.typing = false
							p.move(int(Welcome - Thinking))
							return
						}
						p.move(-1)
					})
				}
				ui.Spacer(c)
				p.next(c, store, cat)
			})
		})
	})
}

// arrive starts what a step needs as the user reaches it.
func (p *Page) arrive(store *runtime.Store) {
	switch p.step {
	case Hands:
		if !p.probed {
			p.probed = true
			go store.Orb.ProbeAgents()
		}
	}
}

func (p *Page) move(delta int) {
	next := p.step + Step(delta)
	if next < Welcome || next >= steps {
		return
	}
	p.direction = delta
	p.step = next
}

func (p *Page) finish(store *runtime.Store) {
	store.Orb.CompleteOnboarding()
	if !p.typing && micReady(store) {
		store.Orb.Listen(true)
	}
	if p.Done != nil {
		p.Done()
	}
}

func (p *Page) next(c *ui.Context, store *runtime.Store, cat copy.Catalog) {
	switch p.step {
	case Welcome:
		sunbeam.GhostButton(c, cat.Text(copy.OnbTyping)).OnClick(func() {
			p.typing = true
			p.move(int(Thinking - Welcome))
		})
		sunbeam.PrimaryButton(c, cat.Text(copy.TalkHere)).OnClick(func() { p.move(1) })
		return
	case Microphone:
		if !micReady(store) {
			sunbeam.GhostButton(c, cat.Text(copy.OnbTyping)).Disabled(p.asking).OnClick(func() { p.typing = true; p.move(1) })
			return
		}
	case Thinking:
		if p.starting {
			sunbeam.PrimaryButton(c, cat.Text(copy.BrainChecking)).Disabled(true)
			return
		}
		if plan, ok := p.quickVoice(store); ok {
			sunbeam.GhostButton(c, cat.Text(copy.OnbOptions)).OnClick(func() { p.move(1) })
			sunbeam.PrimaryButton(c, cat.Text(copy.OnbStartVoice)).OnClick(func() { p.startVoice(store, plan) })
			return
		}
		// Orb cannot think without a model, but the user may set it up later.
		if !thinking(store) {
			sunbeam.GhostButton(c, cat.Text(copy.OnbSkip)).OnClick(func() {
				if p.typing {
					p.finish(store)
					return
				}
				p.move(1)
			})
			return
		}
		if p.typing {
			sunbeam.PrimaryButton(c, cat.Text(copy.OnbFinish)).OnClick(func() { p.finish(store) })
			return
		}
	case Voice:
		h := store.State.Health
		if p.voiceTab == 0 && h.Hearing.State == application.Ready && h.Voice.State != application.Ready {
			sunbeam.GhostButton(c, cat.Text(copy.OnbSkip)).OnClick(func() { p.move(1) })
			sunbeam.PrimaryButton(c, cat.Text(copy.OnbChooseOutput)).OnClick(func() { p.voiceTab = 1 })
			return
		}
		if thinking(store) && micReady(store) && h.Hearing.State == application.Ready && h.Voice.State == application.Ready {
			sunbeam.GhostButton(c, cat.Text(copy.OnbOptions)).OnClick(func() { p.move(1) })
			sunbeam.PrimaryButton(c, cat.Text(copy.OnbFinish)).OnClick(func() { p.finish(store) })
			return
		}
	case Hello:
		sunbeam.PrimaryButton(c, cat.Text(copy.OnbFinish)).OnClick(func() { p.finish(store) })
		return
	}
	sunbeam.PrimaryButton(c, cat.Text(copy.OnbContinue)).OnClick(func() { p.move(1) })
}

// thinking reports whether Orb has a language model in use.
func thinking(store *runtime.Store) bool {
	for _, s := range store.State.BrainSources {
		if s.InUse {
			return true
		}
	}
	return false
}

func (p *Page) voiceKindState() (domain.ModelKind, *speechsetup.State) {
	switch p.voiceTab {
	case 1:
		return domain.ModelKindTTS, &p.tts
	case 2:
		return domain.ModelKindRealtime, &p.realtime
	default:
		return domain.ModelKindASR, &p.asr
	}
}

func (p *Page) voiceState() *speechsetup.State {
	_, st := p.voiceKindState()
	return st
}

// voice lets the user configure on-device or cloud ASR, TTS, or Live speech
// providers during onboarding using the same flow as the Thinking step.
func (p *Page) voice(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog) {
	kind, st := p.voiceKindState()
	ui.Column(c).Width(Content + 12).Gap(12).AlignItems(ui.Start).Children(func() {
		kit.Segmented(c, &p.voiceTab,
			cat.Text(copy.OnbHear),
			cat.Text(copy.OnbSpeak),
			cat.Text(copy.OnbVoiceTabLive),
		).Label(cat.Text(copy.SettingsVoice))
		ui.Scroll(c.Key(p.voiceTab)).Width(Content + 12).MaxHeight(252).Children(func() {
			ui.Column(c).Width(Content).Children(func() {
				speechsetup.Render(c, t, store, kind, st)
			})
		})
	})
}

func micReady(store *runtime.Store) bool {
	return store.State.Health.Microphone.State == application.Ready
}

// art is the left pane: the photograph, and the Orb as its one solid surface.
func (p *Page) art(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog) {
	s := store.State
	phase := domain.VoiceOff
	if p.step >= Microphone && micReady(store) {
		phase = s.Voice.Phase
	}
	var moons []orb.Moon
	if p.step >= Hands {
		for _, a := range s.Agents {
			if a.Availability == domain.AgentReady && a.Enabled {
				moons = append(moons, orb.Moon{Key: string(a.ID), Mark: agent.Mark(a.ID), Label: a.Name})
			}
		}
	}
	ui.Box(c).Width(Pane).FillHeight().Clip().Background(ui.Hex("#19201f")).Children(func() {
		if img := assets.Night(); img != nil {
			ui.Image(c, img).Fill().Fit(ui.Cover).AccessHidden(true)
		}
		ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(220).LinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			{Color: t.Scrim.Alpha(0), At: 0}, {Color: t.Scrim.Alpha(0.5), At: 1},
		}})
		ui.Column(c).Absolute().Left(0).Right(0).Top(150).AlignItems(ui.Center).Children(func() {
			sunbeam.Scheme(c, true, func() {
				dt := theme.Resolve(c)
				orb.Figure(c, dt, orb.Props{
					Size: 132, Phase: phase, Levels: store.Orb.Levels, Moons: moons, Style: store.OrbStyle(),
					Label: cat.Text(copy.AppName),
				})
			})
		})
		ui.Box(c).Absolute().Top(0).Left(0).Right(0).Height(52).DragWindow()
	})
}

func stepper(c *ui.Context, t theme.Tokens, current, total int) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Role(ui.RoleProgress).Range(0, float64(total-1), float64(current)).Children(func() {
		for i := 0; i < total; i++ {
			d := ui.Box(c.Key(i)).Height(6).Radius(3)
			w := float32(6)
			color := t.Border
			if i == current {
				w, color = 18, t.Text
			} else if i < current {
				color = t.Muted
			}
			d.Width(d.AnimateTo("w", w, theme.Settle)).Background(d.AnimateColor("c", color, theme.Settle))
		}
	})
}

func language(c *ui.Context, store *runtime.Store, cat copy.Catalog) {
	i := 0
	if cat.Zh() {
		i = 1
	}
	if sunbeam.Segmented(c, &i, "EN", "中文").Label(cat.Text(copy.SettingsLanguage)).Changed() {
		_ = store.Orb.UpdateSettings(func(s *application.Settings) {
			s.Language = []application.Language{application.English, application.SimplifiedChinese}[i]
		})
	}
}

func title(c *ui.Context, t theme.Tokens, text, lead string) {
	ui.Column(c).Gap(10).Width(Content).Children(func() {
		ui.Text(c, text).Font(theme.DisplayFont).FontSize(theme.Display + 2).FontWeight(400).TextColor(t.Text).LineHeight(1.15).Balance()
		ui.Text(c, lead).FontSize(theme.Heading).TextColor(t.Muted).LineHeight(1.55)
	})
}

func (p *Page) content(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog) {
	switch p.step {
	case Welcome:
		title(c, t, cat.Text(copy.OnbWelcomeTitle), cat.Text(copy.OnbWelcomeLead))
	case Microphone:
		title(c, t, cat.Text(copy.OnbMicTitle), cat.Text(copy.OnbMicLead))
		p.microphone(c, t, store, cat)
	case Thinking:
		title(c, t, cat.Text(copy.OnbBrainTitle), cat.Text(copy.OnbBrainLead))
		plan, quick := p.quickVoice(store)
		height := float32(300)
		if quick {
			height = 198
		}
		if p.starting {
			return
		}
		ui.Scroll(c).Width(Content + 12).MaxHeight(height).Children(func() {
			ui.Column(c).Width(Content).Children(func() { brain.Render(c, t, store, &p.brain) })
		})
		if quick {
			key := copy.OnbLocalSpeech
			if plan.hear.Provider != "local" {
				key = copy.OnbCloudSpeech
			}
			ui.Text(c, cat.Format(key, speechsetup.SourceTitle(cat, plan.hear), speechsetup.SourceTitle(cat, plan.read))).Width(Content).FontSize(theme.Body + 1).TextColor(t.Text).LineHeight(1.45)
		}
	case Voice:
		lead := copy.OnbVoiceLead
		if p.setupFailed {
			lead = copy.OnbSpeechFailed
		}
		title(c, t, cat.Text(copy.OnbVoiceTitle), cat.Text(lead))
		p.voice(c, t, store, cat)
	case Hands:
		title(c, t, cat.Text(copy.OnbHandsTitle), cat.Text(copy.OnbHandsLead))
		hands(c, t, store, cat)
	case Speaking:
		title(c, t, cat.Text(copy.OnbProactiveTitle), cat.Text(copy.OnbProactiveLead))
		speaking(c, t, store, cat)
	case Hello:
		title(c, t, cat.Text(copy.OnbHelloTitle), cat.Text(copy.OnbHelloLead))
		readiness(c, t, store, cat)
	}
}

func (p *Page) microphone(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog) {
	switch {
	case micReady(store):
		ui.Row(c).Gap(8).AlignItems(ui.Center).Transition(kit.Enter).Children(func() {
			ui.Icon(c, icons.CircleCheck).Size(16, 16).TextColor(t.Success)
			ui.Text(c, cat.Text(copy.OnbMicGranted)).FontSize(theme.Body + 1).TextColor(t.Text)
		})
	case p.micErr != nil || store.State.Health.Microphone.State == application.Unavailable:
		ui.Column(c).Width(Content).Gap(10).Transition(kit.Enter).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
				ui.Icon(c, icons.TriangleAlert).Size(16, 16).TextColor(t.Warning).Margin(2, 0, 0, 0)
				ui.Text(c, cat.Text(copy.OnbMicDenied)).FontSize(theme.Body + 1).TextColor(t.Text).LineHeight(1.5).Grow(1)
			})
			sunbeam.Button(c, cat.Text(copy.OnbMicTry)).OnClick(func() {
				// The host opens System Settings with a guide floating under it
				// that closes, and brings this window back, once the
				// microphone is allowed; headless, only the pane opens.
				if store.OpenGuide == nil || !store.OpenGuide(runtime.GuideMicrophone) {
					_ = exec.Command("open", "x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone").Start()
				}
				p.micErr = nil
			})
		})
	default:
		b := sunbeam.Button(c, cat.Text(copy.OnbMicAllow)).Disabled(p.asking)
		b.OnClick(func() {
			p.asking = true
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				defer cancel()
				err := store.Orb.RequestMicrophone(ctx)
				store.Apply(func() {
					p.asking = false
					p.micErr = err
					if err == nil && p.step == Microphone && store.Orb.Snapshot().Health.Microphone.State == application.Ready {
						p.move(1)
					}
				})
			}()
		})
	}
}

func hands(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog) {
	var shown []domain.Agent
	for _, a := range store.State.Agents {
		if a.Availability != domain.AgentMissing {
			shown = append(shown, a)
		}
	}
	if len(shown) == 0 {
		ui.Text(c, cat.Text(copy.OnbHandsNone)).FontSize(theme.Body + 1).TextColor(t.Muted).Width(Content)
		return
	}
	ui.Scroll(c).Width(Content + 12).MaxHeight(250).Children(func() {
		ui.Column(c).Width(Content).Gap(2).Children(func() {
			for _, a := range shown {
				a := a
				ui.Row(c.Key(a.ID)).FillWidth().Height(40).Gap(10).AlignItems(ui.Center).
					Transition(kit.Enter).
					Children(func() {
						agent.Tile(c, t, a.ID, 26)
						ui.Text(c, a.Name).FontSize(theme.Body + 1).TextColor(t.Text).Grow(1)
						switch a.Availability {
						case domain.AgentProbing, domain.AgentUnknown:
							sunbeam.Spinner(c).Size(14, 14)
						case domain.AgentReady:
							on := a.Enabled
							if sunbeam.Switch(c, &on).Label(a.Name).Changed() {
								_ = store.Orb.EnableAgent(a.ID, on)
							}
						default:
							key, color := agent.Availability(t, a.Availability)
							detail := cat.Text(key)
							if a.Problem != "" {
								detail = a.Problem
							}
							kit.Dot(c, color, 6)
							ui.Text(c, detail).FontSize(theme.Caption + 0.5).TextColor(t.Muted).SingleLine().MaxWidth(170).Ellipsis("…")
						}
					})
			}
		})
	})
}

func speaking(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog) {
	levels := []application.Proactivity{application.Quiet, application.Balanced, application.Eager}
	names := []copy.Key{copy.ProactivityQuiet, copy.ProactivityBalanced, copy.ProactivityEager}
	descs := []copy.Key{copy.ProactivityQuietD, copy.ProactivityBalD, copy.ProactivityEagerD}
	ui.Column(c).Width(Content).Gap(8).Role(ui.RoleRadioGroup).Children(func() {
		for i, lv := range levels {
			lv := lv
			chosen := store.State.Settings.Proactivity == lv
			e := ui.ButtonBase(c.Key(lv)).FillWidth().Padding(12, 14).Gap(12).Radius(theme.RadiusCard).AlignItems(ui.Start).Cursor(ui.CursorPointer).
				Role(ui.RoleRadio).Checked(chosen).Label(cat.Text(names[i]))
			e.Border(1, e.AnimateColor("edge", pickColor(chosen, t.Text, t.Border), theme.Quick)).Background(t.Card)
			if e.Pressed() {
				e.Scale(0.99, 0.99)
			}
			e.OnClick(func() { _ = store.Orb.UpdateSettings(func(s *application.Settings) { s.Proactivity = lv }) })
			e.Children(func() {
				ring := ui.Box(c).Size(16, 16).Radius(8).Margin(2, 0, 0, 0).Border(1.5, pickColor(chosen, t.Text, t.Border)).Center()
				ring.Children(func() {
					if chosen {
						ui.Box(c).Size(8, 8).Radius(4).Background(t.Text).Transition(kit.Enter)
					}
				})
				ui.Column(c).Grow(1).Gap(3).Children(func() {
					ui.Text(c, cat.Text(names[i])).FontSize(theme.Body + 1).FontWeight(500).TextColor(t.Text)
					ui.Text(c, cat.Text(descs[i])).FontSize(theme.Body).TextColor(t.Muted).LineHeight(1.45)
				})
			})
		}
	})
}

func readiness(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog) {
	h := store.State.Health
	rows := []struct {
		icon *ui.SVG
		name copy.Key
		dep  application.Dependency
	}{
		{icons.Mic, copy.HealthMic, h.Microphone},
		{icons.AudioLines, copy.HealthHearing, h.Hearing},
		{icons.Brain, copy.HealthBrain, h.Brain},
		{icons.Sparkles, copy.HealthVoice, h.Voice},
	}
	ui.Column(c).Width(Content).Gap(8).Children(func() {
		for _, r := range rows {
			ui.Row(c.Key(r.name)).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, r.icon).Size(15, 15).TextColor(t.Muted)
				ui.Text(c, cat.Text(r.name)).FontSize(theme.Body + 1).TextColor(t.Text).Width(90)
				detail := r.dep.Detail
				color := t.Success
				switch r.dep.State {
				case application.Ready:
				case application.Preparing:
					color = t.Faint
				default:
					color = t.Warning
				}
				kit.Dot(c, color, 7)
				if detail == "" {
					detail = cat.Text(healthKey(r.dep.State))
				} else if r.dep.State != application.Ready && detail != cat.Text(healthKey(r.dep.State)) {
					detail = cat.Text(healthKey(r.dep.State)) + " · " + detail
				}
				ui.Text(c, detail).FontSize(theme.Body).TextColor(t.Muted).SingleLine().Ellipsis("…").Grow(1)
			})
		}
	})
}

func healthKey(s application.Readiness) copy.Key {
	switch s {
	case application.Ready:
		return copy.HealthReady
	case application.Preparing:
		return copy.HealthPreparing
	case application.Unavailable:
		return copy.HealthUnavailable
	}
	return copy.HealthNotReady
}

func pickColor(cond bool, a, b ui.Color) ui.Color {
	if cond {
		return a
	}
	return b
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}
