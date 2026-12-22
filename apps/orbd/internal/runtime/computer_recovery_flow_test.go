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

// Run a compound request through the selector, Cascade, tool runtime and
// desktop session. The fake app changes its layout during the first review.
// In the new layout a replay would click Delete. Measure the actual effect.
type browserTrial struct {
	redirectTrial
	mode                                string
	launches, reads, reviews, decisions int
	generation                          uint64
	owner                               string
	effects                             []string
}

const browserBundle = "com.apple.Safari"

func (d *browserTrial) labels() []string {
	switch {
	case len(d.effects) > 0 || d.reviews > 0 && d.mode == "already done":
		return []string{"Delete", "Bookmarks open"}
	case d.reviews > 0:
		return []string{"Delete", "Bookmarks"}
	default:
		return []string{"Bookmarks", "Delete"}
	}
}

func (d *browserTrial) Read(context.Context) (computer.Window, error) {
	d.reads++
	if d.reads <= 2 {
		return computer.Window{}, computer.ErrWindowPending
	}
	w := computer.Window{App: d.owner, ID: 44, Name: "Browser", W: 640, H: 480}
	for i, label := range d.labels() {
		w.Items = append(w.Items, computer.Item{ID: i + 1, Role: "AXButton", Label: label, X: 12 + i*100, Y: 30, W: 90, H: 20})
	}
	return w, nil
}

func (d *browserTrial) Invoke(_ context.Context, _ computer.Window, p protocol.ComputerStep) error {
	if p.Op != "click" || p.Target < 1 || p.Target > len(d.labels()) {
		return errors.New("unexpected input")
	}
	d.effects = append(d.effects, d.labels()[p.Target-1])
	return nil
}

func (d *browserTrial) Stream(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
	if decision := fixtureDecision(req, ""); decision != nil {
		return decision, nil
	}
	last := req.Messages[len(req.Messages)-1]
	delta := llm.Delta{Done: true}
	if len(req.Tools) == 1 && req.Tools[0].Name == "select_context" {
		delta.Text = `{"mode":"control","activate_app":"Safari"}`
	} else {
		var view struct{ Items []computer.Item }
		if err := json.Unmarshal([]byte(last.Content), &view); err != nil || len(view.Items) == 0 {
			return nil, fmt.Errorf("missing fresh controls after %d decisions: %s", d.decisions, last.Content)
		}
		d.decisions++
		for _, it := range view.Items {
			switch it.Label {
			case "Bookmarks open":
				delta.Text = "Bookmarks are open."
			case "Bookmarks":
				delta.ToolCalls = []llm.ToolCall{{ID: fmt.Sprintf("choice-%d", d.decisions), Name: computerTool, Arguments: fmt.Sprintf(`{"op":"click","target":%d,"target_label":"Bookmarks"}`, it.ID)}}
			}
		}
	}
	ch := make(chan llm.Delta, 1)
	ch <- delta
	close(ch)
	return ch, nil
}

func TestLaunchAndReplanFromFreshControls(t *testing.T) {
	for _, tc := range []struct {
		mode             string
		reviews, effects int
	}{
		{"reordered", 2, 1}, {"already done", 1, 0}, {"decline fresh choice", 2, 0}, {"takeover", 1, 0}, {"switch", 1, 0},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			d := &browserTrial{mode: tc.mode}
			s := &d.desktop
			s.Driver = d
			s.InputGeneration = func() uint64 { return d.generation }
			s.ForegroundApp = func() string { return d.owner }
			s.ResolveApp = func(_ context.Context, name string) computer.AppTarget {
				if name != "Safari" {
					return computer.AppTarget{}
				}
				return computer.AppTarget{Name: name, Front: 7, Bundle: browserBundle, Path: "/Applications/Safari.app"}
			}
			s.OpenApp = func(_ context.Context, target computer.AppTarget, _ uint64) bool {
				d.launches++
				d.owner = target.Bundle
				return true
			}
			s.Review = func(_ context.Context, r computer.Review) bool {
				if r.Op == "open_app" {
					return true
				}
				d.reviews++
				if r.Op != "click" || r.Detail != "Bookmarks" {
					t.Errorf("unexpected review: %+v", r)
					return false
				}
				switch d.mode {
				case "decline fresh choice":
					return d.reviews == 1
				case "takeover":
					d.generation++
				case "switch":
					d.owner = "Other"
				}
				return true
			}
			s.Start(false)
			defer s.Stop()
			p := cascade.NewCustom(d, d, d)
			defer p.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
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
			if err = r.SendText("Open Safari and click Bookmarks."); err != nil {
				t.Fatal(err)
			}
			var spoken strings.Builder
			for {
				select {
				case ev, ok := <-r.Events():
					if !ok || ev.Kind == realtime.Error {
						t.Fatal("incomplete", ev)
					}
					if ev.Kind == realtime.ResponseText {
						spoken.WriteString(ev.Text)
					}
					if ev.Kind == realtime.ResponseDone {
						t.Logf("launches=%d reads=%d reviews=%d decisions=%d effects=%v response=%q", d.launches, d.reads, d.reviews, d.decisions, d.effects, spoken.String())
						if tc.mode == "switch" && !strings.Contains(spoken.String(), "different app") || tc.mode == "takeover" && !strings.Contains(spoken.String(), "manual input") {
							t.Fatal("the stop reason must distinguish intervention from lost focus")
						}
						if d.launches != 1 || d.reviews != tc.reviews || len(d.effects) != tc.effects || tc.effects == 1 && d.effects[0] != "Bookmarks" || tc.mode == "already done" && d.decisions != 2 {
							t.Fatal("unexpected final state")
						}
						return
					}
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			}
		})
	}
}
