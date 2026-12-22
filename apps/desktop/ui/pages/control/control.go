// Package control renders the expanded computer mode of the bottom voice pill.
package control

import (
	"math"
	"strings"
	"time"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
	"orb.local/desktop/ui/widgets/voicepill"
)

const (
	Width          = 400
	reviewComposer = 40 + theme.GapRelated
	// Sunbeam includes a one-point border outside the tile inset.
	inset     = int(sunbeam.SpaceTileInset) + 1
	Height    = 40 + 2*inset
	textWidth = float32(Width - 2*(inset+theme.GapRelated))
)

type Panel struct {
	Store                  *runtime.Store
	Started                time.Time
	Status                 copy.Key
	Op, App, Detail, Draft string
	Decide                 func(bool)
	AllowNavigation        func()
	Submit                 func(string)
	Compose                func(bool)
	Interrupt              func()
	Compact                bool
	Resize                 func(int, int)
}

// A native MyGo window in v0.8.3 only fits web content automatically.
// Measure with the same font and width the view uses. Long replies scroll.
func textHeight(c *ui.Context, s string, limit float32) float32 {
	_, h := c.MeasureText(textWidth, ui.Span{Text: s, Size: theme.Body})
	return min(limit, float32(math.Ceil(float64(h)))+2)
}

func (p *Panel) View(c *ui.Context) {
	theme.Apply(c)
	c.Root().Background(ui.Transparent)
	sunbeam.Scheme(c, true, func() { p.content(c) })
}

func (p *Panel) content(c *ui.Context) {
	t := theme.Resolve(c)
	cat := p.Store.Copy()
	var answer string
	if turns := p.Store.State.Conversation; len(turns) > 0 && !p.Started.IsZero() {
		last := turns[len(turns)-1]
		if last.Speaker == domain.SpeakerOrb && last.At.After(p.Started) && !last.Interrupted {
			answer = strings.TrimSpace(last.Text)
		}
	}
	v := p.Store.State.Voice
	if v.Phase == domain.VoiceThinking || v.Phase == domain.VoiceHearing {
		answer, _ = voicepill.Line(cat, v, p.Store.State.Conversation)
	}
	h := Height
	width := Width
	compact := p.Compact && p.Decide == nil
	if compact {
		width = 2*inset + 3*40 + 2*theme.GapRelated
		if p.Store.ShareFrames {
			width += 16 + theme.GapRelated
		}
	}
	sunbeam.Panel(c.Key("control"), func() {
		if p.Decide != nil {
			h += p.review(c, t, cat)
			h += reviewComposer
			answer = ""
		}
		if !compact && answer != "" {
			height := textHeight(c, answer, 37)
			h += int(height) + theme.GapRelated + theme.GapTight
			ui.Scroll(c.Key("reply")).FillWidth().Height(height + theme.GapTight).Children(func() {
				ui.Text(c, answer).Width(textWidth).Margin(theme.GapTight, theme.GapRelated, 0, theme.GapRelated).FontSize(theme.Body).TextColor(t.Text)
			})
		}
		ui.Row(c.Key("composer")).FillWidth().Gap(theme.GapRelated).AlignItems(ui.Center).DragWindow().Children(func() {
			voicepill.Microphone(c, p.Store, 40)
			if p.Store.ShareFrames {
				ui.Icon(c, icons.Eye).Size(16, 16).TextColor(t.Success)
			}
			if compact {
				sunbeam.IconButton(c.Key("expand"), icons.ChevronDown, cat.Text(copy.ControlExpand)).OnClick(func() { p.Compact = false })
				p.stop(c, cat)
				return
			}
			send := func() {
				if v := strings.TrimSpace(p.Draft); v != "" {
					p.Draft = ""
					p.draftChanged()
					p.Submit(v)
				}
			}
			placeholder := cat.Text(copy.ControlPrompt)
			if p.Decide == nil && p.Status != "" && answer == "" {
				placeholder = cat.Text(p.Status)
			}
			input := sunbeam.TextInput(c.Key("instruction"), &p.Draft, placeholder)
			input.Grow(1).MinWidth(0).Height(40).Radius(20).PaddingX(16).TextColor(t.Text).PlaceholderColor(t.Muted).OnChange(p.draftChanged).OnSubmit(send)
			if strings.TrimSpace(p.Draft) != "" {
				sunbeam.IconButton(c.Key("send"), icons.ArrowUp, cat.Text(copy.ComposerSend)).OnClick(send)
			}
			if p.Decide != nil {
				return
			}
			if p.Resize != nil && strings.TrimSpace(p.Draft) == "" {
				sunbeam.IconButton(c.Key("collapse"), icons.Minus, cat.Text(copy.ControlCollapse)).OnClick(func() { p.Compact = true })
			} else if kit.Hints(c, false) {
				kit.Keys(c, "esc", "esc")
			}
			p.stop(c, cat)
		})
	}).Width(float32(width)).Radius(float32(Height) / 2).Shrink(0)
	if p.Resize != nil {
		p.Resize(width, h)
	}

}

func (p *Panel) draftChanged() {
	if p.Compose != nil {
		p.Compose(strings.TrimSpace(p.Draft) != "")
	}
}

func (p *Panel) stop(c *ui.Context, cat copy.Catalog) {
	if p.Interrupt != nil && p.Decide == nil && p.Status == copy.ControlWorking {
		sunbeam.IconButton(c.Key("interrupt"), icons.Square, cat.Text(copy.ControlInterrupt)).OnClick(p.Interrupt)
		return
	}
	sunbeam.IconButton(c.Key("stop"), icons.Square, cat.Text(copy.ControlStop)).OnClick(p.Store.ToggleComputer)
}

// Like Home's Feed review, keep a short decision on one row. Never
// truncate what the person is authorizing to make it fit beside a button.
func (p *Panel) review(c *ui.Context, t theme.Tokens, cat copy.Catalog) int {
	decide := p.Decide
	allow, deny := cat.Text(copy.ControlAllow), cat.Text(copy.ControlDecline)
	action := cat.Text(copy.Key("control." + p.Op))
	width := func(s string, size float32) float32 {
		w, _ := c.MeasureText(0, ui.Span{Text: s, Size: size, Weight: 500})
		return w
	}
	available := float32(Width-2*inset-40-4*theme.GapRelated-68) - width(allow, sunbeam.TypeLabelMD.Size) - width(deny, sunbeam.TypeLabelMD.Size)
	title := p.App + " · " + action
	if width(title, theme.Caption) > available {
		title = action + " · " + p.App
	}
	browse := p.AllowNavigation
	if browse != nil {
		// Keep the application and scope visible even for a long URL.
		ui.Row(c.Key("scope")).FillWidth().AlignItems(ui.Center).DragWindow().Children(func() {
			ui.Text(c, title).Margin(0, 0, 0, theme.GapRelated).Grow(1).MinWidth(0).FontSize(theme.Caption).TextColor(t.Muted).SingleLine().Ellipsis("…")
			p.stop(c, cat)
		})
	}
	inline := browse == nil && max(width(title, theme.Caption), width(p.Detail, theme.Body)) <= available && !strings.ContainsAny(p.Detail, "\n\r")
	extra := 0
	if !inline {
		height := textHeight(c, p.Detail, 112)
		extra = int(height) + theme.GapRelated + theme.GapTight
		ui.Scroll(c.Key("preview")).FillWidth().Height(height + theme.GapTight).Children(func() {
			ui.Text(c, p.Detail).Width(textWidth).Margin(theme.GapTight, theme.GapRelated, 0, theme.GapRelated).FontSize(theme.Body).TextColor(t.Text)
		})
	}
	ui.Row(c.Key("decision")).FillWidth().Gap(theme.GapRelated).AlignItems(ui.Center).DragWindow().Children(func() {
		if browse != nil {
			extra += 40 + theme.GapRelated
			label := cat.Text(copy.ControlBrowse)
			sunbeam.PrimaryButton(c, label).Label(label).OnClick(browse)
			sunbeam.GhostButton(c, allow).Label(allow).OnClick(func() { decide(true) })
		} else {
			ui.Column(c).Margin(0, 0, 0, theme.GapRelated).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, title).FontSize(theme.Caption).TextColor(t.Muted).SingleLine().Ellipsis("…")
				if inline {
					ui.Text(c, p.Detail).FontSize(theme.Body).FontWeight(500).TextColor(t.Text).SingleLine()
				}
			})
			sunbeam.PrimaryButton(c, allow).Label(allow).OnClick(func() { decide(true) })
		}
		sunbeam.GhostButton(c, deny).Label(deny).OnClick(func() { decide(false) })
		if browse == nil {
			p.stop(c, cat)
		}
	})
	return extra
}
