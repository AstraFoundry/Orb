package plugin

import "testing"

func TestParseManifest(t *testing.T) {
	data := []byte(`{
		"spec": 1,
		"id": "focus-timer",
		"name": "Focus timer",
		"version": "1.2.0",
		"description": "Starts a focus block.",
		"engines": {"orb": ">=0.9"},
		"requires": ["orb.voice", "notes@^1.2.0"],
		"permissions": ["window"]
	}`)
	manifest, problems := Parse(data)
	if len(problems) != 0 {
		t.Fatal(problemText(problems))
	}
	if manifest.ID != "focus-timer" || manifest.Engines.Orb != ">=0.9" || len(manifest.Requires) != 2 {
		t.Fatalf("%+v", manifest)
	}
}

func TestParseManifestProblems(t *testing.T) {
	tests := []struct {
		name string
		json string
		want string
	}{
		{"syntax", "{\n\"spec\": 1,\n", "not valid JSON"},
		{"spec", `{"spec":2,"id":"aa","name":"A","version":"1.0.0","description":"One."}`, "spec to 1"},
		{"reserved", `{"spec":1,"id":"orb.voice","name":"A","version":"1.0.0","description":"One."}`, "reserved"},
		{"short id", `{"spec":1,"id":"a","name":"A","version":"1.0.0","description":"One."}`, "lowercase id"},
		{"version", `{"spec":1,"id":"aa","name":"A","version":"one","description":"One."}`, "semantic version"},
		{"unknown", `{"spec":1,"id":"aa","name":"A","version":"1.0.0","description":"One.","colour":"blue"}`, "does not use"},
		{"require", `{"spec":1,"id":"aa","name":"A","version":"1.0.0","description":"One.","requires":["No"]}`, "not a plugin id"},
		{"or range", `{"spec":1,"id":"aa","name":"A","version":"1.0.0","description":"One.","engines":{"orb":">=1.0.0 || <2.0.0"}}`, "version range"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, problems := Parse([]byte(test.json))
			if !hasProblem(problems, test.want) {
				t.Fatalf("want %q in %s", test.want, problemText(problems))
			}
		})
	}
}

func TestParseSyntaxLine(t *testing.T) {
	_, problems := Parse([]byte("{\n\"spec\":\n"))
	if len(problems) != 1 || problems[0].Line == 0 {
		t.Fatalf("%+v", problems)
	}
}

func TestContributionRules(t *testing.T) {
	base := `"spec":1,"id":"focus-timer","name":"Focus","version":"1.0.0","description":"A timer."`
	tests := []struct {
		name string
		json string
		want string
	}{
		{"hook timeout", `{` + base + `,"contributes":{"hooks":[{"event":"tool.before","command":"hooks/guard","timeout_ms":50}]}}`, "100 to 10000"},
		{"turn budget", `{` + base + `,"contributes":{"hooks":[{"event":"turn.user","command":"hooks/guard","timeout_ms":500}]}}`, "300"},
		{"replace slot", `{` + base + `,"contributes":{"prompts":[{"slot":"agent.main","file":"p.md","mode":"replace"}]}}`, "voice.persona"},
		{"agent tools", `{` + base + `,"contributes":{"agents":[{"id":"reviewer","name":"Reviewer","instructions":"a.md","tools":"all"}]}}`, "read-only"},
		{"page both", `{` + base + `,"contributes":{"pages":[{"id":"timer","title":"Focus","view":"a.json","entry":"a.html"}]}}`, "both a view and an entry"},
		{"card slot", `{` + base + `,"contributes":{"cards":[{"id":"today","slot":"home","view":"a.json"}]}}`, "home.board"},
		{"http secret", `{` + base + `,"contributes":{"connectors":[{"id":"linear","url":"https://mcp.linear.app/sse","secret":"linear-token"}]}}`, ""},
		{"orb theme", `{` + base + `,"contributes":{"themes":[{"id":"dusk","name":"Dusk","orb":{"material":"glass","color":"#7c6cf2"}}]}}`, ""},
		{"bad accent", `{` + base + `,"contributes":{"themes":[{"id":"mint","name":"Mint","accent":"green"}]}}`, "#RRGGBB"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, problems := Parse([]byte(test.json))
			if test.want == "" {
				if len(problems) != 0 {
					t.Fatal(problemText(problems))
				}
				return
			}
			if !hasProblem(problems, test.want) {
				t.Fatalf("want %q in %s", test.want, problemText(problems))
			}
		})
	}
}
