// Package skills is the page of what Orb can use for the user: websites and
// apps it turned into commands, command-line tools, and skills borrowed from
// the user's other agents. A field at the top teaches it a new one.
package skills

import (
	"strings"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// State is the page's own state.
type State struct {
	target string
}

// Render draws the page.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store, st *State) {
	cat := store.Copy()
	list := store.State.Skills
	kit.Page(c, t, cat.Text(copy.SkillsTitle), cat.Text(copy.SkillsLead), nil, func() {
		learn(c, t, store, cat, st)
		if len(list) == 0 {
			kit.Card(c, t).Children(func() {
				kit.EmptyNote(c, t, cat.Text(copy.SkillsEmpty), cat.Text(copy.SkillsEmptyDetail))
			})
			return
		}
		kit.Rows(c, t, func() {
			for _, s := range list {
				row(c.Key(s.ID), t, store, cat, s)
			}
		})
	})
}

func learn(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, st *State) {
	submit := func() {
		target := strings.TrimSpace(st.target)
		if target == "" {
			return
		}
		st.target = ""
		_ = store.Orb.Learn(target)
	}
	field := ui.Row(c).FillWidth().Height(48).Radius(24).PaddingX(6).PaddingStart(16).Gap(8).AlignItems(ui.Center).Background(t.FlatFace)
	if files := field.DroppedFiles(); len(files) > 0 {
		st.target = files[0]
	}
	field.Children(func() {
		ui.Icon(c, icons.WandSparkles).Size(16, 16).TextColor(t.Muted)
		ui.TextInput(c, &st.target).Placeholder(cat.Text(copy.SkillsLearnHint)).Grow(1).Height(36).
			Background(ui.Transparent).Border(0, ui.Transparent).FocusRing(false).FontSize(theme.Heading).
			PlaceholderColor(t.Faint).OnSubmit(submit)
		b := sunbeam.PrimaryButton(c, cat.Text(copy.SkillsLearn)).Height(36)
		b.Disabled(strings.TrimSpace(st.target) == "").OnClick(submit)
	})
}

func kindIcon(k domain.SkillKind) *ui.SVG {
	switch k {
	case domain.SkillWeb:
		return icons.Globe
	case domain.SkillApp:
		return icons.AppWindow
	case domain.SkillCLI:
		return icons.Terminal
	}
	return icons.Package
}

func kindKey(k domain.SkillKind) copy.Key {
	switch k {
	case domain.SkillWeb:
		return copy.SkillKindWeb
	case domain.SkillApp:
		return copy.SkillKindApp
	case domain.SkillCLI:
		return copy.SkillKindCLI
	}
	return copy.SkillKindBorrowed
}

func row(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, s domain.Skill) {
	r := kit.Row(c).AlignItems(ui.Start).Transition(kit.Enter)
	r.Children(func() {
		ui.Box(c).Size(36, 36).Radius(10).Center().Background(t.Subtle).Children(func() {
			ui.Icon(c, kindIcon(s.Kind)).Size(17, 17).TextColor(t.Text)
		})
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, s.Name).FontSize(theme.Heading).FontWeight(500).TextColor(t.Text)
				sunbeam.Badge(c, cat.Text(kindKey(s.Kind)))
			})
			desc := s.Description
			if desc == "" {
				desc = s.Target
			}
			if desc != "" {
				ui.Text(c, desc).FontSize(theme.Body).TextColor(t.Muted).MaxLines(2).Ellipsis("…")
			}
			if len(s.Commands) > 0 {
				ui.Row(c).Gap(6).Wrap().Margin(2, 0, 0, 0).Children(func() {
					for i, cmd := range s.Commands {
						text := cmd.Name
						for _, a := range cmd.Args {
							text += " ‹" + a + "›"
						}
						ui.Text(c.Key(i), text).Font(theme.MonoFont).FontSize(theme.Caption).TextColor(t.Text).
							Padding(3, 7).Radius(6).Background(t.Subtle)
					}
				})
			}
			switch s.Status {
			case domain.SkillLearning:
				learning(c, t, cat)
			case domain.SkillFailed:
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icons.CircleAlert).Size(13, 13).TextColor(t.Danger)
					msg := s.Problem
					if msg == "" {
						msg = cat.Text(copy.SkillFailed)
					}
					ui.Text(c, msg).FontSize(theme.Caption + 0.5).TextColor(t.Text)
				})
			}
		})
		if s.Origin != "" {
			ui.Text(c, cat.Format(copy.SkillFrom, s.Origin)).FontSize(theme.Caption).TextColor(t.Faint).SingleLine()
		}
		del := kit.Ghost(c, t, icons.Trash, cat.Text(copy.SkillDelete)).OnClick(func() { _ = store.Orb.DeleteSkill(s.ID) })
		del.Opacity(del.AnimateTo("shown", pick(r.Hovered() || del.Focused(), float32(1), 0), theme.Quick))
	})
}

// learning is a shimmer across a caption: the one loop the page runs, and
// only while Orb is really working on the skill.
func learning(c *ui.Context, t theme.Tokens, cat copy.Catalog) {
	label := cat.Text(copy.SkillLearning)
	ui.Box(c).Height(18).Width(200).Draw(func(p *ui.Painter, r ui.Rect) {
		p.AnimationFrameRate(30)
		phase := float32(p.Now().UnixMilli()%1600) / 1600
		w, _ := p.MeasureText(0, ui.Span{Text: label, Size: theme.Caption + 0.5})
		x := r.X - 40 + (w+80)*phase
		p.Clip(ui.Rect{X: r.X, Y: r.Y, W: w, H: r.H}, 0, func() {
			p.RichText(r.X, r.Y+1, 0, ui.Span{Text: label, Size: theme.Caption + 0.5, Color: t.Faint})
			p.Clip(ui.Rect{X: x, Y: r.Y, W: 40, H: r.H}, 0, func() {
				p.RichText(r.X, r.Y+1, 0, ui.Span{Text: label, Size: theme.Caption + 0.5, Color: t.Text})
			})
		})
	}).Label(label)
}

func pick[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}
