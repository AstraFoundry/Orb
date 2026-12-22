package cascade

import (
	"encoding/json"
	"strings"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestRejectedPreviewExplainsFailureAndKeepsPendingRequest(t *testing.T) {
	selection := func(args string) []llm.Delta {
		return []llm.Delta{{Done: true, ToolCalls: []llm.ToolCall{{ID: "select", Name: "select_context", Arguments: args}}}}
	}
	preview := llm.ToolCall{ID: "draft", Name: realtime.AnnotateScreen, Arguments: `{"points":["120,220","180,250",`}
	model := &scriptModel{script: [][]llm.Delta{
		selection(`{"mode":"ink","drawing":{"edit":"add_separate","color":"green","caption":"Finished!"}}`),
		{{ArgumentFragment: &preview}, {Done: true}},
		selection(`{"mode":"interruption_feedback"}`), {{Text: "Only a preview was ready.", Done: true}},
		selection(`{"mode":"ink","drawing":{"edit":"resume"}}`),
		{{Done: true, ToolCalls: []llm.ToolCall{{ID: "retry", Name: realtime.AnnotateScreen, Arguments: `{"points":["80,50","210,70"]}`}}}},
	}}
	p := NewCustom(model, &fakeEar{}, fakeSpeech{})
	defer p.Close()
	ss, err := p.Open(t.Context(), realtime.Config{Language: "en", Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	const request = "Draw a green line."
	if err := ss.SendText(request); err != nil {
		t.Fatal(err)
	}
	call := waitEvent(t, ss, realtime.ToolCall)
	var packet inkPacket
	if !call.InkPreview || json.Unmarshal([]byte(call.Arguments), &packet) != nil {
		t.Fatal("missing preview")
	}
	if err := ss.RespondTool(call.CallID, inkAck(packet.Ink)); err != nil {
		t.Fatal(err)
	}
	line := waitEvent(t, ss, realtime.ResponseText).Text
	if !strings.Contains(line, "preview") || strings.Contains(line, "Finished!") {
		t.Fatal(line)
	}
	waitEvent(t, ss, realtime.ResponseAudio)
	if waitEvent(t, ss, realtime.ResponseDone).Interrupted {
		t.Fatal("failure explanation was cut off")
	}
	state := ss.(*session).canvasSnapshot()
	if state == nil || state.Committed != nil || state.Pending == nil || state.Interruption != "validation" || state.Uncertain {
		t.Fatal("rejection lost or committed the drawing")
	}
	if err := ss.SendText("Why did it disappear?"); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, ss, realtime.ResponseDone)
	reqs := model.requests()
	if len(reqs) != 4 || len(reqs[3].Tools) != 0 || !strings.Contains(reqs[3].Messages[0].Content, rejectedDrawingContext) {
		t.Fatal("missing cause or extra tool")
	}
	recent := reqs[2].Messages[1].Content
	if !strings.Contains(recent, request) || !strings.Contains(recent, line) || strings.Contains(recent, "120,220") || strings.Contains(recent, "Finished!") {
		t.Fatal("incorrect public history", recent)
	}
	if err := ss.SendText("Try drawing it again."); err != nil {
		t.Fatal(err)
	}
	retry := waitEvent(t, ss, realtime.ToolCall)
	var ready inkPacket
	if retry.InkPreview || json.Unmarshal([]byte(retry.Arguments), &ready) != nil || ready.Ink.Phase != "ready" || ready.Ink.ID == packet.Ink.ID {
		t.Fatal("missing new final submission")
	}
	if err := ss.RespondTool(retry.CallID, `{"status":"ink_ready","id":"`+ready.Ink.ID+`","finish":true,"seq":0}`); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, ss, realtime.ResponseDone)
	state = ss.(*session).canvasSnapshot()
	if state == nil || state.Committed == nil || state.Committed.Request != request || state.Pending != nil || state.Interruption != "" {
		t.Fatal("stale rejection after confirmed retry")
	}
}
