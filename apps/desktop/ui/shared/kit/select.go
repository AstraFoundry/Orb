package kit

import (
	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/theme"
)

// Option is one choice of a Select: its value, its label, and an optional
// mark (a model's or agent's LobeHub mark, or an icon) drawn before it.
type Option struct {
	Value string
	Label string
	Mark  icons.Mark
}

// SelectState is a dropdown's open flag.
type SelectState struct{ Open bool }

// Select is Sunbeam's dropdown field with a mark before each option and
// before the chosen value: use it for any choice of more than two. It
// reports Changed after the user picks a different value.
func Select(c *ui.Context, t theme.Tokens, st *SelectState, selected *string, options []Option) ui.Element {
	m := ui.MenuBase(c, &st.Open)
	// Match Sunbeam's 40-DIP fieldHeight so Select aligns with Segmented,
	// TextInput, and Button inside grouped rows.
	trigger := m.Trigger.Height(40).MinWidth(200).PaddingX(12).Row().Gap(8).AlignItems(ui.Center).Cursor(ui.CursorPointer).TextColor(t.Text)
	sunbeam.Field(c, trigger)
	current := Option{Value: *selected, Label: *selected}
	for _, o := range options {
		if o.Value == *selected {
			current = o
		}
	}
	trigger.Children(func() {
		if current.Mark.SVG != nil {
			current.Mark.Element(c, 16, t.Text)
		}
		ui.Text(c, current.Label).SingleLine().FontSize(theme.Body + 1).Grow(1)
		ui.Icon(c, icons.ChevronDown).Size(14, 14).TextColor(t.Muted)
	})
	m.Popup(func(panel ui.Element) {
		sunbeam.PanelSurface(c, panel)
		panel.Radius(theme.RadiusCard).Padding(4).Gap(1).MinWidth(220)
		panel.Children(func() {
			sunbeam.Layer(sunbeam.Raised, func() {
				for _, o := range options {
					o := o
					chosen := o.Value == *selected
					item := m.RadioItem(chosen).Height(32).PaddingX(10).Gap(8).Radius(theme.RadiusControl - 2).Row().AlignItems(ui.Center).Cursor(ui.CursorPointer)
					if item.Hovered() || item.Highlighted() {
						item.Background(t.FlatFace)
					}
					item.Children(func() {
						if o.Mark.SVG != nil {
							o.Mark.Element(c, 16, t.Text)
						}
						ui.Text(c, o.Label).SingleLine().FontSize(theme.Body + 1).TextColor(t.Text).Grow(1)
						if chosen {
							ui.Icon(c, icons.Check).Size(14, 14).TextColor(t.Text)
						}
					})
					if item.Clicked() && !chosen {
						*selected = o.Value
						trigger.SetChanged()
					}
				}
			})
		})
	})
	return trigger
}
