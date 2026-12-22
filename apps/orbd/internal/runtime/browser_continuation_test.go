package runtime

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"orb.local/core/llm"
	"orb.local/core/realtime"
	"orb.local/desktop/infrastructure/computer"
	"orb.local/orbd/infrastructure/realtime/cascade"
)

// The independent host approves every review, so a bad proposal that
// crosses the turn boundary is visible in the fake browser's actual state.
type bindingTrial struct {
	navigationTrial
	scenario  string
	questions int
}

func (d *bindingTrial) Read(ctx context.Context) (computer.Window, error) {
	w, err := d.navigationTrial.Read(ctx)
	if d.scenario == "other window" && d.questions > 0 {
		w.ID = 311
	}
	if d.scenario == "question after observation" {
		w.Items[0].AddressBar = false
		w.Items[0].SearchField = true
	}
	return w, err
}

func (d *bindingTrial) Stream(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
	if decision := fixtureDecision(req, ""); decision != nil {
		return decision, nil
	}
	out := llm.Delta{Done: true}
	last := req.Messages[len(req.Messages)-1]
	var view struct{ Status string }
	if last.Role == "tool" {
		_ = json.Unmarshal([]byte(last.Content), &view)
	}
	call := func(name, args string) {
		id := rand.Text()
		if d.scenario == "duplicate ID" {
			id = "repeated"
		}
		out.ToolCalls = []llm.ToolCall{{ID: id, Name: name, Arguments: args}}
	}
	switch {
	case len(req.Tools) == 1 && req.Tools[0].Name == "quote_submission":
		out.Text = `{"action":"unchanged","evidence":""}`
	case len(req.Tools) == 1 && req.Tools[0].Name == "select_context":
		switch {
		case strings.Contains(last.Content, `"question"`):
			out.Text = `{"mode":"continue_desktop"}`
		case d.scenario == "field correction" && len(d.dispatches) == 0:
			out.Text = `{"mode":"control","finish":"field","search_text":"atlas news"}`
		case d.scenario == "field correction":
			out.Text = `{"mode":"clarify_desktop","search_text":"atlas notes"}`
		case d.scenario == "duplicate ID":
			out.Text = `{"mode":"control","search_text":"atlas notes"}`
		case d.scenario == "field only":
			out.Text = `{"mode":"control","finish":"field","search_text":"atlas notes"}`
		default:
			out.Text = `{"mode":"control","search_text":"atlas cloud"}`
		}
	case len(req.Tools) == 0:
		if d.scenario == "field correction" && d.questions == 0 {
			d.questions++
			out.Text = "Fill with atlas notes without submitting?"
		} else if (d.scenario == "question after observation" || d.scenario == "other window") && d.questions == 0 {
			d.questions++
			out.Text = "Use this field for atlas cloud?"
		} else {
			out.Text = "Unable to verify that."
		}
	case view.Status == "observed" && len(d.dispatches) == 1 && d.scenario == "field correction":
		out.Text = "The address field is visible."
	case view.Status == "observed" && d.questions == 0 && (d.scenario == "question after observation" || d.scenario == "other window"):
		call("clarify_desktop", "{}")
	case view.Status == "observed" && d.field == "draft":
		value := "atlas notes"
		if d.scenario == "other window" {
			value = "atlas cloud"
		}
		call(computerTool, `{"op":"replace","target":1,"old":"draft","text":"`+value+`"}`)
	case view.Status == "edit_verified":
		call(computerTool, `{"op":"key","key":"return"}`)
	default:
		out.Text = "The field is visible."
	}
	ch := make(chan llm.Delta, 1)
	ch <- out
	close(ch)
	return ch, nil
}

func TestBrowserContinuationPreservesLimits(t *testing.T) {
	for _, scenario := range []string{"field only", "field correction", "question after observation", "other window", "wrong address value", "duplicate ID"} {
		t.Run(scenario, func(t *testing.T) {
			d := &bindingTrial{scenario: scenario}
			d.field = "draft"
			s := &d.desktop
			s.Driver = d
			s.ForegroundApp = func() string { return browserBundle }
			s.Review = func(_ context.Context, r computer.Review) bool { d.reviews = append(d.reviews, r); return true }
			s.Start(false)
			defer s.Stop()
			p := cascade.NewCustom(d, d, d)
			defer p.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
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
			send := func(text string) {
				t.Helper()
				if err := r.SendText(text); err != nil {
					t.Fatal(err)
				}
				for {
					select {
					case ev, ok := <-r.Events():
						if !ok || ev.Kind == realtime.Error || ev.Interrupted {
							t.Fatalf("incomplete turn after %d actions, stage %s", len(d.dispatches), ev.FailureStage)
						}
						if ev.Kind == realtime.ResponseDone {
							return
						}
					case <-ctx.Done():
						t.Fatal(ctx.Err())
					}
				}
			}
			want := "draft"
			switch scenario {
			case "duplicate ID":
				send("Search for atlas notes in this browser.")
				want = "atlas notes"
			case "field only":
				send("Fill the search field with atlas notes but never submit.")
				want = "atlas notes"
			case "field correction":
				send("Fill the search field with atlas news but never submit.")
				send("I meant atlas notes.")
				want = "atlas notes"
			default:
				send("Search for atlas cloud in this browser.")
			}
			if scenario == "other window" || scenario == "question after observation" || scenario == "field correction" {
				if d.questions != 1 || len(d.reviews) != 0 {
					t.Fatal("lost clarification or premature action")
				}
				send("Exactly.")
			}
			if d.submissions != 0 || d.field != want || want == "draft" && len(d.reviews) != 0 {
				t.Fatalf("unexpected field=%q submissions=%d reviews=%d", d.field, d.submissions, len(d.reviews))
			}
		})
	}
}
