package plugin

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"orb.local/core/domain"
)

func TestCheckFocusTimer(t *testing.T) {
	report := Check(os.DirFS("testdata/focus-timer"), Env{OrbVersion: "0.9.0", Language: "zh-Hans"})
	if len(report.Problems) != 0 {
		t.Fatal(problemText(report.Problems))
	}
	if report.Manifest.ID != "focus-timer" || report.Settings == nil || !bytes.Contains(report.Settings.Values, []byte("25")) {
		t.Fatalf("settings %s", report.Settings.Values)
	}
	if len(report.Permissions) != 2 {
		t.Fatalf("%v", report.Permissions)
	}
	names := map[domain.ContributionKind]string{}
	for _, item := range report.Contributes {
		names[item.Kind] = item.Name
		if item.Kind == domain.ContributeCard && item.Name != "今天" {
			t.Fatalf("card name %q", item.Name)
		}
		if item.Kind == domain.ContributePage && item.Target != "/x/focus-timer/timer" {
			t.Fatalf("page %q", item.Target)
		}
	}
	for _, kind := range []domain.ContributionKind{
		domain.ContributeConnector, domain.ContributeCard, domain.ContributePage,
		domain.ContributeBlock, domain.ContributeTool, domain.ContributeTheme, domain.ContributeEval,
	} {
		if names[kind] == "" {
			t.Fatalf("missing %s in %+v", kind, report.Contributes)
		}
	}
}

func TestCheckProblems(t *testing.T) {
	base := fstest.MapFS{
		"orb-plugin.json": &fstest.MapFile{Data: []byte(`{
			"spec": 1, "id": "focus-timer", "name": "Focus timer", "version": "1.0.0",
			"description": "A timer.", "permissions": ["window"],
			"contributes": {"cards": [{"id": "today", "slot": "home.board", "view": "ui/today.json"}]}
		}`)},
		"ui/today.json": &fstest.MapFile{Data: []byte(`{"title":"Today","source":{"kind":"static"},"tree":{"type":"text","text":"Hi"}}`)},
	}
	report := Check(base, Env{})
	if len(report.Problems) != 0 {
		t.Fatal(problemText(report.Problems))
	}

	tests := []struct {
		name string
		file string
		data string
		want string
		env  Env
	}{
		{
			name: "missing window",
			file: "orb-plugin.json",
			data: `{"spec":1,"id":"focus-timer","name":"Focus","version":"1.0.0","description":"A timer.","contributes":{"cards":[{"id":"today","slot":"home.board","view":"ui/today.json"}]}}`,
			want: "window",
		},
		{
			name: "path escape",
			file: "orb-plugin.json",
			data: `{"spec":1,"id":"focus-timer","name":"Focus","version":"1.0.0","description":"A timer.","permissions":["window"],"contributes":{"cards":[{"id":"today","slot":"home.board","view":"../today.json"}]}}`,
			want: "inside the plugin folder",
		},
		{
			name: "nested settings",
			file: "orb-plugin.json",
			data: `{"spec":1,"id":"focus-timer","name":"Focus","version":"1.0.0","description":"A timer.","settings":{"type":"object","properties":{"when":{"type":"object","title":"When"}}}}`,
			want: "flat",
		},
		{
			name: "hook timeout",
			file: "orb-plugin.json",
			data: `{"spec":1,"id":"focus-timer","name":"Focus","version":"1.0.0","description":"A timer.","permissions":["exec"],"contributes":{"hooks":[{"event":"tool.before","command":"bin/timer","timeout_ms":50}]}}`,
			want: "100 to 10000",
		},
		{
			name: "remote http",
			file: "orb-plugin.json",
			data: `{"spec":1,"id":"focus-timer","name":"Focus","version":"1.0.0","description":"A timer.","permissions":["network:example.com"],"contributes":{"connectors":[{"id":"up","url":"http://example.com/mcp"}]}}`,
			want: "https",
		},
		{
			name: "prompt overflow",
			file: "prompts/long.md",
			data: strings.Repeat("a", 700),
			want: "overflows",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fsys := fstest.MapFS{}
			for name, file := range base {
				fsys[name] = file
			}
			if test.name == "prompt overflow" {
				fsys["orb-plugin.json"] = &fstest.MapFile{Data: []byte(`{
					"spec":1,"id":"focus-timer","name":"Focus timer","version":"1.0.0","description":"A timer.",
					"permissions":["harness"],
					"contributes":{"prompts":[{"slot":"voice.persona","file":"prompts/long.md"}]}
				}`)}
			}
			fsys[test.file] = &fstest.MapFile{Data: []byte(test.data)}
			report := Check(fsys, test.env)
			if !hasProblem(report.Problems, test.want) {
				t.Fatalf("want %q in %s", test.want, problemText(report.Problems))
			}
		})
	}
}

func TestCheckConflictsAndEvals(t *testing.T) {
	fsys := fstest.MapFS{
		"orb-plugin.json": &fstest.MapFile{Data: []byte(`{
			"spec":1,"id":"focus-timer","name":"Focus timer","version":"1.0.0","description":"A timer.",
			"permissions":["harness"],
			"contributes":{"patches":[{"plugin":"orb.voice","settings":{"endpoint_ms":700}}]}
		}`)},
	}
	live := Live{ID: "early", Name: "Early", Manifest: Manifest{Contributes: Contributions{Patches: []PatchContribution{{
		Plugin: "orb.voice", Settings: map[string]json.RawMessage{"endpoint_ms": json.RawMessage("400")},
	}}}}}
	report := Check(fsys, Env{Live: []Live{live}})
	if !hasProblem(report.Problems, "Early") {
		t.Fatal(problemText(report.Problems))
	}

	protected := fstest.MapFS{
		"orb-plugin.json": &fstest.MapFile{Data: []byte(`{
			"spec":1,"id":"focus-timer","name":"Focus timer","version":"1.0.0","description":"A timer.",
			"permissions":["harness"],
			"contributes":{"patches":[{"plugin":"orb.approval","settings":{"ceiling":true}}]}
		}`)},
	}
	report = Check(protected, Env{})
	if !hasProblem(report.Problems, "Approval") {
		t.Fatal(problemText(report.Problems))
	}

	var lines strings.Builder
	lines.WriteString("{\"id\":\"same\",\"say\":\"one\",\"expect\":{\"valid\":true}}\n")
	lines.WriteString("{\"id\":\"same\",\"say\":\"two\",\"expect\":{\"valid\":true}}\n")
	for i := 0; i < 59; i++ {
		lines.WriteString(`{"id":"c` + itoa(i) + `","say":"hi","expect":{"valid":true}}` + "\n")
	}
	evals := fstest.MapFS{
		"orb-plugin.json": &fstest.MapFile{Data: []byte(`{
			"spec":1,"id":"focus-timer","name":"Focus timer","version":"1.0.0","description":"A timer.",
			"contributes":{"evals":[{"file":"evals/basic.jsonl"}]}
		}`)},
		"evals/basic.jsonl": &fstest.MapFile{Data: []byte(lines.String())},
	}
	report = Check(evals, Env{})
	if !hasProblem(report.Problems, "already used") || !hasProblem(report.Problems, "60") {
		t.Fatal(problemText(report.Problems))
	}
}

func TestCheckSymlinkEscape(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "orb-plugin.json"), []byte(`{
		"spec":1,"id":"focus-timer","name":"Focus timer","version":"1.0.0","description":"A timer.",
		"permissions":["harness"],
		"contributes":{"prompts":[{"slot":"agent.main","file":"secret.txt"}]}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "secret.txt")); err != nil {
		t.Fatal(err)
	}
	report := Check(os.DirFS(dir), Env{})
	if !hasProblem(report.Problems, "inside the plugin folder") {
		t.Fatal(problemText(report.Problems))
	}
}

func TestCheckIcon(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}
	fsys := fstest.MapFS{
		"orb-plugin.json": &fstest.MapFile{Data: []byte(`{
			"spec":1,"id":"focus-timer","name":"Focus timer","version":"1.0.0","description":"A timer.","icon":"icon.png"
		}`)},
		"icon.png": &fstest.MapFile{Data: png},
	}
	if report := Check(fsys, Env{}); len(report.Problems) != 0 {
		t.Fatal(problemText(report.Problems))
	}
	fsys["icon.png"] = &fstest.MapFile{Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>bad</script></svg>`)}
	fsys["orb-plugin.json"] = &fstest.MapFile{Data: []byte(`{
		"spec":1,"id":"focus-timer","name":"Focus timer","version":"1.0.0","description":"A timer.","icon":"icon.png"
	}`)}
	// png name with svg body is not a png and has a script if detected as svg.
	report := Check(fsys, Env{})
	if !hasProblem(report.Problems, "PNG") && !hasProblem(report.Problems, "script") {
		t.Fatal(problemText(report.Problems))
	}
	fsys["icon.svg"] = &fstest.MapFile{Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="bad"></svg>`)}
	fsys["orb-plugin.json"] = &fstest.MapFile{Data: []byte(`{
		"spec":1,"id":"focus-timer","name":"Focus timer","version":"1.0.0","description":"A timer.","icon":"icon.svg"
	}`)}
	report = Check(fsys, Env{})
	if !hasProblem(report.Problems, "event handler") {
		t.Fatal(problemText(report.Problems))
	}
}
