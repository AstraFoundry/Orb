package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/pages/plugins"
	"orb.local/desktop/ui/shared/runtime"
)

// TestPageTools drives the window as Orb would through its page tools
// (ADR 013): what each page tells, and its tools carried out.
func TestPageTools(t *testing.T) {
	a, orb := newApp(application.English, "/feed/p-upload-race")
	tt := ui.NewTester(a.View, 1280, 800)
	frame := func() {
		tt.Advance(time.Second)
		tt.Frame()
	}
	run := func(name, args string) domain.PageToolResult {
		t.Helper()
		page := a.Store.Page()
		res := a.Store.RunPageTool(domain.PageToolCall{Name: name, Args: json.RawMessage(args), Version: page.Version})
		frame()
		return res
	}
	tool := func(name string) (domain.PageTool, bool) {
		for _, x := range a.Store.Page().Tools {
			if x.Name == name {
				return x, true
			}
		}
		return domain.PageTool{}, false
	}
	frame()

	// An earlier delivery keeps its own ask and original handler.
	page := a.Store.Page()
	if page.Path != "/feed/p-upload-race" || !strings.Contains(string(page.Context), `"ask":"run-tests"`) {
		t.Fatalf("feed page: %s %s", page.Path, page.Context)
	}
	if orb.Snapshot().Page.Version != page.Version {
		t.Fatalf("the daemon has page %d, the window %d", orb.Snapshot().Page.Version, page.Version)
	}
	for _, name := range []string{"open", "filter", "answer_ask", "reply", "pin", "go_to"} {
		if _, ok := tool(name); !ok {
			t.Errorf("feed lacks %s", name)
		}
	}
	if x, _ := tool("answer_ask"); x.Risk != domain.PageWrite {
		t.Errorf("answer_ask risk %s", x.Risk)
	}

	// A call against an older page is refused.
	if res := a.Store.RunPageTool(domain.PageToolCall{Name: "go_to", Args: json.RawMessage(`{"section":"home"}`), Version: page.Version + 5}); res.OK {
		t.Fatal("a stale call ran")
	}

	// Answering the ask works as the tap does.
	if res := run("answer_ask", `{"ask":"run-tests","option":"allow"}`); !res.OK {
		t.Fatalf("answer_ask: %+v", res)
	}
	// The test store applies nothing on the main thread, so read the surface.
	if d, _ := orb.Surfaces().GetDetail("post", "p-upload-race"); d.Answers["run-tests"].Value != "allow" {
		t.Fatalf("answer not saved: %+v", d.Answers)
	}

	// A reader action can never settle a work decision.
	a.Navigate("/feed")
	frame()
	for _, name := range []string{"search", "view", "open"} {
		if _, ok := tool(name); !ok {
			t.Errorf("missing reader tool %s", name)
		}
	}
	for _, name := range []string{"answer_ask", "pin", "ask_review"} {
		if _, ok := tool(name); ok {
			t.Errorf("work tool leaked to reader: %s", name)
		}
	}
	// Moving about: a goal, then Plugins and its tabs.
	if res := run("go_to", `{"section":"goals"}`); !res.OK || a.Router.Path() != "/goals" {
		t.Fatalf("go_to goals: %+v %s", res, a.Router.Path())
	}
	frame()
	if res := run("open", `{"id":"g-dark-mode"}`); !res.OK || a.Router.Path() != "/goals/g-dark-mode" {
		t.Fatalf("open goal: %+v %s", res, a.Router.Path())
	}
	frame()
	if !strings.Contains(string(a.Store.Page().Context), `"branches"`) {
		t.Fatalf("goal page: %s", a.Store.Page().Context)
	}
	run("go_to", `{"section":"plugins"}`)
	frame()
	if res := run("switch_tab", `{"tab":"connectors"}`); !res.OK || a.plugins.Tab != plugins.TabConnectors {
		t.Fatalf("switch_tab: %+v", res)
	}
	if res := run("switch_tab", `{"tab":"history"}`); res.OK || a.plugins.Tab != plugins.TabConnectors {
		t.Fatalf("unexpected history navigation: %+v", res)
	}
	if _, ok := tool("undo_change"); ok {
		t.Error("Plugins still exposes undo_change")
	}
	if x, _ := tool("remove_connector"); x.Risk != domain.PageDestructive {
		t.Errorf("remove_connector risk %s", x.Risk)
	}
	if res := run("remove_connector", `{"name":"playwright"}`); !res.OK || len(orb.Snapshot().Connectors) != 2 {
		t.Fatalf("remove_connector: %+v", res)
	}
	if res := run("nope", `{}`); res.OK || res.Error == "" {
		t.Fatal("an unknown tool ran")
	}

	// Settings exposes starter prompts and lets Orb update or reset them.
	run("go_to", `{"section":"settings"}`)
	frame()
	if !strings.Contains(string(a.Store.Page().Context), `"suggestions"`) {
		t.Fatalf("settings context lacks suggestions: %s", a.Store.Page().Context)
	}
	if res := run("set_suggestions", `{"suggestions":["  Check CI  ","","Summarize PRs"]}`); !res.OK {
		t.Fatalf("set_suggestions: %+v", res)
	}
	if got := orb.Snapshot().Settings.Suggestions; len(got) != 2 || got[0] != "Check CI" || got[1] != "Summarize PRs" {
		t.Fatalf("saved suggestions: %#v", got)
	}
	if res := run("set_suggestions", `{"suggestions":[]}`); !res.OK || orb.Snapshot().Settings.Suggestions != nil {
		t.Fatalf("reset suggestions: %+v %#v", res, orb.Snapshot().Settings.Suggestions)
	}
}

func TestScreenPreferenceFromHome(t *testing.T) {
	a, o := newApp(application.English, "/")
	a.declarePage()
	p := a.Store.Page()
	res := a.Store.RunPageTool(domain.PageToolCall{Name: "set_visual", Version: p.Version, Args: json.RawMessage(`{"value":"on-demand"}`)})
	if !res.OK || o.Snapshot().Settings.Visual != "on-demand" || a.Router.Path() != "/" {
		t.Fatalf("Home screen setting: %+v", res)
	}
}

func TestGoToSettingsGroup(t *testing.T) {
	a, _ := newApp(application.English, "/")
	a.Store.ReadAccess = func() runtime.ComputerAccess {
		return runtime.ComputerAccess{ScreenRecording: true, Accessibility: true}
	}
	a.Store.SetComputerPolicy = func(bool, bool) { t.Fatal("navigation changed control policy") }
	a.Store.State.Settings.Visual = "on-demand"
	tt := ui.NewTester(a.View, 960, 620)
	frame := func() { tt.Advance(time.Second); tt.Frame() }
	frame()
	for _, tc := range []struct{ section, path, label string }{
		{"computer_use", "/settings/computer", "Computer control"},
		{"health", "/settings/status", "Status"},
		{"agents", "/settings/agents", "Hands"},
		{"voice_protection", "/settings/voice", "Voice protection"},
		{"computer_use", "/settings/computer", "Computer control"},
		{"appearance", "/settings/appearance", "Appearance"},
		{"suggestions", "/settings/behavior", "Starter prompts"},
		{"permissions", "/settings/permissions", "Permissions"},
		{"general", "/settings/general", "General"},
	} {
		page := a.Store.Page()
		res := a.Store.RunPageTool(domain.PageToolCall{Name: "go_to", Version: page.Version, Args: json.RawMessage(`{"section":"` + tc.section + `"}`)})
		frame()
		frame()
		r, ok := tt.Find(tc.label)
		if !res.OK || a.Router.Path() != tc.path || !ok || r.Y < 0 || r.Y+r.H > 620 {
			t.Fatalf("%s: %+v path=%s want=%s bounds=%+v found=%t", tc.section, res, a.Router.Path(), tc.path, r, ok)
		}
	}
}
