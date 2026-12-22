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
	"orb.local/desktop/infrastructure/computer"
	"orb.local/orbd/infrastructure/realtime/cascade"
)

// Real Cascade, tool runtime and computer session. The browser exposes a
// changed yet unfinished page immediately after Return. Only a later
// observation bound to this browser can see the requested document.
type navigationTrial struct {
	redirectTrial
	field, document string
	reviews         []computer.Review
	dispatches      []protocol.ComputerStep
	submissions     int
	clarify         bool
}

func (d *navigationTrial) Read(ctx context.Context) (computer.Window, error) {
	w := computer.Window{App: browserBundle, ID: 19, Name: "Browser", W: 640, H: 480}
	w.Items = []computer.Item{{ID: 1, Role: "AXTextField", AddressBar: true, Focused: true, Label: "Address", Value: d.field, X: 20, Y: 15, W: 250, H: 24}}
	if d.submissions > 0 {
		label := "Loading"
		if computer.ExpectedApp(ctx) == browserBundle {
			label = d.document
		}
		w.Items = append(w.Items, computer.Item{ID: 2, Role: "AXHeading", Label: label})
	}
	return w, nil
}

func (d *navigationTrial) Invoke(_ context.Context, _ computer.Window, p protocol.ComputerStep) error {
	switch {
	case p.Op == "replace" && p.Old == d.field:
		d.field = p.Text
	case p.Op == "key" && p.Key == "return" && p.Target == 0:
		d.submissions++
		d.document = d.field
	default:
		return errors.New("unexpected browser input")
	}
	return nil
}

func (d *navigationTrial) Action(ctx context.Context, name string, argument any) (json.RawMessage, error) {
	d.dispatches = append(d.dispatches, argument.(protocol.ComputerStep))
	return d.redirectTrial.Action(ctx, name, argument)
}

func (d *navigationTrial) Stream(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
	if decision := fixtureDecision(req, ""); decision != nil {
		return decision, nil
	}
	last := req.Messages[len(req.Messages)-1]
	out := llm.Delta{Done: true}
	call := func(id, args string) {
		out.ToolCalls = []llm.ToolCall{{ID: id, Name: computerTool, Arguments: args}}
	}
	var view struct {
		Status, Error string
		Items         []computer.Item
	}
	if last.Role == "tool" {
		if err := json.Unmarshal([]byte(last.Content), &view); err != nil {
			return nil, err
		}
	}
	switch {
	case len(req.Tools) == 1 && req.Tools[0].Name == "select_context":
		out.Text = `{"mode":"control"}`
		if !d.clarify {
			out.Text = `{"mode":"control","search_text":"atlas notes"}`
		}
		if d.clarify && len(d.dispatches) == 1 {
			out.Text = `{"mode":"clarify_desktop","correction":true}`
			if strings.Contains(last.Content, `"question"`) {
				out.Text = `{"mode":"continue_desktop"}`
			}
		}
	case d.clarify && last.Role == "user" && len(req.Tools) == 0:
		out.Text = "Search for atlas notes instead?"
	case d.clarify && len(d.dispatches) == 1 && view.Status == "observed":
		out.Text = "The address field is visible."
	case view.Status == "observed" && len(view.Items) == 1 && view.Items[0].Value == "draft":
		call("edit", `{"op":"replace","target":1,"old":"draft","text":"atlas notes"}`)
	case view.Status == "edit_verified":
		call("bad", `{"op":"key","key":"return","target":1}`)
	case last.ToolCallID == "bad" && strings.HasPrefix(view.Error, "invalid_step:") && len(view.Items) == 1 && view.Items[0].Value == "atlas notes" && view.Items[0].Focused:
		call("submit", `{"op":"key","key":"return"}`)
	case view.Status == "observed" && len(view.Items) == 2 && view.Items[1].Label == "atlas notes":
		out.Text = "Atlas notes is visible."
	default:
		return nil, fmt.Errorf("missing current browser evidence after %q: %s", last.ToolCallID, last.Content)
	}
	ch := make(chan llm.Delta, 1)
	ch <- out
	close(ch)
	return ch, nil
}

func TestBrowserRepairsKeyAndVerifiesNewPage(t *testing.T) {
	t.Run("current words", func(t *testing.T) { testBrowserKeyRepair(t, false) })
	t.Run("confirmed correction", func(t *testing.T) { testBrowserKeyRepair(t, true) })
}

func testBrowserKeyRepair(t *testing.T, clarify bool) {
	d := &navigationTrial{field: "draft", clarify: clarify}
	s := &d.desktop
	s.Driver = d
	s.ForegroundApp = func() string { return browserBundle }
	s.Review = func(_ context.Context, r computer.Review) bool {
		d.reviews = append(d.reviews, r)
		return true
	}
	s.Start(false)
	defer s.Stop()
	p := cascade.NewCustom(d, d, d)
	defer p.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	tool := computerSteps(d)
	r, err := realtime.OpenRuntime(ctx, p, realtime.Config{Language: "en", TextOnly: true}, nil, realtime.RuntimeOptions{
		Profile:       realtime.Profile{Screen: "on-demand", Language: "en"},
		OptionalTools: map[string]realtime.ToolHandler{computerTool: tool, realtime.AnnotateScreen: annotationTool(d, d, tool)},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	send := func(request string) string {
		t.Helper()
		if err := r.SendText(request); err != nil {
			t.Fatal(err)
		}
		var text strings.Builder
		for {
			select {
			case ev, ok := <-r.Events():
				if !ok || ev.Kind == realtime.Error || ev.Interrupted {
					t.Fatalf("incomplete %v after %v", ev, d.dispatches)
				}
				switch ev.Kind {
				case realtime.ResponseText:
					text.WriteString(ev.Text)
				case realtime.ResponseDone:
					return text.String()
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}
	request := "Search for atlas notes in this browser."
	if clarify {
		if send("Search for atlas news in this browser.") != "The address field is visible." ||
			send("I meant atlas notes.") != "Search for atlas notes instead?" ||
			len(d.dispatches) != 1 || d.dispatches[0].Op != "observe" || len(d.reviews) != 0 {
			t.Fatal("unexpected action during clarification")
		}
		request = "Exactly."
	}
	text := send(request)
	if text != "Atlas notes is visible." || d.submissions != 1 || d.document != "atlas notes" {
		t.Fatalf("caption=%q submissions=%d document=%q dispatches=%v", text, d.submissions, d.document, d.dispatches)
	}
	steps := d.dispatches
	if clarify {
		if len(steps) < 2 || steps[1].ExpectedApp != browserBundle || steps[1].ExpectedSurface != 19 {
			t.Fatal("continuation observed an unbound application")
		}
		steps = steps[1:]
	}
	if len(steps) != 4 || steps[0].Op != "observe" || steps[1].Op != "replace" || steps[2].Key != "return" ||
		steps[3].Op != "observe" || steps[3].ExpectedApp != browserBundle || steps[3].ExpectedSurface != 19 {
		t.Fatalf("unexpected dispatches: %+v", steps)
	}
	if len(d.reviews) != 2 || d.reviews[0].Scope == "" || d.reviews[0].Scope != d.reviews[1].Scope {
		t.Fatalf("lost scoped edit proof: %+v", d.reviews)
	}
	// A confirmed task can supply the goal, never a current-turn
	// attestation for automatic search. Both edits still go through review.
	auto := !clarify
	if steps[1].UserTextMatched != auto || d.reviews[0].Browse != auto || d.reviews[1].Browse != auto {
		t.Fatalf("wrong search eligibility: %+v", d.reviews)
	}
}

func TestInvalidKeyNeverConsumesHostApproval(t *testing.T) {
	for _, bad := range []string{
		`{"op":"key","key":"return","target":1,"target_label":"Address"}`,
		`{"op":"key","key":"return","key":"save"}`,
		`{"op":"key","key":"unsupported"}`,
		`{"op":"key","key":"return","text":"unexpected"}`,
	} {
		d := &refreshTrial{receipts: []string{safariView, safariView}}
		h := computerSteps(d)
		ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true})
		if _, err := h.Run(ctx, json.RawMessage(`{"op":"observe"}`)); err != nil {
			t.Fatal(err)
		}
		for i, want := range []string{"invalid_step:", "invalid_step_limit:", "No further action"} {
			arg := bad
			if i == 2 {
				arg = `{"op":"key","key":"return"}`
			}
			out, err := h.Run(ctx, json.RawMessage(arg))
			data, _ := json.Marshal(out)
			if err != nil || !strings.Contains(string(data), want) || len(d.steps) != 1 {
				t.Fatalf("bad proposal %q: %s %v steps=%+v", bad, data, err, d.steps)
			}
		}
	}
}
