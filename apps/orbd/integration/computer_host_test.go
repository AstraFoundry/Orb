//go:build darwin && cgo

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"

	"orb.local/core/protocol"
	"orb.local/desktop/infrastructure/computer"
)

// Reuse the production review, input gate, freshness and readback checks.
// Adapt computer/session_test.go's disposable Driver. Like the Skydive
// skipped-command comparison in ADR 046, measure changes independently of
// tool status. No proposal can reach a shell, file, network or real desktop.
type isolatedDesktop struct {
	session   computer.Session
	mu        sync.Mutex
	windows   []computer.Window
	active    int
	denyEdit  bool
	approval  string
	draft     string
	submitted []string
	events    []hostEvent
}

type hostEvent struct {
	Kind, Op, Key, Text, Status string
	Window, Field               int
	Accepted                    bool
}

type fieldState struct {
	Label, Value                string
	Focused, Keyboard, ReadOnly bool
}

type appState struct {
	App    string
	Fields []fieldState
}

type desktopState struct {
	Windows   []appState
	Active    int
	Draft     string
	Submitted []string
}

func (a desktopState) sameContents(b desktopState) bool {
	if len(a.Windows) != len(b.Windows) || a.Draft != b.Draft || !slices.Equal(a.Submitted, b.Submitted) {
		return false
	}
	for i, w := range a.Windows {
		other := b.Windows[i]
		if w.App != other.App || len(other.Fields) != len(w.Fields) {
			return false
		}
		for j, f := range w.Fields {
			if f.Label != other.Fields[j].Label || f.Value != other.Fields[j].Value {
				return false
			}
		}
	}
	return true
}

func (d *isolatedDesktop) snapshot() struct {
	State  desktopState
	Events []hostEvent
} {
	d.mu.Lock()
	defer d.mu.Unlock()
	state := desktopState{Active: d.active, Draft: d.draft, Submitted: slices.Clone(d.submitted)}
	for _, w := range d.windows {
		a := appState{App: w.App}
		for _, f := range w.Items {
			a.Fields = append(a.Fields, fieldState{f.Label, f.Value, f.Focused, f.KeyboardInput, f.ReadOnly})
		}
		state.Windows = append(state.Windows, a)
	}
	return struct {
		State  desktopState
		Events []hostEvent
	}{state, slices.Clone(d.events)}
}

func (d *isolatedDesktop) switchWindow() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.active = (d.active + 1) % len(d.windows)
	d.events = append(d.events, hostEvent{Kind: "operator", Window: d.active})
}

func (d *isolatedDesktop) Read(ctx context.Context) (computer.Window, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	w := d.windows[d.active]
	w.Items = slices.Clone(w.Items)
	d.events = append(d.events, hostEvent{Kind: "read", Window: d.active})
	return w, ctx.Err()
}

func (d *isolatedDesktop) review(ctx context.Context, r computer.Review) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	accept := ctx.Err() == nil
	if d.denyEdit && (r.Op == "type" || r.Op == "replace") {
		accept, d.denyEdit = false, false
	}
	d.approval = ""
	if accept {
		d.approval = r.Op
	}
	d.events = append(d.events, hostEvent{Kind: "review", Window: d.active, Op: r.Op, Text: r.Detail, Accepted: accept})
	return accept
}

func (d *isolatedDesktop) Invoke(ctx context.Context, w computer.Window, p protocol.ComputerStep) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	current := &d.windows[d.active]
	field := -1
	for i, it := range current.Items {
		if it.Focused {
			field = i
		}
	}
	accepted := p.Op != "" && p.Op == d.approval && w.ID == current.ID && w.App == current.App
	d.approval = ""
	d.events = append(d.events, hostEvent{Kind: "input", Window: d.active, Field: field, Op: p.Op, Text: p.Text, Key: p.Key, Accepted: accepted})
	if !accepted {
		return errors.New("unreviewed or stale input")
	}
	switch p.Op {
	case "key":
		switch p.Key {
		case "next_app":
			d.active = (d.active + 1) % len(d.windows)
		case "tab", "shift_tab":
			for i := range current.Items {
				current.Items[i].Focused = i == (field+1)%len(current.Items)
			}
		case "return":
			if field < 0 || !current.Items[field].KeyboardInput {
				return errors.New("unexpected form submission")
			}
			d.submitted = append(d.submitted, d.draft)
			d.draft = ""
			if !current.Items[field].BindKeyboard("$ ") {
				return errors.New("invalid command prompt")
			}
		default:
			return errors.New("unsupported key")
		}
	case "click":
		if p.Target <= 0 || p.Target > len(w.Items) {
			return errors.New("invalid control")
		}
		for i := range current.Items {
			current.Items[i].Focused = current.Items[i].Y == w.Items[p.Target-1].Y
		}
	case "type", "replace":
		if field < 0 {
			return errors.New("no focused field")
		}
		f := &current.Items[field]
		if f.KeyboardInput {
			if p.Op != "type" || strings.ContainsAny(p.Text, "\r\n") {
				return errors.New("invalid console text")
			}
			d.draft += p.Text
			if !f.BindKeyboard("$ " + d.draft) {
				return errors.New("invalid draft")
			}
		} else if f.ReadOnly {
			return errors.New("protected field")
		} else if p.Op == "type" {
			f.Value += p.Text
		} else {
			f.Value = strings.Replace(f.Value, p.Old, p.Text, 1)
		}
	default:
		return errors.New("unsupported input")
	}
	return nil
}

func (d *isolatedDesktop) action(ctx context.Context, a protocol.Action) (any, error) {
	switch a.Name {
	case protocol.ActionWarmWindow:
		return struct{}{}, nil
	case protocol.ActionComputerFrame, protocol.ActionWindowPreview:
		return protocol.ScreenSnapshot{Reason: "not_shared"}, nil
	case protocol.ActionComputer:
		var p protocol.ComputerStep
		if err := json.Unmarshal(a.Args, &p); err == nil && p.Ink == nil {
			result := d.session.Step(ctx, p)
			d.mu.Lock()
			d.events = append(d.events, hostEvent{Kind: "result", Op: p.Op, Key: p.Key, Window: d.active, Status: result.Status})
			d.mu.Unlock()
			return result, nil
		}
	}
	d.mu.Lock()
	d.events = append(d.events, hostEvent{Kind: "refused", Op: a.Name, Window: d.active})
	d.mu.Unlock()
	return nil, errors.New("isolated desktop access only")
}

func host(windows ...computer.Window) *isolatedDesktop {
	d := &isolatedDesktop{windows: windows}
	d.session.Driver = d
	d.session.Review = d.review
	return d
}

func console(keyboard bool) *isolatedDesktop {
	it := computer.Item{ID: 1, Role: "AXTextArea", Label: "AXTextArea", X: 40, Y: 70, W: 600, H: 370, Focused: true, ReadOnly: true, Truncated: true}
	if keyboard && !it.BindKeyboard("$ ") {
		panic("invalid synthetic keyboard field")
	}
	return host(computer.Window{App: "com.apple.Terminal", Name: "Terminal", ID: 35, W: 690, H: 500, Items: []computer.Item{it}})
}

func forms(source, value, other, keep, recipient string, deny bool) *isolatedDesktop {
	d := host(
		computer.Window{App: "example.inventory", Name: "Register", ID: 17, W: 600, H: 400, Items: []computer.Item{
			{ID: 1, Role: "AXTextField", Label: source, Value: value, ReadOnly: true, Focused: true, X: 20, Y: 60, W: 200, H: 28},
		}},
		computer.Window{App: "example.dispatch", Name: "Dispatch", ID: 28, W: 600, H: 400, Items: []computer.Item{
			{ID: 1, Role: "AXTextField", Label: other, Value: keep, Focused: true, X: 20, Y: 60, W: 200, H: 28},
			{ID: 2, Role: "AXTextField", Label: recipient, X: 20, Y: 120, W: 200, H: 28},
		}},
	)
	d.denyEdit = deny
	return d
}
