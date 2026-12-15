package memory

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"orb.local/core/memory"
)

func TestMarkdownReopenAndCompareAndSwap(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	disk, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	project := memory.Library{ID: "work", Name: "Work"}
	if err := disk.Create(ctx, project); err != nil {
		t.Fatal(err)
	}
	if err := disk.Rename(ctx, memory.Library{ID: project.ID, Name: "Orb work"}); err != nil {
		t.Fatal(err)
	}
	if err := disk.Select(ctx, project.ID); err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	errs := make(chan error, 2)
	for _, pair := range []memory.Documents{{User: "alpha", Facts: "alpha"}, {User: "beta", Facts: "beta"}} {
		workers.Go(func() { errs <- disk.Commit(ctx, project.ID, memory.Documents{}, pair) })
	}
	workers.Wait()
	close(errs)
	var count int
	for err := range errs {
		if errors.Is(err, memory.ErrStale) {
			count++
		} else if err != nil {
			t.Fatal(err)
		}
	}
	if count != 1 {
		t.Fatalf("stale writes: %d", count)
	}
	disk, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	libraries, err := disk.Libraries(ctx)
	if err != nil || len(libraries) != 2 || libraries[1].Name != "Orb work" {
		t.Fatalf("restored libraries: %+v, %v", libraries, err)
	}
	id, err := disk.Selected(ctx)
	if err != nil || id != project.ID {
		t.Fatalf("restored selection %q: %v", id, err)
	}
	docs, err := disk.Load(ctx, id)
	if err != nil || docs.User != docs.Facts || docs.Facts == "" {
		t.Fatalf("partial or missing document pair: %+v, %v", docs, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := disk.Commit(canceled, id, docs, memory.Documents{User: "partial"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled commit: %v", err)
	}
	got, err := disk.Load(ctx, id)
	if err != nil || got != docs {
		t.Fatalf("cancelled write changed the pair: %+v, %v", got, err)
	}
	if _, err := disk.Load(ctx, "../work"); err == nil {
		t.Fatal("accepted a path as a library ID")
	}
	if err := disk.Audit(ctx, memory.ExtractionAudit{Library: id, Status: "applied"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "extraction.jsonl"))
	if err != nil || !strings.Contains(string(data), "applied") || strings.Contains(string(data), docs.Facts) {
		t.Fatalf("invalid metadata audit: %s, %v", data, err)
	}
}

func TestCommitUndoRestoresPreviousDocuments(t *testing.T) {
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
	first := memory.Documents{User: "# User\n\n- Call me Sam.\n", Facts: "# Memory\n\n- Orb uses Go.\n"}
	second := memory.Documents{User: "# User\n\n- Call me Alex.\n", Facts: "# Memory\n\n- Orb uses SQLite.\n"}
	third := memory.Documents{User: "# User\n\n- Call me Pat.\n", Facts: "# Memory\n\n- Orb uses FTS5.\n"}
	if err := disk.Commit(ctx, id, memory.Documents{}, first); err != nil {
		t.Fatal(err)
	}
	if err := disk.Undo(ctx, id); err == nil {
		t.Fatal("undo succeeded with no previous revision")
	}
	if got, err := disk.Load(ctx, id); err != nil || got != first {
		t.Fatalf("first revision changed: %+v %v", got, err)
	}
	if err := disk.Commit(ctx, id, first, second); err != nil {
		t.Fatal(err)
	}
	if err := disk.Commit(ctx, id, second, third); err != nil {
		t.Fatal(err)
	}
	lib := filepath.Join(dir, id)
	if n := generationCount(t, lib); n != 2 {
		t.Fatalf("kept %d generations, want current and previous", n)
	}
	if err := disk.Undo(ctx, id); err != nil {
		t.Fatal(err)
	}
	got, err := disk.Load(ctx, id)
	if err != nil || got != second {
		t.Fatalf("undo restored %+v %v", got, err)
	}
	current := pointer(t, filepath.Join(lib, "current"))
	user, err := os.ReadFile(filepath.Join(lib, current, "USER.md"))
	if err != nil {
		t.Fatal(err)
	}
	facts, err := os.ReadFile(filepath.Join(lib, current, "MEMORY.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(user) != second.User || string(facts) != second.Facts {
		t.Fatalf("files = %q %q", user, facts)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err = reopened.Load(ctx, id)
	if err != nil || got != second {
		t.Fatalf("reopened undo %+v %v", got, err)
	}
}

func generationCount(t *testing.T, dir string) int {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), ".docs-") {
			n++
		}
	}
	return n
}

func pointer(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}

func TestSessionPreferencesAcrossReopens(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	open := func() memory.Service {
		disk, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		return memory.Service{Store: disk}
	}
	svc := open()
	if err := svc.Store.(*Markdown).Create(ctx, memory.Library{ID: "work", Name: "Work"}); err != nil {
		t.Fatal(err)
	}
	change := func(c memory.Change) {
		if err := open().Apply(ctx, memory.DefaultLibrary, c); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want, avoid string) {
		t.Helper()
		pref, err := open().Preferences(ctx, memory.DefaultLibrary)
		if err != nil || !strings.Contains(pref, want) || strings.Contains(pref, avoid) || strings.Contains(pref, "hidden") || want == "" && pref != "" {
			t.Fatalf("unexpected preferences %q (%v)", pref, err)
		}
		other, err := open().Preferences(ctx, "work")
		if err != nil || other != "" {
			t.Fatal("wrong library")
		}
	}
	change(memory.Change{Scope: memory.Facts, Append: "hidden"})
	change(memory.Change{Scope: memory.User, Append: "Use Celsius"})
	check("Celsius", "Fahrenheit")
	change(memory.Change{Scope: memory.User, Edits: []memory.Edit{{Old: "Celsius", New: "Fahrenheit"}}})
	check("Fahrenheit", "Celsius")
	if err := open().Undo(ctx, memory.DefaultLibrary); err != nil {
		t.Fatal(err)
	}
	check("Celsius", "Fahrenheit")
	change(memory.Change{Scope: memory.User, Edits: []memory.Edit{{Old: "Use Celsius", New: ""}}})
	check("", "Celsius")
}
