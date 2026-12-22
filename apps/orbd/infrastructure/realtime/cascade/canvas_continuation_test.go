package cascade

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestCanvasMovesBetweenTypedAndSpokenTurns(t *testing.T) {
	selectInk := func(args string) []llm.Delta {
		return []llm.Delta{{Done: true, ToolCalls: []llm.ToolCall{{ID: "pick", Name: "select_context", Arguments: args}}}}
	}
	draw := func(args string) []llm.Delta {
		return []llm.Delta{{Done: true, ToolCalls: []llm.ToolCall{{ID: "stroke", Name: realtime.AnnotateScreen, Arguments: args}}}}
	}
	const stripe = `{"points":["100,150","200,300","150,210"]}`
	const crossbar = `{"strokes":[{"color":"red","fill":false,"path":"M 120 225 L 180 225"}]}`
	const wider = `{"strokes":[{"color":"red","fill":false,"path":"M 100 225 L 200 225"}]}`
	model := &scriptModel{script: [][]llm.Delta{
		selectInk(`{"mode":"ink","drawing":{"edit":"add_separate","design":"a stripe","color":"green","brush":"pen","width":4,"caption":"A green stripe."}}`),
		draw(stripe),
		selectInk(`{"mode":"ink","drawing":{"edit":"recolor","layer":1,"design":"a red stripe","color":"red","caption":"Red."}}`),
		selectInk(`{"mode":"ink","drawing":{"edit":"recolor","layer":1,"design":"a blue stripe","color":"blue","caption":"Blue."}}`),
		selectInk(`{"mode":"ink","drawing":{"edit":"add_detail","layer":1,"design":"a horizontal crossbar","color":"red","brush":"pen","width":3,"caption":"Added the bar."}}`),
		draw(crossbar),
		selectInk(`{"mode":"ink","drawing":{"edit":"replace_layer","layer":2,"design":"a wider crossbar","color":"red","brush":"pen","width":3,"caption":"Wider."}}`),
		draw(wider),
		selectInk(`{"mode":"ink","drawing":{"edit":"add_separate","design":"a loop on the right","color":"red","brush":"pen","width":3,"caption":"Added."}}`),
		draw(`{"points":["700,400","850,470","850,560","700,400"]}`),
	}}
	var shared DesktopContinuation
	ear := &fakeEar{}
	open := func(typed bool) realtime.Session {
		t.Helper()
		p := NewCustom(model, ear, fakeSpeech{})
		p.Continuation = &shared
		t.Cleanup(p.Close)
		s, err := p.Open(t.Context(), realtime.Config{TextOnly: typed, Language: "en", Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	typed, voice := open(true), open(false)
	var prior string
	for i, turn := range []struct {
		session        realtime.Session
		request, color string
	}{
		{typed, "Draw a green stripe.", "green"},
		{voice, "Make it red.", "red"},
		{typed, "Now blue.", "blue"},
	} {
		s := turn.session
		if s == voice {
			ear.latest().events <- application.HearingEvent{Kind: application.SpeechFinal, Text: turn.request}
		} else if err := s.SendText(turn.request); err != nil {
			t.Fatal(err)
		}
		call := waitEvent(t, s, realtime.ToolCall)
		var packet inkPacket
		if call.Tool != realtime.AnnotateScreen || call.PriorInk != prior || json.Unmarshal([]byte(call.Arguments), &packet) != nil ||
			packet.Ink.ID == "" || packet.Ink.ID == prior || packet.Ink.Color != turn.color || packet.Ink.Width != 4 || packet.Ink.Path != "100,150 200,300 150,210" {
			t.Fatalf("turn %d did not preserve the intended layer: %+v", i, call)
		}
		if i != 0 {
			requests := model.requests()
			selector := requests[len(requests)-1]
			data := selector.Messages[len(selector.Messages)-1].Content
			if !strings.Contains(data, `"layers"`) || strings.Contains(data, prior) || strings.Contains(data, "100,150") {
				t.Fatalf("unexpected selector context: %s", data)
			}
		}
		prior = packet.Ink.ID
		if err := s.RespondTool(call.CallID, fmt.Sprintf(`{"status":"ink_ready","id":%q,"finish":true,"seq":0}`, prior)); err != nil {
			t.Fatal(err)
		}
		waitEvent(t, s, realtime.ResponseDone)
	}
	if len(model.requests()) != 4 {
		t.Fatal("recolor regenerated the drawing")
	}
	baseID := prior
	var detailID string
	for _, s := range []realtime.Session{voice, typed} {
		if s == voice {
			ear.latest().events <- application.HearingEvent{Kind: application.SpeechFinal, Text: "Add a red crossbar halfway up it."}
		} else if err := s.SendText("Widen the crossbar."); err != nil {
			t.Fatal(err)
		}
		call := waitEvent(t, s, realtime.ToolCall)
		var packet inkPacket
		if json.Unmarshal([]byte(call.Arguments), &packet) != nil || packet.Ink.ID == "" || packet.Ink.Square || strings.Contains(packet.Ink.Path, "100,150") {
			t.Fatal("addition redrew the base or changed its coordinate system")
		}
		requests := model.requests()
		geometry := requests[len(requests)-1].Messages
		data := geometry[len(geometry)-1].Content
		if !strings.Contains(data, `"base_geometry":`+stripe) || strings.Contains(data, baseID) {
			t.Fatalf("geometry expected the original points without the private key: %s", data)
		}
		if s == voice {
			if call.InkBase != baseID || call.PriorInk != "" || strings.Contains(data, "previous_geometry") {
				t.Fatal("addition was given replacement authority")
			}
			detailID = packet.Ink.ID
		} else if call.PriorInk != detailID || call.InkBase != "" || !strings.Contains(data, `"previous_geometry":`+crossbar) || strings.Contains(data, detailID) {
			t.Fatal("revision did not target only the addition")
		}
		if err := s.RespondTool(call.CallID, fmt.Sprintf(`{"status":"ink_ready","id":%q,"finish":true,"seq":0}`, packet.Ink.ID)); err != nil {
			t.Fatal(err)
		}
		waitEvent(t, s, realtime.ResponseDone)
	}
	state := typed.(*session).canvasSnapshot()
	if state == nil || len(state.Layers) != 2 || state.Layers[0].key != baseID || state.Layers[0].plan.contours != stripe ||
		state.Layers[1].On != 1 || state.Layers[1].plan.contours != wider || state.Layers[1].key == detailID {
		t.Fatal("revision changed the base or left an obsolete addition")
	}
	if err := typed.SendText("Leave the stripe and crossbar alone. Add a loop on the right."); err != nil {
		t.Fatal(err)
	}
	call := waitEvent(t, typed, realtime.ToolCall)
	requests := model.requests()
	geometry := requests[len(requests)-1].Messages
	data := geometry[len(geometry)-1].Content
	if call.PriorInk != "" || call.InkBase != "" || strings.Contains(data, "stripe") || strings.Contains(data, "crossbar") || !strings.Contains(data, "a loop on the right") {
		t.Fatalf("independent geometry inherited unrelated work: %s", data)
	}
	if err := typed.Interrupt(); err != nil {
		t.Fatal(err)
	}
}

func TestCanvasHandoffBoundaries(t *testing.T) {
	for _, scenario := range []string{"handoff", "expired", "disabled", "wrong receipt", "late receipt"} {
		t.Run(scenario, func(t *testing.T) {
			var d DesktopContinuation
			begin := func(s *session) *response {
				r := &response{}
				s.active = r
				d.take(r)
				d.syncCanvas(s, r)
				return r
			}
			cfg := realtime.Config{Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}}
			first := &session{provider: &Provider{Continuation: &d}, cfg: cfg}
			r := begin(first)
			r.nextInk, r.drawing, r.contours = "one", &canvasPlan{Request: "private request", Design: "boat", Color: "blue", brush: "pen"}, "private points"
			first.recordCanvas(r, `{"status":"ink_ready","id":"one","finish":true,"seq":0}`)
			first.canvas.Interruption, first.canvas.LastPoint = "speech", "private point"
			first.canvas.Pending = &canvasPlan{Request: "unconfirmed"}
			d.confirmCanvas(r, first.canvas)
			second := &session{cfg: cfg}
			next := begin(first)
			if first.canvas.Pending == nil {
				t.Fatal("discarded a local pending edit")
			}
			switch scenario {
			case "expired":
				d.canvasUntil = time.Now().Add(-time.Second)
				d.publish(next, nil, false)
			case "disabled":
				begin(&session{cfg: realtime.Config{ScreenOff: true}})
			case "wrong receipt", "late receipt":
				d.invalidateCanvas(next)
				first.canvas.Uncertain = true
				next.nextInk, next.drawing, next.priorInk = "two", &canvasPlan{Design: "ship"}, "one"
				if scenario == "late receipt" {
					begin(second)
					first.recordCanvas(next, `{"status":"ink_ready","id":"two","finish":true,"seq":0}`)
				} else {
					first.recordCanvas(next, `{"status":"ink_ready","id":"wrong","finish":true,"seq":0}`)
				}
				d.confirmCanvas(next, first.canvas)
			}
			begin(second)
			if scenario == "handoff" {
				got := second.canvas
				if len(got.Layers) != 1 || got.mark != "one" || got.Committed == nil || got.Committed.Request != "" || got.Committed.contours != "private points" ||
					got.Layers[0].plan != got.Committed || got.Pending != nil || got.LastPoint != "" || got.Interruption != "" || got.recent {
					t.Fatal("handoff must carry only confirmed artwork")
				}
				if first.canvas.Committed.Request != "private request" {
					t.Fatal("handoff mutated the origin")
				}
			} else if second.canvasSnapshot() != nil {
				t.Fatal("restored an unavailable layer")
			}
			begin(first)
			if first.canvas.Pending != nil || (first.canvas.Committed != nil) != (scenario == "handoff") {
				t.Fatal("returning session kept stale state")
			}
		})
	}
}

// A session can be retired between emitting a command and getting its
// result, or between receiving the result and finishing the spoken cue.
func TestCanvasHandoffAtDispatchAndReceipt(t *testing.T) {
	const recolor = `{"mode":"ink","drawing":{"edit":"recolor","layer":1,"color":"red","caption":"Red."}}`
	for _, tc := range []struct {
		name, selection, op, receipt string
		committed                    bool
	}{
		{"stop before receipt", `{"mode":"stop"}`, "stop", "", false},
		{"clear before receipt", `{"mode":"clear"}`, "clear", "", false},
		{"replacement before receipt", recolor, "ink", "", false},
		{"replacement rejected", recolor, "ink", `{"error":"unknown_layer"}`, false},
		{"replacement confirmed", recolor, "ink", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &DesktopContinuation{}
			old := &response{nextInk: "first", drawing: &canvasPlan{Design: "stripe", Color: "green", brush: "pen", width: 4}, contours: `{"points":["100,150","200,300","150,210"]}`}
			d.take(old)
			var origin session
			origin.recordCanvas(old, `{"status":"ink_ready","id":"first","finish":true,"seq":0}`)
			d.confirmCanvas(old, origin.canvas)
			model := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: tc.selection}}}}
			p := NewCustom(model, &fakeEar{}, fakeSpeech{})
			defer p.Close()
			p.Continuation = d
			cfg := realtime.Config{TextOnly: true, Language: "en", Tools: []realtime.Tool{{Name: "computer_step"}, {Name: realtime.AnnotateScreen}}}
			s, err := p.Open(t.Context(), cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if err := s.SendText(tc.name); err != nil {
				t.Fatal(err)
			}
			call := waitEvent(t, s, realtime.ToolCall)
			var packet inkPacket
			if json.Unmarshal([]byte(call.Arguments), &packet) != nil || packet.Op != tc.op {
				t.Fatal(call)
			}
			if tc.committed {
				tc.receipt = readyFor(t, call)
			}
			if tc.receipt != "" {
				if err := s.RespondTool(call.CallID, tc.receipt); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.Interrupt(); err != nil {
				t.Fatal(err)
			}
			next := &session{cfg: cfg}
			r := &response{}
			d.take(r)
			d.syncCanvas(next, r)
			if tc.committed {
				if next.canvas.mark != packet.Ink.ID || next.canvas.Committed == nil || next.canvas.Committed.Color != "red" {
					t.Fatal("lost confirmed edit")
				}
			} else if next.canvasSnapshot() != nil {
				t.Fatal("a dispatched command left an obsolete layer available")
			}
		})
	}
}
