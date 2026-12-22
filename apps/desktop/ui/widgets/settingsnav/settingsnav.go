// Package settingsnav renders Orb's replaced Settings navigation rail: a sticky
// Back control and scored search field, a scrollable 4-group / 10-section
// directory (or flat ranked search results), and a pinned Account footer.
//
// Visual chrome, traffic-light clearance, and semantic tokens mirror
// widgets/sidebar without importing it (FSD forbids sibling imports within
// widgets/). Search UX follows Orca's SettingsSidebar.tsx /
// SettingsSidebarSearch.tsx: typing replaces the directory with auto-selected
// ranked results, ArrowUp/ArrowDown moves selection, Enter activates, and an
// inline clear button restores the full directory.
package settingsnav

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	nav "orb.local/desktop/ui/features/settingsnav"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// Controller holds transient UI state for the Settings navigation sidebar.
type Controller struct {
	Query       string
	Selected    int
	lastQuery   string
	focusTarget bool
	scrollMove  bool
	accountOpen bool
}

// HasQuery reports whether the search field contains non-whitespace text.
func (c *Controller) HasQuery() bool {
	return c != nil && strings.TrimSpace(c.Query) != ""
}

// ClearSearch empties the search query and resets result selection.
func (c *Controller) ClearSearch() {
	if c == nil {
		return
	}
	c.Query = ""
	c.lastQuery = ""
	c.Selected = 0
	c.scrollMove = false
}

// RequestFocus focuses the search input on the next rendered frame.
func (c *Controller) RequestFocus() {
	if c == nil {
		return
	}
	c.focusTarget = true
}

// Props wire the Settings sidebar to navigation and live status indicators.
type Props struct {
	Path              string
	Controller        *Controller
	BadgePlugins      int
	AttentionComputer bool
	AttentionStatus   bool
	AttentionVoice    bool
	OnBack            func()
	OnSelect          func(sectionID string, anchorID string)
}

// Render draws the 248-DIP Settings navigation rail.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store, p Props) ui.Element {
	ctrl := p.Controller
	if ctrl == nil {
		var local Controller
		ctrl = &local
	}
	cat := store.Copy()
	bar := c.TitleBar()
	top := max(bar.Height, theme.TitleBar)

	if ctrl.Query != ctrl.lastQuery {
		ctrl.lastQuery = ctrl.Query
		ctrl.Selected = 0
		ctrl.scrollMove = true
	}

	var results []nav.Result
	searching := ctrl.HasQuery()
	if searching {
		results = nav.Search(ctrl.Query, cat.Lang)
		ctrl.Selected = clampIndex(ctrl.Selected, len(results))
	} else {
		ctrl.Selected = 0
	}

	return ui.Column(c).Width(theme.SidebarWidth).FillHeight().Background(t.Sidebar).Children(func() {
		// Leave room for macOS traffic lights while keeping the top edge draggable.
		ui.Box(c).Height(top).FillWidth().DragWindow()

		// Sticky top chrome: Back + Search.
		ui.Column(c).FillWidth().Padding(0, 10, 8, 10).Gap(6).Children(func() {
			renderBack(c, t, cat, p.OnBack)
			renderSearch(c, t, cat, ctrl, results, p.OnSelect)
		})

		// Scrollable middle: either ranked search hits or the 4-group directory.
		ui.Scroll(c).Grow(1).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(0, 10, 12, 10).Children(func() {
				if searching {
					renderResults(c, t, cat, ctrl, results, p.OnSelect)
				} else {
					renderDirectory(c, t, cat, p)
				}
			})
		})
		ctrl.scrollMove = false

		// Pinned Account footer separated by a hairline divider.
		ui.Box(c).Height(1).FillWidth().Background(t.Hairline)
		ui.Column(c).FillWidth().Padding(8, 10, 8, 10).Children(func() {
			renderAccount(c, t, store, cat, &ctrl.accountOpen)
		})
	})
}

func renderBack(c *ui.Context, t theme.Tokens, cat copy.Catalog, onBack func()) {
	label := cat.Text(copy.SettingsNavBack)
	btn := ui.ButtonBase(c).Height(32).FillWidth().PaddingX(8).Gap(9).Radius(theme.RadiusMD).
		AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(label).Tooltip("⌘[")
	color := t.Muted
	if btn.Hovered() || btn.Focused() {
		btn.Background(t.FlatHover)
		color = t.Text
	}
	if btn.Pressed() {
		btn.Scale(0.985, 0.985)
	}
	if onBack != nil {
		btn.OnClick(onBack)
	}
	btn.Children(func() {
		ui.Icon(c, icons.ArrowLeft).Size(16, 16).TextColor(color)
		ui.Text(c, label).FontSize(theme.Body).FontWeight(500).TextColor(color).SingleLine().Ellipsis("…").Grow(1)
	})
}

func renderSearch(c *ui.Context, t theme.Tokens, cat copy.Catalog, ctrl *Controller, results []nav.Result, onSelect func(sectionID, anchorID string)) {
	placeholder := cat.Text(copy.SettingsSearchPlaceholder)
	box := ui.Row(c).Height(32).FillWidth().PaddingX(8).Gap(6).Radius(theme.RadiusMD).
		AlignItems(ui.Center).Background(t.Card)
	focused := box.FocusWithin() || ctrl.focusTarget
	border := t.Border
	if focused {
		// Quiet border shift avoids a bright yellow ring without shifting text layout.
		border = t.Border.Mix(t.Text, 0.25)
	}
	box.Border(1, border)
	box.Children(func() {
		ui.Icon(c, icons.Search).Size(14, 14).TextColor(pick(focused, t.Text, t.Muted))
		in := ui.TextInputBase(c, &ctrl.Query).
			Grow(1).Shrink(1).Height(30).
			Background(ui.Transparent).Border(0, ui.Transparent).
			FontSize(theme.Body).TextColor(t.Text).
			Placeholder(placeholder).PlaceholderColor(t.Faint).
			Label(placeholder).
			FocusRing(false).FocusBind(&ctrl.focusTarget, true)
		in.OnTextKey(func(k ui.TextKey) bool {
			if k.Mods != 0 {
				return false
			}
			switch k.Key {
			case ui.KeyDown:
				if len(results) == 0 {
					return false
				}
				ctrl.Selected = (ctrl.Selected + 1) % len(results)
				ctrl.scrollMove = true
				return true
			case ui.KeyUp:
				if len(results) == 0 {
					return false
				}
				ctrl.Selected = (ctrl.Selected - 1 + len(results)) % len(results)
				ctrl.scrollMove = true
				return true
			case ui.KeyEnter:
				if len(results) == 0 {
					return false
				}
				r := results[clampIndex(ctrl.Selected, len(results))]
				if onSelect != nil {
					onSelect(r.Section.ID, r.Entry.AnchorID)
				}
				return true
			}
			return false
		})
		if ctrl.Query == "" {
			kit.Keys(c, "⌘", "F")
		} else {
			clearLabel := cat.Text(copy.SettingsSearchClear)
			clearBtn := ui.ButtonBase(c).Size(20, 20).Radius(theme.RadiusSM).Center().
				Cursor(ui.CursorPointer).Label(clearLabel).Tooltip(clearLabel)
			iconColor := t.Muted
			if clearBtn.Hovered() {
				clearBtn.Background(t.FlatHover)
				iconColor = t.Text
			}
			clearBtn.OnClick(func() {
				ctrl.ClearSearch()
				ctrl.RequestFocus()
			})
			clearBtn.Children(func() {
				ui.Icon(c, icons.X).Size(13, 13).TextColor(iconColor)
			})
		}
	})
}

func renderDirectory(c *ui.Context, t theme.Tokens, cat copy.Catalog, p Props) {
	groups := nav.Groups()
	sections := nav.Sections()
	activeID := nav.ActiveSectionForPath(p.Path)

	for gi, g := range groups {
		topPad := float32(16)
		if gi == 0 {
			topPad = 4
		}
		title := cat.Text(g.TitleKey)
		header := title
		spacing := float32(0)
		if !cat.Zh() {
			header = strings.ToUpper(title)
			spacing = 0.06
		}
		ui.Text(c, header).
			FontSize(theme.Caption-0.5).FontWeight(500).TextColor(t.Muted).
			LetterSpacing(spacing).SingleLine().Ellipsis("…").
			Padding(topPad, 8, 5, 8)

		ui.Column(c).FillWidth().Gap(2).Children(func() {
			for _, sec := range sections {
				if sec.GroupID != g.ID {
					continue
				}
				renderSectionRow(c, t, cat, sec, sec.ID == activeID, p)
			}
		})
	}
}

func renderSectionRow(c *ui.Context, t theme.Tokens, cat copy.Catalog, sec nav.Section, active bool, p Props) {
	label := cat.Text(sec.TitleKey)
	row := ui.ButtonBase(c.Key(sec.ID)).Height(32).FillWidth().PaddingX(8).Gap(9).
		Radius(theme.RadiusMD).AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(label)
	if active {
		// Neutral tinted pill + semibold text obeys the one-yellow rule.
		row.Current(ui.CurrentPage).Background(t.FlatHover)
	} else if row.Hovered() {
		row.Background(t.FlatFace)
	}
	if row.Pressed() {
		row.Scale(0.985, 0.985)
	}
	if p.OnSelect != nil {
		id := sec.ID
		row.OnClick(func() { p.OnSelect(id, "") })
	}

	fg := t.Muted
	weight := 400
	if active {
		fg = t.Text
		weight = 600
	} else if row.Hovered() {
		fg = t.Text
	}

	attention := (sec.ID == "computer" && p.AttentionComputer) ||
		(sec.ID == "status" && p.AttentionStatus) ||
		(sec.ID == "voice" && p.AttentionVoice)

	row.Children(func() {
		if sec.Icon != nil {
			ui.Icon(c, sec.Icon).Size(16, 16).TextColor(fg)
		}
		ui.Text(c, label).FontSize(theme.Body).FontWeight(weight).TextColor(fg).SingleLine().Ellipsis("…").Grow(1)
		switch {
		case sec.ID == "plugins" && p.BadgePlugins > 0:
			ui.Text(c, strconv.Itoa(p.BadgePlugins)).
				FontSize(theme.Caption).TextColor(t.Faint).FontFeatures("tnum")
		case attention:
			kit.Dot(c, t.Warning, 6)
		}
	})
}

func renderResults(c *ui.Context, t theme.Tokens, cat copy.Catalog, ctrl *Controller, results []nav.Result, onSelect func(sectionID, anchorID string)) {
	if len(results) == 0 {
		msg := cat.Format(copy.SettingsSearchEmpty, strings.TrimSpace(ctrl.Query))
		ui.Column(c).FillWidth().Padding(24, 12, 16, 12).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, msg).Role(ui.RoleStatus).FontSize(theme.Caption).TextColor(t.Muted).
				TextAlign(ui.Center).LineHeight(1.4)
			clearLabel := cat.Text(copy.SettingsSearchClear)
			btn := ui.ButtonBase(c).Height(28).PaddingX(10).Radius(theme.RadiusMD).
				Center().Cursor(ui.CursorPointer).Label(clearLabel)
			btn.Background(t.FlatFace)
			if btn.Hovered() {
				btn.Background(t.FlatHover)
			}
			btn.OnClick(func() {
				ctrl.ClearSearch()
				ctrl.RequestFocus()
			})
			btn.Children(func() {
				ui.Text(c, clearLabel).FontSize(theme.Caption).FontWeight(500).TextColor(t.Text).SingleLine()
			})
		})
		return
	}

	selected := clampIndex(ctrl.Selected, len(results))
	list := ui.Column(c).FillWidth().Gap(2).Role(ui.RoleList).Label(cat.Text(copy.SettingsSearchResults))
	list.Children(func() {
		for i, r := range results {
			isSelected := i == selected
			entryTitle := cat.Text(r.Entry.TitleKey)
			secTitle := cat.Text(r.Section.TitleKey)
			row := ui.ButtonBase(c.Key(r.Entry.ID)).FillWidth().MinHeight(42).Padding(6, 8, 6, 8).
				Gap(9).Radius(theme.RadiusMD).AlignItems(ui.Center).Cursor(ui.CursorPointer).
				Role(ui.RoleListItem).Selected(isSelected).Label(entryTitle + ", " + secTitle)
			if isSelected {
				row.Background(t.FlatHover)
				if ctrl.scrollMove {
					row.ScrollIntoView()
				}
			} else if row.Hovered() {
				row.Background(t.FlatFace)
			}
			if row.Pressed() {
				row.Scale(0.985, 0.985)
			}
			idx := i
			secID, anchorID := r.Section.ID, r.Entry.AnchorID
			row.OnClick(func() {
				ctrl.Selected = idx
				if onSelect != nil {
					onSelect(secID, anchorID)
				}
			})

			iconColor := t.Muted
			titleWeight := 500
			if isSelected {
				iconColor = t.Text
				titleWeight = 600
			}
			row.Children(func() {
				if r.Section.Icon != nil {
					ui.Icon(c, r.Section.Icon).Size(16, 16).TextColor(iconColor)
				}
				ui.Column(c).Grow(1).Shrink(1).Gap(1).Children(func() {
					ui.Text(c, entryTitle).FontSize(theme.Body).FontWeight(titleWeight).TextColor(t.Text).SingleLine().Ellipsis("…")
					ui.Text(c, secTitle).FontSize(theme.Caption - 0.5).TextColor(t.Muted).SingleLine().Ellipsis("…")
				})
			})
		}
	})
}

func clampIndex(idx, n int) int {
	if n <= 0 || idx < 0 {
		return 0
	}
	if idx >= n {
		return n - 1
	}
	return idx
}

func pick[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}
