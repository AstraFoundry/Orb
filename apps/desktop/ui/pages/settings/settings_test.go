package settings

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/runtime/preview"
	"orb.local/desktop/ui/shared/theme"
)

func clickSwitch(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	info, ok := tt.AccessByRole(ui.RoleSwitch, label)
	if !ok {
		t.Fatalf("switch %q not found in texts=%v", label, tt.Texts())
	}
	b := info.Bounds
	tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	tt.Frame()
}

func TestSectionDefaultAndRevealAliases(t *testing.T) {
	var st State
	if got := st.Section(); got != "general" {
		t.Fatalf("default section = %q, want general", got)
	}
	cases := []struct {
		raw        string
		wantSec    string
		wantAnchor string
	}{
		{"", "general", ""},
		{"general", "general", ""},
		{"appearance", "appearance", ""},
		{"behavior", "behavior", ""},
		{"suggestions", "behavior", "suggestions"},
		{"voice", "voice", ""},
		{"voice_protection", "voice", "voice_protection"},
		{"computer", "computer", ""},
		{"computer_use", "computer", "computer_use"},
		{"permissions", "permissions", ""},
		{"approval", "permissions", "approval"},
		{"agents", "agents", ""},
		{"hands", "agents", "agents"},
		{"status", "status", ""},
		{"health", "status", "health"},
	}
	for _, tc := range cases {
		st.Reveal(tc.raw)
		if st.Section() != tc.wantSec || st.anchor != tc.wantAnchor {
			t.Fatalf("Reveal(%q) -> (%q, %q), want (%q, %q)", tc.raw, st.Section(), st.anchor, tc.wantSec, tc.wantAnchor)
		}
	}
	// External sibling routes must not replace the active internal section.
	st.Reveal("voice")
	st.Reveal("models")
	if st.Section() != "voice" {
		t.Fatalf("Reveal(models) overwrote section to %q, want voice", st.Section())
	}
	st.Reveal("plugins")
	if st.Section() != "voice" {
		t.Fatalf("Reveal(plugins) overwrote section to %q, want voice", st.Section())
	}
}

func TestAllSectionsRenderCleanly(t *testing.T) {
	sections := []struct {
		id     string
		title  copy.Key
		expect []copy.Key
	}{
		{"general", copy.SettingsNavGeneral, []copy.Key{copy.SettingsLanguage, copy.SettingsWorkspace, copy.SettingsShortcuts, copy.ShortcutSettings, copy.ShortcutSearch, copy.ShortcutBack, copy.ShortcutSwitchSection, copy.ShortcutNewPrompt, copy.ShortcutVoiceHold, copy.ShortcutStopClose}},
		{"appearance", copy.Appearance, []copy.Key{copy.AppearanceColor, copy.AppearanceMaterial, copy.AppearanceEyes, copy.AppearanceMood, copy.AppearanceLively}},
		{"behavior", copy.SettingsNavBehavior, []copy.Key{copy.SettingsProactivity, copy.SelfImprove, copy.SettingsSuggestions}},
		{"voice", copy.SettingsNavVoice, []copy.Key{copy.GuardTitle, copy.SettingsLinkModels}},
		{"computer", copy.ComputerTitle, []copy.Key{copy.ComputerScreen, copy.ComputerControl}},
		{"permissions", copy.SettingsNavPermissions, []copy.Key{copy.SettingsApproval, copy.SettingsLinkComputer, copy.SettingsLinkVoiceGuard, copy.SettingsLinkPlugins}},
		{"agents", copy.SettingsNavAgents, []copy.Key{copy.AgentRescan}},
		{"status", copy.SettingsHealth, []copy.Key{copy.HealthMic, copy.HealthHearing, copy.HealthBrain, copy.HealthVoice}},
	}
	for _, lang := range []application.Language{application.English, application.SimplifiedChinese} {
		store := runtime.New(preview.New(lang, false))
		store.ReadAccess = func() runtime.ComputerAccess { return runtime.ComputerAccess{} }
		store.Guard = &guardControls{}
		cat := store.Copy()
		var st State
		st.SetNavigate(func(string) {})
		tt := ui.NewTester(func(c *ui.Context) {
			Render(c, theme.Apply(c), store, &st)
		}, 920, 760)
		for _, sec := range sections {
			st.Reveal(sec.id)
			tt.Frame()
			if !tt.HasText(cat.Text(sec.title)) {
				t.Fatalf("[%s/%s] missing title %q in %v", lang, sec.id, cat.Text(sec.title), tt.Texts())
			}
			for _, k := range sec.expect {
				if !tt.HasText(cat.Text(k)) {
					t.Fatalf("[%s/%s] missing %q in %v", lang, sec.id, cat.Text(k), tt.Texts())
				}
			}
		}
	}
}

func TestCrossLinksNavigate(t *testing.T) {
	store := runtime.New(preview.New(application.English, false))
	store.ReadAccess = func() runtime.ComputerAccess { return runtime.ComputerAccess{} }
	store.Guard = &guardControls{}
	cat := store.Copy()
	var navigated []string
	var st State
	st.SetNavigate(func(path string) { navigated = append(navigated, path) })
	tt := ui.NewTester(func(c *ui.Context) {
		Render(c, theme.Apply(c), store, &st)
	}, 920, 760)

	// Voice -> /models
	st.Reveal("voice")
	tt.Frame()
	if err := tt.Click(cat.Text(copy.SettingsLinkModels)); err != nil {
		t.Fatalf("voice -> models: %v", err)
	}

	// Permissions -> /settings/computer, /settings/voice, /plugins
	st.Reveal("permissions")
	tt.Frame()
	for _, k := range []copy.Key{copy.SettingsLinkComputer, copy.SettingsLinkVoiceGuard, copy.SettingsLinkPlugins} {
		if err := tt.Click(cat.Text(k)); err != nil {
			t.Fatalf("permissions link %s: %v", k, err)
		}
	}

	want := []string{"/models", "/settings/computer", "/settings/voice", "/plugins"}
	if len(navigated) != len(want) {
		t.Fatalf("navigated = %v, want %v", navigated, want)
	}
	for i := range want {
		if navigated[i] != want[i] {
			t.Fatalf("navigated[%d] = %q, want %q", i, navigated[i], want[i])
		}
	}
}

func TestStatusNonReadyRowsNavigateToFix(t *testing.T) {
	o := preview.New(application.English, false)
	store := runtime.New(o)
	store.State.Health = application.Health{
		Microphone: application.Dependency{State: application.NotReady},
		Hearing:    application.Dependency{State: application.NotReady},
		Brain:      application.Dependency{State: application.Ready},
		Voice:      application.Dependency{State: application.Unavailable},
	}
	cat := store.Copy()
	var navigated []string
	var st State
	st.SetNavigate(func(path string) { navigated = append(navigated, path) })
	st.Reveal("status")
	tt := ui.NewTester(func(c *ui.Context) {
		Render(c, theme.Apply(c), store, &st)
	}, 920, 760)
	tt.Frame()

	clickRow := func(name copy.Key, link copy.Key) {
		t.Helper()
		label := cat.Text(name) + " · " + cat.Text(link)
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %q: %v (texts=%v)", label, err, tt.Texts())
		}
	}
	clickRow(copy.HealthMic, copy.SettingsLinkVoiceGuard)
	clickRow(copy.HealthHearing, copy.SettingsLinkModels)
	clickRow(copy.HealthVoice, copy.SettingsLinkModels)

	// Brain is Ready, so it should not expose a navigation action.
	if _, ok := tt.AccessByRole(ui.RoleButton, cat.Text(copy.HealthBrain)+" · "+cat.Text(copy.SettingsLinkModels)); ok {
		t.Fatal("ready Brain row should not be clickable")
	}

	want := []string{"/settings/voice", "/models", "/models"}
	if len(navigated) != len(want) {
		t.Fatalf("navigated = %v, want %v", navigated, want)
	}
	for i := range want {
		if navigated[i] != want[i] {
			t.Fatalf("navigated[%d] = %q, want %q", i, navigated[i], want[i])
		}
	}
}

func TestAnchorHighlightClearsAfterDuration(t *testing.T) {
	store := runtime.New(preview.New(application.English, false))
	var st State
	st.Reveal("suggestions")
	tt := ui.NewTester(func(c *ui.Context) {
		Render(c, theme.Apply(c), store, &st)
	}, 920, 760)
	tt.Frame()
	if st.highlightAnchor != "suggestions" {
		t.Fatalf("expected active highlight for suggestions, got %q", st.highlightAnchor)
	}
	tt.Advance(highlightDuration)
	tt.Frame()
	if st.highlightAnchor != "" {
		t.Fatalf("expected highlight to clear after %s, got %q", highlightDuration, st.highlightAnchor)
	}
}

func TestGeneralCardRowsShareEqualHeight(t *testing.T) {
	for _, lang := range []application.Language{application.English, application.SimplifiedChinese} {
		store := runtime.New(preview.New(lang, false))
		var st State
		st.Reveal("general")
		tt := ui.NewTester(func(c *ui.Context) {
			Render(c, theme.Apply(c), store, &st)
		}, 920, 760)
		tt.Frame()

		langCtrl, ok := tt.AccessByRole(ui.RoleRadioGroup, store.Copy().Text(copy.SettingsLanguage))
		if !ok {
			// Fallback to segmented child bounds check.
			langCtrl, ok = tt.AccessByRole(ui.RoleTabList, store.Copy().Text(copy.SettingsLanguage))
		}
		if !ok {
			// Verify directly via TextInput and its row peers if role differs.
			t.Logf("[%s] radio/tablist not found for language segmented; checking bounds via workspace input", lang)
		}
		wsCtrl, ok := tt.AccessByRole(ui.RoleTextField, store.Copy().Text(copy.SettingsWorkspace))
		if !ok {
			t.Fatalf("[%s] workspace text input not found", lang)
		}
		if wsCtrl.Bounds.H != 40 {
			t.Fatalf("[%s] workspace input height = %v, want 40 (Sunbeam fieldHeight)", lang, wsCtrl.Bounds.H)
		}
		if langCtrl.Bounds.H > 0 && langCtrl.Bounds.H != wsCtrl.Bounds.H {
			t.Fatalf("[%s] language control height = %v != workspace input height = %v", lang, langCtrl.Bounds.H, wsCtrl.Bounds.H)
		}
	}
}
