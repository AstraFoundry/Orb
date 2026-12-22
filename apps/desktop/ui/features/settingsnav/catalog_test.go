package settingsnav

import (
	"testing"

	"orb.local/desktop/ui/shared/copy"
)

func TestCatalogIntegrity(t *testing.T) {
	gs := Groups()
	ss := Sections()
	es := Entries()

	if len(gs) != 4 {
		t.Fatalf("expected 4 groups, got %d", len(gs))
	}
	if len(ss) != 10 {
		t.Fatalf("expected 10 sections, got %d", len(ss))
	}

	enCat := copy.For(string(copy.English))
	zhCat := copy.For(string(copy.Chinese))

	groupIDs := map[string]bool{}
	for _, g := range gs {
		if g.ID == "" || groupIDs[g.ID] {
			t.Errorf("invalid or duplicate group ID %q", g.ID)
		}
		groupIDs[g.ID] = true
		checkCopyPair(t, "group "+g.ID, g.TitleKey, enCat, zhCat)
	}

	sectionIDs := map[string]bool{}
	for _, s := range ss {
		if s.ID == "" || sectionIDs[s.ID] {
			t.Errorf("invalid or duplicate section ID %q", s.ID)
		}
		sectionIDs[s.ID] = true
		if !groupIDs[s.GroupID] {
			t.Errorf("section %q references unknown group %q", s.ID, s.GroupID)
		}
		if s.Icon == nil {
			t.Errorf("section %q missing icon", s.ID)
		}
		if !IsSettingsRoute(s.Route) {
			t.Errorf("section %q route %q is not recognized by IsSettingsRoute", s.ID, s.Route)
		}
		if got := ActiveSectionForPath(s.Route); got != s.ID {
			t.Errorf("ActiveSectionForPath(%q) = %q, want %q", s.Route, got, s.ID)
		}
		checkCopyPair(t, "section "+s.ID+" title", s.TitleKey, enCat, zhCat)
		if s.DescKey != "" {
			checkCopyPair(t, "section "+s.ID+" desc", s.DescKey, enCat, zhCat)
		}
	}

	// Keep zh-Hans "Hands" distinct from "Assistant" ("助手").
	if got := zhCat.Text(copy.SettingsNavAgents); got != "外部助手" {
		t.Errorf("zh agents title = %q, want 外部助手", got)
	}
	if got := zhCat.Text(copy.SettingsNavVoice); got != "语音" {
		t.Errorf("zh voice title = %q, want 语音", got)
	}

	entryIDs := map[string]bool{}
	for _, e := range es {
		if e.ID == "" || entryIDs[e.ID] {
			t.Errorf("invalid or duplicate entry ID %q", e.ID)
		}
		entryIDs[e.ID] = true
		if !sectionIDs[e.SectionID] {
			t.Errorf("entry %q references unknown section %q", e.ID, e.SectionID)
		}
		checkCopyPair(t, "entry "+e.ID+" title", e.TitleKey, enCat, zhCat)
		if e.DescKey != "" {
			checkCopyPair(t, "entry "+e.ID+" desc", e.DescKey, enCat, zhCat)
		}
	}

	// Returning cloned slices must prevent callers from mutating package state.
	ss[0].ID = "mutated"
	if got, ok := FindSection("general"); !ok || got.ID != "general" {
		t.Errorf("Sections() mutation leaked into FindSection")
	}
}

func checkCopyPair(t *testing.T, label string, key copy.Key, enCat, zhCat copy.Catalog) {
	t.Helper()
	if key == "" {
		t.Errorf("%s has empty copy key", label)
		return
	}
	en := enCat.Text(key)
	zh := zhCat.Text(key)
	if en == "" || en == string(key) {
		t.Errorf("%s missing EN translation for key %q", label, key)
	}
	if zh == "" || zh == string(key) {
		t.Errorf("%s missing zh-Hans translation for key %q", label, key)
	}
}

func TestResolveSection(t *testing.T) {
	cases := []struct {
		raw     string
		section string
		anchor  string
	}{
		{"", "general", ""},
		{"general", "general", ""},
		{"appearance", "appearance", ""},
		{"behavior", "behavior", ""},
		{"suggestions", "behavior", "suggestions"},
		{"voice", "voice", ""},
		{"voice_protection", "voice", "voice_protection"},
		{"models", "models", ""},
		{"computer", "computer", ""},
		{"computer_use", "computer", "computer_use"},
		{"permissions", "permissions", ""},
		{"approval", "permissions", "approval"},
		{"plugins", "plugins", ""},
		{"agents", "agents", ""},
		{"hands", "agents", "agents"},
		{"status", "status", ""},
		{"health", "status", "health"},
		{"  HEALTH ", "status", "health"},
		{"unknown", "general", ""},
	}
	for _, tc := range cases {
		sec, anchor := ResolveSection(tc.raw)
		if sec != tc.section || anchor != tc.anchor {
			t.Errorf("ResolveSection(%q) = (%q, %q), want (%q, %q)", tc.raw, sec, anchor, tc.section, tc.anchor)
		}
	}
}

func TestRouteHelpers(t *testing.T) {
	isSettings := map[string]bool{
		"/settings":             true,
		"/settings/":            true,
		"/settings/general":     true,
		"/settings/voice?tab=1": true,
		"/models":               true,
		"/models/openai":        true,
		"/plugins":              true,
		"/plugins/my-plugin":    true,
		"/settings-other":       false,
		"/models2":              false,
		"/pluginsx":             false,
		"/":                     false,
		"/feed":                 false,
		"/goals":                false,
		"/triggers":             false,
	}
	for path, want := range isSettings {
		if got := IsSettingsRoute(path); got != want {
			t.Errorf("IsSettingsRoute(%q) = %v, want %v", path, got, want)
		}
	}

	active := map[string]string{
		"/settings":            "general",
		"/settings/":           "general",
		"/settings/appearance": "appearance",
		"/settings/health":     "status",
		"/settings/hands#top":  "agents",
		"/models":              "models",
		"/models/deepseek":     "models",
		"/plugins":             "plugins",
		"/plugins/foo/bar":     "plugins",
		"/feed":                "",
		"/triggers":            "",
	}
	for path, want := range active {
		if got := ActiveSectionForPath(path); got != want {
			t.Errorf("ActiveSectionForPath(%q) = %q, want %q", path, got, want)
		}
	}
}
