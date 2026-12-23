package runtime

import (
	"context"
	"encoding/json"
	"testing"

	"orb.local/core/ink"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
)

type transitionReceipt string

func (h transitionReceipt) Action(context.Context, string, any) (json.RawMessage, error) {
	return json.RawMessage(h), nil
}

func TestDrawingTransitionRequiresExplicitHostConfirmation(t *testing.T) {
	step := protocol.ComputerStep{Op: protocol.DisplayInk, PriorInk: "original", TranslateInk: true, RetireInk: "duplicate", Ink: &ink.Update{ID: "revision", Phase: "ready", Replace: true}}
	for _, tc := range []struct {
		body    string
		success bool
	}{
		{`{"status":"ink_ready"}`, false},
		{`{"status":"ink_ready","translated":true}`, false},
		{`{"status":"ink_ready","retired":true}`, false},
		{`{"status":"ink_ready","translated":false,"retired":true}`, false},
		{`{"status":"ink_ready","translated":true,"retired":true,"translated":true}`, false},
		{`{"status":"ink_ready","translated":true,"retired":true}`, false},
		{`{"status":"ink_ready","projection":"bogus","translated":true,"retired":true}`, false},
		{`{"status":"ink_ready","projection":"` + (ink.Stroke{}).Projection() + `","translated":true,"retired":true}`, true},
	} {
		out, ok, err := sendInk(t.Context(), transitionReceipt(tc.body), step)
		if err != nil || ok != tc.success || (out["status"] == "ink_ready") != tc.success {
			t.Fatalf("bad transition acknowledgement %s: %v, %v", tc.body, out, err)
		}
	}
	step.TranslateInk, step.RetireInk = false, ""
	if _, ok, _ := sendInk(t.Context(), transitionReceipt(`{"status":"ink_ready","translated":true}`), step); ok {
		t.Fatal("accepted unrequested motion")
	}
}

func TestPrivateMotionCannotBeProposedByProvider(t *testing.T) {
	for _, raw := range []string{`{"op":"observe","verify_ink":true}`, `{"op":"observe","translate_ink":true}`, `{"op":"clear","retire_ink":"layer"}`, `{"op":"ink","translate_ink":true,"ink":{"phase":"ready","id":"f","tool":"pen","path":"1,1 2,2"}}`} {
		h := newLayerHost()
		ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{User: true, ID: 1, DisplayDrawing: true})
		out, err := computerSteps(h).Run(ctx, json.RawMessage(raw))
		if err != nil || out.(map[string]string)["error"] == "" || len(h.begins) > 0 || len(h.paints) > 0 {
			t.Fatal("provider acquired private drawing authority", out, err)
		}
	}
}
