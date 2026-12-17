package cascade

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestContourStreamPaintsOnlyCompleteRecords(t *testing.T) {
	var updates []inkPacket
	stream := inkStream{display: (turnContext{Color: "multicolor", Width: 6}).displayStyle(), send: func(data string) string {
		var pkt inkPacket
		if err := json.Unmarshal([]byte(data), &pkt); err != nil {
			t.Fatal(err)
		}
		updates = append(updates, pkt)
		return inkAck(pkt.Ink)
	}}
	call := llm.ToolCall{Name: realtime.AnnotateScreen, ID: "a"}
	chunk := func(part string) {
		frag := call
		frag.Arguments = part
		call.Arguments += part
		stream.last = time.Time{}
		stream.accept(frag)
	}
	chunk(`{"strokes":[{"color":"red","fill":true,"path":"M100 100L300 100L200 300Z"`)
	if len(updates) != 0 {
		t.Fatal("incomplete shape appeared")
	}
	chunk(`},{"color":"magenta","fill":false,"path":"M50 60 L70`)
	chunk(` 80M100 200L300 400"},`)
	chunk(`{"color":"green","fill":true,"path":"M20 20 Q50 0 80 20 C80 60 20 60 20 20Z"}]}`)
	if len(updates) != 2 || !updates[0].Ink.Square || updates[0].Ink.Path != "red!:100,100 300,100 200,300 100,100" || updates[1].Ink.Path != "| magenta:50,60 70,80 | magenta:100,200 300,400" {
		t.Fatal("lost contour or lift", updates)
	}
	changed := call
	changed.Arguments = strings.Replace(call.Arguments, "red", "blue", 1)
	if stream.finish([]llm.ToolCall{changed}) {
		t.Fatal("changed a preview color")
	}
	calls := []llm.ToolCall{call}
	if !stream.finish(calls) {
		t.Fatal("matching contour failed")
	}
	var pkt inkPacket
	if json.Unmarshal([]byte(calls[0].Arguments), &pkt) != nil || pkt.Ink.Seq != 2 || pkt.Ink.Square {
		t.Fatal("unexpected terminal style")
	}
	next, _, err := stream.scene.Apply(pkt.Ink)
	if err != nil || len(next.Marks) != 1 || next.Preview != nil {
		t.Fatal(err)
	}
	m := next.Marks[0]
	pts := m.Points
	if !m.Square || m.Width != 6 || len(pts) != 33 || !pts[0].Fill || !pts[6].Move || !pts[8].Move || pts[8].Color != "green" || !pts[8].Fill || pts[14].Y != 10 || pts[32].X != 20 || pts[32].Y != 20 {
		t.Fatal("unexpected geometry", m)
	}
}

func TestContoursRejectUntrustedOrUnboundedData(t *testing.T) {
	const valid = `{"color":"cyan","fill":false,"path":"M10 20 L30 40"}`
	if parts, ok := contours(`{"strokes":[`+strings.Repeat(valid+",", maxContours-1)+valid+`]}`, true, 0); !ok || len(parts) != maxContours {
		t.Fatal("valid detailed picture rejected")
	}
	for _, item := range []string{
		strings.Repeat(valid+",", maxContours) + valid,
		`{"color":"red","color":"cyan","fill":false,"path":"M10 20 L30 40"}`,
		`{"color":"cyan","path":"M10 20 L30 40"}`,
		strings.Replace(valid, "cyan", "unknown", 1),
		strings.Replace(valid, "false", "true", 1),
		strings.Replace(valid, "false", "null", 1),
		strings.Replace(valid, "false", `false,"op":"click"`, 1),
	} {
		if _, ok := contours(`{"strokes":[`+item+`]}`, true, 0); ok {
			t.Fatal("accepted malformed record")
		}
	}
	for _, bad := range []string{"", "M1 2", "M1 2 L3", "M0 0 L1001 1", "M1 1 L2 -3", "M0 0 Q10 20 30", "M10 10 L40 40 Z L50 50", "M1 1 A2 2 0 0 2 3 3", "M1 1 A2 2 0 0 0 3", "M0 0 A10 10 0 0 1 20 0", "M1 1 A0 2 0 1 0 3 3", "M10 10 L1 1 M", "<svg/>", "M0 0 L10 20" + strings.Repeat(" L1 2", 500)} {
		if _, ok := contourPath([]byte(strings.Replace(valid, "M10 20 L30 40", bad, 1))); ok {
			t.Fatal("accepted", bad)
		}
	}
}

func TestContourArcCircleAndSweep(t *testing.T) {
	path, ok := flattenContour("M 445 385 A 18 18 0 1 0 481 385 A 18 18 0 1 0 445 385 Z", "red", true)
	if !ok || !strings.HasPrefix(path, "red!:445,385 ") || !strings.Contains(path, "463,403") || !strings.Contains(path, "463,367") || !strings.HasSuffix(path, "445,385") {
		t.Fatal(path)
	}
	for _, arc := range []string{"M10 20 A1 1 0 0 1 50 20", "M500 500 A40 65 45 1 0 535 510"} {
		if _, ok := flattenContour(pathReader(arc), "blue", false); !ok {
			t.Fatal(arc)
		}
	}
}

func TestOneCommitForSplitGeometry(t *testing.T) {
	p := inkStream{display: (turnContext{Brush: "pen"}).displayStyle()}
	first := llm.ToolCall{ID: "a", Name: realtime.AnnotateScreen, Arguments: `{"points":["10,20","30,40"]}`}
	second := llm.ToolCall{ID: "b", Name: realtime.AnnotateScreen, Arguments: `{"points":["50,60","70,80"]}`}
	for _, bad := range []llm.ToolCall{first, {ID: "b", Name: "computer_step", Arguments: second.Arguments}, {ID: "b", Name: second.Name, Arguments: `{"points":["50,60","70,80"],"op":"clear"}`}} {
		if _, ok := p.combineGeometry([]llm.ToolCall{first, bad}); ok {
			t.Fatal("accepted mixed or duplicate call")
		}
	}
	p.send = func(raw string) string {
		var pkt inkPacket
		if err := json.Unmarshal([]byte(raw), &pkt); err != nil {
			t.Fatal(err)
		}
		return inkAck(pkt.Ink)
	}
	p.accept(llm.ToolCall{ID: "a", Name: first.Name, Arguments: `{"points":["10,20","30,40"`})
	p.accept(llm.ToolCall{ID: "a", Name: first.Name, Arguments: `]}`})
	p.accept(second)
	combined, ok := p.combineGeometry([]llm.ToolCall{first, second})
	calls := []llm.ToolCall{combined}
	if !ok || !p.attempted || !p.finish(calls) || !strings.Contains(calls[0].Arguments, "10,20 30,40 | 50,60 70,80") {
		t.Fatal(calls)
	}
}

func TestIncompleteMulticolorDoesNotCommit(t *testing.T) {
	p := inkStream{display: (turnContext{Color: "multicolor"}).displayStyle()}
	if p.finish([]llm.ToolCall{{ID: "a", Name: realtime.AnnotateScreen, Arguments: `{"strokes":[{"color":"green","fill":false,"path":"M1 2 L3 4"}]}`}}) {
		t.Fatal("one color satisfied a multicolor request")
	}
}

func TestRepairUnpaintedContoursOnly(t *testing.T) {
	const prefix = `{"strokes":[{"path":"M10 10L20 20","color":"red","fill":false},`
	const invalid = `{"path":"M60 60L70 70","color":"dark","fill":true}]}`
	const valid = `{"strokes":[{"path":"M60 60L70 70","color":"blue","fill":false}]}`
	for _, tc := range []struct {
		name, tool, patch string
		accept            bool
	}{
		{"valid", realtime.AnnotateScreen, valid, true},
		{"extra terminator", realtime.AnnotateScreen, valid, true},
		{"bad color", realtime.AnnotateScreen, strings.Replace(valid, "blue", "dark", 1), false},
		{"other tool", "computer_step", valid, false},
		{"invalid field", realtime.AnnotateScreen, strings.Replace(valid, `"fill":false`, `"fill":false,"op":"click"`, 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &scriptModel{script: [][]llm.Delta{{{Done: true, ToolCalls: []llm.ToolCall{{ID: "patch", Name: tc.tool, Arguments: tc.patch}}}}}}
			s := session{provider: &Provider{model: m}}
			previews := 0
			p := inkStream{display: (turnContext{Color: "multicolor"}).displayStyle(), send: func(raw string) string {
				previews++
				var pkt inkPacket
				if err := json.Unmarshal([]byte(raw), &pkt); err != nil {
					t.Fatal(err)
				}
				return inkAck(pkt.Ink)
			}}
			call := llm.ToolCall{ID: "draft", Name: realtime.AnnotateScreen, Arguments: prefix}
			p.accept(call)
			call.Arguments = invalid
			if tc.name == "extra terminator" {
				call.Arguments = strings.TrimPrefix(valid, `{"strokes":[`) + "}"
			}
			p.last = time.Time{}
			p.accept(call)
			call.Arguments = prefix + call.Arguments
			calls := []llm.ToolCall{call}
			req := llm.Request{Tools: []llm.Tool{{Name: realtime.AnnotateScreen}}}
			if p.finish(calls) || s.correctContours(t.Context(), req, &p, calls) != tc.accept || previews != 1 || len(m.requests()) != 1 {
				t.Fatal("unexpected repair")
			}
			if tc.accept && !strings.Contains(calls[0].Arguments, "red:10,10 20,20 | blue:60,60 70,70") {
				t.Fatal("changed previewed geometry", calls)
			}
		})
	}
}
