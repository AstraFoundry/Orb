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
