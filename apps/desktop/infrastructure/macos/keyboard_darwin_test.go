package macos

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"

	"orb.local/core/protocol"
	"orb.local/desktop/infrastructure/computer"
)

// Run only against a disposable line reader, never an interactive shell.
// Match the independent window ID and the exact random marker in the
// current line. This test cannot submit, replace, or choose its own target.
func TestKeyboardInputFrontWindow(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_KEYBOARD_IT") != "1" {
		t.Skip("requires a disposable keyboard fixture")
	}
	marker := os.Getenv("ORB_KEYBOARD_IT_MARK")
	id, err := strconv.ParseUint(os.Getenv("ORB_KEYBOARD_IT_WINDOW"), 10, 32)
	if len(marker) < 12 || id == 0 || err != nil || computer.Find() == "" {
		t.Fatal("expected a unique marker, window ID and AUV")
	}
	const line = "orbKeyboardCheck"
	ctx := t.Context()
	s := computer.Session{Front: FrontMatches, Driver: computer.AUV{Observe: FrontControls}, InputGeneration: InputGeneration}
	reviews := 0
	s.Review = func(_ context.Context, r computer.Review) bool {
		reviews++
		return reviews == 1 && r.Op == "type" && r.Detail == marker+line && !r.Navigation && !r.Browse
	}
	s.Start(false)
	defer s.Stop()
	view := s.Step(ctx, protocol.ComputerStep{Op: "observe"})
	if view.Status != "observed" || view.Surface != uint32(id) || view.Frame == "" {
		t.Fatalf("fixture unavailable: status=%s window=%d", view.Status, view.Surface)
	}
	for _, it := range view.Items {
		if !it.Focused {
			continue
		}
		expected := it
		if !expected.BindKeyboard(marker) || expected != it {
			t.Fatalf("ineligible or mismatched fixture: role=%s read_only=%t truncated=%t keyboard_input=%t", it.Role, it.ReadOnly, it.Truncated, it.KeyboardInput)
		}
		result := s.Step(ctx, protocol.ComputerStep{Op: "type", Target: it.ID, Frame: view.Frame, Text: line})
		t.Logf("status=%s observed_bytes=%d reviews=%d", result.Status, result.ObservedBytes, reviews)
		if result.Status != "edit_verified" || result.ObservedBytes != len(line) || reviews != 1 {
			t.Fatal("missing verified input")
		}
		return
	}
	t.Fatal("no visible focus")
}

// Capability flags can cross the wire. A private visible caret cannot.
func TestDecodeKeyboardEvidence(t *testing.T) {
	const raw = `{"ID":10,"App":"org.example.scratch","Items":[
 {"id":1,"role":"AXTextArea","focused":true,"W":100,"H":100,"read_only":true,"CaretLine":"private prompt","truncated":true},
 {"id":2,"role":"AXTextArea","W":100,"H":100,"read_only":true,"value":"Visible terms"},
 {"id":3,"role":"AXTextArea","focused":true,"W":100,"H":100,"read_only":true,"keyboard_input":true}
 ]}`
	for _, tc := range []struct {
		name, extra string
		ok          bool
	}{{"ready", "", true}, {"dialog", `"Dialog":true,`, false}, {"protected", `"NoPreview":true,`, false}} {
		t.Run(tc.name, func(t *testing.T) {
			w, err := decodeFrontControls([]byte("{" + tc.extra + raw[1:]))
			if err != nil || len(w.Items) != 3 {
				t.Fatal("bad projection", err)
			}
			a, b, c := w.Items[0], w.Items[1], w.Items[2]
			if a.KeyboardInput != tc.ok || !a.ReadOnly || !a.Truncated || b.KeyboardInput || b.Value != "Visible terms" || c.KeyboardInput {
				t.Fatal("wrong capability or ordinary read hidden")
			}
			projected, err := json.Marshal(w.Items)
			if err != nil || strings.Contains(string(projected), "private prompt") || strings.Contains(string(projected), "CaretLine") {
				t.Fatal("private content crossed host boundary")
			}
		})
	}
}
