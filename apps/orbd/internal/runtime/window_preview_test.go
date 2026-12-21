package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"strings"
	"testing"

	"orb.local/core/protocol"
	"orb.local/core/realtime"
)

type previewHost struct {
	testComputer
	frames []string
	data   []byte
}

func (h *previewHost) Action(ctx context.Context, name string, arg any) (json.RawMessage, error) {
	if name != protocol.ActionWindowPreview {
		if step, ok := arg.(protocol.ComputerStep); ok && step.Op == "observe" {
			h.calls = append(h.calls, step)
			return json.RawMessage(`{"status":"observed","frame":"local-only","items":[{"id":1,"label":"Open"}]}`), nil
		}
		return h.testComputer.Action(ctx, name, arg)
	}
	h.frames = append(h.frames, arg.(protocol.WindowPreview).Frame)
	return json.Marshal(protocol.ScreenSnapshot{Image: h.data})
}

func TestPrivatePreviewConsumedOnceWithoutSpendingAction(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	host := &previewHost{data: buf.Bytes()}
	tool := computerSteps(host)
	ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true, ResponseID: "r", CallID: "c"})
	out, err := tool.Run(ctx, json.RawMessage(`{"op":"observe"}`))
	wire, _ := json.Marshal(out)
	if err != nil || strings.Contains(string(wire), "local-only") || strings.Contains(string(wire), "image") {
		t.Fatal("leaked private attachment")
	}
	if tool.WindowPreview(ctx, "old", "c") != nil || tool.WindowPreview(ctx, "r", "wrong") != nil || len(host.frames) != 0 {
		t.Fatal("foreign call")
	}
	if !bytes.Equal(tool.WindowPreview(ctx, "r", "c"), buf.Bytes()) || tool.WindowPreview(ctx, "r", "c") != nil || len(host.frames) != 1 || host.frames[0] != "local-only" {
		t.Fatal("bad preview binding")
	}
	if _, err = tool.Run(ctx, json.RawMessage(`{"op":"highlight","target":1,"target_label":"wrong"}`)); err != nil || len(host.calls) != 1 {
		t.Fatal("a numeral in the image authorized a different mark")
	}
	if _, err = tool.Run(ctx, json.RawMessage(`{"op":"click","target":1}`)); err != nil || len(host.calls) != 1 {
		t.Fatal("missing target label authorized input")
	}
	if _, err = tool.Run(ctx, json.RawMessage(`{"op":"click","target":1,"target_label":"Open"}`)); err != nil || len(host.calls) != 2 || host.calls[1].Frame != "local-only" {
		t.Fatal("missing action after preview")
	}
	if tool.WindowPreview(ctx, "r", "c") != nil {
		t.Fatal("declined frame reused")
	}
}
func TestRejectUnusableWindowImage(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 1281, 1)), nil); err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{nil, []byte("invalid"), buf.Bytes(), make([]byte, 2<<20+1)} {
		if windowPreview(t.Context(), &previewHost{data: data}, "f") != nil {
			t.Fatal("unusable preview accepted")
		}
	}
}

func TestQuestionCannotManipulateDesktop(t *testing.T) {
	host := &testComputer{}
	tool := computerSteps(host)
	ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true, InspectionOnly: true})
	for _, op := range []string{"observe", "click", "highlight", "scroll_down", "key", "type", "snapshot"} {
		if _, err := tool.Run(ctx, json.RawMessage(`{"op":"`+op+`","target":1}`)); err != nil {
			t.Fatal(err)
		}
	}
	if len(host.calls) != 1 || host.calls[0].Op != "observe" {
		t.Fatal("dispatched an action for a question")
	}
}

func TestDragRequiresBothImageLabels(t *testing.T) {
	items := []json.RawMessage{json.RawMessage(`{"id":1,"label":"A"}`), json.RawMessage(`{"id":2,"label":"B"}`)}
	step := protocol.ComputerStep{Op: "drag", Target: 1, To: 2}
	if matchesLabeledTargets(json.RawMessage(`{"target_label":"A","to_label":"X"}`), step, items) ||
		!matchesLabeledTargets(json.RawMessage(`{"target_label":"A","to_label":"B"}`), step, items) {
		t.Fatal("drag mismatch")
	}
}

type iconHost struct{ previewHost }

func (h *iconHost) Action(ctx context.Context, name string, arg any) (json.RawMessage, error) {
	data, err := h.previewHost.Action(ctx, name, arg)
	if name == protocol.ActionComputer {
		data = bytes.Replace(data, []byte(`"label":"Open"`), []byte(`"label":"Open","visual_only":true,"icon":"A"`), 1)
	}
	return data, err
}
func TestUnpicturedIconCannotAuthorizeInput(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	h := &iconHost{previewHost{data: buf.Bytes()}}
	tool := computerSteps(h)
	run := func(ctx context.Context, raw string) {
		if _, err := tool.Run(ctx, json.RawMessage(raw)); err != nil {
			t.Fatal(err)
		}
	}
	const click = `{"op":"click","target":1,"target_label":"Open"}`
	for id := uint64(1); id <= 2; id++ {
		ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: id, User: true, ResponseID: "r", CallID: "c"})
		run(ctx, `{"op":"observe"}`)
		if id == 1 {
			for i := 0; i < 3; i++ {
				run(ctx, click)
			}
			run(ctx, `{"op":"observe"}`)
			if len(h.calls) != 1 {
				t.Fatal("unpictured input or retries allowed")
			}
		} else {
			if len(tool.WindowPreview(ctx, "r", "c")) == 0 {
				t.Fatal("missing preview")
			}
			run(ctx, click)
			if len(h.calls) != 3 || h.calls[2].Op != "click" {
				t.Fatal("fresh user turn blocked")
			}
		}
	}
}

type movingWindow struct{ clicks int }

func (h *movingWindow) Action(_ context.Context, _ string, arg any) (json.RawMessage, error) {
	if arg.(protocol.ComputerStep).Op == "observe" {
		return json.RawMessage(`{"frame":"local","status":"observed","items":[{"id":1}]}`), nil
	}
	h.clicks++
	return json.RawMessage(`{"status":"screen_changed: observe again"}`), nil
}
func TestUnboundInputStopsButReadbackRemains(t *testing.T) {
	h := &movingWindow{}
	tool := computerSteps(h)
	for id := uint64(1); id <= 2; id++ {
		ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: id, User: true})
		for i := 0; i < 4; i++ {
			r, err := tool.Run(ctx, json.RawMessage(`{"op":"observe"}`))
			data, _ := json.Marshal(r)
			if err != nil || !bytes.Contains(data, []byte("observed")) {
				t.Fatal("readback lost")
			}
			if _, err := tool.Run(ctx, json.RawMessage(`{"op":"click","target":1}`)); err != nil {
				t.Fatal(err)
			}
		}
		// This legacy host supplies neither app nor window identity.
		// Do not retry even once when the binding cannot be verified.
		if h.clicks != int(id) {
			t.Fatalf("tried %d inputs", h.clicks)
		}
	}
}

func TestMissingPointerTargetsStayInPreflight(t *testing.T) {
	items := []json.RawMessage{json.RawMessage(`{"id":1,"label":"A"}`)}
	for _, step := range []protocol.ComputerStep{
		{Op: "scroll_up"}, {Op: "scroll_down"}, {Op: "drag", To: 1}, {Op: "drag", Target: 1},
	} {
		if matchesLabeledTargets(json.RawMessage(`{"target_label":"A","to_label":"A"}`), step, items) {
			t.Fatal(step)
		}
	}
}

type gridHost struct{ previewHost }

func (h *gridHost) Action(ctx context.Context, name string, arg any) (json.RawMessage, error) {
	if p, ok := arg.(protocol.ComputerStep); ok && p.Op == "observe" {
		return json.RawMessage(`{"status":"observed","frame":"current","items":[{"id":1,"label":"Paints","role":"AXGrid","focused":true}]}`), nil
	}
	return h.previewHost.Action(ctx, name, arg)
}

func TestGridRequiresPictureAndCellTextBeforeHostReview(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 48, 48)), nil); err != nil {
		t.Fatal(err)
	}
	ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true, ResponseID: "r", CallID: "c"})
	for _, pictured := range []bool{false, true} {
		h := &gridHost{previewHost: previewHost{data: buf.Bytes()}}
		tool := computerSteps(h)
		call := func(args string) string {
			result, err := tool.Run(ctx, json.RawMessage(args))
			if err != nil {
				t.Fatal(err)
			}
			b, _ := json.Marshal(result)
			return string(b)
		}
		if !strings.Contains(call(`{"op":"observe"}`), "unique word") {
			t.Fatal("missing hint")
		}
		if pictured && tool.WindowPreview(ctx, "r", "c") == nil {
			t.Fatal("no picture")
		}
		if !strings.Contains(call(`{"op":"click","target":1,"target_label":"Paints"}`), "No click sent") || len(h.calls) > 0 {
			t.Fatal("whole grid click")
		}
		got := call(`{"op":"click","target":1,"target_label":"Paints","text":"Blue"}`)
		if pictured {
			if len(h.calls) != 1 || h.calls[0].Frame != "current" || h.calls[0].Text != "Blue" {
				t.Fatal(h.calls, got)
			}
		} else if len(h.calls) != 0 || !strings.Contains(got, "target_unverified") {
			t.Fatal(h.calls, got)
		}
	}
}

func TestRetryTargetsExposeOnlyTheSuppliedBindings(t *testing.T) {
	items := []json.RawMessage{
		json.RawMessage(`{"id":1,"label":"Next","role":"AXButton","X":12,"Y":30}`),
		json.RawMessage(`{"id":2,"label":"Next","role":"AXButton","X":12,"Y":67}`),
		json.RawMessage(`{"id":3,"label":"& >","role":"AXLink","target":90,"target_label":"untrusted"}`),
		json.RawMessage(`{"id":37,"label":"invalid"}`),
		json.RawMessage(`{"id":5,"label":""}`),
	}
	original, _ := json.Marshal(items)
	proposal := retryTargets(items, "drag")
	data, _ := json.Marshal(proposal)
	var got struct {
		Error string
		Items []struct {
			Target      int
			TargetLabel string `json:"target_label"`
			ID, Y       int
			Label       string
		}
	}
	if err := json.Unmarshal(data, &got); err != nil || len(got.Items) != 3 || !strings.Contains(got.Error, "to_label") {
		t.Fatal(string(data), err)
	}
	for i, item := range got.Items {
		if item.Target != i+1 || item.TargetLabel != []string{"Next", "Next", "& >"}[i] || item.ID != 0 || item.Label != "" {
			t.Fatal(item)
		}
	}
	if got.Items[0].Y != 30 || got.Items[1].Y != 67 {
		t.Fatal("dropped ambiguity context")
	}
	after, _ := json.Marshal(items)
	if !bytes.Equal(original, after) {
		t.Fatal("modified the canonical view")
	}
	p := protocol.ComputerStep{Op: "drag", Target: 1, To: 3}
	if matchesLabeledTargets(json.RawMessage(`{"target_label":"Next","to_label":"Next"}`), p, items) || !matchesLabeledTargets(json.RawMessage(`{"target_label":"Next","to_label":"& >"}`), p, items) {
		t.Fatal("changed validation")
	}
}

func TestCaptionCannotBorrowAnIDOrSendInput(t *testing.T) {
	for _, arg := range []string{
		`{"op":"circle","visible_text":"Coast"}`,
		`{"op":"highlight","visible_text":"Coast"}`,
		`{"op":"arrow","visible_text":"Coast"}`,
		`{"op":"circle","visible_text":"Coast","target":1}`,
		`{"op":"circle","visible_text":"Coast","target_label":"Open"}`,
		`{"op":"click","visible_text":"Coast","target":1,"target_label":"Open"}`,
		`{"op":"key","visible_text":"Coast","key":"undo"}`,
	} {
		var p protocol.ComputerStep
		raw := json.RawMessage(arg)
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		if matchesLabeledTargets(raw, p, nil) != strings.HasSuffix(arg, `"Coast"}`) {
			t.Fatal(arg)
		}
	}
	host := &previewHost{}
	tool := computerSteps(host)
	ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true, GuidanceOnly: true})
	tool.Run(ctx, json.RawMessage(`{"op":"observe"}`))
	tool.Run(ctx, json.RawMessage(`{"op":"circle","visible_text":"Coast"}`))
	if len(host.calls) != 1 {
		t.Fatal("used caption without sharing")
	}
}

func TestCellFocusUsesFormattingHint(t *testing.T) {
	for _, role := range []string{"AXCell", "table cell"} {
		cell := json.RawMessage(`{"id":2,"focused":true,"role":"` + role + `"}`)
		grid := json.RawMessage(`{"id":1,"focused":true,"role":"table"}`)
		hint, _ := viewHints([]json.RawMessage{grid, cell}, false, false, false)
		if !strings.Contains(hint, "toolbar") || strings.Contains(hint, "Double-click") {
			t.Fatal(hint)
		}
	}
}
