package store

import (
	"context"
	"testing"

	"orb.local/core/domain"
	"orb.local/core/gateway"
	"orb.local/core/session/journal"
)

func TestBranchJournalSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	st := openTest(t, dir)
	book, err := journal.Open(context.Background(), journal.Config{Store: st})
	if err != nil {
		t.Fatal(err)
	}
	book.Note("codex", gateway.Work{SessionID: "sess", Instruction: "Remember the branch"})
	book.Apply(gateway.Event{Kind: gateway.EvText, SessionID: "sess", Agent: "codex", Text: "Working"})
	book.Apply(gateway.Event{
		Kind: gateway.EvTool, SessionID: "sess", ToolID: "call-1", ToolTitle: "Edit retry.go", ToolKind: "edit", ToolState: "completed",
		Diffs: []gateway.FileDiff{{Path: "retry.go", OldText: "a", NewText: "b"}},
	})
	book.Apply(gateway.Event{Kind: gateway.EvPlan, SessionID: "sess", Plan: []gateway.PlanStep{{Text: "Edit retry.go", Status: "completed"}}})
	book.Apply(gateway.Event{Kind: gateway.EvTurnEnded, SessionID: "sess", Text: "end_turn"})
	book.Close()
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	reopened := openTest(t, dir)
	again, err := journal.Open(context.Background(), journal.Config{Store: reopened})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(again.Close)
	entries := again.Timeline("sess")
	if len(entries) != 4 || entries[0].By != "orb" || entries[0].Text != "Remember the branch" || entries[1].Text != "Working" {
		t.Fatalf("timeline %+v", entries)
	}
	if entries[2].Tool == nil || entries[2].Tool.Status != domain.ToolCompleted || len(entries[2].Tool.Diffs) != 1 || entries[2].Tool.Diffs[0].NewText != "b" {
		t.Fatalf("tool %+v", entries[2].Tool)
	}
	if entries[3].Text != "end_turn" {
		t.Fatalf("stop %+v", entries[3])
	}
	rows := again.Sessions()
	if len(rows) != 1 || rows[0].Status != domain.SessionIdle || rows[0].AgentID != "codex" || len(rows[0].Plan) != 1 || rows[0].StopReason != "end_turn" {
		t.Fatalf("session %+v", rows)
	}
	plain, err := reopened.Sessions()
	if err != nil {
		t.Fatal(err)
	}
	for _, sess := range plain {
		if sess.ID == "sess" {
			t.Fatal("branch journal was written into the Phase 1 session table")
		}
	}
}
