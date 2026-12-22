package settings

import (
	"strconv"
	"strings"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

type suggestionsState struct {
	drafts [application.MaxSuggestions]string
	synced [application.MaxSuggestions]string
	adding string
}

func defaultSuggestions(cat copy.Catalog) []string {
	return []string{cat.Text(copy.Suggest1), cat.Text(copy.Suggest2), cat.Text(copy.Suggest3)}
}

// suggestions edits the starter prompts shown on Home while the conversation
// is empty, with one-click reset back to the localized defaults.
func suggestions(c *ui.Context, t theme.Tokens, store *runtime.Store, st *suggestionsState) ui.Element {
	cat := store.Copy()
	custom := application.NormalizeSuggestions(store.State.Settings.Suggestions)
	shown := custom
	if len(shown) == 0 {
		shown = defaultSuggestions(cat)
	}
	save := func(next []string) {
		clean := application.NormalizeSuggestions(next)
		if clean == nil {
			clean = []string{}
		}
		st.synced = [application.MaxSuggestions]string{}
		_ = store.Orb.UpdateSettings(func(x *application.Settings) { x.Suggestions = clean })
	}

	var card ui.Element
	ui.Column(c).FillWidth().Gap(theme.GapRelated).Children(func() {
		ui.Row(c).FillWidth().PaddingX(4).AlignItems(ui.Center).Children(func() {
			kit.SectionTitle(c, t, cat.Text(copy.SettingsSuggestions)).Grow(1)
			if len(custom) > 0 {
				kit.Ghost(c.Key("reset-suggestions"), t, icons.RefreshCw, cat.Text(copy.SuggestionsReset)).OnClick(func() {
					*st = suggestionsState{}
					save(nil)
				})
			}
		})
		card = kit.Rows(c.Key("card-suggestions"), t, func() {
			for i, item := range shown {
				i, item := i, item
				if st.synced[i] != item {
					st.drafts[i] = item
					st.synced[i] = item
				}
				kit.Row(c.Key("suggest-row-" + strconv.Itoa(i))).Children(func() {
					commit := func() {
						val := strings.TrimSpace(st.drafts[i])
						if val == item {
							st.drafts[i] = item
							return
						}
						next := append([]string(nil), shown...)
						if val == "" {
							next = append(next[:i], next[i+1:]...)
						} else {
							next[i] = val
						}
						save(next)
					}
					in := ui.TextInput(c, &st.drafts[i]).Grow(1).Height(34).FontSize(theme.Body)
					in.OnSubmit(commit)
					sunbeam.Field(c, in)
					if strings.TrimSpace(st.drafts[i]) != item {
						kit.Ghost(c.Key("save"), t, icons.Check, cat.Text(copy.SuggestionsSave)).OnClick(commit)
					}
					kit.Ghost(c.Key("remove"), t, icons.Trash, cat.Text(copy.SuggestionsRemove)).OnClick(func() {
						next := append([]string(nil), shown[:i]...)
						next = append(next, shown[i+1:]...)
						save(next)
					})
				})
			}
			if len(shown) < application.MaxSuggestions {
				kit.Row(c.Key("suggest-add")).Children(func() {
					add := func() {
						val := strings.TrimSpace(st.adding)
						if val == "" {
							return
						}
						st.adding = ""
						next := append(append([]string(nil), shown...), val)
						save(next)
					}
					in := ui.TextInput(c, &st.adding).Placeholder(cat.Text(copy.SuggestionsHint)).Grow(1).Height(34).FontSize(theme.Body).PlaceholderColor(t.Faint)
					in.OnSubmit(add)
					sunbeam.Field(c, in)
					b := sunbeam.Button(c, cat.Text(copy.SuggestionsAdd)).Height(34)
					b.Disabled(strings.TrimSpace(st.adding) == "").OnClick(add)
				})
			}
		})
	})
	return card
}
