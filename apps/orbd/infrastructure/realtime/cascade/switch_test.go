package cascade

import (
	"encoding/json"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
)

func TestSwitchCueUsesOnlyLivePairedEvidence(t *testing.T) {
	s := session{cfg: realtime.Config{Language: "en"}}
	type field = map[string]any
	const name = "Subtitles"
	check := func(prompt, op, status string, change func(field), want string) {
		t.Helper()
		item := field{"role": "AXCheckBox", "label": name, "value": "on"}
		if status == protocol.SwitchOff {
			item["value"] = "off"
		}
		data := field{"status": status, "previous_target": name, "items": []field{item}}
		if change != nil {
			change(data)
		}
		raw, _ := json.Marshal(data)
		call := llm.ToolCall{ID: "a", Name: "computer_step", Arguments: `{"op":"` + op + `","target":1}`}
		messages := []llm.Message{{Role: "user", Content: prompt}, {Role: "assistant", ToolCalls: []llm.ToolCall{call}}, {Role: "tool", ToolCallID: "a", Content: string(raw)}}
		cue := func() string {
			if op == "observe" {
				return s.switchCue(messages, true)
			}
			return s.desktopStopCue(string(raw), messages)
		}
		if got := cue(); got != want {
			t.Errorf("prompt %q, %s: %q, want %q", prompt, raw, got, want)
		}
		messages[2].ToolCallID = "other"
		if cue() != "" {
			t.Fatal("mismatched receipt")
		}
	}
	const prompt = "Enable subtitles"
	check(prompt, "observe", "observed", nil, "It's already on.")
	check(prompt, "click", protocol.SwitchOn, nil, "It's on now.")
	check("Disable Subtitles.", "click", protocol.SwitchOff, nil, "It's off now.")
	check(prompt, "key", protocol.SwitchOn, nil, "")
	check(prompt, "click", protocol.SwitchOff, nil, "")
	check(prompt, "click", protocol.InputDelivered, nil, "")
	check("Enable subtitles and save.", "click", protocol.SwitchOn, nil, "")
	check(prompt, "click", protocol.SwitchOn, func(d field) { d["previous_target"] = "Other" }, "")
	for _, modify := range []func(field){
		func(d field) { d["expired"] = true },
		func(d field) { d["error"] = "declined" },
		func(d field) { items := d["items"].([]field); d["items"] = append(items, items[0]) },
		func(d field) { d["items"].([]field)[0]["role"] = "AXStaticText" },
		func(d field) { d["items"].([]field)[0]["value"] = "mixed" },
		func(d field) { d["items"].([]field)[0]["truncated"] = true },
		func(d field) { d["items"].([]field)[0]["visual_only"] = true },
	} {
		check(prompt, "observe", "observed", modify, "")
		check(prompt, "click", protocol.SwitchOn, modify, "")
	}
}
