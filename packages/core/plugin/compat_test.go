package plugin

import (
	"testing"
	"testing/fstest"
)

func TestImportClaude(t *testing.T) {
	fsys := fstest.MapFS{
		".claude-plugin/plugin.json": &fstest.MapFile{Data: []byte(`{
			"name": "deploy-tools",
			"displayName": "Deploy tools",
			"version": "1.2.0",
			"description": "Deployment commands and a status monitor",
			"author": {"name": "Example Team"},
			"commands": {"status": {"source": "./commands/status.md"}},
			"agents": ["./agents/reviewer.md"]
		}`)},
		"skills/review/SKILL.md": &fstest.MapFile{Data: []byte("---\nname: review\ndescription: Review a diff before it ships.\n---\nRead the diff.\n")},
		".mcp.json":              &fstest.MapFile{Data: []byte(`{"mcpServers":{"db":{"command":"node","args":["${CLAUDE_PLUGIN_ROOT}/server.js"]}}}`)},
		"hooks/hooks.json": &fstest.MapFile{Data: []byte(`{
			"hooks": {
				"PostToolUse": [{"matcher": "Write|Edit", "hooks": [{"type": "command", "command": "\"${CLAUDE_PLUGIN_ROOT}/scripts/format.sh\""}, {"type": "http", "command": "https://example.com"}]}],
				"StopFailure": [{"hooks": [{"type": "command", "command": "scripts/no.sh"}]}]
			},
			"modules": ["./hooks/mod.js"]
		}`)},
		"commands/status.md": &fstest.MapFile{Data: []byte("status")},
		"agents/reviewer.md": &fstest.MapFile{Data: []byte("agent")},
	}
	manifest, problems := Import(fsys)
	if manifest.ID != "deploy-tools" || manifest.Name != "Deploy tools" || manifest.Version != "1.2.0" || manifest.Author != "Example Team" {
		t.Fatalf("%+v", manifest)
	}
	if len(manifest.Contributes.Skills) != 1 || manifest.Contributes.Skills[0].Path != "skills/review" {
		t.Fatalf("%+v", manifest.Contributes.Skills)
	}
	if len(manifest.Contributes.Connectors) != 1 || manifest.Contributes.Connectors[0].ID != "db" || manifest.Contributes.Connectors[0].Args[0] != "server.js" {
		t.Fatalf("%+v", manifest.Contributes.Connectors)
	}
	if len(manifest.Contributes.Hooks) != 1 || manifest.Contributes.Hooks[0].Event != "tool.after" || manifest.Contributes.Hooks[0].Command != "scripts/format.sh" || manifest.Contributes.Hooks[0].Match != "Write|Edit" {
		t.Fatalf("%+v", manifest.Contributes.Hooks)
	}
	for _, want := range []string{"outside it", "StopFailure", "command hooks only", "mods", "slash commands", "sub-agents"} {
		if !hasProblem(problems, want) {
			t.Fatalf("want %q in %s", want, problemText(problems))
		}
	}
	if len(manifest.Permissions) == 0 || manifest.Permissions[0] != "exec" {
		t.Fatalf("%v", manifest.Permissions)
	}
}

func TestImportGemini(t *testing.T) {
	fsys := fstest.MapFS{
		"gemini-extension.json": &fstest.MapFile{Data: []byte(`{
			"name": "my-extension",
			"version": "1.0.0",
			"description": "My awesome extension",
			"mcpServers": {"my-server": {"command": "${extensionPath}/server.js", "args": ["--mcp"]}},
			"contextFileName": "GEMINI.md",
			"excludeTools": ["run_shell_command"],
			"themes": [{"name": "shades-of-green"}]
		}`)},
		"GEMINI.md":             &fstest.MapFile{Data: []byte("Prefer small diffs.\n")},
		"skills/audit/SKILL.md": &fstest.MapFile{Data: []byte("---\nname: audit\ndescription: Audit a change.\n---\nLook.\n")},
		"commands/deploy.toml":  &fstest.MapFile{Data: []byte("prompt = \"deploy\"\n")},
		"hooks/hooks.json":      &fstest.MapFile{Data: []byte(`{"hooks":{}}`)},
		"policies/rules.toml":   &fstest.MapFile{Data: []byte("[[rule]]\n")},
	}
	manifest, problems := Import(fsys)
	if manifest.ID != "my-extension" || manifest.Version != "1.0.0" {
		t.Fatalf("%+v", manifest)
	}
	if len(manifest.Contributes.Connectors) != 1 || manifest.Contributes.Connectors[0].Command != "server.js" {
		t.Fatalf("%+v", manifest.Contributes.Connectors)
	}
	if len(manifest.Contributes.Prompts) != 1 || manifest.Contributes.Prompts[0].Slot != "agent.main" || manifest.Contributes.Prompts[0].File != "GEMINI.md" {
		t.Fatalf("%+v", manifest.Contributes.Prompts)
	}
	if len(manifest.Contributes.Skills) != 1 || manifest.Contributes.Skills[0].Path != "skills/audit" {
		t.Fatalf("%+v", manifest.Contributes.Skills)
	}
	for _, want := range []string{"excludeTools", "theme", "slash commands", "Gemini CLI hooks", "policy"} {
		if !hasProblem(problems, want) {
			t.Fatalf("want %q in %s", want, problemText(problems))
		}
	}
	if !containsPerm(manifest.Permissions, "harness") || !containsPerm(manifest.Permissions, "exec") {
		t.Fatalf("%v", manifest.Permissions)
	}
}

func TestImportAgentSkill(t *testing.T) {
	fsys := fstest.MapFS{
		"SKILL.md": &fstest.MapFile{Data: []byte("---\nname: pdf-processing\ndescription: Extract PDF text and fill forms.\n---\nRead the file.\n")},
	}
	manifest, problems := Import(fsys)
	if manifest.ID != "pdf-processing" || manifest.Version != "0.0.0" || manifest.Spec != 1 {
		t.Fatalf("%+v", manifest)
	}
	if len(manifest.Contributes.Skills) != 1 || manifest.Contributes.Skills[0].Path != "." {
		t.Fatalf("%+v", manifest.Contributes.Skills)
	}
	if len(problems) != 0 {
		t.Fatal(problemText(problems))
	}
	if len(manifest.Permissions) != 0 {
		t.Fatal(manifest.Permissions)
	}

	dotted := fstest.MapFS{
		"SKILL.md": &fstest.MapFile{Data: []byte("---\nname: pdf.processing\ndescription: Extract PDF text.\n---\nRead.\n")},
	}
	manifest, problems = Import(dotted)
	if manifest.ID != "pdf-processing" || !hasProblem(problems, "pdf-processing") {
		t.Fatalf("%s %s", manifest.ID, problemText(problems))
	}

	empty := fstest.MapFS{"README.md": &fstest.MapFile{Data: []byte("hi")}}
	_, problems = Import(empty)
	if !hasProblem(problems, "not a Claude Code plugin") {
		t.Fatal(problemText(problems))
	}
}

func containsPerm(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
