package settingsnav

import (
	"image/color"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	nav "orb.local/desktop/ui/features/settingsnav"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/runtime/preview"
	"orb.local/desktop/ui/shared/theme"
)

func newStore(lang application.Language) *runtime.Store {
	o := preview.New(lang, false)
	o.Static = true
	s := runtime.New(o)
	s.Dispatch = func(fn func()) {}
	return s
}

func TestEmptyQueryRendersGroupsAndSections(t *testing.T) {
	store := newStore(application.English)
	cat := store.Copy()
	var ctrl Controller
	tt := ui.NewTester(func(c *ui.Context) {
		Render(c, theme.Apply(c), store, Props{
			Path:         "/settings/general",
			Controller:   &ctrl,
			BadgePlugins: 7,
		})
	}, 260, 800)
	tt.Frame()

	for _, g := range nav.Groups() {
		want := strings.ToUpper(cat.Text(g.TitleKey))
		if !tt.HasText(want) {
			t.Errorf("missing group header %q", want)
		}
	}
	for _, sec := range nav.Sections() {
		want := cat.Text(sec.TitleKey)
		if !tt.HasText(want) {
			t.Errorf("missing section %q (%s)", want, sec.ID)
		}
	}
	if !tt.HasText("7") {
		t.Errorf("missing plugins badge count 7")
	}
	if !tt.HasText(cat.Text(copy.SettingsNavBack)) {
		t.Errorf("missing Back button")
	}
}

func TestEmptyQueryChinese(t *testing.T) {
	store := newStore(application.SimplifiedChinese)
	cat := store.Copy()
	var ctrl Controller
	tt := ui.NewTester(func(c *ui.Context) {
		Render(c, theme.Apply(c), store, Props{
			Path:              "/settings/computer",
			Controller:        &ctrl,
			AttentionComputer: true,
			AttentionStatus:   true,
			AttentionVoice:    true,
		})
	}, 260, 800)
	tt.Frame()

	for _, g := range nav.Groups() {
		want := cat.Text(g.TitleKey)
		if !tt.HasText(want) {
			t.Errorf("missing zh group header %q", want)
		}
	}
	for _, sec := range nav.Sections() {
		want := cat.Text(sec.TitleKey)
		if !tt.HasText(want) {
			t.Errorf("missing zh section %q (%s)", want, sec.ID)
		}
	}
}

func TestActiveHighlightForRoutes(t *testing.T) {
	store := newStore(application.English)
	cat := store.Copy()
	for _, tc := range []struct {
		path string
		want copy.Key
	}{
		{"/settings/computer", copy.ComputerTitle},
		{"/models", copy.NavModels},
		{"/plugins", copy.NavPlugins},
		{"/plugins/focus-timer", copy.NavPlugins},
	} {
		var ctrl Controller
		tt := ui.NewTester(func(c *ui.Context) {
			Render(c, theme.Apply(c), store, Props{
				Path:       tc.path,
				Controller: &ctrl,
			})
		}, 260, 800)
		tt.Frame()
		info, ok := tt.Access(cat.Text(tc.want))
		if !ok {
			t.Fatalf("%s: missing accessible node for %q", tc.path, cat.Text(tc.want))
		}
		if info.Current != ui.CurrentPage {
			t.Errorf("%s: active item %q has Current=%v, want CurrentPage", tc.path, cat.Text(tc.want), info.Current)
		}
	}
}

func TestSearchResultsEmptyStateAndClear(t *testing.T) {
	store := newStore(application.English)
	cat := store.Copy()
	var ctrl Controller
	var gotSec, gotAnchor string
	tt := ui.NewTester(func(c *ui.Context) {
		Render(c, theme.Apply(c), store, Props{
			Path:       "/settings/general",
			Controller: &ctrl,
			OnSelect: func(sec, anchor string) {
				gotSec, gotAnchor = sec, anchor
			},
		})
	}, 260, 800)

	// Matching query renders ranked entries and auto-highlights index 0.
	ctrl.Query = "language"
	tt.Frame()
	hits := nav.Search("language", cat.Lang)
	if len(hits) == 0 {
		t.Fatal("expected search hits for 'language'")
	}
	if !tt.HasText(cat.Text(hits[0].Entry.TitleKey)) {
		t.Errorf("missing top hit title %q", cat.Text(hits[0].Entry.TitleKey))
	}
	if ctrl.Selected != 0 {
		t.Errorf("expected Selected=0 after query change, got %d", ctrl.Selected)
	}

	// Clicking search result fires OnSelect with section and anchor.
	if err := tt.Click(cat.Text(hits[0].Entry.TitleKey)); err != nil {
		t.Fatalf("click top hit: %v", err)
	}
	if gotSec != hits[0].Section.ID || gotAnchor != hits[0].Entry.AnchorID {
		t.Errorf("got OnSelect(%q, %q), want (%q, %q)", gotSec, gotAnchor, hits[0].Section.ID, hits[0].Entry.AnchorID)
	}

	// Non-matching query shows empty state + Clear button.
	ctrl.Query = "zzznomatchxyz"
	ctrl.Selected = 3
	tt.Frame()
	if ctrl.Selected != 0 {
		t.Errorf("expected Selected clamped to 0, got %d", ctrl.Selected)
	}
	wantEmpty := cat.Format(copy.SettingsSearchEmpty, "zzznomatchxyz")
	if !tt.HasText(wantEmpty) {
		t.Errorf("missing empty state %q", wantEmpty)
	}

	// Clear button resets query & selection and restores directory.
	if err := tt.Click(cat.Text(copy.SettingsSearchClear)); err != nil {
		t.Fatalf("click clear button: %v", err)
	}
	tt.Frame()
	if ctrl.HasQuery() || ctrl.Query != "" || ctrl.Selected != 0 {
		t.Errorf("Clear button left Query=%q Selected=%d", ctrl.Query, ctrl.Selected)
	}
	if !tt.HasText(cat.Text(copy.SettingsNavGeneral)) {
		t.Errorf("directory not restored after clear")
	}
}

func TestSearchKeyboardNavigationAndCallbacks(t *testing.T) {
	store := newStore(application.English)
	cat := store.Copy()
	var ctrl Controller
	backed := 0
	var gotSec, gotAnchor string
	tt := ui.NewTester(func(c *ui.Context) {
		Render(c, theme.Apply(c), store, Props{
			Path:       "/settings/general",
			Controller: &ctrl,
			OnBack:     func() { backed++ },
			OnSelect: func(sec, anchor string) {
				gotSec, gotAnchor = sec, anchor
			},
		})
	}, 260, 800)
	tt.Frame()

	// Back button fires OnBack.
	if err := tt.Click(cat.Text(copy.SettingsNavBack)); err != nil {
		t.Fatalf("click Back: %v", err)
	}
	if backed != 1 {
		t.Fatalf("OnBack count = %d, want 1", backed)
	}

	// Section row click fires OnSelect(sec.ID, "").
	if err := tt.Click(cat.Text(copy.SettingsNavVoice)); err != nil {
		t.Fatalf("click Voice: %v", err)
	}
	if gotSec != "voice" || gotAnchor != "" {
		t.Fatalf("got OnSelect(%q, %q), want (voice, \"\")", gotSec, gotAnchor)
	}

	// RequestFocus focuses the search input; ArrowDown + Enter activates hit #1.
	ctrl.RequestFocus()
	tt.Frame()
	tt.Frame()
	if !tt.Focused(cat.Text(copy.SettingsSearchPlaceholder)) {
		t.Fatalf("search input did not receive focus after RequestFocus")
	}
	ctrl.Query = "mic"
	tt.Frame()
	hits := nav.Search("mic", cat.Lang)
	if len(hits) < 2 {
		t.Fatalf("expected at least 2 hits for 'mic', got %d", len(hits))
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if ctrl.Selected != 1 {
		t.Fatalf("after ArrowDown, Selected = %d, want 1", ctrl.Selected)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if gotSec != hits[1].Section.ID || gotAnchor != hits[1].Entry.AnchorID {
		t.Fatalf("after Enter, got OnSelect(%q, %q), want (%q, %q)", gotSec, gotAnchor, hits[1].Section.ID, hits[1].Entry.AnchorID)
	}

	// ClearSearch resets query and selection directly.
	ctrl.ClearSearch()
	if ctrl.HasQuery() || ctrl.Query != "" || ctrl.Selected != 0 {
		t.Fatalf("ClearSearch left Query=%q Selected=%d", ctrl.Query, ctrl.Selected)
	}
}

func TestSearchFocusHasNoYellowRing(t *testing.T) {
	store := newStore(application.English)
	cat := store.Copy()
	placeholder := cat.Text(copy.SettingsSearchPlaceholder)

	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			var ctrl Controller
			var tokens theme.Tokens
			tt := ui.NewTester(func(c *ui.Context) {
				tokens = theme.Apply(c)
				Render(c, tokens, store, Props{
					Path:       "/settings/general",
					Controller: &ctrl,
				})
			}, 260, 800)
			tt.SetDark(dark)
			tt.Frame()

			ctrl.RequestFocus()
			tt.Frame()
			tt.Frame()
			if !tt.Focused(placeholder) {
				t.Fatalf("search input did not receive focus")
			}

			r, ok := tt.Find(placeholder)
			if !ok {
				t.Fatalf("missing bounds for search input %q", placeholder)
			}
			img := tt.Image()
			accent := tokens.Accent
			isYellow := func(c color.RGBA) bool {
				return c.R >= accent.R-10 && c.G >= accent.G-15 && c.B <= 40 && c.A > 200
			}
			// Scan bands just above and below the focused search box where a 2-DIP
			// shadow halo would appear (avoiding the interior text caret).
			b := img.Bounds()
			yTopMin, yTopMax := max(b.Min.Y, int(r.Y)-5), max(b.Min.Y, int(r.Y)-1)
			yBotMin, yBotMax := min(b.Max.Y-1, int(r.Y+r.H)+1), min(b.Max.Y-1, int(r.Y+r.H)+5)
			for x := b.Min.X; x < b.Max.X; x++ {
				for _, span := range [][2]int{{yTopMin, yTopMax}, {yBotMin, yBotMax}} {
					for y := span[0]; y <= span[1]; y++ {
						px := img.RGBAAt(x, y)
						if isYellow(px) {
							t.Fatalf("found yellow focus halo pixel %v at (%d,%d) around search input %+v", px, x, y, r)
						}
					}
				}
			}
		})
	}
}
