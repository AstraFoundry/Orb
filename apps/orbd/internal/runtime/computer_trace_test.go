package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"orb.local/core/ink"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
)

type diagnosticHost struct{}

func (diagnosticHost) Action(ctx context.Context, method string, arg any) (json.RawMessage, error) {
	if method == protocol.ActionWindowPreview {
		return json.RawMessage(`{"image":"hidden"}`), nil
	}
	if arg.(protocol.ComputerStep).Op == "observe" {
		return json.RawMessage(`{"status":"observed","frame":"hidden-token","total":83,"app":"com.apple.systempreferences","items":[{"id":1,"role":"AXRow","sidebar":true,"label":"Wi‑Fi"},{"id":2,"role":"AXRow","label":"Battery","selected":true},{"id":3,"role":"AXTextField","label":"hidden-account","value":"hidden-field","focused":true},{"id":4,"role":"hidden-role","label":"hidden-network","value":"on"}]}`), nil
	}
	return json.RawMessage(`{"status":"user_takeover_or_screen_changed: hidden-details","diagnostic":"title"}`), nil
}

type traceCanvasHost struct{ canvasHost }

func (h *traceCanvasHost) Action(ctx context.Context, method string, arg any) (json.RawMessage, error) {
	p := arg.(protocol.ComputerStep)
	if p.Op == protocol.DisplayBegin && p.PriorInk == "hidden-base" {
		p.PriorInk = ""
	}
	return h.canvasHost.Action(ctx, method, p)
}

func TestComputerTraceDrawingReceipts(t *testing.T) {
	for _, tc := range []struct {
		name, hostStatus, op, want, binding string
	}{
		{"new", "ink_ready", protocol.DisplayInk, "ink_ready", "independent"},
		{"replace", "ink_ready", protocol.DisplayInk, "ink_ready", "replace"},
		{"append", "ink_ready", protocol.DisplayInk, "ink_ready", "append"},
		{"clear", "", "clear", "cleared", ""},
		{"changed", "display_changed: hidden-detail", protocol.DisplayInk, "display_changed", ""},
		{"unknown", "hidden-status", protocol.DisplayInk, "display_unconfirmed", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			trace := &computerTrace{log: slog.New(slog.NewJSONHandler(&buf, nil))}
			host := &traceCanvasHost{canvasHost{status: tc.hostStatus}}
			tool := tracedComputerSteps(host, trace)
			turn := realtime.ToolTurn{ID: 13, ResponseID: "hidden-response", CallID: "hidden-call", User: true, DisplayDrawing: true, GuidanceOnly: true}
			body := strings.Replace(freehandMark, `"one"`, `"hidden-stroke"`, 1)
			switch tc.name {
			case "clear":
				turn.ClearDisplay = true
				body = `{"op":"clear"}`
			case "replace":
				turn.PriorInk = "hidden-prior"
			case "append":
				turn.InkBase = "hidden-base"
			}
			if _, err := tool.Run(realtime.WithToolTurn(t.Context(), turn), json.RawMessage(body)); err != nil {
				t.Fatal(err)
			}
			var event struct {
				Op, Status, Binding string
				Host                bool
				Blocked             bool `json:"blocked_before_input"`
			}
			if err := json.Unmarshal(buf.Bytes(), &event); err != nil {
				t.Fatal(err)
			}
			confirmed := tc.want == "ink_ready" || tc.want == "cleared"
			if event.Op != tc.op || event.Status != tc.want || event.Binding != tc.binding || event.Host != confirmed || event.Blocked != (tc.want == "display_changed") {
				t.Fatal(buf.String())
			}
			for _, private := range []string{"hidden", "host-private", "400,450", "550,400", "primary display overlay"} {
				if strings.Contains(buf.String(), private) {
					t.Fatalf("private drawing data in trace: %s", buf.String())
				}
			}
		})
	}
}

func TestTraceDrawingRejectsMismatchedReceipt(t *testing.T) {
	turn := realtime.ToolTurn{DisplayDrawing: true}
	step := protocol.ComputerStep{Op: protocol.DisplayInk, Ink: &ink.Update{ID: "private", Seq: 3, Phase: "ready"}}
	for _, r := range []map[string]any{
		{"status": "ink_ready", "id": "other", "seq": 3},
		{"status": "ink_ready", "id": "private", "seq": 2},
		{"status": "ink_ready", "id": "private", "seq": 3, "error": "unconfirmed"},
		{"status": "ink_begin", "id": "private", "seq": 3},
		{"status": "ink_ready: secret", "id": "private", "seq": 3},
	} {
		if traceDrawingReceipt(turn, step, r) != "" {
			t.Fatal("accepted invalid drawing receipt")
		}
	}
}

func TestComputerTraceRedactsAndCorrelates(t *testing.T) {
	dir := t.TempDir()
	tr, stop := openComputerTrace(dir, slog.Default())
	defer stop()
	tool := tracedComputerSteps(diagnosticHost{}, tr)
	turn := realtime.ToolTurn{User: true, ID: 8, ResponseID: "hidden-id", CallID: "hidden-observe"}
	tr.scope(turn.ResponseID, "control", true, true)
	run := func(arg string) {
		result, err := tool.Run(realtime.WithToolTurn(t.Context(), turn), json.RawMessage(arg))
		b, _ := json.Marshal(result)
		if err != nil || bytes.Contains(b, []byte("diagnostic")) || bytes.Contains(b, []byte("hidden-token")) || bytes.Contains(b, []byte("total")) {
			t.Fatalf("host-only fields leaked: %s", b)
		}
	}
	run(`{"op":"observe","query":"hidden-search"}`)
	tool.WindowPreview(t.Context(), turn.ResponseID, turn.CallID)
	turn.CallID = "hidden-repair"
	run(`{"op":"key","key":"return","target":3,"target_label":"hidden-account"}`)
	turn.CallID = "hidden-action"
	run(`{"op":"click","target":1}`)
	tr.scope("hidden-provider", "hidden-choice", false, false)
	stop()
	path := filepath.Join(dir, "computer.jsonl")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	text := string(data)
	for _, want := range []string{`"mode":"control"`, `"resumed":true`, `"label":"Wi‑Fi"`, `"selected":true`, `"sidebar":true`, `"target":1`, `"total":83`, `"reason":"title"`, `"blocked_before_input":true`, `"status":"user_takeover_or_screen_changed"`, `"available":false`} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %s", want, text)
		}
	}
	if strings.Contains(text, "hidden") || strings.Count(text, traceID(turn.ResponseID)) != 5 || !strings.Contains(text, `"status":"invalid_step"`) {
		t.Fatal(text)
	}
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		if !json.Valid(line) {
			t.Fatal("broken line")
		}
	}
}

func TestTraceFileBoundAndLink(t *testing.T) {
	path := filepath.Join(t.TempDir(), "computer.jsonl")
	for _, s := range []string{"first", "next", "last"} {
		if err := appendTrace(path, []byte(s), 5); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]string{path: "last", path + ".1": "next"} {
		if got, err := os.ReadFile(name); err != nil || string(got) != want {
			t.Fatal(name, err, string(got))
		}
	}
	link := path + "-link"
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if err := appendTrace(link, []byte("no"), 5); err == nil {
		t.Fatal("followed link")
	}
}

func TestTraceSettingsControlsAndPosition(t *testing.T) {
	const app = "com.apple.systempreferences"
	menu := controlSummary(app, json.RawMessage(`{"role":"AXMenuItem","native_select":true,"label":"Wi‑Fi","value":"hidden"}`))
	if menu.Label != "Wi‑Fi" || !menu.NativeSelect || menu.State != "" {
		t.Fatal(menu)
	}
	for _, position := range []string{"0%", "100%", "54.4%", "100.5%", "NaN%", "0x1p0%", "12345", "secret", "1e1%"} {
		data, _ := json.Marshal(map[string]string{"role": "AXScrollArea", "scroll_y": position})
		got := controlSummary(app, data)
		if valid := position == "0%" || position == "100%" || position == "54.4%"; valid != (got.ScrollY == position) {
			t.Fatal(position, got)
		}
	}
	if traceStatus("Changing window. Only readback is available.") != "unstable" {
		t.Fatal("blocked retry misclassified")
	}
}

func TestComputerTracePreviewDiscard(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var buf bytes.Buffer
		trace := &computerTrace{log: slog.New(slog.NewJSONHandler(&buf, nil))}
		h := newLayerHost()
		tool := tracedComputerSteps(h, trace)
		turn := realtime.ToolTurn{ID: 3, ResponseID: "hidden-response", CallID: "hidden-begin", User: true, DisplayDrawing: true, GuidanceOnly: true, InkPreview: true}
		body := strings.Replace(freehandMark, `"ready"`, `"begin"`, 1)
		if _, err := tool.Run(realtime.WithToolTurn(t.Context(), turn), json.RawMessage(body)); err != nil {
			t.Fatal(err)
		}
		tool.DiscardPreview()
		tool.DiscardPreview()
		synctest.Wait()
		frames, _ := h.snapshot()
		if len(frames) < 2 || frames[0].Preview == nil || frames[len(frames)-1].Preview != nil || len(frames[len(frames)-1].Marks) != 0 {
			t.Fatal("expected a preview followed by rollback")
		}
		var event struct {
			Msg, Response string
			Begin         string `json:"begin_call"`
			Delivered     bool
		}
		if json.Unmarshal(buf.Bytes(), &event) != nil || event.Msg != "preview_discard" || !event.Delivered || event.Response != traceID(turn.ResponseID) || event.Begin != traceID(turn.CallID) || strings.Contains(buf.String(), "hidden-") || strings.Contains(buf.String(), "400,450") {
			t.Fatal("missing, repeated or unsafe discard trace", buf.String())
		}
	})
}

func TestDrawingResultTraceIsClosed(t *testing.T) {
	var b bytes.Buffer
	tr := &computerTrace{log: slog.New(slog.NewJSONHandler(&b, nil))}
	tr.drawing("secret-response", "secret-call", "ink", "failed", "invalid_contours", 2, true)
	for _, reason := range []string{"unresolved_style", "style_generation", "invalid_selection", "unavailable_edit"} {
		tr.drawing("secret-response", "", "ink", "failed", reason, 0, false)
		if !strings.Contains(b.String(), `"reason":"`+reason+`"`) {
			t.Fatal("missing pre-dispatch reason", reason)
		}
	}
	tr.drawing("secret-response", "secret-call", "secret-op", "secret-status", "secret-detail", 0, false)
	for _, want := range []string{traceID("secret-response"), traceID("secret-call"), `"reason":"invalid_contours"`, `"preview_acks":2`, `"repair_attempted":true`, `"reason":"other"`} {
		if !strings.Contains(b.String(), want) {
			t.Fatal(b.String())
		}
	}
	if strings.Contains(b.String(), "secret") {
		t.Fatal("leaked drawing data")
	}
}

type drawingWireReply string

func (wire drawingWireReply) Action(context.Context, string, any) (json.RawMessage, error) {
	return json.RawMessage(wire), nil
}

func TestDrawingHostRejectsMixedResults(t *testing.T) {
	step := protocol.ComputerStep{Op: protocol.DisplayInk, Ink: &ink.Update{ID: "one", Seq: 2, Phase: "ready"}}
	for _, wire := range []drawingWireReply{
		`{"status":"ink_ready","error":"declined"}`,
		`{"status":"declined","status":"ink_ready"}`,
		`{"Status":"ink_ready"}`,
		`{"status":"ink_ready","id":"other","seq":0}`,
	} {
		out, ok, err := sendInk(t.Context(), wire, step)
		if ok || err != nil || out["status"] != nil || out["id"] != nil || out["seq"] != nil {
			t.Fatal("minted receipt for mixed result", wire)
		}
	}
	if out, err := clearDisplay(t.Context(), drawingWireReply(`{"status":"cleared","error":"declined"}`), "one"); err != nil || out.(map[string]any)["error"] == nil {
		t.Fatal("ambiguous clear succeeded")
	}
	if frame, _, err := openDisplay(t.Context(), drawingWireReply(`{"status":"canvas","frame":"one","frame":"two"}`), ""); err != nil || frame != "" {
		t.Fatal("mixed frame accepted")
	}
}

func TestTaskReviewRedactsUnknownReasons(t *testing.T) {
	var b bytes.Buffer
	tr := &computerTrace{log: slog.New(slog.NewJSONHandler(&b, nil))}
	tr.task("private-id", "target_occupied", "private-detail", 1)
	if strings.Contains(b.String(), "private") || !strings.Contains(b.String(), `"initial_issue":"target_occupied"`) || !strings.Contains(b.String(), `"last_issue":"other"`) || !strings.Contains(b.String(), `"reply_retries":1`) {
		t.Fatal(b.String())
	}
}

func TestDraftTraceContainsOnlyProtocolCategories(t *testing.T) {
	var buf bytes.Buffer
	trace := &computerTrace{log: slog.New(slog.NewJSONHandler(&buf, nil))}
	trace.draft("hidden-id", "hidden user content")
	trace.draft("hidden-id", "time_reference")
	text := buf.String()
	if strings.Contains(text, "hidden") || !strings.Contains(text, `"issue":"other"`) || !strings.Contains(text, `"issue":"time_reference"`) {
		t.Fatal(text)
	}
}
