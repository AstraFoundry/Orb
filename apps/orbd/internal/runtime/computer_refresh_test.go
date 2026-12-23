package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/orbd/infrastructure/realtime/cascade"
)

// Keep scope decisions separate from the scripted planner and driver.
func fixtureDecision(req llm.Request, mode string) <-chan llm.Delta {
	if len(req.Tools) != 1 {
		return nil
	}
	var text string
	switch req.Tools[0].Name {
	case "verify_member_change":
		text = `{"authority":"unconditional","decision":"accept"}`
	case "select_context":
		if mode == "" {
			return nil
		}
		text = `{"mode":"` + mode + `"}`
	case "review_readback":
		text = `{"decision":"release"}`
	default:
		return nil
	}
	ch := make(chan llm.Delta, 1)
	ch <- llm.Delta{Done: true, Text: text}
	close(ch)
	return ch
}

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
	if decision := fixtureDecision(req, "control"); decision != nil {
		return decision, nil
	}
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
		{"lost window", `{"status":"user_takeover_or_screen_changed: stop","diagnostic":"window"}`, "window_not_ready"},
		{"display revision", `{"status":"user_takeover_or_screen_changed: stop","diagnostic":"display_changed"}`, "view_changed"},
		{"unbound target", `{"status":"user_takeover_or_screen_changed: stop","diagnostic":"target_changed"}`, "target_unverified"},
		{"missing observation", `{"status":"observed"}`, "window_not_ready"},
		{"empty controls", `{"status":"observed","frame":"second","app":"Editor","surface":4,"items":[]}`, "window_not_ready"},
		{"moving controls", freshView, "stale_context"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &refreshTrial{receipts: []string{firstView, skippedInput, tc.refresh, skippedInput, `{"status":"manual_input: stop"}`}}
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
				run(click, "Observe")
				run(observe, "manual_input")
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
	if decision := fixtureDecision(req, "control"); decision != nil {
		return decision, nil
	}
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
	t.Run("immediate", func(t *testing.T) { testSearchReplans(t, false) })
	t.Run("delayed", func(t *testing.T) { testSearchReplans(t, true) })
}

func testSearchReplans(t *testing.T, delayed bool) {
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
	if delayed {
		d.receipts[2] = strings.Replace(d.receipts[2], `"focused":true`, `"focused":true,"search_field":true`, 1)
		d.receipts[3] = `{"status":"input_delivered but no visible change in accessibility controls.","frame":"loading","app":"com.apple.Safari","surface":4,"items":[{"id":1,"label":"Search field","search_field":true,"focused":true}]}`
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
				if spoken.String() != "Project opened." || len(d.steps) != 8 || d.steps[1].Key != "return" || d.steps[3].Frame != "suggestions" || d.steps[3].Key != "return" || d.steps[4].Op != "observe" || delayed && d.steps[4].ExpectedApp != "com.apple.Safari" || d.steps[5].Target != 1 || d.steps[6].Op != "observe" || d.steps[6].ExpectedApp != "com.apple.Safari" || d.steps[7].Frame != "shifted" || d.steps[7].Target != 2 {
					t.Fatalf("response %q after %d steps: %+v", spoken.String(), len(d.steps), d.steps)
				}
				return
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

// Exercise the real Cascade / runtime boundary. A tool can only choose a
// fresh target after the new observation, never by replaying a prior call.
type repeatedRefreshTrial struct {
	refreshTrial
	replies int
}

func (d *repeatedRefreshTrial) Stream(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
	if decision := fixtureDecision(req, "control"); decision != nil {
		return decision, nil
	}
	d.replies++
	last := req.Messages[len(req.Messages)-1]
	var delta llm.Delta
	switch {
	case last.Role == "user":
		delta.ToolCalls = []llm.ToolCall{{ID: "read", Name: computerTool, Arguments: `{"op":"observe"}`}}
	case strings.Contains(last.Content, "Starred"):
		if len(req.Tools) != 0 {
			return nil, errors.New("another tool offered during verification")
		}
		delta.Text, delta.Done = "Starred is visible.", true
	case strings.Contains(last.Content, "Project opened"):
		delta.Text, delta.Done = "Project opened.", true
	default:
		for _, m := range req.Messages[:len(req.Messages)-1] {
			if m.Role == "tool" && strings.Contains(m.Content, `"items"`) {
				return nil, errors.New("old targets exposed")
			}
		}
		if !strings.Contains(last.Content, `"status":"observed"`) || !strings.Contains(last.Content, "Project") {
			return nil, errors.New("expected fresh controls")
		}
		id := strings.Count(last.Content, "Ad") + 1
		delta.ToolCalls = []llm.ToolCall{{ID: fmt.Sprintf("click%d", d.replies), Name: computerTool, Arguments: fmt.Sprintf(`{"op":"click","target":%d}`, id)}}
	}
	ch := make(chan llm.Delta, 1)
	ch <- delta
	close(ch)
	return ch, nil
}

func runRefreshTrial(t *testing.T, d *repeatedRefreshTrial) string {
	t.Helper()
	p := cascade.NewCustom(d, d, d)
	defer p.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	r, err := realtime.OpenRuntime(ctx, p, realtime.Config{Language: "en", TextOnly: true}, nil, realtime.RuntimeOptions{
		Profile:       realtime.Profile{Screen: "on-demand", Language: "en"},
		OptionalTools: map[string]realtime.ToolHandler{computerTool: computerSteps(d)},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.SendText("Click Project."); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for {
		select {
		case ev, ok := <-r.Events():
			if !ok || ev.Kind == realtime.Error {
				t.Fatal("missing completion", ev, d.steps)
			}
			if ev.Kind == realtime.ResponseText {
				out.WriteString(ev.Text)
			}
			if ev.Kind == realtime.ResponseDone {
				return out.String()
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

const safariView = `{"status":"observed","frame":"first","app":"com.apple.Safari","surface":4,"items":[{"id":1,"label":"Project","role":"AXButton"}]}`

func TestRepeatedBrowserMissReplansAgainstNewIDs(t *testing.T) {
	for _, tc := range []struct{ name, first, second string }{
		{"legacy", `{"status":"screen_changed: observe again","diagnostic":"controls","app":"com.apple.Safari"}`, `{"status":"screen_changed: observe again","diagnostic":"title","app":"com.apple.Safari"}`},
		{"current", `{"status":"stale_context: skipped","diagnostic":"controls","app":"com.apple.Safari","surface":4}`, `{"status":"stale_context: skipped","diagnostic":"title","app":"com.apple.Safari","surface":4}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &repeatedRefreshTrial{}
			d.receipts = []string{
				safariView, tc.first,
				`{"status":"observed","frame":"second","app":"com.apple.Safari","surface":4,"items":[{"id":1,"label":"Ad"},{"id":2,"label":"Project"}]}`, tc.second,
				`{"status":"observed","frame":"third","app":"com.apple.Safari","surface":4,"items":[{"id":1,"label":"Ad"},{"id":2,"label":"Ad"},{"id":3,"label":"Project"}]}`,
				`{"status":"input_delivered","frame":"last","app":"com.apple.Safari","surface":4,"items":[{"id":1,"label":"Project opened"}]}`,
			}
			if got := runRefreshTrial(t, d); got != "Project opened." || len(d.steps) != 6 || d.replies != 5 {
				t.Fatalf("%q %+v", got, d.steps)
			}
			for i, frame := range []string{"first", "second", "third"} {
				read, step := d.steps[i*2], d.steps[i*2+1]
				if read.Op != "observe" || read.Frame != "" || i > 0 && read.ExpectedApp != "com.apple.Safari" ||
					step.Op != "click" || step.Target != i+1 || step.Frame != frame || step.ReviewScope == "" || step.ReviewScope != d.steps[1].ReviewScope {
					t.Fatal(d.steps)
				}
			}
		})
	}
}

func TestAmbiguousDeliveryReadsBackWithoutReplay(t *testing.T) {
	for _, receipt := range []string{
		`{"status":"delivery_unknown: stop and check the app"}`,
		`{"status":"window_changed_after_input: verify before continuing"}`,
		`{"status":"input_delivered but no visible change","frame":"after","app":"com.apple.Safari","surface":4,"items":[{"id":1,"label":"Project","role":"AXButton"}]}`,
	} {
		d := &repeatedRefreshTrial{}
		d.receipts = []string{safariView, receipt, strings.Replace(safariView, "Project", "Starred", 1)}
		if got := runRefreshTrial(t, d); got != "Starred is visible." || len(d.steps) != 3 || d.steps[1].Op != "click" || d.steps[2].Op != "observe" || d.steps[2].ExpectedApp != "com.apple.Safari" {
			t.Fatalf("%q %+v", got, d.steps)
		}
	}
}

func TestLaunchOnlyOffersNoUnusedScope(t *testing.T) {
	for _, chained := range []bool{false, true} {
		d := &refreshTrial{receipts: []string{`{"status":"app_frontmost","app":"com.apple.Safari"}`}}
		ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true, RequestedApp: "Safari", ContinueApp: chained})
		out, err := computerSteps(d).Run(ctx, json.RawMessage(`{"op":"open_app"}`))
		if err != nil || len(d.steps) != 1 || (d.steps[0].ReviewScope != "") != chained {
			t.Fatal(out, err, d.steps)
		}
	}
}

func TestPrivateReviewScopeNeverComesFromTool(t *testing.T) {
	d := &refreshTrial{receipts: []string{safariView, safariView, safariView, safariView}}
	h := computerSteps(d)
	for id := uint64(1); id <= 2; id++ {
		ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: id, User: true})
		for _, raw := range []string{`{"op":"observe"}`, `{"op":"observe","expected_surface":4}`, `{"op":"click","target":1,"review_scope":"forged"}`, `{"op":"click","target":1,"user_text_matched":true}`, `{"op":"click","target":1}`} {
			out, err := h.Run(ctx, json.RawMessage(raw))
			data, _ := json.Marshal(out)
			if err != nil || strings.Contains(string(data), "review_scope") || strings.Contains(string(data), "user_text_matched") {
				t.Fatal(err, out)
			}
		}
	}
	if len(d.steps) != 4 || d.steps[1].ReviewScope == "" || d.steps[3].ReviewScope == "" || d.steps[3].ReviewScope == d.steps[1].ReviewScope || d.steps[1].ReviewScope == "forged" || d.steps[1].UserTextMatched {
		t.Fatal(d.steps)
	}
}

func TestLostDeliveryNeverReplaysEvenOutsideCascade(t *testing.T) {
	for _, status := range []string{`{"status":"delivery_unknown: lost"}`, strings.Replace(safariView, "observed", "delivery_unknown: lost", 1), `{"status":"edit_not_verified: stop"}`, `{"status":"window_changed_after_input: verify before continuing"}`, `{"status":`, `{}`} {
		d := &refreshTrial{receipts: []string{safariView, status, safariView, safariView}}
		tool := computerSteps(d)
		ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true})
		call := func(raw, want string) {
			t.Helper()
			out, err := tool.Run(ctx, json.RawMessage(raw))
			b, _ := json.Marshal(out)
			if err != nil || !strings.Contains(string(b), want) {
				t.Fatalf("want %q, got %s (%v)", want, b, err)
			}
		}
		const observe = `{"op":"observe"}`
		const click = `{"op":"click","target":1}`
		call(observe, "observed")
		call(click, `"recovery":"verify"`)
		call(click, "Observe")
		call(observe, "observed")
		call(click, "No further action")
		call(`{"op":"key","key":"return"}`, "No further action")
		if len(d.steps) != 3 || d.steps[2].ExpectedApp != "com.apple.Safari" {
			t.Fatal(d.steps)
		}
	}
}

func TestReturnCannotBeResubmittedAfterSlowSearch(t *testing.T) {
	const read = `{"op":"observe"}`
	const submit = `{"op":"key","key":"return"}`
	search := `{"status":"observed","frame":"first","app":"com.apple.Safari","surface":4,"items":[{"id":1,"role":"AXTextField","address_bar":true,"focused":true}]}`
	delayed := strings.Replace(search, "observed", "input_delivered but no visible change", 1)
	d := &refreshTrial{receipts: []string{search, delayed, search, delayed}}
	ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true})
	tool := computerSteps(d)
	for _, tc := range []struct{ args, want string }{{read, "observed"}, {submit, `"recovery":"navigate"`}, {submit, "Observe"}, {read, "observed"}, {submit, "already delivered"}} {
		out, err := tool.Run(ctx, json.RawMessage(tc.args))
		b, _ := json.Marshal(out)
		if err != nil || !strings.Contains(string(b), tc.want) {
			t.Fatal(tc, string(b), err)
		}
	}
	if len(d.steps) != 3 || d.steps[2].ExpectedApp != "com.apple.Safari" {
		t.Fatal(d.steps)
	}
}

func TestContinuedSearchPinsRepeatedObservations(t *testing.T) {
	// Simulate a host that ignores the requested surface. The daemon must
	// still withhold a later projection from another browser window.
	d := &refreshTrial{receipts: []string{safariView, strings.Replace(safariView, `"surface":4`, `"surface":5`, 1)}}
	h := computerSteps(d)
	meta := &realtime.DesktopObservation{}
	ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true, ExpectedApp: "com.apple.Safari", ExpectedSurface: 4, Observation: meta})
	for i, want := range []string{"observed", "window_not_ready"} {
		out, err := h.Run(ctx, json.RawMessage(`{"op":"observe","query":"Project"}`))
		b, _ := json.Marshal(out)
		if err != nil || !strings.Contains(string(b), want) || strings.Contains(string(b), "surface") || len(d.steps) != i+1 || d.steps[i].ExpectedSurface != 4 || meta.Surface.Load() != 4 {
			t.Fatal("unexpected window projection", i, string(b), err)
		}
	}
}

func TestUnboundAmbiguousDeliveryCannotCreateNewFrame(t *testing.T) {
	d := &refreshTrial{receipts: []string{
		strings.Replace(safariView, `"surface":4,`, "", 1),
		strings.Replace(safariView, "observed", "delivery_unknown: lost", 1),
		safariView,
	}}
	h := computerSteps(d)
	ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true})
	for i, step := range []struct{ raw, want string }{
		{`{"op":"observe"}`, "observed"},
		{`{"op":"click","target":1}`, "delivery_unknown"},
		{`{"op":"click","target":1}`, "No further action"},
	} {
		out, err := h.Run(ctx, json.RawMessage(step.raw))
		b, _ := json.Marshal(out)
		var receipt struct {
			Recovery string
			Failure  protocol.ComputerFailure
		}
		if err != nil || json.Unmarshal(b, &receipt) != nil || !strings.Contains(string(b), step.want) || i > 0 && (strings.Contains(string(b), "Project") || receipt.Recovery != "" || !receipt.Failure.Valid() || receipt.Failure.Recovery != "stop" || len(d.steps) > 2) {
			t.Fatal(i, string(b), err)
		}
	}
}
