package settings

import (
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/runtime/preview"
	"orb.local/desktop/ui/shared/theme"
	"orb.local/desktop/ui/shared/typography"
)

func init() { typography.Register() }

func TestSettingsSuggestionsAddRemoveAndReset(t *testing.T) {
	orb := preview.New(application.English, true)
	orb.Static = true
	store := runtime.New(orb)
	store.Dispatch = func(fn func()) { fn() }
	sync := func() { store.State = orb.Snapshot() }
	sync()

	var st suggestionsState
	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		suggestions(c, theme.Resolve(c), store, &st)
	}, 760, 600)

	// Add a fourth starter prompt.
	st.adding = "  Summarize today's commits  "
	tt.Frame()
	if err := tt.Click(store.Copy().Text(copy.SuggestionsAdd)); err != nil {
		t.Fatalf("click add: %v", err)
	}
	sync()
	cat := store.Copy()
	want := []string{
		cat.Text(copy.Suggest1),
		cat.Text(copy.Suggest2),
		cat.Text(copy.Suggest3),
		"Summarize today's commits",
	}
	if !reflect.DeepEqual(store.State.Settings.Suggestions, want) {
		t.Fatalf("after add = %#v, want %#v", store.State.Settings.Suggestions, want)
	}

	// Reset restores built-in defaults (empty Suggestions).
	tt.Frame()
	if err := tt.Click(cat.Text(copy.SuggestionsReset)); err != nil {
		t.Fatalf("click reset: %v", err)
	}
	sync()
	if store.State.Settings.Suggestions != nil {
		t.Fatalf("after reset = %#v, want nil", store.State.Settings.Suggestions)
	}
}
