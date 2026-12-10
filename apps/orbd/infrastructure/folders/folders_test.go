package folders

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFoldersStayInHomeAndSkipSecrets(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "code", "trip")
	for _, p := range []string{"art", ".git/objects", "node_modules/x"} {
		if err := os.MkdirAll(filepath.Join(repo, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("README.md", "# Tokyo trip")
	write("art/mark.png", "\x89PNG")
	write(".env", "KEY=1")
	f := Folders{Home: home}
	entries, err := f.List(t.Context(), repo, 2)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, strings.TrimPrefix(e.Path, repo+"/"))
	}
	got := strings.Join(names, " ")
	for _, want := range []string{"README.md", "art/mark.png", ".git", "node_modules"} {
		if !strings.Contains(got, want) {
			t.Errorf("listing %q lacks %s", got, want)
		}
	}
	if strings.Contains(got, ".env") || strings.Contains(got, "objects") || strings.Contains(got, "node_modules/x") {
		t.Errorf("listing %q shows a secret or walked a skipped folder", got)
	}
	if text, err := f.ReadText(t.Context(), filepath.Join(repo, "README.md")); err != nil || text != "# Tokyo trip" {
		t.Fatalf("read = %q, %v", text, err)
	}
	for _, bad := range []string{filepath.Join(repo, ".env"), "/etc/hosts", "relative/path", filepath.Join(repo, "art/mark.png")} {
		if _, err := f.ReadText(t.Context(), bad); err == nil {
			t.Errorf("read %s", bad)
		}
	}
	if _, err := f.List(t.Context(), "/", 1); err == nil {
		t.Error("listed outside home")
	}
}
