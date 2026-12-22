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
