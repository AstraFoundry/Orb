// Package onboarding is Orb's first run, in a window of its own: the Orb on
// a night-sky photograph beside the steps. The figure answers each step with
// real data — it wakes when the microphone is allowed and moves with the
// user's voice, and a moon rises for each agent found on the Mac.
package onboarding

import (
	"context"
	"fmt"
	"os/exec"
	"time"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/entities/agent"
	"orb.local/desktop/ui/features/brain"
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
	Hearing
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

	step      Step
	direction int
	probed    bool
	asking    bool
	micErr    error
	brain     brain.State
}

// New makes the flow.
func New(store *runtime.Store, done func()) *Page {
	return &Page{Store: store, Done: done}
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
					sunbeam.GhostButton(c, cat.Text(copy.OnbBack)).OnClick(func() {
						// A provider's page goes back to the list first.
						if p.step == Thinking && p.brain.Back() {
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

func (p *Page) next(c *ui.Context, store *runtime.Store, cat copy.Catalog) {
	switch p.step {
	case Microphone:
		if !micReady(store) {
			sunbeam.GhostButton(c, cat.Text(copy.OnbSkip)).OnClick(func() { p.move(1) })
			return
		}
	case Thinking:
		// Orb cannot think without a model, but the user may set it up later.
		if !thinking(store) {
			sunbeam.GhostButton(c, cat.Text(copy.OnbSkip)).OnClick(func() { p.move(1) })
			return
		}
	case Hello:
		sunbeam.PrimaryButton(c, cat.Text(copy.OnbFinish)).OnClick(func() {
			store.Orb.CompleteOnboarding()
			if !micOff(store) {
				store.Orb.Listen(true)
			}
			if p.Done != nil {
				p.Done()
			}
		})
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

// voices are the voices Orb can speak in, each with a sample to hear;
// choosing one sets it.
func voices(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog) {
	chosen := store.State.Settings.Voice
	list := store.State.Voices
	listed := false
	for _, v := range list {
		listed = listed || v.ID == chosen
	}
	if chosen == "af_sarah" {
		// The speech pack has no af_sarah; it speaks as Maple.
		chosen, listed = "af_maple", true
	}
	if !listed && len(list) > 0 {
		chosen = list[0].ID
		for _, v := range list {
			if string(store.State.Settings.Language) == v.Language {
				chosen = v.ID
				break
			}
		}
	}
	ui.Column(c).Width(Content).Gap(8).Children(func() {
		for _, v := range list {
			on := v.ID == chosen
			e := ui.ButtonBase(c.Key(v.ID)).FillWidth().Height(48).PaddingX(14).Gap(12).Radius(theme.RadiusCard).AlignItems(ui.Center).
				Cursor(ui.CursorPointer).Role(ui.RoleRadio).Checked(on).Label(v.Name).Background(t.Card)
			e.Border(1, e.AnimateColor("edge", pickColor(on, t.Text, t.Border), theme.Quick))
			id := v.ID
			e.OnClick(func() {
				_ = store.Orb.UpdateSettings(func(x *application.Settings) { x.Voice = id })
				store.Orb.PreviewVoice(id)
			})
			e.Children(func() {
				ring := ui.Box(c).Size(16, 16).Radius(8).Border(1.5, pickColor(on, t.Text, t.Border)).Center()
				ring.Children(func() {
					if on {
						ui.Box(c).Size(8, 8).Radius(4).Background(t.Text)
					}
				})
				ui.Text(c, v.Name).FontSize(theme.Body + 1).TextColor(t.Text).Grow(1)
				ui.Text(c, langName(cat, v.Language)).FontSize(theme.Caption).TextColor(t.Muted)
				kit.Ghost(c.Key("play"), t, icons.AudioLines, cat.Text(copy.VoicePlay)).OnClick(func() { store.Orb.PreviewVoice(id) })
			})
		}
	})
}

func langName(cat copy.Catalog, lang string) string {
	if lang == "zh-Hans" {
		return "中文"
	}
	return "English"
}

func micReady(store *runtime.Store) bool {
	return store.State.Health.Microphone.State == application.Ready
}

func micOff(store *runtime.Store) bool { return !micReady(store) }

// art is the left pane: the photograph, and the Orb as its one solid surface.
func (p *Page) art(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog) {
	s := store.State
	phase := domain.VoiceOff
	if p.step >= Microphone && micReady(store) {
		phase = s.Voice.Phase
		if phase == domain.VoiceOff || phase == "" {
			phase = domain.VoiceListening
		}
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
					Size: 132, Phase: phase, Levels: store.Orb.Levels, Moons: moons,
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
	case Hearing:
		title(c, t, cat.Text(copy.OnbHearTitle), cat.Text(copy.OnbHearLead))
		hearing(c, t, store, cat)
	case Thinking:
		title(c, t, cat.Text(copy.OnbBrainTitle), cat.Text(copy.OnbBrainLead))
		ui.Scroll(c).Width(Content + 12).MaxHeight(300).Children(func() {
			ui.Column(c).Width(Content).Children(func() { brain.Render(c, t, store, &p.brain) })
		})
	case Voice:
		title(c, t, cat.Text(copy.OnbVoiceTitle), cat.Text(copy.OnbVoiceLead))
		voices(c, t, store, cat)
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
				p.asking = false
				p.micErr = err
				if err == nil {
					store.Orb.Listen(true)
				}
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

// hearing is the speech model: what Orb hears with and where its install
// stands. Arion's verified copy is reused when it is on this Mac; otherwise
// the user starts the download, which goes on while they continue.
func hearing(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog) {
	m := store.State.SpeechModel
	kit.Card(c, t).Width(Content).Padding(16).Gap(12).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.AudioLines).Size(16, 16).TextColor(t.Muted)
			ui.Column(c).Gap(1).Grow(1).Children(func() {
				name := m.Name
				if name == "" {
					name = "Qwen3-ASR"
				}
				ui.Text(c, name).FontSize(theme.Body + 1).FontWeight(600).TextColor(t.Text).SingleLine()
				if m.State == domain.SpeechModelMissing && m.SizeBytes > 0 {
					ui.Text(c, bytesText(m.SizeBytes)).FontSize(theme.Caption).TextColor(t.Muted)
				}
			})
			switch m.State {
			case domain.SpeechModelMissing, "":
				sunbeam.PrimaryButton(c, cat.Format(copy.OnbHearDownload, bytesText(m.SizeBytes))).OnClick(store.Orb.InstallSpeechModel)
			case domain.SpeechModelFailed:
				sunbeam.Button(c, cat.Text(copy.OnbHearRetry)).OnClick(store.Orb.InstallSpeechModel)
			}
		})
		switch m.State {
		case domain.SpeechModelDownloading:
			fraction := -1.0
			if m.Total > 0 {
				fraction = float64(m.Done) / float64(m.Total)
			}
			ui.Progress(c.Key("bar"), fraction).FillWidth()
			ui.Row(c).FillWidth().Children(func() {
				ui.Text(c, cat.Text(copy.OnbHearBackground)).FontSize(theme.Caption).TextColor(t.Muted).Grow(1)
				ui.Text(c, cat.Format(copy.OnbHearProgress, bytesText(m.Done), bytesText(m.Total))).FontSize(theme.Caption).TextColor(t.Muted).FontFeatures("tnum")
			})
		case domain.SpeechModelVerifying:
			ui.Progress(c.Key("bar"), -1).FillWidth()
			ui.Text(c, cat.Text(copy.OnbHearVerifying)).FontSize(theme.Caption).TextColor(t.Muted)
		case domain.SpeechModelReady:
			ui.Row(c.Key("ready")).Gap(8).AlignItems(ui.Center).Transition(kit.Enter).Children(func() {
				ui.Icon(c, icons.CircleCheck).Size(15, 15).TextColor(t.Success)
				key := copy.OnbHearReady
				if m.From == "arion" {
					key = copy.OnbHearReused
				}
				ui.Text(c, cat.Text(key)).FontSize(theme.Body).TextColor(t.Text).LineHeight(1.4).Grow(1)
			})
		case domain.SpeechModelFailed:
			ui.Row(c.Key("failed")).Gap(8).AlignItems(ui.Start).Children(func() {
				ui.Icon(c, icons.TriangleAlert).Size(15, 15).TextColor(t.Warning).Margin(2, 0, 0, 0)
				ui.Text(c, m.Problem).FontSize(theme.Body).TextColor(t.Text).LineHeight(1.4).Grow(1)
			})
		}
	})
}

// bytesText is a size in GB with one decimal, or MB below a gigabyte.
func bytesText(n int64) string {
	if n >= 1<<30 {
		return fmt.Sprintf("%.1f GB", float64(n)/float64(1<<30))
	}
	return fmt.Sprintf("%d MB", n>>20)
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
