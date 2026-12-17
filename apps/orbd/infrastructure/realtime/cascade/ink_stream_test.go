package cascade

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"orb.local/core/ink"
	"orb.local/core/llm"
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
