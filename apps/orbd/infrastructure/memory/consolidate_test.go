package memory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orb.local/core/llm"
	"orb.local/core/memory"
)

type consolidateModel func(context.Context, llm.Request) (<-chan llm.Delta, error)

func (f consolidateModel) Stream(ctx context.Context, req llm.Request) (<-chan llm.Delta, error) {
	return f(ctx, req)
}

func TestConsolidateCompactsMemoryAndUndoRestoresBothFiles(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	disk, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	const id = "work"
	if err := disk.Create(ctx, memory.Library{ID: id, Name: "Work"}); err != nil {
		t.Fatal(err)
	}
	original := memory.Documents{
		User:  "# User\n\n- Call me Sam.\n",
		Facts: "# Memory\n\n- Orb uses Go.\n- Orb uses Go.\n- Favorite color is blue.\n",
	}
	compacted := "# Memory\n\n- Orb uses Go.\n- Favorite color is blue.\n"
	if err := disk.Commit(ctx, id, memory.Documents{}, original); err != nil {
		t.Fatal(err)
	}
	var requests int
	consolidator := &memory.Consolidator{
		Memory:   memory.Service{Store: disk},
		Cooldown: time.Hour,
		Now:      func() time.Time { return time.Unix(1_700_000_000, 0) },
		Model: consolidateModel(func(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
			requests++
			if len(req.Tools) != 0 || req.Tools != nil {
				t.Errorf("tools = %#v", req.Tools)
			}
			out := make(chan llm.Delta, 1)
			out <- llm.Delta{Text: `{"changes":[{"document":"user","edits":[{"old_text":"- Call me Sam.","new_text":"- Call me Alex."}]},{"document":"memory","edits":[{"old_text":"- Orb uses Go.\n- Orb uses Go.\n","new_text":"- Orb uses Go.\n"}],"append":""}]}`, Done: true}
			close(out)
			return out, nil
		}),
	}
	if err := consolidator.Consolidate(ctx, id); err != nil {
		t.Fatal(err)
	}
	user, facts := readLibraryFiles(t, dir, id)
	if requests != 1 || user != original.User || facts != compacted || strings.Count(facts, "Orb uses Go.") != 1 {
		t.Fatalf("requests=%d user=%q facts=%q", requests, user, facts)
	}
	if err := consolidator.Undo(ctx, id); err != nil {
		t.Fatal(err)
	}
	user, facts = readLibraryFiles(t, dir, id)
	if user != original.User || facts != original.Facts {
		t.Fatalf("restored user=%q facts=%q", user, facts)
	}
	loaded, err := disk.Load(ctx, id)
	if err != nil || loaded != original {
		t.Fatalf("loaded %+v %v", loaded, err)
	}
}

func readLibraryFiles(t *testing.T, root, id string) (string, string) {
	t.Helper()
	lib := filepath.Join(root, id)
	current := pointer(t, filepath.Join(lib, "current"))
	user, err := os.ReadFile(filepath.Join(lib, current, "USER.md"))
	if err != nil {
		t.Fatal(err)
	}
	facts, err := os.ReadFile(filepath.Join(lib, current, "MEMORY.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(user), string(facts)
}
