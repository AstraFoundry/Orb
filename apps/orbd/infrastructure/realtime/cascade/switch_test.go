package cascade

import (
	"encoding/json"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
)

func TestSwitchProgressUsesOnlyLivePairedEvidence(t *testing.T) {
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
		if got := s.desktopStopCue(string(raw), messages); got != "" {
			t.Errorf("premature end for %q: %q", prompt, got)
		}
		cue := func() string { return s.verifiedProgress(messages) }
		if got := cue(); got != want {
			t.Errorf("prompt %q, %s: %q, want %q", prompt, raw, got, want)
		}
		messages[2].ToolCallID = "other"
		if cue() != "" {
			t.Fatal("mismatched receipt")
		}
	}
	const prompt = "Enable subtitles"
	check(prompt, "observe", "observed", nil, "")
	check(prompt, "click", protocol.SwitchOn, nil, "It's on now.")
	check("Disable Subtitles.", "click", protocol.SwitchOff, nil, "It's off now.")
	check(prompt, "key", protocol.SwitchOn, nil, "")
	check("Zeig mir die Änderung.", "click", protocol.SwitchOff, nil, "It's off now.")
	check(prompt, "click", protocol.InputDelivered, nil, "")
	check("Enable subtitles and save.", "click", protocol.SwitchOn, nil, "It's on now.")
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

func TestSelectedSwitchReturnsToPlannerWithFreshEvidence(t *testing.T) {
	const click = `{"op":"click","target":1}`
	const after = `{"status":"` + protocol.SwitchOn + `","app":"test.player","previous_target":"Subtitles","items":[{"id":1,"role":"AXCheckBox","label":"Subtitles","value":"on"}]}`
	const answer = "Subtitles are on."
	model := &scriptModel{script: [][]llm.Delta{
		{{Done: true, ToolCalls: []llm.ToolCall{{ID: "intent", Name: "select_context", Arguments: `{"mode":"control"}`}}}},
		{{Done: true, ToolCalls: []llm.ToolCall{{ID: "command", Name: "computer_step", Arguments: click}}}},
		{{Done: true, Text: answer}},
	}}
	p := NewCustom(model, &fakeEar{}, fakeSpeech{})
	defer p.Close()
	s, err := p.Open(t.Context(), realtime.Config{Language: "en", TextOnly: true, PrimeDesktop: true, Tools: []realtime.Tool{{Name: "computer_step"}, {Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SendText("Enable subtitles"); err != nil {
		t.Fatal(err)
	}
	prime := waitEvent(t, s, realtime.ToolCall)
	if prime.Arguments != `{"op":"prime"}` {
		t.Fatal(prime)
	}
	if err := s.RespondTool(prime.CallID, `{"status":"observed","app":"test.player","items":[{"id":1,"role":"AXCheckBox","label":"Subtitles","value":"off"}]}`); err != nil {
		t.Fatal(err)
	}
	action := waitEvent(t, s, realtime.ToolCall)
	if action.Arguments != click {
		t.Fatal(action)
	}
	if _, intent := s.(*session).activeTurn(); intent.task.App != "test.player" {
		t.Fatal("live observation lost its application")
	}
	if err := s.RespondTool(action.CallID, after); err != nil {
		t.Fatal(err)
	}
	if got := waitEvent(t, s, realtime.ResponseText); got.Text != answer {
		t.Fatal(got)
	}
	waitEvent(t, s, realtime.ResponseDone)
	requests := model.requests()
	if len(requests) != 3 {
		t.Fatal("planner did not see the switch result")
	}
	messages := requests[2].Messages
	if messages[len(messages)-1].Content != after {
		t.Fatal("missing updated state")
	}
}
