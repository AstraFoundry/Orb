package runtime

import (
	"testing"

	"orb.local/core/domain"
	"orb.local/core/gateway"
	branchjournal "orb.local/core/session/journal"
)

func TestEngineTimelineFallsBackToTheBranchJournal(t *testing.T) {
	book, err := branchjournal.Open(t.Context(), branchjournal.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(book.Close)
	book.Note("codex", gateway.Work{SessionID: "branch", Instruction: "Fix the retry"})
	book.Apply(gateway.Event{Kind: gateway.EvText, SessionID: "branch", Agent: "codex", Text: "Editing"})
	book.Apply(gateway.Event{Kind: gateway.EvPlan, SessionID: "branch", Plan: []gateway.PlanStep{{Text: "Edit retry.go", Status: "in_progress"}}})
	book.Apply(gateway.Event{Kind: gateway.EvTool, SessionID: "branch", ToolID: "call-1", ToolTitle: "Edit retry.go", ToolKind: "edit", ToolState: "in_progress"})

	app := scriptOrb{entries: []domain.Entry{{Seq: 1, Kind: domain.EntryAgent, Text: "from the app"}}}
	e := &engine{Orb: app, branches: book}
	if got := e.Timeline("app-session"); len(got) != 1 || got[0].Text != "from the app" {
		t.Fatalf("app timeline %+v", got)
	}
	got := e.Timeline("branch")
	if len(got) != 3 || got[0].By != "orb" || got[0].Text != "Fix the retry" || got[1].Text != "Editing" || got[2].Tool == nil || got[2].Tool.Status != domain.ToolInProgress {
		t.Fatalf("branch timeline %+v", got)
	}
	rows := book.Sessions()
	if len(rows) != 1 || rows[0].Status != domain.SessionWorking || rows[0].Activity != "Edit retry.go" || len(rows[0].Plan) != 1 {
		t.Fatalf("snapshot row %+v", rows[0])
	}
	merged := branchjournal.Overlay(nil, rows)
	if len(merged) != 1 || merged[0].ID != "branch" || merged[0].Activity != "Edit retry.go" {
		t.Fatalf("overlay %+v", merged)
	}
}

type scriptOrb struct {
	settingsOrb
	entries []domain.Entry
}

func (o scriptOrb) Timeline(id domain.SessionID) []domain.Entry {
	if id == "app-session" {
		return o.entries
	}
	return nil
}
