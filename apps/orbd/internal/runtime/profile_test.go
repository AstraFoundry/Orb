package runtime

import (
	"strings"
	"testing"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/realtime"
)

// TestVoiceProfile checks that the voice prompt states Orb's model and
// hands, and routes work to them, instead of denying it can look things up
// (the session of 2026-12-08: "I can't check what model I run on").
func TestVoiceProfile(t *testing.T) {
	st := application.State{
		Settings: application.Settings{Language: application.SimplifiedChinese, BrainModel: "deepseek-flash"},
		Agents: []domain.Agent{
			{Name: "Claude Code", Enabled: true, Availability: domain.AgentReady},
			{Name: "Codex", Enabled: true, Availability: domain.AgentProbing},
			{Name: "Kimi", Enabled: true, Availability: domain.AgentNeedsAuth},
			{Name: "Qwen", Enabled: true, Availability: domain.AgentBroken},
			{Name: "Cursor", Enabled: false, Availability: domain.AgentReady},
		},
	}
	p := voiceProfile(st, true)
	if strings.Join(p.Hands, ",") != "Claude Code,Codex" || strings.Join(p.SigningIn, ",") != "Kimi" {
		t.Fatalf("profile %+v", p)
	}
	p.Tasks = true
	text := realtime.BuildInstructions(p)
	for _, want := range []string{"You are Orb", "deepseek-flash", "Ready hands on this Mac: Claude Code, Codex", "spawn_thinking", "screen viewing is off", "look_at_page", "Unclear audio", "post_note", "Call rest", "Call wake"} {
		if !strings.Contains(text, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	if strings.Contains(text, "voice assistant") {
		t.Error("the prompt still calls Orb a voice assistant")
	}
}
