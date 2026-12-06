package proactive

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orb.local/core/domain"
)

func TestURLFingerprint(t *testing.T) {
	var ua string
	pages := []string{
		`<!doctype html><html><head><script>secret()</script><style>b{}</style></head><body><h1>Hello</h1><p>one &amp; two</p></body></html>`,
		`<!doctype html><html><body><h1>Hello</h1><p>one &amp; two</p><p>A fresh paragraph arrived.</p></body></html>`,
		`<!doctype html><html><body><h1>Hello</h1><p>one &amp; two</p><p>A fresh paragraph arrived.</p></body></html>`,
	}
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/missing") {
			http.NotFound(w, r)
			return
		}
		ua = r.Header.Get("User-Agent")
		page := pages[n]
		if n < len(pages)-1 {
			n++
		}
		_, _ = w.Write([]byte(page))
	}))
	defer srv.Close()

	w := &Watcher{DataDir: t.TempDir(), Client: srv.Client()}
	fp1, ex1, err := w.Fingerprint(context.Background(), domain.TriggerWatchURL, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if ua != "Orb/0.1" {
		t.Fatalf("user agent = %q", ua)
	}
	if strings.Contains(ex1, "secret") || strings.Contains(ex1, "<") {
		t.Fatalf("excerpt = %q", ex1)
	}
	if !strings.Contains(ex1, "Hello") || !strings.Contains(ex1, "one & two") {
		t.Fatalf("excerpt = %q", ex1)
	}
	fp2, ex2, err := w.Fingerprint(context.Background(), domain.TriggerWatchURL, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if fp2 == fp1 {
		t.Fatal("fingerprint did not change")
	}
	if !strings.Contains(ex2, "fresh paragraph") || strings.Contains(ex2, "Hello") {
		t.Fatalf("changed excerpt = %q", ex2)
	}
	if len([]rune(ex2)) > 280 {
		t.Fatalf("excerpt length %d", len([]rune(ex2)))
	}
	fp3, ex3, err := w.Fingerprint(context.Background(), domain.TriggerWatchURL, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if fp3 != fp2 || ex3 != "" {
		t.Fatalf("unchanged fp=%s excerpt=%q", fp3, ex3)
	}

	w2 := &Watcher{DataDir: w.DataDir, Client: srv.Client()}
	if _, _, err := w2.Fingerprint(context.Background(), domain.TriggerWatchURL, srv.URL+"/missing"); err == nil {
		t.Fatal("expected HTTP error")
	}
}

func TestPathFingerprint(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "sub", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "b.txt"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "deep", "c.txt"), []byte("c"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "a.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Fatal(err)
	}
	old := time.Unix(1_700_000_000, 0)
	if err := os.Chtimes(filepath.Join(root, "a.txt"), old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(root, "sub", "b.txt"), old, old); err != nil {
		t.Fatal(err)
	}

	w := &Watcher{DataDir: t.TempDir(), MaxDepth: 2}
	fp1, ex1, err := w.Fingerprint(context.Background(), domain.TriggerWatchPath, root)
	if err != nil {
		t.Fatal(err)
	}
	if ex1 != "" {
		t.Fatalf("baseline excerpt = %q", ex1)
	}
	shallow := &Watcher{DataDir: t.TempDir(), MaxDepth: 1}
	shallowFP, _, err := shallow.Fingerprint(context.Background(), domain.TriggerWatchPath, root)
	if err != nil {
		t.Fatal(err)
	}
	if shallowFP == fp1 {
		t.Fatal("depth limit did not change the fingerprint")
	}

	next := old.Add(time.Hour)
	if err := os.Chtimes(filepath.Join(root, "a.txt"), next, next); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "d.txt"), []byte("d"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "sub", "b.txt")); err != nil {
		t.Fatal(err)
	}
	fp2, ex2, err := w.Fingerprint(context.Background(), domain.TriggerWatchPath, root)
	if err != nil {
		t.Fatal(err)
	}
	if fp2 == fp1 {
		t.Fatal("fingerprint did not change")
	}
	for _, want := range []string{"changed a.txt", "added sub/d.txt", "removed sub/b.txt"} {
		if !strings.Contains(ex2, want) {
			t.Fatalf("excerpt %q missing %s", ex2, want)
		}
	}
	if strings.Contains(ex2, "c.txt") || strings.Contains(ex2, "link.txt") {
		t.Fatalf("excerpt included an ignored file: %s", ex2)
	}

	if _, _, err := w.Fingerprint(context.Background(), domain.TriggerSchedule, root); err == nil {
		t.Fatal("expected kind error")
	}
}
