package app

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/surface"
	"orb.local/desktop/ui/pages/home"
	"orb.local/desktop/ui/pages/models"
	"orb.local/desktop/ui/pages/plugins"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/runtime/preview"
	"orb.local/desktop/ui/shared/theme"
	"orb.local/desktop/ui/shared/typography"
)

func newApp(lang application.Language, path string) (*App, *preview.Orb) {
	orb := preview.New(lang, false)
	orb.Static = true
	store := runtime.New(orb)
	store.Dispatch = func(fn func()) {}
	store.Surfaces = orb.Surfaces()
	if err := store.SyncSurfaces(); err != nil {
		panic(err)
	}
	return New(store, path), orb
}

// TestPagesBuild walks every page in both languages and both appearances.
func init() { typography.Register() }

func TestPagesBuild(t *testing.T) {
	for _, lang := range []application.Language{application.English, application.SimplifiedChinese} {
		a, _ := newApp(lang, "/")
		tt := ui.NewTester(a.View, 1280, 800)
		for _, p := range []string{"/", "/session/s-codex", "/goals/g-dark-mode", "/session/missing", "/feed", "/feed/p-upload-race", "/feed/p-ci-check", "/goals/g-upload-race", "/goals", "/goals/missing", "/feed/missing", "/feed", "/models", "/plugins", "/plugins/brief-replies", "/plugins/focus-timer", "/plugins/standup-notes", "/plugins/pr-radar", "/plugins/meeting-prep", "/plugins/orb.voice", "/plugins/missing", "/x/focus-timer/week", "/x/weather/today", "/x/missing", "/memory", "/triggers", "/settings"} {
			a.Navigate(p)
			tt.Advance(time.Second)
			tt.Frame()
		}
	}
}

// TestSectionsAreSeparate checks that the Feed and the Goals are two pages,
// each telling the shell its own section, and that links to work Orb handed
// off land on the goal it serves.
func TestSectionsAreSeparate(t *testing.T) {
	a, _ := newApp(application.English, "/")
	tt := ui.NewTester(a.View, 1280, 800)
	for _, step := range []struct {
		path, shown string
		focus       runtime.SurfaceTarget
	}{
		{"/feed", "/feed", runtime.SurfaceTarget{Kind: surface.Post}},
		{"/goals", "/goals", runtime.SurfaceTarget{Kind: surface.Goal}},
		{"/feed/story-cache", "/feed/story-cache", runtime.PostTarget("story-cache")},
		{"/feed/p-upload-race", "/feed/p-upload-race", runtime.PostTarget("p-upload-race")},
		{"/goals/g-dark-mode", "/goals/g-dark-mode", runtime.GoalTarget("g-dark-mode")},
		{"/session/s-codex", "/goals/g-upload-race", runtime.GoalTarget("g-upload-race")},
	} {
		a.Navigate(step.path)
		tt.Advance(time.Second)
		tt.Frame()
		if a.Store.Reading != (step.path == "/feed" || step.path == "/feed/story-cache") {
			t.Errorf("reader active on %s: %v", step.path, a.Store.Reading)
		}
		if got := a.Router.Path(); got != step.shown {
			t.Errorf("%s shows %s, want %s", step.path, got, step.shown)
		}
		if got := a.Store.SurfaceFocus(); got != step.focus {
			t.Errorf("%s focuses %+v, want %+v", step.path, got, step.focus)
		}
	}
	for _, p := range []string{"/feeds", "/goalsx", "/plugins"} {
		if _, ok := surfaceFocus(p); ok {
			t.Errorf("%s read as a stream", p)
		}
	}
}

// TestWaitingPluginOpensItsPost: a plugin waiting for the user links
// straight to the Feed post that asks, where the answer is given.
func TestWaitingPluginOpensItsPost(t *testing.T) {
	a, _ := newApp(application.English, "/plugins/pr-radar")
	tt := ui.NewTester(a.View, 1280, 800)
	tt.Advance(time.Second)
	tt.Frame()
	if err := tt.Click("Answer"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if got := a.Router.Path(); got != "/feed/p-plugin-pr-radar" {
		t.Fatalf("Answer went to %s", got)
	}
}

// TestSnapshots writes the main window's pages to ORB_SNAPSHOT when set.
func TestSnapshots(t *testing.T) {
	dir := os.Getenv("ORB_SNAPSHOT")
	if dir == "" {
		t.Skip("ORB_SNAPSHOT not set")
	}
	pages := []struct {
		name, path string
		lang       application.Language
		dark       bool
	}{
		{"home", "/", application.English, false},
		{"home-dark", "/", application.English, true},
		{"home-zh", "/", application.SimplifiedChinese, false},
		{"feed", "/feed", application.English, false},
		{"feed-dark", "/feed", application.English, true},
		{"feed-zh", "/feed", application.SimplifiedChinese, false},
		{"goals", "/goals", application.English, false},
		{"goal", "/goals/g-upload-race", application.English, false},
		{"goal-zh-dark", "/goals/g-dark-mode", application.SimplifiedChinese, true},
		{"models-llm", "/models", application.English, false},
		{"models-asr", "/models", application.English, false},
		{"models-tts", "/models", application.English, false},
		{"models-tts-zh", "/models", application.SimplifiedChinese, false},
		{"models-realtime", "/models", application.English, false},
		{"plugins", "/plugins", application.English, false},
		{"plugins-connectors-zh", "/plugins", application.SimplifiedChinese, false},
		{"plugins-connectors-dark", "/plugins", application.English, true},
		{"plugins-dark", "/plugins", application.English, true},
		{"plugins-zh", "/plugins", application.SimplifiedChinese, false},
		{"plugins-history", "/plugins", application.English, false},
		{"plugins-history-zh-dark", "/plugins", application.SimplifiedChinese, true},
		{"plugin-orb-made", "/plugins/brief-replies", application.English, false},
		{"plugin-user", "/plugins/focus-timer", application.English, false},
		{"plugin-user-dark", "/plugins/focus-timer", application.English, true},
		{"plugin-invalid", "/plugins/standup-notes", application.English, false},
		{"plugin-proposed-zh", "/plugins/pr-radar", application.SimplifiedChinese, false},
		{"plugin-draft", "/plugins/meeting-prep", application.English, false},
		{"plugin-draft-zh-dark", "/plugins/meeting-prep", application.SimplifiedChinese, true},
		{"plugin-builtin", "/plugins/orb.voice", application.English, false},
		{"plugin-page", "/x/focus-timer/week", application.English, false},
		{"plugin-page-zh-dark", "/x/focus-timer/week", application.SimplifiedChinese, true},
		{"plugin-page-off", "/x/weather/today", application.English, false},
		{"triggers", "/triggers", application.English, false},
		{"settings", "/settings", application.English, false},
		{"settings-zh-dark", "/settings", application.SimplifiedChinese, true},
		{"home-empty", "/", application.English, false},
		{"account-menu", "/", application.English, false},
		{"account-menu-zh-dark", "/", application.SimplifiedChinese, true},
	}
	only := os.Getenv("ORB_SNAPSHOT_ONLY")
	for _, p := range pages {
		if only != "" && only != p.name {
			continue
		}
		a, _ := newApp(p.lang, p.path)
		if p.path == "/settings" {
			a.Store.ReadAccess = func() runtime.ComputerAccess { return runtime.ComputerAccess{ScreenRecording: p.dark} }
		}
		if p.name == "settings-zh-dark" {
			a.Store.Guard = previewGuard{}
		}
		if p.name == "models-asr" {
			a.models.Tab = models.TabASR
		}
		if p.name == "models-tts" || p.name == "models-tts-zh" {
			a.models.Tab = models.TabTTS
		}
		if p.name == "models-realtime" {
			a.models.Tab = models.TabRealtime
		}
		if p.name == "plugins-connectors-zh" || p.name == "plugins-connectors-dark" {
			a.plugins.Tab = plugins.TabConnectors
		}
		if strings.HasPrefix(p.name, "plugins-history") {
			a.plugins.Tab = plugins.TabHistory
		}
		if p.name == "home-empty" {
			_ = a.Store.Orb.UpdateSettings(func(*application.Settings) {})
		}
		if strings.HasPrefix(p.name, "account-menu") {
			a.Store.Accounts = noAccounts{}
		}
		if p.name == "account-menu-zh-dark" {
			a.Store.Account = runtime.Account{Stage: runtime.AccountSignedIn, Name: "Alex Rivera", Email: "alex@example.com"}
		}
		tt := ui.NewTesterWith(a.View, 1280, 800, ui.TesterOptions{Dark: p.dark})
		if os.Getenv("ORB_SNAPSHOT_2X") == "1" {
			tt.SetScale(2)
		}
		for i := 0; i < 8; i++ {
			tt.Advance(200 * time.Millisecond)
			tt.Frame()
		}
		if strings.HasPrefix(p.name, "account-menu") {
			// Open the avatar menu at the sidebar's foot (ADR 025).
			tt.ClickAt(100, 770)
			for i := 0; i < 4; i++ {
				tt.Advance(200 * time.Millisecond)
				tt.Frame()
			}
		}
		f, err := os.Create(filepath.Join(dir, "app-"+p.name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}

// TestOrbFlight writes the Orb leaving Home for the feed and coming back, a
// frame every 60 ms, to ORB_SNAPSHOT when set.
func TestOrbFlight(t *testing.T) {
	dir := os.Getenv("ORB_SNAPSHOT")
	if dir == "" {
		t.Skip("ORB_SNAPSHOT not set")
	}
	a, _ := newApp(application.English, "/")
	tt := ui.NewTesterWith(a.View, 1280, 800, ui.TesterOptions{})
	for range 6 {
		tt.Advance(200 * time.Millisecond)
		tt.Frame()
	}
	shot := func(name string) {
		f, err := os.Create(filepath.Join(dir, "flight-"+name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	for _, leg := range []struct{ name, path string }{{"out", "/plugins"}, {"back", "/"}} {
		a.Navigate(leg.path)
		for i := range 8 {
			tt.Advance(60 * time.Millisecond)
			tt.Frame()
			if i%2 == 1 {
				shot(leg.name + "-" + string(rune('0'+i/2)))
			}
		}
	}
}

// TestOrbDocksAwayFromHome checks where the Orb rests, large on the stage
// at Home and small at the top right elsewhere, and that a click on it
// there toggles the conversation.
func TestOrbDocksAwayFromHome(t *testing.T) {
	a, _ := newApp(application.English, "/")
	tt := ui.NewTester(a.View, 1280, 800)
	settle := func() {
		for range 10 {
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
		}
	}
	label := a.Store.Copy().Text(copy.OrbToggleListen)
	settle()
	r, ok := tt.Find(label)
	if !ok || r.W < home.OrbSize || r.X < theme.SidebarWidth || r.X+r.W > 1280-theme.FeedWidth {
		t.Fatalf("Orb on Home at %+v (found %t)", r, ok)
	}
	a.Navigate("/settings")
	settle()
	r, ok = tt.Find(label)
	cx, cy := r.X+r.W/2, r.Y+r.H*0.46
	if !ok || r.W > theme.DockOrb*2 || cx < 1280-theme.DockReserve || cy > theme.TitleBar {
		t.Fatalf("Orb docked at %+v (found %t)", r, ok)
	}
	before := a.Store.Orb.Snapshot().Voice.Phase
	tt.ClickAt(cx, cy)
	settle()
	if a.Store.Orb.Snapshot().Voice.Phase == before {
		t.Fatalf("clicking the docked Orb left the voice %q", before)
	}
}

// TestShortcutHints checks that ⌘ held in the feed shell shows every
// sidebar row's shortcut after a moment, and that a shortcut the shell
// forwards navigates as the window's own does.
func TestShortcutHints(t *testing.T) {
	a, _ := newApp(application.English, "/")
	tt := ui.NewTester(a.View, 1280, 800)
	tt.Frame()
	if tt.HasText("⌘") {
		t.Fatal("hints show without ⌘ held")
	}
	a.Store.ShellCmd = true
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	for _, k := range []string{"⌘", "1", "3", "4", "7", "N"} {
		if !tt.HasText(k) {
			t.Errorf("no hint key %q while ⌘ is held", k)
		}
	}
	a.Store.ShellCmd = false
	a.Store.Shortcut("3")
	tt.Advance(time.Second)
	tt.Frame()
	if got := a.Router.Path(); got != "/goals" {
		t.Errorf("⌘3 from the shell went to %q", got)
	}
	if tt.HasText("⌘") {
		t.Error("hints stay after ⌘ went up")
	}
}

// noAccounts stands in for the account service in snapshots.
type noAccounts struct{}

func (noAccounts) SignIn()       {}
func (noAccounts) CancelSignIn() {}
func (noAccounts) SignOut()      {}

type previewGuard struct{ application.VoiceGuard }

func (previewGuard) Status() application.VoiceGuardStatus {
	return application.VoiceGuardStatus{
		Wake: true, Restricted: true,
		Profiles: []application.Voiceprint{{ID: 1, Trusted: true}, {ID: 2}},
	}
}

func (previewGuard) Record() {}

type firstReply struct{ application.Orb }

func (o firstReply) Say(string) {}

func TestFirstReplyKeepsComposerFocus(t *testing.T) {
	a, _ := newApp(application.English, "/")
	a.Store.Orb = firstReply{a.Store.Orb}
	a.Store.State.Conversation = nil
	a.Store.State.Voice.Phase = domain.VoiceOff
	tt := ui.NewTesterWith(a.View, 1240, 800, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	frame := func() { tt.Frame(); tt.Advance(100 * time.Millisecond); tt.Frame() }
	frame()
	tt.ClickAt(515, 751)
	frame()
	tt.Type("first")
	frame()
	if a.home.Composer.Draft != "first" {
		t.Fatal("initial input was not focused")
	}
	tt.Key(0, ui.KeyEnter)
	a.Store.State.Conversation = []domain.Turn{{Speaker: domain.SpeakerOrb, Text: "Reply", Done: true}}
	frame()
	tt.Type("follow up")
	frame()
	if a.home.Composer.Draft != "follow up" {
		t.Fatalf("follow-up draft %q", a.home.Composer.Draft)
	}
}

func TestListeningControlsAndUnavailableShortcut(t *testing.T) {
	a, o := newApp(application.English, "/feed")
	o.Listen(false)
	tt := ui.NewTesterWith(a.View, 960, 620, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	frame := func() { a.Store.Refresh(); tt.Frame(); tt.Advance(time.Second); tt.Frame() }
	frame()
	cat := a.Store.Copy()
	if _, ok := tt.Find(cat.Text(copy.TalkAnywhere)); !ok {
		t.Fatal("missing global control")
	}
	r, ok := tt.Find(cat.Text(copy.MenuListen))
	if !ok || r.X < 960-theme.DockReserve || r.Y > theme.TitleBar {
		t.Fatalf("dock control unavailable at minimum width: %+v", r)
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	frame()
	if o.Snapshot().Voice.Phase != domain.VoiceListening {
		t.Fatal("dock did not start listening")
	}
	if err := tt.Click(cat.Text(copy.MenuMute)); err != nil {
		t.Fatal(err)
	}
	frame()
	if o.Snapshot().Voice.Phase != domain.VoiceOff {
		t.Fatal("stop control did not close the mic")
	}
	a.Store.ShortcutUnavailable = true
	frame()
	if _, ok := tt.Find(cat.Text(copy.TalkAnywhere)); ok {
		t.Fatal("unavailable global shortcut still advertised")
	}
	if err := tt.Click(cat.Text(copy.TalkHere)); err != nil {
		t.Fatal(err)
	}
	if o.Snapshot().Voice.Phase != domain.VoiceListening {
		t.Fatal("local fallback did not start listening")
	}
}

func TestInlineAnswerScope(t *testing.T) {
	now := time.Now()
	q := domain.Turn{Speaker: domain.SpeakerUser, At: now}
	answer := domain.Turn{Speaker: domain.SpeakerOrb, Done: true, Text: "350 dollars"}
	check := func(want string) {
		t.Helper()
		if got := inlineAnswer([]domain.Turn{q, answer}, now); got != want {
			t.Fatalf("unexpected inline answer %q", got)
		}
	}
	check(answer.Text)
	q.Typed = true
	check("")
	q.Typed = false
	q.At = now.Add(-time.Minute)
	check("")
	q.At = now
	answer.ResultTaskID = "other"
	check("")
	answer.ResultTaskID = ""
	answer.Interrupted = true
	check("")
	answer.Interrupted = false
	answer.Text = strings.Repeat("a", 101)
	check("")
}
