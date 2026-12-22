package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"strings"
	"testing"
	"time"

	"orb.local/core/protocol"
	"orb.local/core/realtime"
)

type inkHost struct {
	previewHost
	seen    []protocol.ComputerStep
	discard chan string
}

func (h *inkHost) Action(c context.Context, name string, arg any) (json.RawMessage, error) {
	if name == protocol.ActionDiscardInk {
		h.discard <- arg.(protocol.WindowPreview).Frame
		return nil, nil
	}
	if step, ok := arg.(protocol.ComputerStep); ok && step.Op == "ink" {
		h.seen = append(h.seen, step)
		return json.Marshal(map[string]any{"status": "ink_" + step.Ink.Phase})
	}
	return h.previewHost.Action(c, name, arg)
}
func TestInkRequiresDeliveredPicture(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 20, 10)), nil); err != nil {
		t.Fatal(err)
	}
	h := &inkHost{previewHost: previewHost{data: buf.Bytes()}, discard: make(chan string, 2)}
	tool := computerSteps(h)
	turn := realtime.ToolTurn{ResponseID: "one", CallID: "o", User: true, ID: 7}
	run := func(body string) string {
		out, e := tool.Run(realtime.WithToolTurn(t.Context(), turn), json.RawMessage(body))
		data, _ := json.Marshal(out)
		if e != nil || bytes.Contains(data, []byte("local-only")) {
			t.Fatal(e, "private token leaked")
		}
		return string(data)
	}
	const start = `{"op":"ink","frame":"forged","ink":{"phase":"begin","tool":"pen","path":"0,0","id":"v","seq":0}}`
	run(`{"op":"observe"}`)
	run(start)
	run(`{"op":"observe"}`)
	if len(h.seen) != 0 || len(tool.WindowPreview(t.Context(), "one", "o")) == 0 {
		t.Fatal("picture binding")
	}
	if result := run(strings.Replace(start, "0,0", "1001,0", 1)); !strings.Contains(result, "integer pairs") || len(h.seen) != 0 {
		t.Fatal("malformed geometry reached the host or lost its repair hint")
	}
	run(`{"op":"click","target":1,"ink":{"phase":"begin"}}`)
	turn.InspectionOnly = true
	run(start)
	turn.InspectionOnly = false
	if len(h.seen) != 0 || len(h.calls) != 2 {
		t.Fatal("read-only or mixed operation")
	}
	if !strings.Contains(run(start), "ink_begin") || len(h.seen) != 1 || h.seen[0].Frame != "local-only" {
		t.Fatal("drawing unbound")
	}
	run(`{"op":"key","key":"save"}`)
	if len(h.calls) != 2 {
		t.Fatal("drawing reused for input")
	}
	tool.DiscardPreview()
	tool.DiscardPreview()
	select {
	case token := <-h.discard:
		if token != "local-only" {
			t.Fatal("wrong turn")
		}
	case <-time.After(time.Second):
		t.Fatal("missing discard")
	}
	turn.ID++
	run(start)
	if len(h.seen) != 1 {
		t.Fatal("old picture used on a later turn")
	}
}

func TestInkStyleAndTerminalReceipt(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 20, 10)), nil); err != nil {
		t.Fatal(err)
	}
	h := &inkHost{previewHost: previewHost{data: buf.Bytes()}}
	tool := computerSteps(h)
	turn := realtime.ToolTurn{ResponseID: "turn", CallID: "view", ID: 1, User: true, GuidanceOnly: true}
	run := func(input string) string {
		out, err := tool.Run(realtime.WithToolTurn(t.Context(), turn), json.RawMessage(input))
		if err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(out)
		return string(data)
	}
	run(`{"op":"observe"}`)
	if len(tool.WindowPreview(t.Context(), "turn", "view")) == 0 {
		t.Fatal("missing image")
	}
	for _, raw := range []string{
		`{"op":"ink","color":"green","ink":{"tool":"pen","phase":"ready","id":"a","seq":0,"color":"red","path":"20,30"}}`,
		`{"op":"ink","key":"return","ink":{"tool":"pen","phase":"ready","id":"a","seq":0,"path":"20,30"}}`,
		`{"op":"ink","ink":"pen"}`,
		`{"op":"ink"}`,
	} {
		if !strings.Contains(run(raw), `"error"`) || len(h.seen) != 0 {
			t.Fatal(raw)
		}
	}
	const ready = `{"op":"ink","reset":true,"color":"green","ink":{"phase":"ready","id":"a","seq":0,"tool":"pen","path":"20,30"}}`
	if !strings.Contains(run(ready), "No further action") || len(h.seen) != 0 {
		t.Fatal("invalid packet limit ignored")
	}
	turn.ID++
	run(`{"op":"observe"}`)
	if len(tool.WindowPreview(t.Context(), "turn", "view")) == 0 {
		t.Fatal("drawing limit leaked across turns")
	}
	if !strings.Contains(run(ready), `"finish":true`) || len(h.seen) != 1 || !h.seen[0].InkOnly() || h.seen[0].Ink.Color != "green" || !h.seen[0].Ink.Replace {
		t.Fatal(h.seen)
	}
	turn.MultiStep = true
	if !strings.Contains(run(ready), `"finish":false`) {
		t.Fatal("truncated multi-step turn")
	}
}

func TestInkRevisionNeverClearsOtherMarks(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 20, 10)), nil); err != nil {
		t.Fatal(err)
	}
	h := &inkHost{previewHost: previewHost{data: buf.Bytes()}}
	tool := computerSteps(h)
	turn := realtime.ToolTurn{ID: 7, ResponseID: "r", CallID: "c", User: true, GuidanceOnly: true, OverlayOnly: true, ReplacePriorInk: true}
	run := func(body string) {
		if _, err := tool.Run(realtime.WithToolTurn(t.Context(), turn), json.RawMessage(body)); err != nil {
			t.Fatal(err)
		}
	}
	run(`{"op":"observe"}`)
	if len(tool.WindowPreview(t.Context(), "r", "c")) == 0 {
		t.Fatal("missing image")
	}
	run(`{"op":"clear"}`)
	if len(h.calls) != 1 {
		t.Fatal("cleared the layer before replacement")
	}
	first := `{"op":"ink","ink":{"id":"fix","phase":"ready","seq":0,"tool":"pen","path":"120,100 180,400"}}`
	run(first)
	run(first)
	run(`{"op":"ink","ink":{"id":"other","phase":"ready","seq":0,"tool":"pen","path":"80,30 50,40"}}`)
	if len(h.seen) != 3 || !h.seen[0].Ink.Replace || !h.seen[1].Ink.Replace || h.seen[2].Ink.Replace {
		t.Fatal("replacement must affect one ID only")
	}
}

func TestInkBaseBindsPreviewAndFinalToLiveBoard(t *testing.T) {
	h := newRepairBoard()
	epoch := uint64(7)
	h.board.Revision = func() uint64 { return epoch }
	handler := annotationTool(h, nil, computerSteps(h))
	run := func(id uint64, base string, preview bool, raw, want string) {
		t.Helper()
		ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{
			ID: id, User: true, ResponseID: "test", InkPreview: preview, InkBase: base, OverlayOnly: true,
		})
		out, err := handler.Run(ctx, json.RawMessage(raw))
		if data, _ := json.Marshal(out); err != nil || !strings.Contains(string(data), want) {
			t.Fatalf("turn %d: %s, %v", id, data, err)
		}
	}
	run(1, "", false, freehandMark, "ink_ready")
	run(2, "one", true, `{"op":"ink","ink":{"phase":"begin","seq":0,"id":"two","tool":"pen","path":"10,15"}}`, "ink_begin")
	run(2, "one", true, `{"op":"ink","ink":{"phase":"delta","seq":1,"id":"two","path":"20,25"}}`, "ink_delta")
	if len(h.scene.Marks) != 1 || h.scene.Preview == nil {
		t.Fatal("lost the base layer during preview")
	}
	run(2, "one", false, `{"op":"ink","ink":{"phase":"ready","seq":2,"id":"two","path":"10,15 20,25"}}`, "ink_ready")
	if h.commits != 2 || len(h.scene.Marks) != 2 || h.scene.Preview != nil || h.scene.Marks[0].Color != "red" {
		t.Fatal("continuation replaced the base layer")
	}
	third := strings.Replace(freehandMark, "one", "three", 1)
	run(3, "missing", false, third, "display_changed")
	epoch++
	run(4, "one", false, third, "display_changed")
	if h.commits != 2 || h.clears != 0 || h.unexpected != 0 {
		t.Fatal("a stale continuation reached the canvas")
	}
	run(5, "", false, third, "ink_ready")
	if h.commits != 3 || len(h.scene.Marks) != 1 || h.scene.Marks[0].ID != "three" {
		t.Fatal("an independent drawing reused dismissed layers")
	}
}
