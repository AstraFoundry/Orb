package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/orbd/infrastructure/realtime/cascade"
)

type refreshTrial struct {
	redirectTrial
	steps    []protocol.ComputerStep
	receipts []string
}

func (d *refreshTrial) Action(_ context.Context, name string, argument any) (json.RawMessage, error) {
	if name != protocol.ActionComputer || len(d.steps) >= len(d.receipts) {
		return nil, errors.New("unexpected host request")
	}
	d.steps = append(d.steps, argument.(protocol.ComputerStep))
	return json.RawMessage(d.receipts[len(d.steps)-1]), nil
}

func (d *refreshTrial) Stream(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
	last := req.Messages[len(req.Messages)-1]
	call := func(id, args string) llm.Delta {
		return llm.Delta{ToolCalls: []llm.ToolCall{{ID: id, Name: computerTool, Arguments: args}}}
	}
	var delta llm.Delta
	switch {
	case last.Role == "user":
		delta = call("read", `{"op":"observe"}`)
	case last.ToolCallID == "read":
		delta = call("old", `{"op":"click","target":1}`)
	case last.ToolCallID == "new":
		delta = llm.Delta{Text: "Done.", Done: true}
	default:
		if len(req.Messages) < 7 {
			return nil, errors.New("missing observation history")
		}
		history := req.Messages[len(req.Messages)-6:]
		for i := 0; i < 6; i += 2 {
			if len(history[i].ToolCalls) != 1 || history[i].ToolCalls[0].ID != history[i+1].ToolCallID {
				return nil, errors.New("unpaired desktop result")
			}
		}
		if !strings.Contains(history[1].Content, `"expired":true`) || strings.Contains(history[1].Content, `"items"`) ||
			!strings.Contains(history[3].Content, "stale_context:") || history[4].ToolCalls[0].Arguments != `{"op":"observe"}` ||
			!strings.Contains(last.Content, `"id":2`) || !strings.Contains(last.Content, "Apply") {
			return nil, errors.New("model saw stale targets or no new observation")
		}
		delta = call("new", `{"op":"click","target":2}`)
	}
	ch := make(chan llm.Delta, 1)
	ch <- delta
	close(ch)
	return ch, nil
}

const (
	firstView    = `{"status":"observed","frame":"first","app":"Editor","surface":4,"items":[{"id":1,"label":"Apply"}]}`
	skippedInput = `{"status":"stale_context: controls","app":"Editor","surface":4}`
	freshView    = `{"status":"observed","frame":"second","app":"Editor","surface":4,"items":[{"id":1,"label":"Cancel"},{"id":2,"label":"Apply"}]}`
)

func TestStaleCommandRequiresFreshDecision(t *testing.T) {
	d := &refreshTrial{receipts: []string{firstView, skippedInput, freshView, `{"frame":"last","app":"Editor","surface":4,"status":"input_delivered","items":[{"id":1,"label":"Applied"}]}`}}
	p := cascade.NewCustom(d, d, d)
	defer p.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	r, err := realtime.OpenRuntime(ctx, p, realtime.Config{Language: "en", TextOnly: true}, nil, realtime.RuntimeOptions{
		Profile:       realtime.Profile{Screen: "on-demand", Language: "en"},
		OptionalTools: map[string]realtime.ToolHandler{computerTool: computerSteps(d)},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err = r.SendText("Click Apply."); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case ev, ok := <-r.Events():
			if !ok || ev.Kind == realtime.Error {
				t.Fatal("missing completion", ev)
			}
			if ev.Kind == realtime.ResponseDone {
				if len(d.steps) != 4 || d.steps[0].Op != "observe" || d.steps[1].Target != 1 || d.steps[1].Frame != "first" ||
					d.steps[2].Op != "observe" || d.steps[2].Frame != "" || d.steps[2].ExpectedApp != "Editor" ||
					d.steps[3].Target != 2 || d.steps[3].Frame != "second" {
					t.Fatalf("expected a new decision for the refreshed target: %+v", d.steps)
				}
				return
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

func TestStaleRefreshStopsAtWindowBoundary(t *testing.T) {
	for _, tc := range []struct{ name, refresh, want string }{
		{"different app", strings.Replace(freshView, "Editor", "Mail", 1), "unexpected_app"},
		{"different surface", strings.Replace(freshView, `"surface":4`, `"surface":5`, 1), "window_not_ready"},
		{"takeover", `{"status":"manual_input: stop"}`, "manual_input"},
		{"legacy takeover", `{"status":"user_takeover_or_screen_changed: stop","diagnostic":"manual_input"}`, `"error":"manual_input: stop"`},
		{"missing observation", `{"status":"observed"}`, "window_not_ready"},
		{"empty controls", `{"status":"observed","frame":"second","app":"Editor","surface":4,"items":[]}`, "window_not_ready"},
		{"moving controls", freshView, "Changing window."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &refreshTrial{receipts: []string{firstView, skippedInput, tc.refresh, skippedInput}}
			tool := computerSteps(d)
			ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true, RequestedApp: "Safari"})
			run := func(raw, want string) {
				t.Helper()
				out, err := tool.Run(ctx, json.RawMessage(raw))
				data, _ := json.Marshal(out)
				if err != nil || !strings.Contains(string(data), want) || strings.Contains(string(data), "diagnostic") {
					t.Fatalf("want %s, got %s %v", want, data, err)
				}
			}
			const observe = `{"op":"observe"}`
			const click = `{"op":"click","target":1}`
			run(observe, "observed")
			run(click, "stale_context")
			run(`{"op":"open_app"}`, "unrequested_app")
			run(click, "Observe")
			if tc.refresh == freshView {
				run(observe, "observed")
				run(`{"op":"click","target":2}`, tc.want)
			} else {
				run(observe, tc.want)
			}
			run(observe, "No further action")
			run(click, "No further action")
		})
	}
}

// A changing suggestion list can invalidate Return. The results can later
// move independently, after Return was delivered. Never submit it twice.
type searchTrial struct{ refreshTrial }

func (d *searchTrial) Stream(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
	last := req.Messages[len(req.Messages)-1]
	var delta llm.Delta
	switch {
	case last.Role == "user":
		delta.ToolCalls = []llm.ToolCall{{ID: "read", Name: computerTool, Arguments: `{"op":"observe"}`}}
	case strings.Contains(last.Content, "Search field"):
		id := "submit"
		if last.ToolCallID != "read" {
			id = "fresh-submit"
		}
		delta.ToolCalls = []llm.ToolCall{{ID: id, Name: computerTool, Arguments: `{"op":"key","key":"return"}`}}
	case strings.Contains(last.Content, "Results loaded"):
		delta.ToolCalls = []llm.ToolCall{{ID: "results", Name: computerTool, Arguments: `{"op":"observe"}`}}
	case strings.Contains(last.Content, "Project open"):
		delta.Text, delta.Done = "Project opened.", true
	case strings.Contains(last.Content, "Project"):
		id, args := "click", `{"op":"click","target":1}`
		if strings.Contains(last.Content, "Ad") {
			id, args = "fresh-click", `{"op":"click","target":2}`
		}
		delta.ToolCalls = []llm.ToolCall{{ID: id, Name: computerTool, Arguments: args}}
	default:
		return nil, errors.New("expected a current observation")
	}
	ch := make(chan llm.Delta, 1)
	ch <- delta
	close(ch)
	return ch, nil
}

func TestSearchReplansClickAfterReplannedReturn(t *testing.T) {
	d := &searchTrial{}
	d.receipts = []string{
		`{"status":"observed","frame":"query","app":"com.apple.Safari","surface":4,"items":[{"id":1,"role":"AXTextField","focused":true,"label":"Search field"}]}`,
		`{"status":"stale_context: controls","app":"com.apple.Safari","surface":4}`,
		`{"status":"observed","frame":"suggestions","app":"com.apple.Safari","surface":4,"items":[{"id":1,"role":"AXTextField","focused":true,"label":"Search field"}]}`,
		`{"status":"input_delivered","frame":"loaded","app":"com.apple.Safari","surface":4,"items":[{"id":1,"label":"Results loaded"}]}`,
		`{"status":"observed","frame":"results","app":"com.apple.Safari","surface":4,"items":[{"id":1,"label":"Project"}]}`,
		`{"status":"stale_context: controls","app":"com.apple.Safari","surface":4}`,
		`{"status":"observed","frame":"shifted","app":"com.apple.Safari","surface":4,"items":[{"id":1,"label":"Ad"},{"id":2,"label":"Project"}]}`,
		`{"status":"input_delivered","frame":"final","app":"com.apple.Safari","surface":4,"items":[{"id":1,"label":"Project open"}]}`,
	}
	p := cascade.NewCustom(d, d, d)
	defer p.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	r, err := realtime.OpenRuntime(ctx, p, realtime.Config{Language: "en", TextOnly: true}, nil, realtime.RuntimeOptions{
		Profile:       realtime.Profile{Screen: "on-demand", Language: "en"},
		OptionalTools: map[string]realtime.ToolHandler{computerTool: computerSteps(d)},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err = r.SendText("Press Return to search and click Project."); err != nil {
		t.Fatal(err)
	}
	var spoken strings.Builder
	for {
		select {
		case ev, ok := <-r.Events():
			if !ok || ev.Kind == realtime.Error {
				t.Fatal("incomplete", ev, len(d.steps))
			}
			if ev.Kind == realtime.ResponseText {
				spoken.WriteString(ev.Text)
			}
			if ev.Kind == realtime.ResponseDone {
				if len(d.steps) != 8 || d.steps[1].Key != "return" || d.steps[3].Frame != "suggestions" || d.steps[3].Key != "return" || d.steps[5].Target != 1 || d.steps[6].Op != "observe" || d.steps[6].ExpectedApp != "com.apple.Safari" || d.steps[7].Frame != "shifted" || d.steps[7].Target != 2 {
					t.Fatalf("response %q after %d steps: %+v", spoken.String(), len(d.steps), d.steps)
				}
				return
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}
