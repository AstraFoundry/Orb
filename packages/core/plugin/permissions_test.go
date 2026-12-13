package plugin

import (
	"testing"

	"orb.local/core/domain"
)

func TestParsePermission(t *testing.T) {
	got, err := ParsePermission("network:mcp.linear.app")
	if err != nil || got.Kind != domain.PermitNetwork || got.Scope != "mcp.linear.app" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := ParsePermission("files.read"); err == nil {
		t.Fatal("scoped permission without a scope")
	}
	if _, err := ParsePermission("window:home"); err == nil {
		t.Fatal("window takes no scope")
	}
	if FormatPermission(got) != "network:mcp.linear.app" {
		t.Fatal(FormatPermission(got))
	}
}

func TestRequiredAndWidened(t *testing.T) {
	manifest := Manifest{Contributes: Contributions{
		Connectors: []ConnectorContribution{
			{Command: "bin/timer"},
			{URL: "https://mcp.linear.app/sse", Secret: "linear-token"},
		},
		Prompts: []PromptContribution{{Slot: "agent.main", File: "p.md"}},
		Patches: []PatchContribution{{Plugin: "orb.voice"}},
		Hooks:   []HookContribution{{Event: "tool.before", Command: "hooks/guard"}},
		Cards:   []CardContribution{{ID: "today"}},
		Themes:  []ThemeContribution{{ID: "dusk"}},
	}}
	required := Required(manifest)
	want := []string{"exec", "network:mcp.linear.app", "secrets:linear-token", "harness", "window"}
	if len(required) != len(want) {
		t.Fatalf("%v", required)
	}
	for i, item := range want {
		if FormatPermission(required[i]) != item {
			t.Fatalf("got %s want %s in %v", FormatPermission(required[i]), item, required)
		}
	}
	declared := []domain.PluginPermission{{Kind: domain.PermitExec}, {Kind: domain.PermitWindow}}
	missing := Missing(declared, required)
	if len(missing) != 3 {
		t.Fatalf("%v", missing)
	}
	live := []domain.PluginPermission{{Kind: domain.PermitWindow}}
	next := []domain.PluginPermission{{Kind: domain.PermitWindow}, {Kind: domain.PermitExec}}
	widened := Widened(live, next)
	if len(widened) != 1 || widened[0].Kind != domain.PermitExec {
		t.Fatalf("%v", widened)
	}
	if len(Widened(next, live)) != 0 {
		t.Fatal("a smaller set is not a widening")
	}
}
