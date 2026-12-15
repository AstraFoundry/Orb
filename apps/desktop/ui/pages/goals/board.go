package goals

import (
	"crypto/rand"
	"github.com/egoist/mygo/ui"
	"orb.local/core/goal"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
	"strconv"
)

func (r *doc) board() {
	c, t, b, st := r.c, r.t, r.d.Board, r.st
	label := func(k string) string { return r.cat.Text(copy.Key("work." + k)) }
	command := func(op, card, value string) {
		st.EditOp, st.EditCard, st.PlanDraft, st.Base = op, card, value, b.Revision
	}
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "v"+strconv.FormatInt(b.Revision, 10)).TextColor(t.Muted).FontSize(theme.Caption)
		filterChip(c, t, label("title"), false, func() { command("title", "", b.Title) })
		filterChip(c, t, label("criteria"), false, func() { command("criteria", "", b.Criteria) })
		filterChip(c, t, label("next"), false, func() { command("next", "", b.Next) })
		filterChip(c, t, label("add"), false, func() { command("add", "manual-"+rand.Text(), "") })
	})
	if r.store.GoalsStatus.Stale {
		ui.Text(c, label("stale")).TextColor(t.Warning)
	}
	if st.EditOp != "" {
		ui.Row(c).FillWidth().Gap(6).Children(func() {
			if st.EditOp == "move" {
				for _, lane := range []string{"backlog", "in-progress", "waiting", "done"} {
					filterChip(c, t, label(lane), st.PlanDraft == lane, func() { st.PlanDraft = lane })
				}
			} else {
				ui.TextInput(c, &st.PlanDraft).Grow(1).Height(32).TextColor(t.Text).Placeholder(label(st.EditOp))
			}
			filterChip(c, t, label("save"), true, func() {
				cmd := goal.Change{Op: st.EditOp, RequestID: rand.Text(), Value: st.PlanDraft, CardID: st.EditCard, Base: st.Base}
				do(r.store, st, func(p runtime.SurfaceProvider) error {
					provider, ok := p.(runtime.BoardProvider)
					if !ok {
						return goal.ErrInvalid
					}
					_, err := provider.ChangeBoard(r.d.ID, cmd)
					if err == nil {
						r.store.Apply(func() {
							if st.PlanDraft == cmd.Value {
								st.EditOp = ""
							}
						})
					}
					return err
				})
			})
			filterChip(c, t, label("cancel"), false, func() { st.EditOp = "" })
		})
	}
	if b.Criteria != "" {
		ui.Text(c, b.Criteria).FontSize(theme.Body).TextColor(t.Muted)
	}
	if b.Next != "" {
		ui.Text(c, b.Next).FontSize(theme.Body).TextColor(t.Text)
	}
	for _, lane := range []goal.Lane{goal.Backlog, goal.InProgress, goal.Waiting, goal.Done} {
		ui.Row(c.Key(string(lane))).FillWidth().AlignItems(ui.Start).Gap(12).Children(func() {
			ui.Text(c, label(string(lane))).Width(88).FontWeight(600).FontSize(theme.Body).TextColor(t.Muted)
			ui.Column(c).Grow(1).Gap(6).Children(func() {
				for _, card := range b.Cards {
					if card.Lane != lane || card.Removed {
						continue
					}
					kit.Card(c.Key(card.ID), t).Padding(10).FillWidth().Gap(5).Children(func() {
						ui.Text(c, card.Title).FontWeight(600).TextColor(t.Text)
						if card.Note != "" {
							ui.Text(c, card.Note).TextColor(t.Muted)
						}
						ui.Row(c).Gap(6).Children(func() {
							filterChip(c, t, label("reply"), st.CardID == card.ID, func() { st.CardID = card.ID; st.CardTitle = card.Title; st.ReplyTo = "" })
							filterChip(c, t, label("title"), false, func() { command("title", card.ID, card.Title) })
							filterChip(c, t, label("note"), false, func() { command("next", card.ID, card.Note) })
							if len(card.Tasks) == 0 {
								filterChip(c, t, label("move"), false, func() { command("move", card.ID, string(card.Lane)) })
							}
						})
					})
				}
			})
		})
	}
	for _, result := range r.d.Results {
		key := "result:" + r.d.ID + ":" + result.ID
		filterChip(c, t, label("results")+" · "+kit.Since(r.cat, result.At), st.open[key], func() {
			if st.open == nil {
				st.open = map[string]bool{}
			}
			st.open[key] = !st.open[key]
			if st.open[key] && result.Managed {
				r.store.ExpandResult(r.d.ID, result, func(body string) {
					if st.resultBodies == nil {
						st.resultBodies = map[string]string{}
					}
					st.resultBodies[key] = body
				})
			}
		})
		if st.open[key] {
			body, ok := st.resultBodies[key]
			if !ok {
				body = result.Body
			}
			ui.Text(c, body).TextColor(t.Text).FontSize(theme.Body)
		}
	}
}
