// Package memory is the page of what Orb knows: facts it remembers about the
// user and their work, and what it borrowed from the user's other agents —
// tool servers, skills and instructions — with what is still there to borrow.
package memory

import (
	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/entities/agent"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// Render draws the page.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store) {
	cat := store.Copy()
	s := store.State
	kit.Page(c, t, cat.Text(copy.MemoryTitle), "", nil, func() {
		kit.Group(c, t, cat.Text(copy.MemoryFacts), func() {
			if len(s.Facts) == 0 {
				kit.Card(c, t).Children(func() { kit.EmptyNote(c, t, cat.Text(copy.MemoryFactsEmpty), "") })
				return
			}
			kit.Rows(c, t, func() {
				for _, f := range s.Facts {
					f := f
					r := kit.Row(c.Key(f.ID)).Transition(kit.Enter)
					r.Children(func() {
						ui.Text(c, f.Text).FontSize(theme.Body + 1).TextColor(t.Text).LineHeight(1.45).Grow(1).Selectable()
						ui.Text(c, kit.Since(cat, f.At)).FontSize(theme.Caption).TextColor(t.Faint)
						del := kit.Ghost(c, t, icons.X, cat.Text(copy.MemoryForget)).OnClick(func() { _ = store.Orb.Forget(f.ID) })
						del.Opacity(del.AnimateTo("shown", pick(r.Hovered() || del.Focused(), float32(1), 0), theme.Quick))
					})
				}
			})
		})
		Borrowables(c, t, store, cat, true)
	})
}

// Borrowables lists other agents' configuration by kind, with a borrow
// action for each item still left; onboarding shows the same list.
func Borrowables(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, rescan bool) {
	items := store.State.Borrowables
	kinds := []struct {
		kind  domain.BorrowKind
		title copy.Key
		icon  *ui.SVG
	}{
		{domain.BorrowMCP, copy.BorrowMCP, icons.Radio},
		{domain.BorrowSkill, copy.BorrowSkill, icons.WandSparkles},
		{domain.BorrowRule, copy.BorrowRule, icons.File},
	}
	ui.Column(c).FillWidth().Gap(theme.GapRelated).Children(func() {
		ui.Row(c).FillWidth().PaddingX(4).AlignItems(ui.Center).Children(func() {
			kit.SectionTitle(c, t, cat.Text(copy.MemoryBorrowed)).Grow(1)
			if rescan {
				kit.Ghost(c, t, icons.RefreshCw, cat.Text(copy.MemoryScan)).OnClick(store.Orb.ScanBorrowables)
			}
		})
		if len(items) == 0 {
			kit.Card(c, t).Children(func() { kit.EmptyNote(c, t, cat.Text(copy.MemoryBorrowedNo), "") })
			return
		}
		kit.Rows(c, t, func() {
			for _, k := range kinds {
				var group []domain.Borrowable
				for _, b := range items {
					if b.Kind == k.kind {
						group = append(group, b)
					}
				}
				if len(group) == 0 {
					continue
				}
				ui.Column(c.Key(k.kind)).FillWidth().Padding(12, 16).Gap(10).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, k.icon).Size(14, 14).TextColor(t.Muted)
						ui.Text(c, cat.Text(k.title)).FontSize(theme.Body).FontWeight(500).TextColor(t.Text)
					})
					for _, b := range group {
						item(c.Key(b.ID), t, store, cat, b)
					}
				})
			}
		})
	})
}

func item(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, b domain.Borrowable) {
	ui.Row(c).FillWidth().Gap(10).MinHeight(36).AlignItems(ui.Center).Children(func() {
		agent.Tile(c, t, b.Origin, 22).Tooltip(agent.Name(store.State.Agents, b.Origin))
		ui.Column(c).Grow(1).Gap(1).Children(func() {
			ui.Text(c, b.Name).FontSize(theme.Body).TextColor(t.Text).SingleLine()
			sub := b.Summary
			if b.Conflict != "" {
				sub = cat.Format(copy.BorrowConflict, b.Conflict)
			}
			if sub != "" {
				ui.Text(c, sub).Font(theme.MonoFont).FontSize(theme.Caption).TextColor(t.Faint).SingleLine().Ellipsis("…")
			}
		})
		if b.Borrowed {
			ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.Check).Size(13, 13).TextColor(t.Success)
				ui.Text(c, cat.Text(copy.BorrowDone)).FontSize(theme.Caption + 0.5).TextColor(t.Muted)
			})
			return
		}
		sunbeam.Button(c, cat.Text(copy.BorrowAction)).Height(30).OnClick(func() { _ = store.Orb.Borrow([]string{b.ID}) })
	})
}

func pick[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}
