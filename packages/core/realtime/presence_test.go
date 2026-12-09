package realtime

import (
	"context"
	"strings"
	"testing"
)

func TestRestWakeAndNoteTools(t *testing.T) {
	p := newVoice()
	var awake []bool
	var said, posted string
	r := openTest(t, p, nil, RuntimeOptions{
		OnPresence: func(on bool) { awake = append(awake, on) },
		OnNote: func(_ context.Context, say, body string) error {
			said, posted = say, body
			return nil
		},
	})
	s := p.Session
	names := map[string]bool{}
	for _, tool := range p.Config.Tools {
		names[tool.Name] = true
	}
	for _, name := range []string{ToolRest, ToolWake, ToolPostNote} {
		if !names[name] {
			t.Fatalf("session tools missing %s", name)
		}
	}
	s.events <- Event{Kind: ResponseStarted, ResponseID: "voice"}
	kind(t, r, ResponseStarted)
	s.events <- Event{Kind: ToolCall, ResponseID: "voice", CallID: "rest", Tool: ToolRest, Arguments: `{}`}
	if !strings.Contains(readValue(t, s.reply), `"resting":true`) {
		t.Fatal("rest receipt missing")
	}
	s.events <- Event{Kind: ToolCall, ResponseID: "voice", CallID: "wake", Tool: ToolWake, Arguments: `{}`}
	if !strings.Contains(readValue(t, s.reply), `"awake":true`) {
		t.Fatal("wake receipt missing")
	}
	if len(awake) != 2 || awake[0] || !awake[1] {
		t.Fatalf("presence callbacks %#v", awake)
	}
	body := "Prices moved. The regular close was 354. After hours it slipped a little further."
	s.events <- Event{Kind: ToolCall, ResponseID: "voice", CallID: "note", Tool: ToolPostNote, Arguments: `{"say":"Prices moved.","body":"` + body + `"}`}
	receipt := readValue(t, s.reply)
	if !strings.Contains(receipt, `"posted":true`) || said != "Prices moved." || posted != body {
		t.Fatalf("receipt %s say %q body %q", receipt, said, posted)
	}
}

func TestPostNoteShortensALongStageLine(t *testing.T) {
	p := newVoice()
	var said string
	r := openTest(t, p, nil, RuntimeOptions{
		OnNote: func(_ context.Context, say, _ string) error {
			said = say
			return nil
		},
	})
	s := p.Session
	s.events <- Event{Kind: ResponseStarted, ResponseID: "voice"}
	kind(t, r, ResponseStarted)
	longSay := "Prices moved today and the regular session close was higher than yesterday. After hours the quote slipped. Tomorrow's open is the next check."
	s.events <- Event{Kind: ToolCall, ResponseID: "voice", CallID: "note", Tool: ToolPostNote, Arguments: `{"say":"` + longSay + `","body":"` + longSay + ` More detail lives in the note itself so the stage stays short."}`}
	if !strings.Contains(readValue(t, s.reply), `"posted":true`) {
		t.Fatal("note was not posted")
	}
	if said != "Prices moved today and the regular session close was higher than yesterday." {
		t.Fatalf("stage line %q", said)
	}
}

func TestInstructionsNameRestWakeAndNote(t *testing.T) {
	text := BuildInstructions(Profile{Tasks: true})
	for _, want := range []string{"post_note", "Call rest", "Call wake", "home stage"} {
		if !strings.Contains(text, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
}
