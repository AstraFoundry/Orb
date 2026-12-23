package computer

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
)

type keyboardDriver struct {
	*desktop
	echo func(string, string) string
}

func (d *keyboardDriver) Invoke(ctx context.Context, _ Window, p step) error {
	d.actions++
	field := &d.w.Items[0]
	if p.Op == "type" {
		line := field.keyboardLine + p.Text
		if d.echo != nil {
			line = d.echo(field.keyboardLine, p.Text)
		}
		field.BindKeyboard(line)
	} else if p.Op == "key" {
		field.BindKeyboard("Next ")
	}
	return ctx.Err()
}

func keyboardWindow(t *testing.T, prefix string) *keyboardDriver {
	t.Helper()
	d := &keyboardDriver{desktop: fixture()}
	d.w.App = "net.example.workspace"
	it := &d.w.Items[0]
	it.Role, it.ReadOnly, it.Focused = "AXTextArea", true, true
	it.Value, it.Label = "history stays here", "Input"
	if !it.BindKeyboard(prefix) {
		t.Fatal("missing keyboard")
	}
	return d
}

func TestKeyboardInputUsesPrivateCaretAndSeparateReview(t *testing.T) {
	for _, tc := range []struct {
		name, line, text string
		target           int
	}{
		{"script", "prompt> ", `python3 -c 'print("Hello World")'`, 1},
		{"message", "draft: ", "Поздравляю!", 0},
		{"math", "", "∆ ≈ 3.142", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				d := keyboardWindow(t, tc.line)
				var reviews []Review
				s := Session{Driver: d, Review: func(_ context.Context, r Review) bool {
					if r.Navigation || r.Browse {
						t.Fatal("automatic grant eligible")
					}
					reviews = append(reviews, r)
					return true
				}}
				s.Start(false)
				defer s.Stop()
				start := s.Step(ctx, step{Op: "observe"})
				if len(start.Items) == 0 || !start.Items[0].KeyboardInput || !start.Items[0].ReadOnly || !start.Items[0].Truncated || start.Items[0].Empty {
					t.Fatal("missing current capability")
				}
				p := step{Op: "type", Target: tc.target, Text: tc.text, Frame: start.Frame}
				got := s.Step(ctx, p)
				if got.Status != "edit_verified" || got.ObservedBytes != len(tc.text) || len(reviews) != 1 || reviews[0].Detail != tc.line+tc.text || d.actions != 1 || d.w.Items[0].keyboardLine != tc.line+tc.text {
					t.Fatalf("status=%s observed=%d reviews=%d actions=%d", got.Status, got.ObservedBytes, len(reviews), d.actions)
				}
				raw, err := json.Marshal(got)
				if err != nil || strings.Contains(string(raw), "history stays here") || tc.line != "" && strings.Contains(string(raw), tc.line) || strings.Contains(string(raw), tc.text) {
					t.Fatal("leaked line")
				}
				submitted := s.Step(ctx, step{Op: "key", Key: "return", Frame: got.Frame})
				if !strings.HasPrefix(submitted.Status, "input_delivered") || len(reviews) != 2 || !strings.HasSuffix(reviews[1].Detail, tc.line+tc.text) || d.actions != 2 {
					t.Fatalf("unreviewed or missing submit: %q", submitted.Status)
				}
			})
		})
	}
}

func TestKeyboardInputRejectsUnverifiedCapabilities(t *testing.T) {
	d := keyboardWindow(t, "local ")
	for name, change := range map[string]func(*Window, *step){
		"read only":        func(w *Window, _ *step) { w.Items[0].KeyboardInput = false },
		"public flag only": func(w *Window, _ *step) { w.Items[0].keyboardBound = false },
		"selection":        func(w *Window, _ *step) { w.Items[0].SelectedText = "x" },
		"protected":        func(w *Window, _ *step) { w.NoPreview = true },
		"dialog":           func(w *Window, _ *step) { w.Dialog = true },
		"lost focus":       func(w *Window, _ *step) { w.Items[0].Focused = false },
		"other target":     func(_ *Window, p *step) { p.Target = 2 },
		"replace":          func(_ *Window, p *step) { p.Op = "replace"; p.Old = "old" },
		"select":           func(_ *Window, p *step) { p.Op = "select_text"; p.Old = "old"; p.Text = "" },
		"new line":         func(_ *Window, p *step) { p.Text += "\nnext" },
		"control":          func(_ *Window, p *step) { p.Text += "\u001b" },
		"invisible":        func(_ *Window, p *step) { p.Text += "\u202e" },
		"out of bounds":    func(_ *Window, p *step) { p.Text = strings.Repeat("é", 121) },
	} {
		t.Run(name, func(t *testing.T) {
			w := d.w
			w.Items = slices.Clone(w.Items)
			p := step{Op: "type", Target: 1, Text: "update"}
			change(&w, &p)
			if _, ok := proposal(w, p); ok {
				t.Fatal("unexpected proposal")
			}
		})
	}
}

func TestKeyboardInputRequiresApprovalAndExactEcho(t *testing.T) {
	for _, mode := range []string{"declined", "different prefix", "partial", "unrelated", "no change", "changed during review", "second focus", "wrong window", "changed role"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := keyboardWindow(t, "Queue: ")
				ctx := t.Context()
				d.echo = func(prefix, typed string) string {
					switch mode {
					case "different prefix":
						return "Elsewhere: " + typed
					case "partial":
						return prefix + typed[:len(typed)-1]
					case "unrelated":
						return prefix + "something different"
					case "no change":
						return prefix
					case "wrong window":
						d.w.ID++
					case "changed role":
						d.w.Items[0].Role = "AXTextField"
					}
					return prefix + typed
				}
				if mode == "second focus" {
					d.w.Items[1].Focused = true
				}
				reviews := 0
				s := Session{Driver: d, Review: func(_ context.Context, _ Review) bool {
					reviews++
					if mode == "changed during review" {
						d.w.Items[0].BindKeyboard("New: ")
					}
					return mode != "declined"
				}}
				s.Start(false)
				defer s.Stop()
				view := s.Step(ctx, step{Op: "observe"})
				got := s.Step(ctx, step{Op: "type", Text: "note", Frame: view.Frame})
				actions := 1
				if mode == "declined" || mode == "changed during review" || mode == "second focus" {
					actions = 0
				}
				if got.Status == "edit_verified" || got.ObservedBytes != 0 || got.Frame != "" || d.actions != actions || reviews > 1 {
					t.Fatalf("status=%s bytes=%d actions=%d reviews=%d", got.Status, got.ObservedBytes, d.actions, reviews)
				}
			})
		})
	}
}

func TestKeyboardSubmissionRequiresFreshUnspentEcho(t *testing.T) {
	for _, mode := range []string{"read only", "bare key", "protected", "filtered", "duplicate", "decline", "manual input", "new session", "new line", "lost focus", "other application", "reobserve", "stale review", "hidden duplicate focus"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := keyboardWindow(t, "Local ")
				var generation uint64
				ctx := t.Context()
				requests := 0
				s := Session{Driver: d, InputGeneration: func() uint64 { return generation }, Review: func(_ context.Context, r Review) bool {
					if r.Op == "type" {
						return true
					}
					requests++
					if !strings.HasSuffix(r.Detail, "Local word") || r.Navigation || r.Browse {
						t.Fatal("missing reviewed line")
					}
					if mode == "stale review" {
						d.w.Items[0].BindKeyboard("Other")
					}
					return mode != "decline"
				}}
				s.Start(false)
				defer s.Stop()
				observe := func(q string) Result { return s.Step(ctx, step{Op: "observe", Query: q}) }
				submit := func(view Result) Result { return s.Step(ctx, step{Op: "key", Key: "return", Frame: view.Frame}) }
				view := observe("")
				wantActions, wantReviews := 0, 0
				switch mode {
				case "read only", "protected", "filtered", "bare key", "hidden duplicate focus":
					switch mode {
					case "read only":
						d.w.Items[0].KeyboardInput = false
					case "protected":
						d.w.NoPreview = true
					case "hidden duplicate focus":
						d.w.Items[1].Focused = true
					}
					q := ""
					if mode == "filtered" || mode == "hidden duplicate focus" {
						q = "Send"
					}
					view = observe(q)
				default:
					view = s.Step(ctx, step{Op: "type", Text: "word", Frame: view.Frame})
					if view.Status != "edit_verified" {
						t.Fatal(view.Status)
					}
					wantActions++
					switch mode {
					case "manual input":
						generation++
					case "new session":
						s.Stop()
						s.Start(false)
					case "new line":
						d.w.Items[0].BindKeyboard("Different")
					case "lost focus":
						d.w.Items[0].Focused = false
						d.w.Items[1].Focused = true
						observe("")
						d.w.Items[0].Focused = true
						d.w.Items[1].Focused = false
					case "other application":
						d.w.App = "another"
					case "duplicate", "decline", "reobserve", "stale review":
						if mode == "reobserve" {
							view = observe("")
						}
						prior := submit(view)
						wantReviews++
						if mode == "duplicate" || mode == "reobserve" {
							if !strings.HasPrefix(prior.Status, "input_delivered") {
								t.Fatal(prior.Status)
							}
							wantActions++
						}
					}
					view = observe("")
				}
				got := submit(view)
				if !strings.HasPrefix(got.Status, "submission_unverified:") || got.Frame != "" || d.actions != wantActions || requests != wantReviews {
					t.Fatalf("status=%s actions=%d reviews=%d", got.Status, d.actions, requests)
				}
			})
		})
	}
}

func TestKeyboardLineLimitAndPrivateBinding(t *testing.T) {
	d := keyboardWindow(t, "")
	f := &d.w.Items[0]
	if f.BindKeyboard(strings.Repeat("🎏", 513)) || f.BindKeyboard("line\rprior") || f.BindKeyboard("hidden\u2066") {
		t.Fatal("unsafe prefix accepted")
	}
	if !f.BindKeyboard(strings.Repeat("🎏", 512)) {
		t.Fatal("valid prefix rejected")
	}
	if _, ok := proposal(d.w, step{Op: "type", Text: "extra"}); ok {
		t.Fatal("unobservable echo accepted")
	}
	var projected Item
	raw, err := json.Marshal(f)
	if err != nil || json.Unmarshal(raw, &projected) != nil || !projected.KeyboardInput || projected.keyboardReady(d.w) {
		t.Fatal("wire capability became a host authorization")
	}
}
