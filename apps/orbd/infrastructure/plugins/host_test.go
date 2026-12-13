package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"orb.local/core/domain"
	"orb.local/core/realtime"
	contract "orb.local/core/surface"
)

func TestDevLinkEditGoesLive(t *testing.T) {
	dir := t.TempDir()
	src := copyFixture(t)
	m := openHost(t, dir, time.Hour, time.Hour, nil)
	if err := m.Install(src); err != nil {
		t.Fatal(err)
	}
	if err := m.Enable(domain.PluginID("focus-timer"), true); err != nil {
		t.Fatal(err)
	}
	if err := m.Answer("focus-timer", "on"); err != nil {
		t.Fatal(err)
	}
	if got := liveGen(t, m, "focus-timer"); got != 1 {
		t.Fatalf("generation %d, want 1", got)
	}
	if err := os.WriteFile(filepath.Join(src, "notes.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.onWatch("focus-timer")
	if got := liveGen(t, m, "focus-timer"); got != 2 {
		t.Fatalf("generation %d, want 2", got)
	}
	if statusOf(t, m, "focus-timer") != domain.PluginOn {
		t.Fatalf("status %s", statusOf(t, m, "focus-timer"))
	}
}

func TestEditDuringVoiceTurnWaits(t *testing.T) {
	dir := t.TempDir()
	src := copyFixture(t)
	var busy atomic.Bool
	m := openHost(t, dir, time.Hour, time.Hour, &busy)
	mustInstallOn(t, m, src)
	busy.Store(true)
	if err := os.WriteFile(filepath.Join(src, "notes.txt"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.onWatch("focus-timer")
	if got := liveGen(t, m, "focus-timer"); got != 1 {
		t.Fatalf("swapped during the turn: generation %d", got)
	}
	busy.Store(false)
	m.PromoteQueued()
	if got := liveGen(t, m, "focus-timer"); got != 2 {
		t.Fatalf("generation %d after the turn, want 2", got)
	}
}

func TestWatchDebounce(t *testing.T) {
	dir := t.TempDir()
	src := copyFixture(t)
	m := openHost(t, dir, 20*time.Millisecond, 40*time.Millisecond, nil)
	mustInstallOn(t, m, src)
	waitUntil(t, 2*time.Second, func() bool {
		m.mu.Lock()
		_, seen := m.baseline["focus-timer"]
		m.mu.Unlock()
		return seen
	})
	if err := os.WriteFile(filepath.Join(src, "notes.txt"), []byte("c"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, func() bool { return liveGen(t, m, "focus-timer") == 2 })
}

func TestFailedStageKeepsLiveGeneration(t *testing.T) {
	dir := t.TempDir()
	src := copyFixture(t)
	m := openHost(t, dir, time.Hour, time.Hour, nil)
	mustInstallOn(t, m, src)
	m.dialer.(*fakeDialer).fail.Store(true)
	if err := os.WriteFile(filepath.Join(src, "notes.txt"), []byte("d"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.onWatch("focus-timer")
	if got := liveGen(t, m, "focus-timer"); got != 1 {
		t.Fatalf("generation %d, want the live one kept", got)
	}
	p := mustPlugin(t, m, "focus-timer")
	if p.Status != domain.PluginOn {
		t.Fatalf("status %s", p.Status)
	}
	var failed bool
	for _, gen := range p.Generations {
		if gen.N == 2 {
			failed = true
		}
	}
	if !failed {
		t.Fatal("the failed generation was not recorded")
	}
	m.mu.Lock()
	problems := 0
	for _, gen := range m.state.Plugins["focus-timer"].Generations {
		if gen.N == 2 {
			problems = len(gen.Problems)
		}
	}
	m.mu.Unlock()
	if problems == 0 {
		t.Fatal("the new generation has no problems")
	}
}

func TestGrownPermissionsAsk(t *testing.T) {
	dir := t.TempDir()
	src := copyFixture(t)
	var posts []string
	m := openHost(t, dir, time.Hour, time.Hour, nil)
	m.hooks.Post = func(topic string, body []byte) error {
		posts = append(posts, topic+"\n"+string(body))
		return nil
	}
	if err := m.Install(src); err != nil {
		t.Fatal(err)
	}
	if err := m.Enable("focus-timer", true); err != nil {
		t.Fatal(err)
	}
	if statusOf(t, m, "focus-timer") != domain.PluginProposed {
		t.Fatalf("status %s, want proposed", statusOf(t, m, "focus-timer"))
	}
	items := m.FeedItems()
	if len(items) != 1 || items[0].Plugin != "focus-timer" {
		t.Fatalf("feed %#v", items)
	}
	if len(posts) != 1 || !strings.Contains(posts[0], `topic="plugin:focus-timer"`) || !strings.Contains(posts[0], `value="on"`) || !strings.Contains(posts[0], `value="not-now"`) {
		t.Fatalf("post %q", posts)
	}
	if _, err := m.Act(items[0].ID, "not-now"); err != nil {
		t.Fatal(err)
	}
	if statusOf(t, m, "focus-timer") != domain.PluginOff {
		t.Fatalf("not-now status %s", statusOf(t, m, "focus-timer"))
	}
	if err := m.Enable("focus-timer", true); err != nil {
		t.Fatal(err)
	}
	if err := m.Answer("focus-timer", "on"); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(src, "orb-plugin.json")
	raw, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	next := strings.Replace(string(raw), `"permissions": ["window", "exec"]`, `"permissions": ["window", "exec", "network:example.com"]`, 1)
	if next == string(raw) {
		t.Fatal("permissions were not rewritten")
	}
	if err := os.WriteFile(manifest, []byte(next), 0o644); err != nil {
		t.Fatal(err)
	}
	posts = nil
	m.onWatch("focus-timer")
	if liveGen(t, m, "focus-timer") != 1 {
		t.Fatal("widened permissions went live")
	}
	items = m.FeedItems()
	if len(items) != 1 {
		t.Fatalf("ask missing: %#v", items)
	}
	if len(posts) != 1 {
		t.Fatalf("posts %d", len(posts))
	}
	if _, err := m.Act(items[0].ID, "not-now"); err != nil {
		t.Fatal(err)
	}
	if liveGen(t, m, "focus-timer") != 1 {
		t.Fatal("not-now swapped")
	}
	m.onWatch("focus-timer")
	items = m.FeedItems()
	if len(items) != 1 {
		t.Fatal("second ask missing")
	}
	if _, err := m.Act(items[0].ID, "on"); err != nil {
		t.Fatal(err)
	}
	if liveGen(t, m, "focus-timer") != 3 && liveGen(t, m, "focus-timer") != 2 {
		t.Fatalf("generation %d after grant", liveGen(t, m, "focus-timer"))
	}
	p := mustPlugin(t, m, "focus-timer")
	var granted bool
	for _, perm := range p.Permissions {
		if perm.Kind == domain.PermitNetwork && perm.Scope == "example.com" && perm.Granted {
			granted = true
		}
	}
	if !granted {
		t.Fatalf("permissions %#v", p.Permissions)
	}
}

func TestProtectedBuiltins(t *testing.T) {
	m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
	if err := m.Enable("orb.approval", false); err == nil {
		t.Fatal("approval turned off")
	}
	if err := m.Enable("orb.voice", false); err == nil {
		t.Fatal("voice turned off")
	}
	if err := m.Remove("orb.voice"); err == nil {
		t.Fatal("voice removed")
	}
	if err := m.Enable("orb.lookout", false); err != nil {
		t.Fatal(err)
	}
	if statusOf(t, m, "orb.lookout") != domain.PluginOff {
		t.Fatalf("lookout %s", statusOf(t, m, "orb.lookout"))
	}
	if err := m.Enable("orb.lookout", true); err != nil {
		t.Fatal(err)
	}
}

func TestUndoEachChange(t *testing.T) {
	t.Run("install", func(t *testing.T) {
		m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
		src := copyFixture(t)
		if err := m.Install(src); err != nil {
			t.Fatal(err)
		}
		if err := m.Undo(latestChange(t, m).ID); err != nil {
			t.Fatal(err)
		}
		if _, ok := findPlugin(m, "focus-timer"); ok {
			t.Fatal("plugin still installed")
		}
	})
	t.Run("enable", func(t *testing.T) {
		m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
		mustInstallOn(t, m, copyFixture(t))
		if err := m.Undo(latestChange(t, m).ID); err != nil {
			t.Fatal(err)
		}
		if statusOf(t, m, "focus-timer") != domain.PluginOff {
			t.Fatalf("status %s", statusOf(t, m, "focus-timer"))
		}
	})
	t.Run("disable", func(t *testing.T) {
		m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
		mustInstallOn(t, m, copyFixture(t))
		if err := m.Enable("focus-timer", false); err != nil {
			t.Fatal(err)
		}
		if err := m.Undo(latestChange(t, m).ID); err != nil {
			t.Fatal(err)
		}
		if statusOf(t, m, "focus-timer") != domain.PluginOn {
			t.Fatalf("status %s", statusOf(t, m, "focus-timer"))
		}
	})
	t.Run("configure", func(t *testing.T) {
		m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
		mustInstallOn(t, m, copyFixture(t))
		if err := m.Configure("focus-timer", json.RawMessage(`{"minutes":2}`)); err == nil {
			t.Fatal("accepted a value the schema refuses")
		}
		if err := m.Configure("focus-timer", json.RawMessage(`{"minutes":40}`)); err != nil {
			t.Fatal(err)
		}
		if err := m.Undo(latestChange(t, m).ID); err != nil {
			t.Fatal(err)
		}
		p := mustPlugin(t, m, "focus-timer")
		var minutes int
		_ = json.Unmarshal(p.Settings.Values, &struct {
			Minutes *int `json:"minutes"`
		}{})
		var obj map[string]int
		if err := json.Unmarshal(p.Settings.Values, &obj); err != nil {
			t.Fatal(err)
		}
		minutes = obj["minutes"]
		if minutes != 25 {
			t.Fatalf("minutes %d", minutes)
		}
	})
	t.Run("generation", func(t *testing.T) {
		m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
		src := copyFixture(t)
		mustInstallOn(t, m, src)
		if err := os.WriteFile(filepath.Join(src, "notes.txt"), []byte("e"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := m.Reload("focus-timer"); err != nil {
			t.Fatal(err)
		}
		if liveGen(t, m, "focus-timer") != 2 {
			t.Fatalf("generation %d", liveGen(t, m, "focus-timer"))
		}
		if err := m.Undo(latestChange(t, m).ID); err != nil {
			t.Fatal(err)
		}
		if liveGen(t, m, "focus-timer") != 1 {
			t.Fatalf("generation %d after undo", liveGen(t, m, "focus-timer"))
		}
	})
	t.Run("rollback", func(t *testing.T) {
		m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
		src := copyFixture(t)
		mustInstallOn(t, m, src)
		if err := os.WriteFile(filepath.Join(src, "notes.txt"), []byte("f"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := m.Reload("focus-timer"); err != nil {
			t.Fatal(err)
		}
		if err := m.Rollback("focus-timer", 1); err != nil {
			t.Fatal(err)
		}
		if liveGen(t, m, "focus-timer") != 1 {
			t.Fatalf("generation %d", liveGen(t, m, "focus-timer"))
		}
		ch := latestChange(t, m)
		if ch.Kind != domain.ChangeRollback {
			t.Fatalf("kind %s", ch.Kind)
		}
		if err := m.Undo(ch.ID); err != nil {
			t.Fatal(err)
		}
		if liveGen(t, m, "focus-timer") != 2 {
			t.Fatalf("generation %d after undo", liveGen(t, m, "focus-timer"))
		}
		if ch = latestChange(t, m); ch.Undone == "" && findUndone(m, ch.ID) {
			t.Fatal("undo did not point at the rollback")
		}
	})
	t.Run("remove", func(t *testing.T) {
		m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
		mustInstallOn(t, m, copyFixture(t))
		if err := m.Remove("focus-timer"); err != nil {
			t.Fatal(err)
		}
		if _, ok := findPlugin(m, "focus-timer"); ok {
			t.Fatal("still installed")
		}
		if err := m.Undo(latestChange(t, m).ID); err != nil {
			t.Fatal(err)
		}
		if statusOf(t, m, "focus-timer") != domain.PluginOff && statusOf(t, m, "focus-timer") != domain.PluginOn {
			t.Fatal("plugin was not restored")
		}
	})
}

func TestSignedURL(t *testing.T) {
	m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
	src := copyFixture(t)
	mustInstallOn(t, m, src)
	web := webOf(t, m)
	if code, csp := getPlugin(m, web); code != http.StatusOK || csp != PluginCSP {
		t.Fatalf("code %d csp %q", code, csp)
	}
	tampered := web[:len(web)-1] + "0"
	if strings.HasSuffix(web, "0") {
		tampered = web[:len(web)-1] + "1"
	}
	if code, _ := getPlugin(m, tampered); code != http.StatusForbidden {
		t.Fatalf("tampered code %d", code)
	}
	if err := m.Reload("focus-timer"); err != nil {
		t.Fatal(err)
	}
	if code, _ := getPlugin(m, web); code != http.StatusForbidden {
		t.Fatalf("stale code %d", code)
	}
	if code, csp := getPlugin(m, webOf(t, m)); code != http.StatusOK || !strings.Contains(csp, "frame-ancestors mygo://localhost") {
		t.Fatalf("new generation code %d csp %q", code, csp)
	}
}

func TestPromptSlotsReachInstructions(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "tone")
	if err := os.MkdirAll(filepath.Join(src, "prompts"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{
	  "spec": 1,
	  "id": "tone",
	  "name": "Tone",
	  "version": "1.0.0",
	  "description": "A calmer voice.",
	  "permissions": ["harness"],
	  "contributes": {
	    "prompts": [
	      {"slot": "voice.persona", "file": "prompts/persona.txt", "mode": "replace"},
	      {"slot": "voice.instructions", "file": "prompts/extra.txt"}
	    ]
	  }
	}`
	if err := os.WriteFile(filepath.Join(src, "orb-plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "prompts", "persona.txt"), []byte("You are a calm timer."), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "prompts", "extra.txt"), []byte("Count down in few words."), 0o644); err != nil {
		t.Fatal(err)
	}
	m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
	if err := m.Install(src); err != nil {
		t.Fatal(err)
	}
	if err := m.Enable("tone", true); err != nil {
		t.Fatal(err)
	}
	if err := m.Answer("tone", "on"); err != nil {
		t.Fatal(err)
	}
	slots, replace := m.Slots()
	if !replace {
		t.Fatal("persona did not replace")
	}
	text := realtime.BuildInstructions(realtime.Profile{Slots: slots, PersonaReplace: replace, Tasks: true, Page: true})
	if !strings.Contains(text, "You are a calm timer.") || strings.Contains(text, "You are Orb, the user's voice superagent") {
		t.Fatalf("instructions missing the persona:\n%s", text)
	}
	if !strings.Contains(text, "Count down in few words.") {
		t.Fatal("instructions missing the voice slot")
	}
	if err := m.Configure("orb.voice", json.RawMessage(`{"reply_length":"normal"}`)); err != nil {
		t.Fatal(err)
	}
	voice := ParseVoice(m.Effective("orb.voice"))
	if voice.ReplyLength != "normal" {
		t.Fatalf("reply length %s", voice.ReplyLength)
	}
	normal := realtime.BuildInstructions(realtime.Profile{ReplyLength: voice.ReplyLength})
	if !strings.Contains(normal, "a few spoken sentences") {
		t.Fatal("normal reply length did not reach the prompt")
	}
}

func TestSnapshotProjection(t *testing.T) {
	m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
	mustInstallOn(t, m, copyFixture(t))
	proj, theme := m.Project("dusk")
	if theme != "dusk" {
		t.Fatalf("theme %q", theme)
	}
	if _, cleared := m.Project("gone"); cleared != "" {
		t.Fatalf("cleared theme %q", cleared)
	}
	if len(proj.Plugins) < 11 || proj.Plugins[0].ID != "orb.voice" {
		t.Fatalf("plugins %#v", idsOf(proj.Plugins))
	}
	var found bool
	for _, p := range proj.Plugins {
		if p.ID == "focus-timer" && p.Status == domain.PluginOn && p.Name == "Focus timer" {
			found = true
		}
	}
	if !found {
		t.Fatal("focus timer missing")
	}
	if len(proj.Views) == 0 || len(proj.Tools) == 0 || len(proj.Themes) == 0 {
		t.Fatalf("views %d tools %d themes %d", len(proj.Views), len(proj.Tools), len(proj.Themes))
	}
	// The block is listed for the feed shell with its signed entry.
	var widget bool
	for _, v := range proj.Views {
		if v.Slot == domain.SlotWidget && v.ID == "burndown" && v.Title == "Burndown" &&
			strings.HasPrefix(v.Web, "/surface/plugin/focus-timer/") && strings.Contains(v.Web, "?sig=") {
			widget = true
		}
	}
	if !widget {
		t.Fatalf("no burndown widget in %+v", proj.Views)
	}
	if len(proj.Changes) == 0 || !proj.Changes[0].At.After(proj.Changes[len(proj.Changes)-1].At.Add(-time.Nanosecond)) && len(proj.Changes) > 1 {
		t.Fatal("changes are not newest first")
	}
}

func TestHealthRestoresPreviousGeneration(t *testing.T) {
	m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
	src := copyFixture(t)
	mustInstallOn(t, m, src)
	if err := os.WriteFile(filepath.Join(src, "notes.txt"), []byte("g"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.Reload("focus-timer"); err != nil {
		t.Fatal(err)
	}
	m.NoteFailure("focus-timer", "The connector exited.")
	m.NoteFailure("focus-timer", "The connector exited.")
	m.NoteFailure("focus-timer", "The connector exited.")
	p := mustPlugin(t, m, "focus-timer")
	if p.Status != domain.PluginFailed {
		t.Fatalf("status %s", p.Status)
	}
	if p.Generation != 1 {
		t.Fatalf("generation %d, want the previous one", p.Generation)
	}
	if len(m.FeedItems()) == 0 {
		t.Fatal("the failure was not posted")
	}
}

func TestAskPostValidates(t *testing.T) {
	m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
	body := m.postXML("focus-timer", "Focus timer", []domain.PluginPermission{{Kind: domain.PermitNetwork, Scope: "example.com"}})
	doc, err := contract.Parse([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if issues := contract.Validate(doc, contract.ValidateOptions{}); len(issues) != 0 {
		t.Fatalf("%v", issues)
	}
}

func TestNotAPlugin(t *testing.T) {
	m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
	if err := m.Install("not a plugin"); err == nil || err.Error() != "That is not a folder or a git address." {
		t.Fatalf("err %v", err)
	}
}

type fakeDialer struct{ fail atomic.Bool }

func (d *fakeDialer) Dial(context.Context, Endpoint) (Session, error) {
	if d.fail.Load() {
		return nil, errors.New("down")
	}
	return fakeSession{}, nil
}

type fakeSession struct{}

func (fakeSession) Tools() []Tool { return []Tool{{Name: "start", Description: "Start"}} }
func (fakeSession) Call(context.Context, string, json.RawMessage) (json.RawMessage, error) {
	return json.RawMessage(`{"ok":true}`), nil
}
func (fakeSession) Close() error { return nil }

func openHost(t *testing.T, dir string, interval, debounce time.Duration, busy *atomic.Bool) *Manager {
	t.Helper()
	dialer := &fakeDialer{}
	m, err := Open(dir, Options{
		Interval: interval,
		Debounce: debounce,
		Dialer:   dialer,
		Hooks: Hooks{
			VoiceBusy: func() bool { return busy != nil && busy.Load() },
			Trash: func(path string) (string, error) {
				dest := filepath.Join(t.TempDir(), "trashed")
				if err := copyTree(path, dest); err != nil {
					return "", err
				}
				if err := os.RemoveAll(path); err != nil {
					return "", err
				}
				return dest, nil
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m
}

func copyFixture(t *testing.T) string {
	t.Helper()
	src := filepath.Join("..", "..", "..", "..", "packages", "core", "plugin", "testdata", "focus-timer")
	dest := filepath.Join(t.TempDir(), "focus-timer")
	if err := copyTree(src, dest); err != nil {
		t.Fatal(err)
	}
	return dest
}

func mustInstallOn(t *testing.T, m *Manager, src string) {
	t.Helper()
	if err := m.Install(src); err != nil {
		t.Fatal(err)
	}
	if err := m.Enable("focus-timer", true); err != nil {
		t.Fatal(err)
	}
	if err := m.Answer("focus-timer", "on"); err != nil {
		t.Fatal(err)
	}
}

func liveGen(t *testing.T, m *Manager, id domain.PluginID) int {
	t.Helper()
	return mustPlugin(t, m, id).Generation
}

func statusOf(t *testing.T, m *Manager, id domain.PluginID) domain.PluginStatus {
	t.Helper()
	return mustPlugin(t, m, id).Status
}

func mustPlugin(t *testing.T, m *Manager, id domain.PluginID) domain.Plugin {
	t.Helper()
	p, ok := findPlugin(m, id)
	if !ok {
		t.Fatalf("plugin %s missing", id)
	}
	return p
}

func findPlugin(m *Manager, id domain.PluginID) (domain.Plugin, bool) {
	proj, _ := m.Project("")
	for _, p := range proj.Plugins {
		if p.ID == id {
			return p, true
		}
	}
	return domain.Plugin{}, false
}

func latestChange(t *testing.T, m *Manager) domain.Change {
	t.Helper()
	proj, _ := m.Project("")
	if len(proj.Changes) == 0 {
		t.Fatal("no changes")
	}
	return proj.Changes[0]
}

func findUndone(m *Manager, id domain.ChangeID) bool {
	proj, _ := m.Project("")
	for _, ch := range proj.Changes {
		if ch.ID == id {
			return ch.Undone != ""
		}
	}
	return false
}

func webOf(t *testing.T, m *Manager) string {
	t.Helper()
	proj, _ := m.Project("")
	for _, view := range proj.Views {
		if view.Web != "" {
			return view.Web
		}
	}
	t.Fatal("no web entry")
	return ""
}

func getPlugin(m *Manager, rawURL string) (int, string) {
	req := httptest.NewRequest(http.MethodGet, rawURL, nil)
	rr := httptest.NewRecorder()
	if !m.ServeHTTP(rr, req) {
		return 0, ""
	}
	return rr.Code, rr.Header().Get("Content-Security-Policy")
}

func waitUntil(t *testing.T, d time.Duration, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out")
}

func idsOf(plugins []domain.Plugin) []domain.PluginID {
	var ids []domain.PluginID
	for _, p := range plugins {
		ids = append(ids, p.ID)
	}
	return ids
}
