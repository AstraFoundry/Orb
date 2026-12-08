package asr

import (
	"fmt"
	"strings"
	"testing"

	"orb.local/core/domain"
)

func TestHotwordsOrderAndCap(t *testing.T) {
	agents := []domain.Agent{
		{Name: "Claude Code", Enabled: true},
		{Name: "Cursor", Enabled: false},
		{Name: "Codex", Enabled: true},
		{Name: "  ", Enabled: true},
		{Name: "Orb", Enabled: true},
	}
	got := Hotwords(agents, "deepseek-flash")
	want := []string{"Claude Code", "Codex", "Orb", "agent", "Feed", "deepseek-flash"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("%v", got)
	}
	prompt, err := Context(got)
	if err != nil || prompt != "Claude Code Codex Orb agent Feed deepseek-flash" {
		t.Fatalf("%q %v", prompt, err)
	}
	empty, err := Context(nil)
	if err != nil || empty != "" {
		t.Fatalf("empty prompt %q %v", empty, err)
	}

	var many []domain.Agent
	for i := 0; i < 40; i++ {
		many = append(many, domain.Agent{Name: fmt.Sprintf("Agent%02d", i), Enabled: true})
	}
	capped := Hotwords(many, "model")
	if len(capped) != 30 {
		t.Fatalf("len %d", len(capped))
	}
}

func TestHotwordEchoDropsALeadingRun(t *testing.T) {
	words := []string{"Orb", "agent", "Feed"}
	if !HotwordEcho("Orb agent", words) {
		t.Fatal("leading run")
	}
	if HotwordEcho("Orb", words) {
		t.Fatal("one term is the bias working")
	}
	if HotwordEcho("hello Orb", words) {
		t.Fatal("a single trailing term")
	}
}
