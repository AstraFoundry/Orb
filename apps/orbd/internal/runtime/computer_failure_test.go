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

type inputSurface struct {
	keyboard bool
	steps    []protocol.ComputerStep
}

func (h *inputSurface) Action(_ context.Context, _ string, arg any) (json.RawMessage, error) {
	p := arg.(protocol.ComputerStep)
	h.steps = append(h.steps, p)
	status := "observed"
	switch p.Op {
	case "type":
		status = "edit_verified"
	case "click":
		status = "input_delivered but no visible change: do not repeat"
	}
	return json.Marshal(map[string]any{
		"frame": "private-token", "app": "different.example", "surface": 44, "status": status,
		"items": []map[string]any{{"id": 1, "role": "AXTextArea", "label": "private-label", "focused": true, "read_only": true, "keyboard_input": h.keyboard, "truncated": true}},
	})
}

// Reproduce the observed control -> type -> unchanged click -> type trace.
// Vary only a capability and keep all labels and proposals identical.
func TestInputRejectionPreservesEachAttempt(t *testing.T) {
	for _, keyboard := range []bool{false, true} {
		dir := t.TempDir()
		trace, closeLog := openComputerTrace(dir, slog.Default())
		defer closeLog()
		h := &inputSurface{keyboard: keyboard}
		handler := tracedComputerSteps(h, trace)
		turn := realtime.ToolTurn{User: true, ID: 44, ResponseID: "private-response"}
		call := func(id, p string) (got struct {
			Status, Error string
			Failure       *protocol.ComputerFailure
		}) {
			turn.CallID = id
			out, err := handler.Run(realtime.WithToolTurn(t.Context(), turn), json.RawMessage(p))
			raw, e := json.Marshal(out)
			if err != nil || e != nil || json.Unmarshal(raw, &got) != nil {
				t.Fatal(err, e, string(raw))
			}
			return
		}
		call("o", `{"op":"observe"}`)
		for i, p := range []string{`{"op":"type","text":"private-content"}`, `{"op":"type","target":1,"text":"private-content"}`} {
			if i > 0 {
				call("c", `{"op":"click","target":1}`)
			}
			result := call(p, p)
			if keyboard {
				if result.Status != "edit_verified" || result.Failure != nil || h.steps[len(h.steps)-1].ReviewScope == "" {
					t.Fatal(result, h.steps)
				}
			} else if result.Error == "" || result.Failure == nil || *result.Failure != protocol.FailureFor("read_only") {
				t.Fatal(result)
			}
		}
		closeLog()
		log, err := os.ReadFile(filepath.Join(dir, "computer.jsonl"))
		if err != nil || bytes.Contains(log, []byte("private-")) {
			t.Fatal(err, string(log))
		}
		if keyboard {
			if len(h.steps) != 4 || !strings.Contains(string(log), `"keyboard_input":true`) {
				t.Fatal(h.steps, string(log))
			}
		} else if len(h.steps) != 2 || bytes.Count(log, []byte(`"failure":{"code":"read_only","delivery":"not_sent","recovery":"replan"}`)) != 2 || bytes.Count(log, []byte(`"blocked_before_input":true`)) != 2 {
			t.Fatal(h.steps, string(log))
		}
	}
}

func TestKeyboardCapabilityDoesNotAuthorizeOtherEdits(t *testing.T) {
	for _, props := range []string{`"focused":false`, `"focused":true,"visual_only":true`, `"focused":true,"selected_text":"x"`, `"focused":true`} {
		items := []json.RawMessage{json.RawMessage(`{"id":1,"role":"AXTextArea","read_only":true,"keyboard_input":true,` + props + `}`)}
		for _, op := range []string{"type", "replace", "select_text"} {
			code, _ := fieldRejection(items, protocol.ComputerStep{Target: 1, Op: op})
			if (code == "") != (op == "type" && props == `"focused":true`) {
				t.Fatal(props, op, code)
			}
		}
	}
}

func TestFilterMissRequiresOriginalWindowAndNewObservation(t *testing.T) {
	const miss = `{"app":"Editor","surface":4,"status":"screen_changed: observe again","diagnostic":"no_match"}`
	for _, tc := range []struct {
		name, reply string
		bound       bool
	}{
		{"same", miss, true},
		{"new window", strings.Replace(miss, `"surface":4`, `"surface":5`, 1), false},
		{"dialog", strings.Replace(miss, `"surface":4`, `"surface":4,"dialog":true`, 1), false},
		{"new app", strings.Replace(miss, "Editor", "Viewer", 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &refreshTrial{receipts: []string{firstView, tc.reply, freshView}}
			h := computerSteps(d)
			ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true})
			run := func(raw string) string {
				t.Helper()
				out, err := h.Run(ctx, json.RawMessage(raw))
				buf, _ := json.Marshal(out)
				if err != nil {
					t.Fatal(err)
				}
				return string(buf)
			}
			run(`{"op":"observe"}`)
			got := run(`{"op":"observe","query":"missing"}`)
			if !strings.Contains(got, `"code":"no_match"`) || strings.Contains(got, `"recovery":"stop"`) == tc.bound {
				t.Fatal(got)
			}
			run(`{"op":"click","target":1}`)
			read := run(`{"op":"observe"}`)
			if !tc.bound {
				if len(d.steps) != 2 {
					t.Fatal(d.steps)
				}
				return
			}
			if len(d.steps) != 3 || d.steps[2].ExpectedApp != "Editor" || d.steps[2].ExpectedSurface != 4 || d.steps[2].Query != "" || d.steps[2].Op != "observe" || !strings.Contains(read, "observed") {
				t.Fatal(d.steps, read)
			}
		})
	}
}

func TestHiddenSubmissionConsumesInputAuthority(t *testing.T) {
	const view = `{"app":"Violet","surface":4,"frame":"a","status":"observed","items":[{"id":1,"role":"AXTextArea","focused":true,"read_only":true,"keyboard_input":true,"truncated":true}]}`
	d := &refreshTrial{receipts: []string{view, strings.Replace(view, "observed", "edit_verified", 1), strings.Replace(view, "observed", "input_delivered", 1), view, view}}
	h := computerSteps(d)
	ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true})
	run := func(raw, expect string) {
		t.Helper()
		out, err := h.Run(ctx, json.RawMessage(raw))
		buf, _ := json.Marshal(out)
		if err != nil || !strings.Contains(string(buf), expect) {
			t.Fatal(string(buf), err)
		}
	}
	run(`{"op":"observe"}`, "observed")
	run(`{"op":"type","text":"one"}`, "edit_verified")
	run(`{"op":"key","key":"return"}`, `"output_unavailable":true`)
	run(`{"op":"type","text":"two"}`, "observation_required")
	run(`{"op":"observe"}`, "observed")
	run(`{"op":"type","text":"three"}`, "stopped")
	run(`{"op":"key","key":"return"}`, "stopped")
	if len(d.steps) != 4 || d.steps[3].ExpectedApp != "Violet" || d.steps[3].ExpectedSurface != 4 {
		t.Fatal(d.steps)
	}
}

func TestNoTextEntryEvenWhenPlannerIgnoresSchema(t *testing.T) {
	d := &inputSurface{keyboard: true}
	h := computerSteps(d)
	ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true, NoTextEntry: true})
	for _, payload := range []string{`{"op":"observe"}`, `{"op":"type","text":"alpha"}`, `{"op":"replace","old":"alpha","text":"beta"}`, `{"op":"click","target":1}`} {
		out, err := h.Run(ctx, json.RawMessage(payload))
		data, _ := json.Marshal(out)
		if err != nil || strings.Contains(payload, "text") != strings.Contains(string(data), "scope_restricted") {
			t.Fatal(payload, string(data), err)
		}
	}
	if len(d.steps) != 2 || d.steps[0].Op != "observe" || d.steps[1].Op != "click" {
		t.Fatal(d.steps)
	}
}
