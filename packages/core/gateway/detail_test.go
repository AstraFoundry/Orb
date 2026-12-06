package gateway

import (
	"strings"
	"testing"
)

func TestSafeDetailRedactsAndLimits(t *testing.T) {
	text := SafeDetail("  token: super-secret\nAuthorization: Bearer abc.def==  sk-abcdefghijklmnopqrstuvwxyz ghp_abcdefghijklmnopqrstuvwxyz", 80)
	if strings.Contains(text, "super-secret") || strings.Contains(text, "abc.def") || strings.Contains(text, "sk-") || strings.Contains(text, "ghp_") {
		t.Fatalf("secret survived: %q", text)
	}
	if strings.Contains(text, "\n") || strings.Contains(text, "  ") {
		t.Fatalf("whitespace was not collapsed: %q", text)
	}
	long := SafeDetail(strings.Repeat("你", 50), 8)
	if long != strings.Repeat("你", 8) {
		t.Fatalf("rune limit = %q", long)
	}
}

func TestInstructionKeepsReferenceSeparate(t *testing.T) {
	if got := Instruction(Work{Instruction: "fix the test"}); got != "fix the test" {
		t.Fatalf("instruction = %q", got)
	}
	got := Instruction(Work{Instruction: "fix the test", Conversation: "user: hi\nassistant: hello"})
	if !strings.Contains(got, "reference only") || !strings.HasSuffix(got, "Current task:\nfix the test") {
		t.Fatalf("instruction = %q", got)
	}
	got = Instruction(Work{Instruction: "now", Conversation: strings.Repeat("你", 2500)})
	context := strings.TrimPrefix(got, "Recent conversation (reference only):\n")
	context, _, _ = strings.Cut(context, "\n\nCurrent task:\n")
	if len([]rune(context)) != 2000 {
		t.Fatalf("context runes = %d", len([]rune(context)))
	}
}
