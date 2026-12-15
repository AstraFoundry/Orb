package home

import (
	"strings"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
	"orb.local/desktop/ui/widgets/composer"
)

// Keep an unrelated draft out of the request and restore it on send or cancel.
func (st *State) EditFeed(cat copy.Catalog, suggestion string) {
	if st.savedComposer == nil {
		prior := st.Composer
		st.savedComposer = &prior
	}
	st.Composer = composer.State{Draft: cat.Text("reader.editPrompt") + strings.TrimSpace(suggestion)}
	st.Composer.Focus()
}

func (st *State) CancelFeedEdit() {
	if st.savedComposer == nil {
		return
	}
	st.Composer = *st.savedComposer
	st.savedComposer = nil
	st.Composer.Focus()
}

func feedReview(c *ui.Context, t theme.Tokens, s *runtime.Store, st *State) {
	cat := s.Copy()
	if st.savedComposer != nil && st.savedComposer.Draft != "" {
		kit.Chip(c, t, icons.X, cat.Text("reader.restoreDraft"), st.CancelFeedEdit).AlignSelf(ui.Start).Label(cat.Text("reader.restoreDraft"))
	}
	pending := s.FeedProposal
	if pending == nil {
		return
	}
	// As in the pinned Feed decision and plugin confirmation, Sunbeam owns
	// the raised material and button geometry. Home reserves yellow for Orb.
	actions := func() {
		ui.Row(c.Key("actions")).Shrink(0).Gap(theme.GapRelated).Justify(ui.End).Children(func() {
			cancel, apply := cat.Text("reader.cancel"), cat.Text("reader.applyFeed")
			sunbeam.GhostButton(c, cancel).Label(cancel).Disabled(pending.Saving).OnClick(func() { s.FeedProposal = nil })
			sunbeam.Button(c, apply).Label(apply).Disabled(pending.Saving).OnClick(s.ApplyFeedProposal)
		})
	}
	labels := make([]string, len(pending.Rules))
	inline := len(labels) == 1 && !pending.Replace
	for i, rule := range pending.Rules {
		labels[i] = cat.Text(copy.Key("reader.rule_"+rule.Kind)) + " · " + rule.Value
		if inline {
			// Reserve the remaining width for both localized buttons.
			width, _ := c.MeasureText(0, ui.Span{Text: labels[i], Size: theme.Body, Weight: 500})
			inline = width <= 204
		}
	}
	rules := func() {
		if pending.Replace {
			ui.Text(c, cat.Text("reader.replace")).FontSize(theme.Body).FontWeight(600).TextColor(t.Text)
		}
		for i, rule := range pending.Rules {
			ui.Column(c).Gap(2).Children(func() {
				ui.Text(c, labels[i]).FontSize(theme.Body).FontWeight(500).TextColor(t.Text).LineHeight(1.4)
				if !rule.Until.IsZero() {
					ui.Text(c, cat.Text("reader.until")+" "+rule.Until.Local().Format("2006-01-02 15:04")).FontSize(theme.Caption).TextColor(t.Muted)
				}
			})
		}
	}
	sunbeam.Panel(c.Key("feed-review"), func() {
		if inline {
			ui.Row(c).Wrap().Justify(ui.End).AlignItems(ui.Center).Gap(theme.GapRelated).Children(func() {
				ui.Column(c).Grow(1).MinWidth(150).PaddingX(theme.GapRelated).Children(rules)
				actions()
			})
			return
		}
		ui.Scroll(c).MinWidth(280).MaxHeight(128).Children(func() {
			ui.Column(c).FillWidth().Padding(theme.GapRelated).Gap(theme.GapRelated).Children(rules)
		})
		actions()
	}).AlignSelf(ui.Center).MaxWidth(460)
}
