package cascade

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func geometryCall(id, raw string) llm.ToolCall {
	return llm.ToolCall{ID: id, Name: realtime.AnnotateScreen, Arguments: raw}
}

func TestDrawingCommandIsSealedOnce(t *testing.T) {
	const a = `{"points":["130,230","180,250"]}`
	const b = `{"points":["350,450","400,510"]}`
	const c = `{"points":["510,590","600,680"]}`
	p := &inkStream{display: turnContext{Color: "red"}.displayStyle(), send: func(raw string) string {
		var pkt inkPacket
		if json.Unmarshal([]byte(raw), &pkt) != nil || pkt.Ink.Phase != "begin" {
			t.Fatal(raw)
		}
		return inkAck(pkt.Ink)
	}}
	p.accept(geometryCall("a", a[:len(a)-2]))
	p.accept(geometryCall("b", b[:8]))
	p.accept(geometryCall("a", a[len(a)-2:]))
	p.accept(geometryCall("b", b[8:]))
	p.accept(geometryCall("c", c))
	if p.seq != 1 {
		t.Fatal("expected one real preview")
	}
	s := new(session)
	final := []llm.ToolCall{geometryCall("a", `{ "points":["130,230","180,250","310,350"]}`), geometryCall("b", " "+b), geometryCall("c", c)}
	calls, err := s.finishDrawing(t.Context(), llm.Request{}, p, final, true)
	var packet inkPacket
	if err != nil || len(calls) != 1 || json.Unmarshal([]byte(calls[0].Arguments), &packet) != nil || packet.Ink.ID != p.display.ID || packet.Ink.Phase != "ready" || packet.Ink.Seq != 1 || packet.Ink.Path != "130,230 180,250 310,350 | 350,450 400,510 | 510,590 600,680" {
		t.Fatal("unexpected ready", calls, err)
	}
	p.accept(geometryCall("late", b))
	if _, err := s.finishDrawing(t.Context(), llm.Request{}, p, final, true); !errors.Is(err, errDrawingProtocol) || p.seq != 1 || len(p.parts) != 0 {
		t.Fatal("reopened a sealed batch")
	}
}

func TestDrawingCommandRejectsChangedStream(t *testing.T) {
	a := geometryCall("a", `{"points":["110,120","220,240"]}`)
	b := geometryCall("b", `{"points":["330,340","440,450"]}`)
	c := geometryCall("c", `{"points":["500,620","700,800"]}`)
	for _, tc := range []struct {
		name  string
		final []llm.ToolCall
	}{
		{"missing", []llm.ToolCall{a, c}}, {"single", []llm.ToolCall{a}},
		{"reordered", []llm.ToolCall{a, c, b}}, {"duplicate", []llm.ToolCall{a, b, b, c}},
		{"substitution", []llm.ToolCall{a, geometryCall("d", b.Arguments), c}},
		{"coordinate", []llm.ToolCall{a, geometryCall("b", c.Arguments), c}},
		{"same number", []llm.ToolCall{a, geometryCall("b", strings.Replace(b.Arguments, "330", "0330", 1)), c}},
		{"other operation", []llm.ToolCall{a, {ID: "b", Name: "computer_step", Arguments: b.Arguments}, c}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &inkStream{display: turnContext{Color: "green"}.displayStyle()}
			for _, call := range []llm.ToolCall{a, b, c} {
				p.accept(call)
			}
			if _, err := new(session).finishDrawing(t.Context(), llm.Request{}, p, tc.final, true); !errors.Is(err, errDrawingProtocol) || p.repairAttempted {
				t.Fatal("authorized changed stream", err)
			}
		})
	}
}

func TestDrawingDraftEnvelope(t *testing.T) {
	const a = `{"points":["10,20","30,40"]}`
	const path = `{"color":"red","fill":false,"path":"M10 10L80 80"}`
	const contours = `{"strokes":[` + path + `]}`
	for _, tc := range []struct {
		name, raw, final string
		choice           turnContext
		want             bool
	}{
		{"duplicate input", `{"points":[],"points":["10,20","30,40"]}`, a, turnContext{}, false},
		{"duplicate contour", strings.Replace(contours, `"fill"`, `"fill":true,"fill"`, 1), contours, turnContext{Color: "multicolor"}, false},
		{"fill change", contours, strings.Replace(contours, "false", "true", 1), turnContext{Color: "multicolor"}, false},
		{"color change", contours, strings.Replace(contours, "red", "blue", 1), turnContext{Color: "multicolor"}, false},
		{"label", `{"text":"Å","x":42,"y":300}`, `{"x":42, "y":300,"text":"\u00c5"}`, turnContext{Brush: "text"}, true},
		{"changed label", `{"text":"a","x":42,"y":300}`, `{"x":42, "y":300,"text":"b"}`, turnContext{Brush: "text"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &inkStream{display: tc.choice.displayStyle()}
			if p.compatibleDraft(tc.raw, tc.final) != tc.want {
				t.Fatal("unexpected comparison")
			}
		})
	}
}

func TestDrawingCorrectionHasNoHostAndPreservesSiblings(t *testing.T) {
	const red = `{"path":"M10 10L35 35","color":"red","fill":false}`
	const blue = `{"path":"M80 80L90 90","color":"blue","fill":false}`
	const green = `{"path":"M110 110L130 130","color":"green","fill":false}`
	const bad = `{"path":"M80 80L90 90","color":"private-invalid","fill":false}`
	for _, tc := range []struct {
		name, records, patch, want string
		queries                    int
	}{
		{"missing color", red, blue, "red:10,10 35,35 | blue:80,80 90,90", 1},
		{"still monochrome", red, red, "", 1},
		{"middle record", red + "," + bad + "," + green, blue, "red:10,10 35,35 | blue:80,80 90,90 | green:110,110 130,130", 1},
		{"extra records", red + "," + bad + "," + green, blue + "," + green, "", 1},
		{"mixed operation", red + `,{"op":"clear"}`, blue, "", 0},
		{"duplicate field", red + `,{"fill":true,"fill":false}`, blue, "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			patch := geometryCall("patch", `{"strokes":[`+tc.patch+`]}`)
			m := &scriptModel{script: [][]llm.Delta{{{Done: true, ToolCalls: []llm.ToolCall{patch}}}}}
			s := &session{provider: &Provider{model: m}}
			p := &inkStream{display: turnContext{Color: "multicolor"}.displayStyle()}
			req := llm.Request{Tools: []llm.Tool{{Name: realtime.AnnotateScreen}}, WindowPreview: func(context.Context) []byte { t.Fatal("window requested"); return nil }, DescribeWindow: true, StreamArguments: true}
			draft := geometryCall("draft", `{"strokes":[`+tc.records+`]}`)
			calls, err := s.finishDrawing(t.Context(), req, p, []llm.ToolCall{draft}, true)
			if (err == nil) != (tc.want != "") || len(m.requests()) != tc.queries {
				t.Fatal("unexpected correction", err, len(m.requests()))
			}
			if tc.want != "" && (len(calls) != 1 || !strings.Contains(calls[0].Arguments, tc.want)) {
				t.Fatal("lost sibling", calls)
			}
			if tc.queries > 0 {
				q := m.requests()[0]
				if q.WindowPreview != nil || q.NavigationProgress != nil || q.DescribeWindow || q.StreamArguments || !q.RequireTool || len(q.Tools) != 1 || strings.Contains(q.Messages[0].Content, "private-invalid") {
					t.Fatal("bad correction context")
				}
				if s.correctContours(t.Context(), req, p, []llm.ToolCall{draft}) || len(m.requests()) > 1 {
					t.Fatal("retried correction")
				}
			}
		})
	}
}
