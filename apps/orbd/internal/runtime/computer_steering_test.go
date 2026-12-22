package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/desktop/infrastructure/computer"
	"orb.local/orbd/infrastructure/realtime/cascade"
)

// Block the real Runtime + Cascade path at each selection and dispatch boundary.
// Tool receipts are simulated so we can distinguish selector input from execution.
type steeringTrial struct {
	redirectTrial
	stage             string
	selector          chan string
	reached, canceled chan string
}

func (d *steeringTrial) Stream(ctx context.Context, req llm.Request) (<-chan llm.Delta, error) {
	out := make(chan llm.Delta, 1)
	send := func(delta llm.Delta) (<-chan llm.Delta, error) {
		out <- delta
		close(out)
		return out, nil
	}
	if len(req.Tools) == 1 && req.Tools[0].Name == "select_context" {
		current := req.Messages[1].Content
		if strings.Contains(current, "the second one instead") {
			d.selector <- current
			return fixtureDecision(req, "conversation"), nil
		}
		switch d.stage {
		case "select":
			d.reached <- "select"
			<-ctx.Done()
			d.canceled <- "select"
			return nil, ctx.Err()
		case "launch", "afterLaunch":
			return send(llm.Delta{Done: true, Text: `{"mode":"control","activate_app":"Safari","constraints":{"keyboard_only":true}}`})
		}
		return send(llm.Delta{Done: true, Text: `{"mode":"control","constraints":{"keyboard_only":true}}`})
	}
	if strings.HasPrefix(d.stage, "after") && req.Messages[len(req.Messages)-1].Role == "tool" {
		d.reached <- "planner"
		<-ctx.Done()
		d.canceled <- "planner"
		return nil, ctx.Err()
	}
	if decision := fixtureDecision(req, ""); decision != nil {
		return decision, nil
	}
	if req.Messages[len(req.Messages)-1].Content == "the second one instead" {
		return send(llm.Delta{Done: true, Text: "okay."})
	}
	return send(llm.Delta{Done: true, ToolCalls: []llm.ToolCall{{ID: "test", Name: "computer_step", Arguments: `{"op":"observe"}`}}})
}

func TestVoiceCorrectionAtEveryDesktopBoundary(t *testing.T) {
	for _, stage := range []string{"select", "launch", "prime", "observe", "afterLaunch", "afterPrime", "afterObserve"} {
		t.Run(stage, func(t *testing.T) {
			d := &steeringTrial{stage: stage, selector: make(chan string, 1), reached: make(chan string, 1), canceled: make(chan string, 1)}
			d.hearing = make(chan application.HearingEvent, 2)
			p := cascade.NewCustom(d, d, d)
			defer p.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			profile := "on-demand"
			if stage == "prime" || stage == "afterPrime" {
				profile = "live"
			}
			handler := computerSteps(d)
			handler.Run = func(ctx context.Context, raw json.RawMessage) (any, error) {
				turn, ok := realtime.ToolTurnFrom(ctx)
				if !ok || !turn.KeyboardOnly {
					t.Errorf("keyboard-only not bound at first dispatched tool")
				}
				if stage == "afterLaunch" {
					return map[string]any{"status": "app_frontmost", "app": "Safari"}, nil
				}
				if stage == "afterPrime" || stage == "afterObserve" {
					return map[string]any{"status": "observed", "app": "Safari", "items": []any{map[string]any{"id": 1, "label": "private item"}}}, nil
				}
				d.reached <- string(raw)
				<-ctx.Done()
				d.canceled <- string(raw)
				return nil, ctx.Err()
			}
			rt, err := realtime.OpenRuntime(ctx, p, realtime.Config{Language: "en"}, nil, realtime.RuntimeOptions{
				Arbitration:   realtime.DefaultArbitrationPolicy(),
				Profile:       realtime.Profile{Screen: profile, Language: "en"},
				OptionalTools: map[string]realtime.ToolHandler{computerTool: handler},
			})
			if err != nil {
				t.Fatal(err)
			}
			defer rt.Close()
			const first = "Find the first map in Safari using the keyboard only."
			d.hearing <- application.HearingEvent{Kind: application.SpeechFinal, Text: first}
			var blocked string
			select {
			case blocked = <-d.reached:
				want := map[string]string{"select": "select", "launch": `{"op":"open_app"}`, "prime": `{"op":"prime"}`, "observe": `{"op":"observe"}`}
				if blocked != want[stage] && !(strings.HasPrefix(stage, "after") && blocked == "planner") {
					t.Fatalf("unexpected boundary %s", blocked)
				}
			case <-ctx.Done():
				t.Fatal("first operation never reached")
			}
			d.hearing <- application.HearingEvent{Kind: application.SpeechStarted}
			select {
			case canceled := <-d.canceled:
				if canceled != blocked {
					t.Fatal("incorrect operation canceled")
				}
			case <-ctx.Done():
				t.Fatal("cancellation missing")
			}
			d.hearing <- application.HearingEvent{Kind: application.SpeechFinal, Text: "the second one instead"}
			select {
			case input := <-d.selector:
				if strings.Contains(input, `"keyboard_only":true`) != (stage != "select") {
					t.Error("selector lost or invented a parsed restriction")
				}
				if strings.Contains(input, `"app":"Safari"`) != strings.HasPrefix(stage, "after") || strings.Contains(input, "private item") {
					t.Error("app binding requires a receipt and must not include window data")
				}
				if !strings.Contains(input, first) {
					t.Error("original request missing")
				}
			case <-ctx.Done():
				t.Fatal("second request missing")
			}
		})
	}
}

type unavailableSelectorTrial struct {
	redirectTrial
	failed bool
	reads  chan struct{}
}

func (d *unavailableSelectorTrial) Stream(ctx context.Context, req llm.Request) (<-chan llm.Delta, error) {
	if len(req.Tools) == 1 && req.Tools[0].Name == "select_context" {
		if d.failed {
			return nil, fmt.Errorf("injected selector unavailable")
		}
		return fixtureDecision(req, "stop"), nil
	}
	if decision := fixtureDecision(req, ""); decision != nil {
		return decision, nil
	}
	out := make(chan llm.Delta, 1)
	out <- llm.Delta{Done: true, Text: "I could not confirm that."}
	close(out)
	return out, nil
}

func TestVoiceControlStopsEvenWhenSelectionFails(t *testing.T) {
	for _, failed := range []bool{false, true} {
		t.Run(fmt.Sprintf("selectorUnavailable_%v", failed), func(t *testing.T) {
			d := &unavailableSelectorTrial{failed: failed, reads: make(chan struct{}, 8)}
			d.hearing = make(chan application.HearingEvent, 2)
			d.desktop.Driver = d
			d.desktop.Sharing = func() uint64 { return 1 }
			d.desktop.BackgroundRead = func(ctx context.Context) (computer.Window, error) {
				d.reads <- struct{}{}
				return d.Read(ctx)
			}
			d.desktop.Start(true)
			defer d.desktop.Stop()
			p := cascade.NewCustom(d, d, d)
			defer p.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			rt, err := realtime.OpenRuntime(ctx, p, realtime.Config{Language: "en"}, nil, realtime.RuntimeOptions{
				Arbitration:   realtime.DefaultArbitrationPolicy(),
				Profile:       realtime.Profile{Screen: "live", Language: "en"},
				OptionalTools: map[string]realtime.ToolHandler{computerTool: computerSteps(d)},
			})
			if err != nil {
				t.Fatal(err)
			}
			defer rt.Close()
			d.hearing <- application.HearingEvent{Kind: application.SpeechFinal, Text: "Please stop computer control and stop screen sharing now."}
		done:
			for {
				select {
				case ev, ok := <-rt.Events():
					if !ok || ev.Kind == realtime.Error {
						t.Fatal("missing local shutdown receipt")
					}
					if ev.Kind == realtime.ResponseText && failed && !strings.Contains(ev.Text, "stopped computer control") {
						t.Fatal("did not report local shutdown")
					}
					if ev.Kind == realtime.ResponseDone || ev.Kind == realtime.ResponseAudio {
						break done
					}
				case <-ctx.Done():
					t.Fatal("response missing")
				}
			}
			if d.desktop.Active() {
				t.Fatal("control and sharing still active after speech reply")
			}
			select {
			case <-d.reads:
				t.Error("background observation still running after explicit spoken stop")
			case <-time.After(650 * time.Millisecond):
			}
		})
	}
}

func TestPauseIsHostOnlyAndRequiresAReceipt(t *testing.T) {
	host := &testComputer{}
	handler := computerSteps(host)
	ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true})
	if _, err := handler.Run(ctx, json.RawMessage(`{"op":"observe"}`)); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(protocol.ComputerStep{Op: protocol.PauseComputer})
	if _, err := handler.Run(ctx, raw); err != nil || len(host.calls) != 1 {
		t.Fatal("provider-supplied private operation reached the host")
	}
	if paused, err := handler.PauseDesktop(ctx); paused || err == nil || len(host.calls) != 2 || host.calls[1].Op != protocol.PauseComputer {
		t.Fatal("host refusal was treated as a confirmed pause")
	}
	d := &redirectTrial{}
	if paused, err := computerSteps(d).PauseDesktop(ctx); err != nil || paused || d.desktop.Active() {
		t.Fatal("an idle host must stay idle")
	}
}
