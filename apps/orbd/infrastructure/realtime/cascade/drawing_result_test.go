package cascade

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func readyAck(id string, seq int) string {
	return fmt.Sprintf(`{"status":"ink_ready","finish":true,"id":%q,"seq":%d}`, id, seq)
}

func readyFor(t *testing.T, ev realtime.Event) string {
	t.Helper()
	var packet inkPacket
	if json.Unmarshal([]byte(ev.Arguments), &packet) != nil || packet.Ink.ID == "" || packet.Ink.Phase != "ready" {
		t.Fatal("expected ready packet")
	}
	scene, _, err := (ink.Scene{}).Apply(packet.Ink)
	if err != nil || len(scene.Marks) != 1 {
		t.Fatal("test display could not paint completed packet", err)
	}
	return attestedAck(packet.Ink.ID, packet.Ink.Seq, scene.Marks[0].Projection())
}

func attestedAck(id string, seq int, projection string) string {
	return strings.TrimSuffix(readyAck(id, seq), "}") + fmt.Sprintf(`,"projection":%q}`, projection)
}

func TestDrawingResultControlsSpeechAndCatalog(t *testing.T) {
	for _, tc := range []struct {
		name, fields string
		confirm      bool
	}{
		{"ready", `"status":"ink_ready","id":ID,"seq":0,"finish":true,"effect":"private"`, true},
		{"other operation", `"status":"highlighted","id":ID,"seq":0,"finish":true`, false},
		{"wrong id", `"status":"ink_ready","id":"wrong","seq":0,"finish":true`, false},
		{"absent id", `"status":"ink_ready","seq":0,"finish":true`, false},
		{"wrong sequence", `"status":"ink_ready","id":ID,"seq":1,"finish":true`, false},
		{"absent sequence", `"status":"ink_ready","id":ID,"finish":true`, false},
		{"error", `"status":"ink_ready","id":ID,"seq":0,"finish":true,"error":"private"`, false},
		{"duplicate", `"status":"ink_begin","status":"ink_ready","id":ID,"seq":0,"finish":true`, false},
		{"unexpected", `"status":"ink_ready","id":ID,"seq":0,"finish":true,"op":"clear"`, false},
		{"case", `"status":"ink_ready","id":ID,"Seq":0,"finish":true`, false},
		{"unfinished", `"status":"ink_ready","id":ID,"seq":0,"finish":false`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := &scriptModel{script: [][]llm.Delta{
				{{Done: true, Text: `{"mode":"ink","drawing":{"edit":"add_separate","color":"blue","caption":"Done!"}}`}},
				{{Done: true, ToolCalls: []llm.ToolCall{{ID: "geometry", Name: realtime.AnnotateScreen, Arguments: `{"points":["150,300","270,450"]}`}}}},
				{{Done: true, Text: `{"mode":"conversation"}`}}, {{Done: true, Text: "I'm listening."}}, {{Done: true, Text: `{"decision":"release"}`}},
			}}
			p := NewCustom(model, &fakeEar{}, fakeSpeech{})
			defer p.Close()
			ss, err := p.Open(t.Context(), realtime.Config{Language: "en", TextOnly: true, Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
			if err != nil {
				t.Fatal(err)
			}
			defer ss.Close()
			if err := ss.SendText("Draw a line."); err != nil {
				t.Fatal(err)
			}
			call := waitEvent(t, ss, realtime.ToolCall)
			var packet inkPacket
			if json.Unmarshal([]byte(call.Arguments), &packet) != nil || packet.Ink.ID == "" {
				t.Fatal("invalid command")
			}
			out := "{" + strings.ReplaceAll(tc.fields, "ID", fmt.Sprintf("%q", packet.Ink.ID)) + "}"
			if tc.confirm {
				var ack inkReceipt
				if json.Unmarshal([]byte(readyFor(t, call)), &ack) != nil || ack.Projection == "" {
					t.Fatal("missing display evidence")
				}
				out = strings.TrimSuffix(out, "}") + fmt.Sprintf(`,"projection":%q}`, ack.Projection)
			}
			if err := ss.RespondTool(call.CallID, out); err != nil {
				t.Fatal(err)
			}
			if ss.RespondTool(call.CallID, readyFor(t, call)) == nil {
				t.Fatal("accepted duplicate result")
			}
			spoken := waitEvent(t, ss, realtime.ResponseText).Text
			waitEvent(t, ss, realtime.ResponseDone)
			state, last := ss.(*session).canvasFacts()
			if spoken == "Done!" || (spoken == "Applied.") != tc.confirm || (len(model.reports) == 1) != tc.confirm || (len(model.reportReviews) == 1) != tc.confirm || strings.Contains(spoken, "private") || state == nil || (state.Committed != nil) != tc.confirm || state.Uncertain == tc.confirm || last == nil || (last.Status == "confirmed") != tc.confirm || len(model.requests()) != 2 {
				t.Fatal("inconsistent publication", spoken, last)
			}
			if err := ss.SendText("What happened?"); err != nil {
				t.Fatal(err)
			}
			waitEvent(t, ss, realtime.ResponseDone)
			data := model.requests()[2].Messages[1].Content
			if !strings.Contains(data, `"last_drawing_result":{"operation":"ink","status":"`+last.Status) || strings.Contains(data, packet.Ink.ID) || strings.Contains(data, "private") || strings.Contains(data, "150,300") {
				t.Fatal("wrong selection context", data)
			}
		})
	}
}

func TestDrawingResultOwnershipAcrossGenerations(t *testing.T) {
	pick := []llm.Delta{{Done: true, Text: `{"mode":"ink","drawing":{"edit":"add_separate","color":"green","caption":"Ready."}}`}}
	draw := []llm.Delta{{Done: true, ToolCalls: []llm.ToolCall{geometryCall("same-provider-id", `{"points":["30,50","50,70","|","170,230","270,380"]}`)}}}
	m := &scriptModel{script: [][]llm.Delta{pick, draw, pick, draw,
		{{Done: true, Text: `{"mode":"ink","drawing":{"edit":"edit_object","layer":1,"caption":"Moved!"}}`}},
		{{Done: true, ToolCalls: []llm.ToolCall{{Name: "edit_object", ID: "edit", Arguments: `{"id":99,"delete":true}`}}}},
		{{Done: true, Text: "Moved!"}}, {{Done: true, Text: `{"decision":"withhold"}`}},
	}}
	p := NewCustom(m, &fakeEar{}, fakeSpeech{})
	defer p.Close()
	var results = make(chan drawingResult, 3)
	p.TraceDrawing = func(_, _, op, status, reason string, _ int, _ bool) { results <- drawingResult{op, status, reason} }
	ss, err := p.Open(t.Context(), realtime.Config{Language: "en", TextOnly: true, Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	submit := func() realtime.Event {
		if err := ss.SendText("Draw two strokes."); err != nil {
			t.Fatal(err)
		}
		return waitEvent(t, ss, realtime.ToolCall)
	}
	first := submit()
	if err := ss.Interrupt(); err != nil {
		t.Fatal(err)
	}
	if !waitEvent(t, ss, realtime.ResponseDone).Interrupted {
		t.Fatal("missing interruption")
	}
	if state, last := ss.(*session).canvasFacts(); state == nil || !state.Uncertain || state.Pending != nil || last == nil || last.Status != "unknown" {
		t.Fatal("missing result was replayable")
	}
	next := submit()
	if first.CallID == next.CallID || ss.RespondTool(first.CallID, readyFor(t, first)) == nil {
		t.Fatal("late receipt consumed the fresh command")
	}
	if err := ss.RespondTool(next.CallID, readyFor(t, next)); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, ss, realtime.ResponseDone)
	before := ss.(*session).canvasSnapshot()
	if before == nil || len(before.Layers) != 1 || before.Committed == nil {
		t.Fatal("lost replacement")
	}
	if err := ss.SendText("Remove that part."); err != nil {
		t.Fatal(err)
	}
	if ev := waitEvent(t, ss, realtime.ResponseText); !strings.Contains(ev.Text, "couldn't apply") {
		t.Fatal("unresolved edit claimed success", ev.Text)
	}
	waitEvent(t, ss, realtime.ResponseDone)
	state, last := ss.(*session).canvasFacts()
	if state == nil || state.Committed != before.Committed || state.Pending != nil || last == nil || last.Reason != "unresolved_edit" || len(m.requests()) != 8 || len(m.requests()[6].Tools) != 0 || m.requests()[7].Tools[0].Name != "review_draft" {
		t.Fatal("unresolved edit changed catalog or requested a caption")
	}
	if err := ss.Close(); err != nil {
		t.Fatal(err)
	}
	close(results)
	got := map[string]bool{}
	for result := range results {
		got[result.Status] = true
	}
	if len(got) != 3 || !got["unknown"] || !got["confirmed"] || !got["failed"] {
		t.Fatal("incomplete command trace", got)
	}
}

func TestDrawingClearIsIndependentOfPreviousReceipt(t *testing.T) {
	for _, tc := range []struct{ outcome, status string }{
		{`{"status":"cleared"}`, "confirmed"},
		{`{"status":"ink_ready","finish":true,"id":"one","seq":0}`, "unknown"},
		{`{"status":"cleared","error":"display_changed"}`, "unknown"},
		{`{"error":"display_changed: stale frame"}`, "skipped"},
	} {
		s := &session{provider: &Provider{}}
		s.recordCanvas(&response{drawing: &canvasPlan{Design: "line"}, nextInk: "one"}, readyAck("one", 0))
		r := &response{}
		s.dispatchDrawing(r, "clear", nil)
		s.acceptCanvasReceipt(r, "clear", tc.outcome)
		state, last := s.canvasFacts()
		if last == nil || last.Operation != "clear" || last.Status != tc.status || (state != nil) != (tc.status == "unknown") || state != nil && !state.Uncertain {
			t.Fatal(tc.outcome, last)
		}
		s.acceptCanvasReceipt(r, "clear", `{"status":"cleared"}`)
		if r.result != last {
			t.Fatal("changed a terminal result")
		}
	}
}

func TestDrawingRepairCannotResetBudgetOnRejectedRedesign(t *testing.T) {
	const old = `{"points":["100,100","200,200","300,100"]}`
	proposal := func(raw string) []llm.Delta {
		return []llm.Delta{{Done: true, ToolCalls: []llm.ToolCall{geometryCall("stroke", raw)}}}
	}
	m := &scriptModel{script: [][]llm.Delta{
		{{Done: true, Text: `{"mode":"ink","drawing":{"edit":"add_separate","color":"red","caption":"Angle."}}`}}, proposal(old),
		{{Done: true, Text: `{"mode":"ink","drawing":{"edit":"replace_latest","redesign":true,"design":"a new angle","color":"red","caption":"Updated."}}`}},
		proposal(strings.Replace(old, "200,200", "1020,200", 1)), proposal(`{"points":["200,200"]}`),
		proposal(strings.Replace(old, "200,200", "180,250", 1)),
	}}
	p := NewCustom(m, &fakeEar{}, fakeSpeech{})
	defer p.Close()
	ss, err := p.Open(t.Context(), realtime.Config{Language: "en", TextOnly: true, Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	if err := ss.SendText("Draw a red angle."); err != nil {
		t.Fatal(err)
	}
	ev := waitEvent(t, ss, realtime.ToolCall)
	if err := ss.RespondTool(ev.CallID, readyFor(t, ev)); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, ss, realtime.ResponseDone)
	if err := ss.SendText("Try a new angle."); err != nil {
		t.Fatal(err)
	}
	if line := waitEvent(t, ss, realtime.ResponseText).Text; line == "Updated." {
		t.Fatal("accepted unchanged redesign")
	}
	waitEvent(t, ss, realtime.ResponseDone)
	state, last := ss.(*session).canvasFacts()
	if len(m.requests()) != 5 || state == nil || state.Pending == nil || state.Committed == nil || state.Committed.contours != old || last == nil || last.Reason != "repeated_design" {
		t.Fatal("retried or replaced a duplicate design", len(m.requests()), last)
	}
}
