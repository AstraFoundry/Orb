package plugins

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"orb.local/core/domain"
	"orb.local/core/plugin"
)

func TestExamplesInstallAndStage(t *testing.T) {
	for _, name := range []string{"focus-timer", "brief-replies", "shell-guard"} {
		t.Run(name, func(t *testing.T) {
			src := copyExample(t, name)
			if name == "shell-guard" {
				if err := os.Chmod(filepath.Join(src, "hooks", "guard"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if name == "focus-timer" {
				if err := os.Chmod(filepath.Join(src, "bin", "timer"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			report := plugin.Check(os.DirFS(src), plugin.Env{OrbVersion: "0.9.0"})
			if len(report.Problems) > 0 {
				t.Fatalf("check: %+v", report.Problems)
			}
			m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
			if err := m.Install(src); err != nil {
				t.Fatal(err)
			}
			id := domain.PluginID(name)
			if err := m.Enable(id, true); err != nil {
				t.Fatal(err)
			}
			if err := m.Answer(id, "on"); err != nil {
				t.Fatal(err)
			}
			if statusOf(t, m, id) != domain.PluginOn {
				t.Fatalf("status %s", statusOf(t, m, id))
			}
			if liveGen(t, m, id) < 1 {
				t.Fatal("not staged")
			}
		})
	}
}

// TestFocusTimerServerAnswers dials the example's tool server for real, as
// orbd does, so a server that cannot speak MCP fails here.
func TestFocusTimerServerAnswers(t *testing.T) {
	src := copyExample(t, "focus-timer")
	if err := os.Chmod(filepath.Join(src, "bin", "timer"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), hookStartBudget)
	defer cancel()
	s, err := dialStdio(ctx, Endpoint{Dir: src, Command: filepath.Join(src, "bin", "timer"),
		Env: map[string]string{"TMPDIR": t.TempDir(), "ORB_PLUGIN_SETTINGS": `{"minutes":30}`}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if tools := s.Tools(); len(tools) != 1 || tools[0].Name != "start" {
		t.Fatalf("tools %+v", tools)
	}
	got, err := s.Call(ctx, "start", []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"left":30}` {
		t.Fatalf("start answered %s", got)
	}
}
