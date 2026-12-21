package bootstrap

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"orb.local/core/protocol"
	"orb.local/desktop/infrastructure/computer"
)

func TestBrowserGrantBounds(t *testing.T) {
	r := computer.Review{Scope: "request", Bundle: "com.apple.Safari", Browse: true}
	now := time.Now()
	for _, mutation := range []string{"new task", "new app", "missing scope", "expiry", "sensitive", "never allowed"} {
		t.Run(mutation, func(t *testing.T) {
			var grant browserGrant
			if mutation != "never allowed" {
				grant.allow(r, now)
				if !grant.covers(r, now.Add(time.Second)) {
					t.Fatal("lost active grant")
				}
			}
			next, when := r, now.Add(2*time.Second)
			switch mutation {
			case "new task":
				next.Scope = "other"
			case "new app":
				next.Bundle = "com.google.Chrome"
			case "missing scope":
				next.Scope = ""
			case "expiry":
				when = now.Add(3 * time.Minute)
			case "sensitive":
				next.Browse = false
			}
			if grant.covers(next, when) {
				t.Fatal("approved outside scope")
			}
			if mutation != "sensitive" && grant.covers(r, when) {
				t.Fatal("resurrected grant")
			}
		})
	}
}

type browseDriver struct {
	window computer.Window
	inputs []string
}

func (d *browseDriver) Read(context.Context) (computer.Window, error) {
	w := d.window
	w.Items = slices.Clone(w.Items)
	return w, nil
}
func (d *browseDriver) Invoke(_ context.Context, _ computer.Window, p protocol.ComputerStep) error {
	d.inputs = append(d.inputs, p.Op)
	switch p.Op {
	case "click":
		d.window.Items[0].Focused = p.Target == 1
	case "type":
		d.window.Items[0].Value = p.Text
	case "key":
		d.window.Items[0].Focused = false
	}
	return nil
}

// Count delivered inputs and actual decisions separately. An unrelated
// interactive control changes between typing and Return, invalidating the
// old frame. The task grant survives but the old proposal must not run.
func TestBrowseTaskAcrossSearchAndFreshResults(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const browser = "com.apple.Safari"
		d := &browseDriver{window: computer.Window{ID: 17, App: browser, Name: "Safari", W: 460, H: 310, Items: []computer.Item{
			{ID: 1, Role: "AXTextField", Label: "Find", SearchField: true, X: 20, Y: 45, W: 180, H: 20},
			{ID: 2, Role: "AXLink", Label: "Project", LinkURL: "https://example.org/org/project", X: 10, Y: 100, W: 140, H: 20},
			{ID: 3, Role: "AXButton", Label: "Watch", X: 220, Y: 100, W: 100, H: 20},
		}}}
		var grant browserGrant
		var decisions []string
		session := computer.Session{
			Driver: d, ForegroundApp: func() string { return browser },
			ResolveApp: func(context.Context, string) computer.AppTarget {
				return computer.AppTarget{Name: "Safari", Bundle: browser, Path: "/Applications/Safari.app", Front: 1}
			},
			OpenApp: func(context.Context, computer.AppTarget, uint64) bool { return true },
			Review: func(ctx context.Context, r computer.Review) bool {
				if grant.covers(r, time.Now()) {
					return true
				}
				decisions = append(decisions, r.Op)
				if len(decisions) == 1 && canBrowse(r) {
					grant.allow(r, time.Now())
					return true
				}
				return false
			},
		}
		session.Start(false)
		defer session.Stop()
		step := func(p protocol.ComputerStep) computer.Result {
			if p.Op != "observe" {
				p.ReviewScope = "task-1"
			}
			return session.Step(t.Context(), p)
		}
		if r := step(protocol.ComputerStep{Op: "open_app", Query: "Safari"}); r.Status != "app_frontmost" {
			t.Fatal(r)
		}
		read := protocol.ComputerStep{Op: "observe", ExpectedApp: browser}
		r := step(read)
		r = step(protocol.ComputerStep{Op: "click", Target: 1, Frame: r.Frame})
		r = step(protocol.ComputerStep{Op: "type", Text: "deepseek harness", UserTextMatched: true, Frame: r.Frame})
		if r.Status != "edit_verified" {
			t.Fatalf("edit=%+v decisions=%v", r, decisions)
		}
		d.window.Items[2].Label = "Star"
		r = step(protocol.ComputerStep{Op: "key", Key: "return", Frame: r.Frame})
		if !strings.HasPrefix(r.Status, "stale_context:") || len(d.inputs) != 2 {
			t.Fatalf("stale=%+v inputs=%v", r, d.inputs)
		}
		r = step(read)
		r = step(protocol.ComputerStep{Op: "key", Key: "return", Frame: r.Frame})
		r = step(protocol.ComputerStep{Op: "click", Target: 2, Frame: r.Frame})
		r = step(protocol.ComputerStep{Op: "click", Target: 3, Frame: r.Frame})
		if !strings.HasPrefix(r.Status, "declined") || !slices.Equal(d.inputs, []string{"click", "type", "key", "click"}) ||
			!slices.Equal(decisions, []string{"open_app", "click"}) {
			t.Fatalf("result=%+v decisions=%v inputs=%v", r, decisions, d.inputs)
		}
	})
}
