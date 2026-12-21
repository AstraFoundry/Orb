package computer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"orb.local/core/protocol"
)

const takeoverInterval = 20 * time.Millisecond

// AUV v0.0.44. Use local invoke exclusively. Each invocation gets a private
// ephemeral Run directory because AUV records arguments and results by default.
type AUV struct {
	Path        string
	Observe     func(context.Context) (Window, error)
	Takeover    func() bool
	SelectText  func(context.Context, Window, Item, string) error
	PressButton func(context.Context, Window, Item) error
	Annotate    func(context.Context, Window, protocol.ComputerStep) error
}

func Find() string {
	exe, _ := os.Executable()
	return findDriver(exe)
}

func findDriver(exe string) string {
	// As with orbd, a packaged Orb only runs its own bundled helper.
	if dir := filepath.Dir(exe); filepath.Base(dir) == "MacOS" && filepath.Base(filepath.Dir(dir)) == "Contents" {
		p := filepath.Join(filepath.Dir(dir), "Resources", "auv")
		if st, err := os.Lstat(p); err == nil && st.Mode().IsRegular() && st.Mode()&0111 != 0 {
			return p
		}
		return ""
	}
	for _, p := range []string{"/opt/homebrew/bin/auv", "/usr/local/bin/auv"} {
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Mode()&0111 != 0 {
			return p
		}
	}
	if p, err := exec.LookPath("auv"); err == nil && filepath.IsAbs(p) {
		return p
	}
	return ""
}

func (d AUV) Read(ctx context.Context) (Window, error) { return d.Observe(ctx) }

func arguments(w Window, p protocol.ComputerStep, dir string) []string {
	target := "window:" + strconv.FormatUint(uint64(w.ID), 10)
	flags := []string{"--json", "--store-root", dir}
	point := func(id int) (string, string) {
		it := w.Items[id-1]
		return strconv.Itoa(it.X + it.W/2 - w.X), strconv.Itoa(it.Y + it.H/2 - w.Y)
	}
	if p.Op == "highlight" {
		it := w.Items[p.Target-1]
		return append([]string{"--no-daemon", "invoke", "overlay.clickTarget", "--x", strconv.Itoa(it.X), "--y", strconv.Itoa(it.Y), "--width", strconv.Itoa(it.W), "--height", strconv.Itoa(it.H), "--hold-duration-ms", "1650", "--status=" + it.Label}, flags...)
	}
	flags = append(flags, "--no-overlay", "--target", target)
	var args []string
	switch p.Op {
	case "replace":
		if _, ok := TextSpan(w, p); ok {
			args = append([]string{"input.typeText"}, flags...)
			args = append(args, "--", p.Text)
			break
		}
		review, _ := proposal(w, p)
		actions, _ := json.Marshal([]any{map[string]any{"kind": "press", "keys": []string{"cmd", "a"}}, map[string]any{"kind": "type_text", "text": review.Detail}})
		args = append([]string{"input.performKeyboardInputs", "--actions", string(actions)}, flags...)
	case "type":
		args = append([]string{"input.typeText"}, flags...)
		args = append(args, "--", p.Text)
	case "key":
		args = append([]string{"input.pressKeys"}, flags...)
		args = append(args, keys[p.Key]...)
	case "click", "double_click", "right_click":
		x, y := point(p.Target)
		args = append([]string{"input.clickPoint", x, y, "--relative-to", "window"}, flags...)
		if p.Op == "double_click" {
			args = append(args, "--click-count", "2")
		} else if p.Op == "right_click" {
			args = append(args, "--button", "right")
		}
	case "drag":
		x, y := point(p.Target)
		tx, ty := point(p.To)
		args = append([]string{"input.dragMouse", x, y, tx, ty, "--relative-to", "window", "--duration-ms", "350"}, flags...)
	case "scroll_down", "scroll_up":
		x, y := point(p.Target)
		dy := strconv.Itoa(ScrollDistance(w, p))
		args = append([]string{"window.scroll", x, y, "--dy", dy}, flags...)
	}
	return append([]string{"--no-daemon", "invoke"}, args...)
}

func (d AUV) Invoke(parent context.Context, w Window, p protocol.ComputerStep) error {
	if _, ok := proposal(w, p); !ok || w.ID == 0 {
		return errors.New("invalid action")
	}
	if p.Reset {
		if d.Annotate == nil {
			return errors.New("annotation unavailable")
		}
		if err := d.Annotate(parent, w, protocol.ComputerStep{Op: "clear"}); err != nil {
			return err
		}
	}
	// Orca's foreground click path prefers AXPress on identified buttons.
	// A dispatched action can have uncertain effects, so never follow it
	// with a second coordinate click. Unlabelled icons still need AUV.
	if p.Op == "click" && p.Target > 0 && p.Target <= len(w.Items) {
		item := w.Items[p.Target-1]
		if item.NativeSelect && (!item.paneTarget() || item.Selected || w.App != "com.apple.systempreferences" || w.Dialog || w.NoPreview) {
			return errors.New("invalid settings pane")
		}
		link := protocol.BrowserApp(w.App) && !w.Dialog && !w.NoPreview && item.BrowsableLink()
		// The center of a covered search field may hit an unrelated control.
		// Never turn a failed native focus or link press into a coordinate click.
		bound := link || item.Searchable(w) || item.NativeSelect
		if bound && d.PressButton == nil {
			return errors.New("native selection unavailable")
		}
		if bound || d.PressButton != nil && item.Role == "AXButton" && !item.VisualOnly && item.Label != "" && item.Label != item.Role {
			if parent.Err() != nil || d.Takeover != nil && d.Takeover() {
				return errors.New("interrupted button press")
			}
			return d.PressButton(parent, w, item)
		}
	}
	// Use the same local mark layer for color, reset and dismissal. A
	// headless integration can still use AUV's unstyled click target.
	if Annotation(p.Op) && (d.Annotate != nil || p.Op != "highlight" || p.Color != "" || p.Background != "") {
		if d.Annotate == nil {
			return errors.New("annotation unavailable")
		}
		return d.Annotate(parent, w, p)
	}
	dir, err := os.MkdirTemp("", "orb-auv-")
	if err != nil {
		return fmt.Errorf("prepare temporary run: %w", err)
	}
	defer os.RemoveAll(dir)
	args := arguments(w, p, dir)
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	if d.Takeover != nil && p.Op != "highlight" {
		if d.Takeover() {
			return errors.New("manual input")
		}
		go func() {
			t := time.NewTicker(takeoverInterval)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					if d.Takeover() {
						cancel()
						return
					}
				}
			}
		}()
	}
	path := d.Path
	if path == "" {
		path = Find()
	}
	if path == "" {
		return errors.New("AUV unavailable")
	}
	if field, span := TextSpan(w, p); span {
		if d.SelectText == nil {
			return errors.New("text selection unavailable")
		}
		if err := d.SelectText(ctx, w, field, p.Old); err != nil {
			return fmt.Errorf("select text: %w", err)
		}
		if ctx.Err() != nil || d.Takeover != nil && d.Takeover() {
			return errors.New("interrupted selection")
		}
		if p.Op == "select_text" {
			return nil
		}
	}
	data, err := exec.CommandContext(ctx, path, args...).Output()
	if err != nil {
		return fmt.Errorf("invoke local AUV: %w", err)
	}
	var run struct {
		Status  string
		Command string `json:"command_id"`
		Result  json.RawMessage
	}
	if json.Unmarshal(data, &run) != nil || run.Status != "completed" || run.Command != args[2] || ctx.Err() != nil {
		return errors.New("unconfirmed AUV result")
	}
	if p.Op != "highlight" && !delivered(run.Command, run.Result) {
		return errors.New("missing input receipt")
	}
	return nil
}

// AUV reports single-keyboard actions directly, pointer actions nested
// under action and keyboard sequences as actions. A successful fallback
// counts as dispatch only. Session.Step checks the resulting field value.
type delivery struct {
	Selected string `json:"selected_path"`
	Attempts []struct {
		Path      string
		Succeeded bool
	}
}

func delivered(command string, raw json.RawMessage) bool {
	var r struct {
		delivery
		Action  delivery
		Actions []delivery
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return false
	}
	switch command {
	case "input.typeText", "input.pressKeys":
		return r.delivery.sent()
	case "input.performKeyboardInputs":
		return len(r.Actions) == 2 && r.Actions[0].sent() && r.Actions[1].sent()
	default:
		return r.Action.sent()
	}
}

func (d delivery) sent() bool {
	if d.Selected == "" || d.Selected == "noop" || d.Selected == "unsupported" || len(d.Attempts) == 0 {
		return false
	}
	last := d.Attempts[len(d.Attempts)-1]
	return last.Succeeded && last.Path == d.Selected
}
