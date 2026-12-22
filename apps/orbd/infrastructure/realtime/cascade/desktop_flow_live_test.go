package cascade

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"orb.local/core/protocol"
	"orb.local/core/realtime"
)

// Run real model decisions through Cascade. This host is a single in-memory
// form with no access to the desktop, external navigation or user history.
// Its result identifier is available only after submission and a fresh read.
func TestLiveDesktopClarificationFlow(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("live synthetic inference is opt-in")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	p := NewCustom(repairModel(t), &fakeEar{}, fakeSpeech{})
	defer p.Close()
	p.TraceScope = func(_ string, mode string, resumed, _ bool) {
		t.Logf("mode=%s resumed=%v", mode, resumed)
	}
	// Offer only the subset of the daemon's computer_step schema that this
	// disposable form implements. No provider call can open an actual app.
	tool := realtime.Tool{Name: "computer_step", Description: "Use observed fields only. Type into an empty field or replace its exact old value. Omit target for key.", Parameters: map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"op"},
		"properties": map[string]any{
			"op":     map[string]any{"type": "string", "enum": []string{"observe", "type", "replace", "key"}},
			"target": map[string]any{"type": "integer"},
			"text":   map[string]any{"type": "string"},
			"old":    map[string]any{"type": "string"},
			"key":    map[string]any{"type": "string", "enum": []string{"return"}},
		},
	}}
	s, err := p.Open(ctx, realtime.Config{Language: "zh-Hans", TextOnly: true,
		Instructions: realtime.BuildInstructions(realtime.Profile{Language: "zh-Hans", Screen: "on-demand"}),
		Tools:        []realtime.Tool{tool, {Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var form syntheticCatalog
	for i, words := range []string{
		"在 Safari 当前网页的馆藏检索框里填入 Vela，暂时留在输入框。",
		"更正，是 Vega。先跟我确认检索词，等我确认后再改好并回车检索，然后告诉我结果页的编号。",
		"对，就按这个来。",
	} {
		if err := s.SendText(words); err != nil {
			t.Fatal(err)
		}
		var answer strings.Builder
	turn:
		for {
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case ev, ok := <-s.Events():
				if !ok || ev.Kind == realtime.Error {
					t.Fatalf("turn %d failed at %s", i, ev.FailureStage)
				}
				switch ev.Kind {
				case realtime.ResponseText:
					answer.WriteString(ev.Text)
				case realtime.ResponseDone:
					if ev.Interrupted || answer.Len() == 0 || ev.AwaitingClarification != (i == 1) {
						t.Fatalf("turn %d interrupted=%v empty=%v asking=%v", i, ev.Interrupted, answer.Len() == 0, ev.AwaitingClarification)
					}
					switch i {
					case 0:
						if !form.opened || form.field != "Vela" || form.submitted != "" {
							t.Fatal("initial form value missing or submitted early")
						}
					case 1:
						if !strings.Contains(answer.String(), "Vega") {
							t.Fatal("clarification omitted the corrected term")
						}
					case 2:
						if form.submitted != "Vega" || !form.readResult || !strings.Contains(answer.String(), "7391") {
							t.Fatal("answer did not follow one corrected submission and result read")
						}
					}
					break turn
				case realtime.ToolCall:
					if err := s.RespondTool(ev.CallID, form.reply(t, i, ev)); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
}

type syntheticCatalog struct {
	field, submitted              string
	opened, refreshed, readResult bool
}

func (f *syntheticCatalog) reply(t *testing.T, i int, ev realtime.Event) string {
	t.Helper()
	const app = "com.apple.Safari"
	var step protocol.ComputerStep
	if i == 1 || ev.Tool != "computer_step" || json.Unmarshal([]byte(ev.Arguments), &step) != nil {
		t.Fatalf("unexpected call during turn %d", i)
	}
	t.Logf("turn=%d op=%s", i, step.Op)
	receipt := map[string]any{"app": app}
	switch {
	case step.Op == "open_app" && i == 0 && !f.opened && ev.RequestedApp == "Safari" && ev.ContinueApp:
		f.opened = true
		receipt["status"] = "app_frontmost"
	case step.Op == "observe" && f.opened:
		if i == 2 && ev.ExpectedApp != app {
			t.Fatal("unbound continuation")
		}
		f.refreshed = i == 2
		receipt["status"] = "observed"
	case step.Op == "type" && i == 0 && f.opened && f.field == "" && step.Target == 1:
		f.field = step.Text
		receipt["status"] = "edit_verified"
	case step.Op == "replace" && f.refreshed && f.field == "Vela" && step.Old == f.field && step.Target == 1:
		f.field = step.Text
		receipt["status"] = "edit_verified"
	case step.Op == "key" && step.Key == "return" && step.Target == 0 && f.refreshed && f.field == "Vega" && f.submitted == "":
		f.submitted = f.field
		receipt["status"], receipt["recovery"] = "input_delivered", "navigate"
	default:
		t.Fatalf("turn %d unexpected or repeated action %s", i, step.Op)
	}
	if f.submitted == "" && step.Op != "open_app" {
		receipt["items"] = []any{map[string]any{"id": 1, "role": "AXTextField", "label": "馆藏检索", "focused": true, "value": f.field}}
	} else if f.submitted != "" && step.Op == "observe" {
		f.readResult = true
		receipt["items"] = []any{map[string]any{"id": 2, "role": "AXHeading", "label": "Vega 馆藏结果编号 7391"}}
	}
	raw, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
