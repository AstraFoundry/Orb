//go:build rustinterop

// Package dbinterop_test tests both implementations against the same closed
// SQLite files, including an older schema. From apps/orbd, run
// go test -tags=rustinterop -count=1 ./tests/dbinterop.
package dbinterop_test

import (
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/gateway"
	"orb.local/core/orbstyle"
	"orb.local/core/task"
	"orb.local/orbd/infrastructure/store"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func writeGo(t *testing.T, dir string) {
	t.Helper()
	db, err := store.Open(dir)
	must(t, err)
	at := time.Date(2026, 11, 1, 3, 4, 5, 123456789, time.UTC)
	must(t, db.SaveSettings(application.Settings{Language: "zh-CN", BrainBaseURL: "https://example.org", Orb: orbstyle.Style{Material: orbstyle.Glass}, Suggestions: []string{"检查迁移", "Read notes"}}))
	must(t, db.Legacy().SaveSession(domain.Session{ID: "s", AgentID: "assistant", Status: domain.SessionWorking, Activity: "building", UpdatedAt: at, CreatedAt: at}))
	must(t, db.AppendEntry("s", domain.Entry{Seq: 1, At: at, Kind: domain.EntryTool, Tool: &domain.ToolCall{ID: "tool", Output: "go-output"}}))
	must(t, db.SaveBranchJournal(t.Context(), domain.Session{ID: "b", AgentID: "assistant", CreatedAt: at, UpdatedAt: at.Add(-time.Second)}, []domain.Entry{{Seq: 1, At: at, Text: "go-branch"}}))
	must(t, db.SaveTurn(domain.Turn{ID: "go-turn", Speaker: domain.SpeakerUser, Text: "问候", At: at}))
	must(t, db.SaveAgentPref("assistant", true))
	must(t, db.SaveFeedItem(domain.FeedItem{ID: "feed", Title: "needs attention", Urgent: true, CreatedAt: at}))
	must(t, db.SaveSession(t.Context(), gateway.SessionBinding{SessionInfo: gateway.SessionInfo{ID: "s", RemoteID: "native", UpdatedAt: at}, AgentID: "assistant", Owner: "local", Role: gateway.Project}))
	must(t, db.SaveTask(t.Context(), task.Task{ID: "job", Owner: "local", State: task.Delegated, CreatedAt: at, UpdatedAt: at}))
	must(t, db.Close())
}

func writeOld(t *testing.T, dir string) {
	t.Helper()
	must(t, os.MkdirAll(dir, 0700))
	db, err := sql.Open("sqlite", filepath.Join(dir, "orb.db"))
	must(t, err)
	_, err = db.Exec("CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)")
	must(t, err)
	for i, name := range []string{"001_init.sql", "002_session_activity.sql"} {
		data, err := os.ReadFile(filepath.Join("../../infrastructure/store/migrations", name))
		must(t, err)
		_, err = db.Exec(string(data))
		must(t, err)
		_, err = db.Exec("INSERT INTO schema_migrations VALUES(?,?)", i+1, time.Now().UTC().Format(time.RFC3339Nano))
		must(t, err)
	}
	_, err = db.Exec("INSERT INTO settings VALUES(1,'en','balanced','ask','/work','local','legacy','','','','','')")
	must(t, err)
	must(t, db.Close())
}

func readGo(t *testing.T, dir, mode string) {
	t.Helper()
	db, err := store.Open(dir)
	must(t, err)
	defer db.Close()
	settings, ok, err := db.LoadSettings()
	must(t, err)
	if !ok || !db.Onboarded() || settings.BrainModel != "updated" || settings.ASRSource != "local" || !slices.Equal(settings.Suggestions, []string{"Next revision", "归档"}) {
		t.Fatalf("settings after Rust write: %+v", settings)
	}
	if mode == "go" && (settings.Orb.Material != orbstyle.Glass || settings.BrainBaseURL != "https://example.org") {
		t.Fatalf("lost original settings: %+v", settings)
	}
	if mode == "upgrade" && settings.Workspace != "/work" {
		t.Fatal("lost pre-upgrade workspace")
	}
	lines, err := db.Timeline("s")
	must(t, err)
	if len(lines) == 0 || lines[len(lines)-1].Seq != 2 || lines[len(lines)-1].Text != "from Rust" || lines[len(lines)-1].At.Nanosecond() != 123456789 {
		t.Fatalf("timeline: %+v", lines)
	}
	if mode == "go" && (len(lines) != 2 || lines[0].Tool == nil || lines[0].Tool.Output != "go-output") {
		t.Fatalf("lost Go timeline: %+v", lines)
	}
	_, journals, err := db.LoadBranchJournals(t.Context())
	must(t, err)
	if len(journals["b"]) != 1 || journals["b"][0].Text != "rust-branch" {
		t.Fatalf("branch timeline: %+v", journals)
	}
	tasks, err := db.LoadTasks(t.Context())
	must(t, err)
	if len(tasks) != 1 || tasks[0].State != task.Completed || tasks[0].Result != "rust result" || len(tasks[0].Artifacts) != 1 || tasks[0].Artifacts[0].Ref != "summary.md" {
		t.Fatalf("tasks: %+v", tasks)
	}
	bindings, err := db.LoadSessions(t.Context())
	must(t, err)
	if len(bindings) != 1 || bindings[0].RemoteID != "rust-native" {
		t.Fatalf("bindings: %+v", bindings)
	}
	turns, err := db.Conversation(10)
	must(t, err)
	if len(turns) == 0 || turns[len(turns)-1].Text != "答复" {
		t.Fatalf("turns: %+v", turns)
	}
	prefs, err := db.AgentPrefs()
	must(t, err)
	if enabled, found := prefs["assistant"]; !found || enabled {
		t.Fatalf("preferences: %+v", prefs)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "goal.id"))
	must(t, err)
	board, err := db.Board(domain.GoalID(raw), 0)
	must(t, err)
	if board.Title != "Go ↔ Rust" || board.LastSuccess != "job" {
		t.Fatalf("board: %+v", board)
	}
	body, err := db.ResultBody("local", string(raw), "job")
	must(t, err)
	if body != "rust result" {
		t.Fatalf("receipt: %q", body)
	}
}

func TestSQLiteHandoff(t *testing.T) {
	root := t.TempDir()
	must(t, os.WriteFile(filepath.Join(root, "test.marker"), []byte("rustinterop"), 0600))
	writeGo(t, filepath.Join(root, "go"))
	writeOld(t, filepath.Join(root, "upgrade"))
	cmd := exec.CommandContext(t.Context(), "cargo", "test", "--offline", "--locked", "--lib", "--", "--ignored", "--exact", "store::dbinterop::cross_language")
	cmd.Dir = "../.."
	cmd.Env = append(os.Environ(), fmt.Sprintf("ORB_DB_INTEROP_ROOT=%s", root))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Rust storage driver: %v\n%s", err, out)
	}
	for _, mode := range []string{"go", "rust", "upgrade"} {
		t.Run(mode, func(t *testing.T) { readGo(t, filepath.Join(root, mode), mode) })
	}
}
