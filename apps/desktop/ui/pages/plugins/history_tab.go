package plugins

import (
	"strings"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/entities/plugin"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// history is the History tab: every change to Orb, newest first, the
// user's and Orb's own alike. Orb's say why and how the change did on its
// checks; each can be undone while nothing later depends on it. Undoing
// adds a change: the history only grows.
func history(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, props Props) {
	changes := store.State.Changes
	if len(changes) == 0 {
		kit.Card(c, t).Children(func() {
			kit.EmptyNote(c, t, cat.Text(copy.HistoryEmpty), cat.Text(copy.HistoryEmptyDetail))
		})
		return
	}
	kit.Rows(c, t, func() {
		for _, ch := range changes {
			change(c.Key(string(ch.ID)), t, store, cat, props, ch)
		}
	})
}

func changeIcon(k domain.ChangeKind) *ui.SVG {
	switch k {
	case domain.ChangeInstalled:
		return icons.Plus
	case domain.ChangeEnabled, domain.ChangeDisabled:
		return icons.Power
	case domain.ChangeUpdated:
		return icons.RefreshCw
	case domain.ChangeRollback:
		return icons.RotateCCW
	case domain.ChangeRemoved:
		return icons.Trash
	case domain.ChangeTuned:
		return icons.SlidersHorizontal
	case domain.ChangeAppearance:
		return icons.Palette
	}
	return icons.History
}

func change(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, props Props, ch domain.Change) {
	byOrb := ch.By == domain.PluginOrb
	r := kit.Row(c).AlignItems(ui.Start)
	r.Children(func() {
		ui.Box(c).Size(30, 30).Radius(9).Center().Background(t.Subtle).Children(func() {
			ui.Icon(c, changeIcon(ch.Kind)).Size(14, 14).TextColor(pick(ch.Undone != "", t.Faint, t.Text))
		})
		ui.Column(c).Grow(1).Shrink(1).Gap(3).Children(func() {
			title := ui.Text(c, ch.Title).FontSize(theme.Body + 1).FontWeight(500).TextColor(pick(ch.Undone != "", t.Muted, t.Text))
			if ch.Undone != "" {
				title.Strikethrough()
			}
			if ch.Why != "" {
				ui.Text(c, ch.Why).FontSize(theme.Body).TextColor(t.Muted).MaxLines(2).Ellipsis("…")
			}
			meta := []string{cat.Text(pick(byOrb, copy.HistoryOrb, copy.HistoryYou)), kit.Since(cat, ch.At)}
			if s := plugin.Score(cat, ch.Score); s != "" {
				meta = append(meta, s)
			}
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				if byOrb {
					ui.Icon(c, icons.Sparkles).Size(11, 11).TextColor(t.Faint)
				}
				ui.Text(c, strings.Join(meta, " · ")).FontSize(theme.Caption + 0.5).TextColor(t.Faint)
				// The plugin the change is about, when it is still here.
				if p, ok := store.Plugin(ch.Plugin); ok && ch.Kind != domain.ChangeRemoved {
					link := ui.ButtonBase(c).Label(p.Name).Cursor(ui.CursorPointer).OnClick(func() { props.Navigate(runtime.PluginPath(p.ID)) })
					link.Children(func() {
						ui.Text(c, "· "+p.Name).FontSize(theme.Caption + 0.5).TextColor(pick(link.Hovered(), t.Text, t.Muted))
					})
				}
			})
		})
		switch {
		case ch.Undone != "":
			sunbeam.Badge(c, cat.Text(copy.HistoryUndone))
		case ch.Undoable:
			undo := kit.Ghost(c, t, icons.Undo, cat.Text(copy.HistoryUndo)).OnClick(func() {
				if err := store.Orb.UndoChange(ch.ID); err != nil {
					c.AddToast(ui.Toast{Title: err.Error(), Type: "error"})
				}
			})
			undo.Opacity(undo.AnimateTo("shown", pick(r.Hovered() || undo.Focused(), float32(1), 0), theme.Quick))
		}
	})
}
