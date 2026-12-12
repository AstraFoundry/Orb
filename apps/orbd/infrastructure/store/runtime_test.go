package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/gateway"
	"orb.local/core/task"
)

func TestRuntimeMigrationUpgradesExistingSettings(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", sqliteDSN(filepath.Join(dir, "orb.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for version, name := range []string{"001_init.sql", "002_session_activity.sql"} {
		body, err := migrationFS.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err := apply(db, version+1, string(body)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO settings VALUES (1, 'en', 'balanced', 'ask', '/work', 'local', 'qwen', '', '', '', '', '')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	st := openTest(t, dir)
	original := application.Settings{Language: application.English, Proactivity: application.Balanced,
		Approval: application.AskAlways, Workspace: "/work", Brain: application.BrainLocal, BrainModel: "qwen"}
	checkSettings := func(want application.Settings) {
		t.Helper()
		if got, ok, err := st.LoadSettings(); err != nil || !ok || !reflect.DeepEqual(got, want) {
			t.Fatalf("LoadSettings() = %+v, %v, %v", got, ok, err)
		}
	}
	checkSettings(original)
	updated := original
	updated.Realtime, updated.RealtimeModel = "openai", "gpt-realtime"
	updated.BrainProfile, updated.Visual, updated.MemoryLibrary = "work", "live", "notes"
	updated.Suggestions = []string{"Check CI", "Review open tasks"}
	if err := st.SaveSettings(updated); err != nil {
		t.Fatal(err)
	}
	checkSettings(updated)
	if err := st.SaveSettings(original); err != nil {
		t.Fatal(err)
	}
	checkSettings(original)
}

func TestRuntimeStoresRoundTrip(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	st := openTest(t, dir)
	at := time.Date(2026, 12, 7, 8, 9, 10, 11, time.UTC)
	receipt := task.Task{ID: "task", Owner: "local", State: task.Delegated,
		Agents: []string{"agent"}, Sessions: []string{"session"}, CreatedAt: at, UpdatedAt: at}
	binding := gateway.SessionBinding{SessionInfo: gateway.SessionInfo{ID: "session", RemoteID: "native", Cwd: "/work", UpdatedAt: at},
		AgentID: "agent", Owner: "local", Role: gateway.Project}
	if err := st.SaveTask(ctx, receipt); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveSession(ctx, binding); err != nil {
		t.Fatal(err)
	}
	receipt.State, receipt.Result, receipt.Heard, receipt.UpdatedAt = task.Completed, "Finished", true, at.Add(time.Second)
	receipt.Artifacts = []task.Artifact{{Kind: "file", Ref: "/work/result"}}
	binding.Title, binding.PromptTurns, binding.UpdatedAt = "Project", 2, at.Add(time.Second)
	if err := st.SaveTask(ctx, receipt); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveSession(ctx, binding); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st = openTest(t, dir)
	assertRuntimeRecords(t, st, []task.Task{receipt}, []gateway.SessionBinding{binding})
	var agent, owner, role, updatedAt string
	if err := st.db.QueryRow(`SELECT agent_id, owner, role, updated_at FROM gateway_sessions WHERE id = ?`, binding.ID).
		Scan(&agent, &owner, &role, &updatedAt); err != nil || agent != binding.AgentID || owner != binding.Owner ||
		role != string(binding.Role) || updatedAt != formatTime(binding.UpdatedAt) {
		t.Fatalf("gateway metadata = %q %q %q %q, %v", agent, owner, role, updatedAt, err)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := st.SaveTask(cancelled, task.Task{ID: "cancelled"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled SaveTask = %v", err)
	}
	if err := st.SaveSession(cancelled, gateway.SessionBinding{SessionInfo: gateway.SessionInfo{ID: "cancelled"}}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled SaveSession = %v", err)
	}
	assertRuntimeRecords(t, st, []task.Task{receipt}, []gateway.SessionBinding{binding})
}

func TestImportLegacyJournals(t *testing.T) {
	dir := t.TempDir()
	st := openTest(t, dir)
	ctx := t.Context()
	if err := st.ImportLegacyJournals(ctx, dir); err != nil {
		t.Fatalf("import missing files: %v", err)
	}

	receipts := []task.Task{{ID: "task", State: task.Completed, Result: "Saved result", Heard: true}}
	bindings := []gateway.SessionBinding{{SessionInfo: gateway.SessionInfo{ID: "session", RemoteID: "native"},
		AgentID: "agent", Owner: "local", Role: gateway.Project}}
	writeLegacyFixture(t, dir, "tasks.json", receipts)
	writeLegacyFixture(t, dir, "sessions.json", append(bindings, gateway.SessionBinding{}))
	if err := st.ImportLegacyJournals(ctx, dir); err == nil {
		t.Fatal("imported an invalid binding")
	}
	assertRuntimeRecords(t, st, nil, nil)

	writeLegacyFixture(t, dir, "sessions.json", bindings)
	if err := st.ImportLegacyJournals(ctx, dir); err != nil {
		t.Fatal(err)
	}
	assertRuntimeRecords(t, st, receipts, bindings)

	// Existing runtime data wins for each populated table.
	if err := os.WriteFile(filepath.Join(dir, "tasks.json"), []byte("{invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeLegacyFixture(t, dir, "sessions.json", []gateway.SessionBinding{{SessionInfo: gateway.SessionInfo{ID: "stale"}}})
	if err := st.ImportLegacyJournals(ctx, dir); err != nil {
		t.Fatal(err)
	}
	assertRuntimeRecords(t, st, receipts, bindings)
}

func TestImportLegacyJournalsChecksTablesIndependently(t *testing.T) {
	dir := t.TempDir()
	st := openTest(t, dir)
	existing := task.Task{ID: "existing", State: task.Completed}
	if err := st.SaveTask(t.Context(), existing); err != nil {
		t.Fatal(err)
	}
	bindings := []gateway.SessionBinding{{SessionInfo: gateway.SessionInfo{ID: "session", RemoteID: "native"},
		AgentID: "agent", Owner: "local", Role: gateway.Project}}
	writeLegacyFixture(t, dir, "tasks.json", []task.Task{{ID: "stale"}})
	writeLegacyFixture(t, dir, "sessions.json", bindings)
	if err := st.ImportLegacyJournals(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	assertRuntimeRecords(t, st, []task.Task{existing}, bindings)
}

func writeLegacyFixture(t *testing.T, dir, name string, value any) {
	t.Helper()
	payload, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), payload, 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertRuntimeRecords(t *testing.T, st *Store, tasks []task.Task, bindings []gateway.SessionBinding) {
	t.Helper()
	if got, err := st.LoadTasks(t.Context()); err != nil || !reflect.DeepEqual(got, tasks) {
		t.Fatalf("LoadTasks() = %+v, %v", got, err)
	}
	if got, err := st.LoadSessions(t.Context()); err != nil || !reflect.DeepEqual(got, bindings) {
		t.Fatalf("LoadSessions() = %+v, %v", got, err)
	}
}
