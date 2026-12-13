package realtime

import "testing"

func TestBuildInstructionsSlots(t *testing.T) {
	replaced := BuildInstructions(Profile{
		PersonaReplace: true,
		Slots: map[string]string{
			"voice.persona":      "You are a terse colleague.",
			"voice.instructions": "Keep numbers in the short answer.",
		},
	})
	if contains(replaced, "You are Orb, the user's voice superagent") {
		t.Fatal("replace left the role section in place")
	}
	if !contains(replaced, "You are a terse colleague.") || !contains(replaced, "Keep numbers in the short answer.") {
		t.Fatal(replaced)
	}
	appended := BuildInstructions(Profile{Slots: map[string]string{"voice.persona": "## Brief\n- Stay brief."}})
	if !contains(appended, "You are Orb") || !contains(appended, "Stay brief.") {
		t.Fatal(appended)
	}
	normal := BuildInstructions(Profile{ReplyLength: "normal"})
	if !contains(normal, "a few spoken sentences") || contains(normal, "one or two short sentences, leading") {
		t.Fatal(normal)
	}
}

func contains(s, part string) bool {
	return len(s) >= len(part) && (s == part || len(part) == 0 || indexOf(s, part) >= 0)
}

func indexOf(s, part string) int {
	for i := 0; i+len(part) <= len(s); i++ {
		if s[i:i+len(part)] == part {
			return i
		}
	}
	return -1
}
