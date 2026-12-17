package cascade

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

const header = `{"op":"ink","ink":{"id":"b","seq":0,"phase":"ready","tool":"marker","color":"red","width":4,"path":"`
const points = "0,0 10,5 20,0 30,5 40,0 50,5 60,0 70,5 80,0 90,5 100,0"

func collectInk(t *testing.T, raw string, send func(ink.Update) string) (*inkStream, []llm.ToolCall) {
	t.Helper()
	p := &inkStream{send: func(data string) string {
		var packet inkPacket
		if json.Unmarshal([]byte(data), &packet) != nil || packet.Op != "ink" || packet.Ink.Phase != "begin" && packet.Ink.Phase != "delta" {
			t.Fatal("non-preview dispatch")
		}
		return send(packet.Ink)
	}}
	call := llm.ToolCall{ID: "call", Name: "computer_step"}
	for _, c := range raw {
		call.Arguments = string(c)
		p.accept(call)
	}
	call.Arguments = raw
	return p, []llm.ToolCall{call}
}

func inkAck(u ink.Update) string {
	return fmt.Sprintf(`{"status":"ink_%s","id":"%s","seq":%d}`, u.Phase, u.ID, u.Seq)
}

func TestInkStreamExtendsWithoutDuplicating(t *testing.T) {
	for _, raw := range []string{
		`{"finish":false,"ink":{"tool":"pen","color":"red","id":"seq","path":"` + points + `"}}`,
		`{"ink":{"id":"x","color":"red","seq":0,"tool":"pen","path":"` + points + `"},"op":"ink","finish":false}`,
		header + points + `|1,1 2,2"},"finish":false}`,
		`{"finish":false,` + header[1:] + points + `"}}`,
	} {
		p, calls := collectInk(t, raw, inkAck)
		if p.seq != 2 || len(p.scene.Preview.Points) != 10 || !p.finish(calls) {
			t.Fatalf("unexpected preview %d", p.seq)
		}
		var packet inkPacket
		if json.Unmarshal([]byte(calls[0].Arguments), &packet) != nil || packet.Ink.Seq != 2 || packet.Finish == nil || *packet.Finish {
			t.Fatal("lost finish or sequence")
		}
		scene, _, err := p.scene.Apply(packet.Ink)
		if err != nil || len(scene.Marks) != 1 || scene.Preview != nil || scene.Marks[0].Color != "red" || len(scene.Marks[0].Points) != strings.Count(packet.Ink.Path, ",") {
			t.Fatal("lost or doubled vertices", err)
		}
		if _, paint, err := scene.Apply(packet.Ink); paint || err != nil {
			t.Fatal("repainted")
		}
	}
}

func TestInkStreamNoProvisionalDispatch(t *testing.T) {
	for _, raw := range []string{
		strings.Replace(header, `"ink"`, `"click"`, 1) + points,
		strings.Replace(header, `"seq":0`, `"seq":1`, 1) + points,
		strings.Replace(header, "marker", "text", 1) + points,
		strings.Replace(header, "ready", "cancel", 1) + points,
		strings.Replace(header, `"phase"`, `"seq":0,"phase"`, 1) + points,
		strings.Replace(header, "marker", "pen", 1) + "1001,0 " + points,
		strings.Replace(header, `"path"`, `"anchor":"File","path"`, 1) + points,
		header + "1,2 3,4 5,6 7,8 9,1",
		header + "0,0 1,1|1,5 2,5 3,0 4,1 ",
	} {
		p, calls := collectInk(t, raw, func(ink.Update) string { t.Fatal("unconfirmed dispatch"); return "" })
		if !p.finish(calls) || calls[0].Arguments != raw {
			t.Fatal("changed final-only path")
		}
	}
}

func TestInkStreamLateChangesCannotCommit(t *testing.T) {
	for _, suffix := range []string{`"},"op":"click"}`, `","color":"blue"}}`, `"},"finish":true,"finish":true}`, `"},"target":7}`, ` 1020,1"}}`, `"`} {
		p, calls := collectInk(t, header+points+suffix, inkAck)
		if !p.attempted || p.finish(calls) {
			t.Fatal("accepted", suffix)
		}
	}
	raw := header + points + `"}}`
	p, calls := collectInk(t, raw, inkAck)
	if p.finish(nil) || p.finish(append(calls, calls[0])) {
		t.Fatal("missing or batched call")
	}
	calls[0].ID = "another"
	if p.finish(calls) {
		t.Fatal("identity mismatch")
	}
	if !p.finish(append(calls, llm.ToolCall{Name: "computer_step", Arguments: `{"op":"stop"}`})) {
		t.Fatal("lost stop")
	}
	p, calls = collectInk(t, raw, func(ink.Update) string { return `{"status":"screen_changed"}` })
	if p.finish(calls) {
		t.Fatal("stale frame")
	}
}

func TestDisplayStreamCarriesPenLiftsAndValidatesTail(t *testing.T) {
	var updates []ink.Update
	p := &inkStream{display: (turnContext{Brush: "marker", Color: "red"}).displayStyle(), send: func(s string) string {
		var pkt inkPacket
		if json.Unmarshal([]byte(s), &pkt) != nil || pkt.Op != "ink" {
			t.Fatal(s)
		}
		updates = append(updates, pkt.Ink)
		return inkAck(pkt.Ink)
	}}
	call := llm.ToolCall{Name: realtime.AnnotateScreen, ID: "a"}
	var raw string
	chunk := func(s string) {
		p.last = time.Time{} // simulate chunks spaced beyond the coalescing interval
		call.Arguments = s
		raw += s
		p.accept(call)
	}
	chunk(`{"points":["10,10","20,2`)
	if len(updates) != 0 {
		t.Fatal("painted an unterminated coordinate")
	}
	chunk(`0","|",`)
	chunk(`"60,60",`)
	if len(updates) != 1 || updates[0].Phase != "begin" || updates[0].Path != "10,10 20,20" {
		t.Fatal(updates)
	}
	chunk(`"70,70","80,`)
	chunk(`80",`)
	chunk(`"90,90"]}`)
	if len(updates) != 3 || updates[1].Path != "| 60,60 70,70" || updates[2].Path != "80,80" || !p.scene.Preview.Points[2].Move {
		t.Fatal(updates)
	}
	call.Arguments = raw
	calls := []llm.ToolCall{call}
	if !p.finish(calls) {
		t.Fatal("did not accept matching final")
	}
	var ready inkPacket
	if json.Unmarshal([]byte(calls[0].Arguments), &ready) != nil || ready.Ink.Seq != 3 {
		t.Fatal(calls)
	}
	scene, _, err := p.scene.Apply(ready.Ink)
	if err != nil || scene.Preview != nil || len(scene.Marks) != 1 || len(scene.Marks[0].Points) != 6 || !scene.Marks[0].Points[2].Move {
		t.Fatal("lost lift or replayed preview", err)
	}
	if p.finish([]llm.ToolCall{call, call}) {
		t.Fatal("allowed extra operation")
	}
	call.Arguments = strings.Replace(raw, "10,10", "11,11", 1)
	if p.finish([]llm.ToolCall{call}) {
		t.Fatal("committed revised preview")
	}
}

func TestDisplayStreamNeverProjectsOtherTools(t *testing.T) {
	for _, name := range []string{"computer_step", "look_at_screen", realtime.ToolSpawnThinking} {
		p := &inkStream{display: (turnContext{Brush: "marker", Color: "red"}).displayStyle(), send: func(string) string { t.Fatal("escaped annotation scope"); return "" }}
		p.accept(llm.ToolCall{Name: name, ID: "a", Arguments: header + points + " "})
	}
}

func TestDisplayStyleSeparateFromGeometry(t *testing.T) {
	for _, raw := range []string{
		`{"points":["10,20","30,40"],"text":"description"}`,
		`{"points":["10,20","30,40"],"color":"blue"}`,
		`{"points":["10,20","30,40"],"points":["30,40"]}`,
		`{"points":["10,20","30,40"],"op":"click"}`,
		`{"points":["M10,20","C30,40"]}`,
		`{"points":["red:10,20","red:30,40"]}`,
		`{"points":["10,20","30,40","|"]}`,
		`{"points":["10,20",null]}`,
		`{"points":["10,20"]}`,
	} {
		p := inkStream{display: (turnContext{}).displayStyle()}
		if p.finish([]llm.ToolCall{{ID: "a", Name: realtime.AnnotateScreen, Arguments: raw}}) {
			t.Fatal(raw)
		}
	}
	for _, tc := range []struct{ brush, raw string }{
		{"text", `{"text":"North","points":["40,100"]}`},
		{"pen", `{"points":["0,0","1000,1000"]}`},
	} {
		p := inkStream{display: (turnContext{Brush: tc.brush, Color: "red", Width: 6}).displayStyle()}
		calls := []llm.ToolCall{{ID: "a", Name: realtime.AnnotateScreen, Arguments: tc.raw}}
		if !p.finish(calls) {
			t.Fatal("single delivery rejected")
		}
		var pkt inkPacket
		if json.Unmarshal([]byte(calls[0].Arguments), &pkt) != nil || pkt.Op != "ink" || pkt.Ink.Tool != tc.brush || pkt.Ink.Width != 6 || pkt.Ink.Color != "red" || pkt.Ink.Phase != "ready" || pkt.Ink.Seq != 0 {
			t.Fatal("lost selected style", pkt)
		}
	}
}
