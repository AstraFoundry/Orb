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
	if strings.Contains(text, "hidden") || strings.Count(text, traceID(turn.ResponseID)) != 4 {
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
