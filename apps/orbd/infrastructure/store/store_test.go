package store

import (
	"orb.local/core/orbstyle"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
)

func TestRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s := openTest(t, dir)
	if s.Onboarded() {
		t.Fatal("onboarded before setup")
	}
	settings, ok, err := s.LoadSettings()
	if err != nil || ok || !reflect.DeepEqual(settings, application.Settings{}) {
		t.Fatalf("settings = %#v ok=%v err=%v", settings, ok, err)
	}

	wantSettings := application.Settings{
		Language:      application.SimplifiedChinese,
		Proactivity:   application.Balanced,
		Approval:      application.AllowReads,
		Workspace:     "/work",
		Brain:         application.BrainDeepSeek,
		BrainModel:    "deepseek-flash",
		BrainBaseURL:  "https://api.deepseek.com",
		Voice:         "af_sarah",
		HoldToTalk:    "fn",
		QuietFrom:     "22:00",
		QuietUntil:    "08:00",
		Realtime:      "openai",
		RealtimeModel: "gpt-realtime",
		BrainProfile:  "work",
		Visual:        "on-demand",
		MemoryLibrary: "research",
		Orb:           orbstyle.Style{Material: orbstyle.Glass, Color: "#7C5CFF", Mood: orbstyle.Curious, Liveliness: 80},
		Suggestions:   []string{"Summarize open PRs", "Run the test suite"},
	}
	if err := s.SaveSettings(wantSettings); err != nil {
		t.Fatal(err)
	}
	if err := s.SetOnboarded(); err != nil {
		t.Fatal(err)
	}

	at := time.Date(2026, 12, 6, 3, 4, 5, 123456789, time.UTC)
	sess := domain.Session{
		ID: "s1", AgentID: "codex", RemoteID: "remote", Title: "Fix tests", Cwd: "/work",
		Status: domain.SessionWaiting, Problem: "", Summary: "Waiting on you", StopReason: "end_turn",
		Pending: &domain.PermissionRequest{
			ID: "p1", Title: "Run tests", Kind: "execute", Detail: "go test",
			Options: []domain.PermissionOption{{ID: "allow", Name: "Allow", Kind: domain.AllowOnce}},
			At:      at,
		},
		Plan:      []domain.PlanStep{{Text: "Run", Status: domain.PlanInProgress}},
		Unread:    2,
		CreatedAt: at,
		UpdatedAt: at.Add(time.Minute),
	}
	older := sess
	older.ID = "s0"
	older.Title = "Older"
	older.UpdatedAt = at
	older.Pending = nil
	older.Plan = nil
	sess.Activity = "Edit main.go"
	legacy := s.Legacy()
	if err := legacy.SaveSession(older); err != nil {
		t.Fatal(err)
	}
	if err := legacy.SaveSession(sess); err != nil {
		t.Fatal(err)
	}
	entry := domain.Entry{
		Seq: 1, At: at, Kind: domain.EntryTool, Text: "ran",
		Tool: &domain.ToolCall{
			ID: "t1", Title: "go test", Kind: "execute", Status: domain.ToolCompleted,
			Locations: []string{"a.go"}, Output: "ok",
			Diffs: []domain.FileDiff{{Path: "a.go", OldText: "x", NewText: "y"}},
		},
		By: "orb",
	}
	if err := s.AppendEntry("s1", entry); err != nil {
		t.Fatal(err)
	}
	entry.Text = "ran again"
	if err := s.AppendEntry("s1", entry); err != nil {
		t.Fatal(err)
	}

	turns := []domain.Turn{
		{ID: "a", Speaker: domain.SpeakerUser, Text: "first", Typed: true, At: at},
		{ID: "b", Speaker: domain.SpeakerOrb, Text: "second", Spoken: 3, Done: true, At: at.Add(time.Second), Actions: []domain.TurnAction{{Kind: domain.ActionRanSkill, Label: "hn", Ref: "skill1"}}},
		{ID: "c", Speaker: domain.SpeakerUser, Text: "third", At: at.Add(2 * time.Second)},
	}
	for _, turn := range turns {
		if err := s.SaveTurn(turn); err != nil {
			t.Fatal(err)
		}
	}

	feed := domain.FeedItem{
		ID: "f1", Kind: domain.FeedWatch, Title: "Page changed", Body: "headline", Source: "example.com",
		Urgent: true, CreatedAt: at,
		Actions: []domain.FeedAction{{ID: "open", Label: "Open", Kind: domain.FeedOpenURL, Ref: "https://example.com", Primary: true}},
	}
	resolved := feed
	resolved.ID = "f0"
	resolved.ResolvedAt = at
	if err := s.SaveFeedItem(feed); err != nil || s.SaveFeedItem(resolved) != nil {
		t.Fatal(err)
	}

	tr := domain.Trigger{
		ID: "tr1", Name: "Morning", Kind: domain.TriggerSchedule, Spec: "0 9 * * 1-5",
		Instruction: "Brief me", ByOrb: true, Enabled: false, CreatedAt: at, LastOutcome: "quiet",
	}
	if err := s.SaveTrigger(tr); err != nil {
		t.Fatal(err)
	}
	sk := domain.Skill{
		ID: "sk1", Name: "HN", Kind: domain.SkillCLI, Description: "stories", Target: "https://news.ycombinator.com",
		Commands: []domain.SkillCommand{{Name: "top", Description: "Top", Args: []string{"limit"}}},
		Status:   domain.SkillReady, Path: "/skills/sk1", CreatedAt: at,
	}
	if err := s.SaveSkill(sk); err != nil {
		t.Fatal(err)
	}
	fact := domain.Fact{ID: "fact1", Text: "Uses Orb", Source: "you", At: at}
	if err := s.SaveFact(fact); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveAgentPref("codex", true); err != nil || s.SaveAgentPref("claude", false) != nil {
		t.Fatal(err)
	}
	if err := s.SaveAgentPref("codex", false); err != nil {
		t.Fatal(err)
	}

	s.Close()
	s = openTest(t, dir)

	if !s.Onboarded() {
		t.Fatal("not onboarded")
	}
	gotSettings, ok, err := s.LoadSettings()
	if err != nil || !ok || !reflect.DeepEqual(gotSettings, wantSettings) {
		t.Fatalf("settings = %#v ok=%v err=%v", gotSettings, ok, err)
	}
	sessions, err := s.Sessions()
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 2 || sessions[0].ID != "s1" || sessions[1].ID != "s0" {
		t.Fatalf("sessions = %#v", sessions)
	}
	if !reflect.DeepEqual(sessions[0].Pending, sess.Pending) || !reflect.DeepEqual(sessions[0].Plan, sess.Plan) {
		t.Fatalf("session payload = %#v", sessions[0])
	}
	if sessions[0].Activity != "Edit main.go" || sessions[1].Activity != "" {
		t.Fatalf("activity %#v %#v", sessions[0].Activity, sessions[1].Activity)
	}
	timeline, err := s.Timeline("s1")
	if err != nil || len(timeline) != 1 || timeline[0].Text != "ran again" || !reflect.DeepEqual(timeline[0].Tool, entry.Tool) {
		t.Fatalf("timeline = %#v err=%v", timeline, err)
	}
	conv, err := s.Conversation(2)
	if err != nil || len(conv) != 2 || conv[0].ID != "b" || conv[1].ID != "c" {
		t.Fatalf("conversation = %#v err=%v", conv, err)
	}
	if !reflect.DeepEqual(conv[0].Actions, turns[1].Actions) || !conv[0].Done {
		t.Fatalf("turn = %#v", conv[0])
	}
	items, err := s.Feed()
	if err != nil || len(items) != 1 || items[0].ID != "f1" || !items[0].Urgent {
		t.Fatalf("feed = %#v err=%v", items, err)
	}
	triggers, err := s.Triggers()
	if err != nil || len(triggers) != 1 || triggers[0].Spec != tr.Spec || triggers[0].Enabled {
		t.Fatalf("triggers = %#v err=%v", triggers, err)
	}
	skills, err := s.Skills()
	if err != nil || len(skills) != 1 || !reflect.DeepEqual(skills[0].Commands, sk.Commands) {
		t.Fatalf("skills = %#v err=%v", skills, err)
	}
	facts, err := s.Facts()
	if err != nil || len(facts) != 1 || facts[0].Text != fact.Text {
		t.Fatalf("facts = %#v err=%v", facts, err)
	}
	prefs, err := s.AgentPrefs()
	if err != nil {
		t.Fatal(err)
	}
	if on, ok := prefs["codex"]; !ok || on {
		t.Fatalf("codex pref = %#v", prefs)
	}
	if on, ok := prefs["claude"]; !ok || on {
		t.Fatalf("claude pref = %#v", prefs)
	}

	if err := s.DeleteTrigger("tr1"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSkill("sk1"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteFact("fact1"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTrigger("missing"); err != nil {
		t.Fatal(err)
	}
	triggers, _ = s.Triggers()
	skills, _ = s.Skills()
	facts, _ = s.Facts()
	if len(triggers)+len(skills)+len(facts) != 0 {
		t.Fatalf("leftovers triggers=%d skills=%d facts=%d", len(triggers), len(skills), len(facts))
	}

	var mode string
	if err := s.db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" {
		t.Fatalf("journal_mode = %s", mode)
	}
	var fk int
	if err := s.db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil {
		t.Fatal(err)
	}
	if fk != 1 {
		t.Fatalf("foreign_keys = %d", fk)
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(1) FROM schema_migrations`).Scan(&n); err != nil || n != 11 {
		t.Fatalf("migrations = %d err=%v", n, err)
	}
	info, err := os.Stat(filepath.Join(dir, "orb.db"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o", info.Mode().Perm())
	}
}

func TestSettingsSuggestionsFilterCapAndCorruptFallback(t *testing.T) {
	s := openTest(t, t.TempDir())
	in := application.Settings{
		Language:    application.English,
		Suggestions: []string{"  one  ", "", "   ", "two", "three", "four", "five", "six", "seven", "eight"},
	}
	if err := s.SaveSettings(in); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.LoadSettings()
	if err != nil || !ok {
		t.Fatalf("LoadSettings() ok=%v err=%v", ok, err)
	}
	want := []string{"one", "two", "three", "four", "five", "six"}
	if !reflect.DeepEqual(got.Suggestions, want) {
		t.Fatalf("Suggestions = %#v, want %#v", got.Suggestions, want)
	}

	// Corrupt JSON degrades to empty/default instead of failing LoadSettings.
	if _, err := s.db.Exec(`UPDATE settings SET suggestions = '{broken-json' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	got, ok, err = s.LoadSettings()
	if err != nil || !ok || got.Suggestions != nil {
		t.Fatalf("corrupt fallback = %#v ok=%v err=%v", got.Suggestions, ok, err)
	}
}

func TestOpenUsesDataDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ORB_DATA_DIR", dir)
	s, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if _, err := os.Stat(filepath.Join(dir, "orb.db")); err != nil {
		t.Fatal(err)
	}
}

func openTest(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}
