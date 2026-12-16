package computer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"orb.local/core/inputgate"
	"orb.local/core/protocol"
)

type desktop struct {
	w              Window
	reads, actions int
	fail           bool
}

func (d *desktop) Read(context.Context) (Window, error) {
	d.reads++
	w := d.w
	w.Items = slices.Clone(d.w.Items)
	return w, nil
}

func (d *desktop) Invoke(ctx context.Context, w Window, p protocol.ComputerStep) error {
	d.actions++
	if d.fail {
		return errors.New("lost receipt")
	}
	if p.Op == "click" {
		d.w.Items[p.Target-1].Focused = true
	}
	if p.Op == "type" {
		d.w.Items[0].Value = p.Text
	}
	return ctx.Err()
}

func fixture() *desktop {
	return &desktop{w: Window{App: "Mail", ID: 72, X: 20, Y: 40, W: 700, H: 500, Items: []Item{
		{ID: 1, Role: "AXTextField", Label: "Subject", X: 40, Y: 80, W: 100, H: 30},
		{ID: 2, Role: "AXButton", Label: "Send", X: 260, Y: 110, W: 40, H: 20},
	}}}
}

type step = protocol.ComputerStep

func TestTeachThenEditAndDeclineSend(t *testing.T) {
	d := fixture()
	reviews := 0
	s := Session{Driver: d, Review: func(ctx context.Context, r Review) bool { reviews++; return r.Detail != "Send" }}
	ctx := t.Context()
	r := s.Step(ctx, step{Op: "observe"})
	if !strings.HasPrefix(r.Status, "off") || d.reads != 0 {
		t.Fatal("capture before start")
	}
	s.Start(false)
	defer s.Stop()
	r = s.Step(ctx, step{Op: "observe"})
	r = s.Step(ctx, step{Op: "highlight", Target: 1, Frame: r.Frame})
	if r.Status != "highlighted" || reviews != 0 {
		t.Fatal("teaching asked to write")
	}
	r = s.Step(ctx, step{Op: "click", Target: 1, Frame: r.Frame})
	if r.Frame == "" || !r.Items[0].Focused {
		t.Fatal("missing focus feedback")
	}
	r = s.Step(ctx, step{Op: "type", Text: "Meeting notes", Frame: r.Frame})
	if r.Items[0].Value != "Meeting notes" {
		t.Fatal("missing post-action view")
	}
	send := step{Op: "click", Target: 2, Frame: r.Frame}
	if !strings.HasPrefix(s.Step(ctx, send).Status, "declined") {
		t.Fatal("missing refusal")
	}
	s.Step(ctx, send)
	if d.actions != 3 || reviews != 3 {
		t.Fatal("replayed or delivered rejected input")
	}
}

func TestNeverDeliverAfterStaleObservationOrInterruption(t *testing.T) {
	for _, mode := range []string{"move", "switch", "timeout", "stop", "restart", "rename", "cancel", "expire"} {
		t.Run(mode, func(t *testing.T) {
			d := fixture()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			s := Session{Driver: d}
			s.Start(false)
			defer s.Stop()
			s.Review = func(_ context.Context, _ Review) bool {
				switch mode {
				case "move":
					d.w.X++
				case "switch":
					d.w.ID++
				case "timeout":
					return false
				case "stop":
					s.Stop()
				case "restart":
					s.Start(false)
				case "cancel":
					cancel()
				}
				return true
			}
			r := s.Step(ctx, step{Op: "observe"})
			if mode == "rename" {
				d.w.Items[1].Label = "Delete"
			}
			if mode == "expire" {
				s.last = time.Now().Add(-4 * time.Minute)
			}
			s.Step(ctx, step{Op: "click", Target: 2, Frame: r.Frame})
			if d.actions != 0 {
				t.Fatal("delivered after invalidation")
			}
		})
	}
}

func TestCancellationDismissesPendingReview(t *testing.T) {
	started := make(chan struct{})
	done := make(chan Result, 1)
	d := fixture()
	s := Session{Driver: d, Review: func(ctx context.Context, r Review) bool { close(started); <-ctx.Done(); return false }}
	s.Start(true)
	r := s.Step(t.Context(), step{Op: "observe"})
	go func() { done <- s.Step(t.Context(), step{Op: "click", Target: 1, Frame: r.Frame}) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("no review")
	}
	s.Stop()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("stuck review")
	}
	if d.actions != 0 {
		t.Fatal("unexpected delivery")
	}
}

func TestAUVArgumentsAndInputRestrictions(t *testing.T) {
	w := fixture().w
	for _, p := range []step{{Op: "shell"}, {Op: "click", Target: 3}, {Op: "drag", Target: 1, To: 1}, {Op: "key", Key: "cmd+q"}, {Op: "type", Text: "unfocused"}} {
		if _, ok := proposal(w, p); ok {
			t.Fatalf("accepted %+v", p)
		}
	}
	w.Items[0].Focused = true
	for _, text := range []string{"\n", "Hello\r", "\u202eexe", "a\x00b", strings.Repeat("a", 121)} {
		if _, ok := proposal(w, step{Op: "type", Text: text}); ok {
			t.Fatal("accepted unsafe text")
		}
	}
	args := arguments(w, step{Op: "click", Target: 1}, "run")
	if !slices.Equal(args[:7], []string{"--no-daemon", "invoke", "input.clickPoint", "70", "55", "--relative-to", "window"}) || !slices.Contains(args, "window:72") {
		t.Fatal(args)
	}
	args = arguments(w, step{Op: "type", Text: "--target"}, "run")
	if !slices.Equal(args[len(args)-2:], []string{"--", "--target"}) {
		t.Fatal(args)
	}
}

func TestAUVReceiptAndTemporaryRun(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	path := filepath.Join(dir, "auv")
	d := AUV{Path: path}
	for _, status := range []string{"completed", "failed", "invalid"} {
		if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf '%s' '{\"status\":\""+status+"\",\"command_id\":\"input.clickPoint\",\"result\":{\"action\":{\"selected_path\":\"ax_press\",\"attempts\":[{\"path\":\"ax_press\",\"succeeded\":true}]}}}'\n"), 0700); err != nil {
			t.Fatal(err)
		}
		err := d.Invoke(t.Context(), fixture().w, step{Op: "click", Target: 1})
		if (err == nil) != (status == "completed") {
			t.Fatalf("receipt %s: %v", status, err)
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
			t.Fatal("run artifacts left behind")
		}
	}
	d.Takeover = func() bool { return true }
	if d.Invoke(t.Context(), fixture().w, step{Op: "click", Target: 1}) == nil {
		t.Fatal("ignored manual input")
	}
}

func TestReplacePreservesSurroundingText(t *testing.T) {
	w := fixture().w
	w.Items[0].Focused = true
	w.Items[0].Value = "See you Saturday at the park!"
	p := step{Op: "replace", Old: "Saturday", Text: "Sunday"}
	r, ok := proposal(w, p)
	if !ok || r.Detail != "See you Sunday at the park!" {
		t.Fatalf("wrong review: %+v", r)
	}
	args := arguments(w, p, "run")
	if args[2] != "input.performKeyboardInputs" || !strings.Contains(args[4], r.Detail) || !strings.Contains(args[4], `"keys":["cmd","a"]`) {
		t.Fatal(args)
	}
	for _, text := range []string{"Saturday Saturday", "not there"} {
		w.Items[0].Value = text
		if _, ok := proposal(w, p); ok {
			t.Fatal("accepted ambiguous change")
		}
	}
	w.Items[0].Value = p.Old
	w.Items[0].Truncated = true
	if _, ok := proposal(w, p); ok {
		t.Fatal("accepted partial value")
	}
}

func TestReadbackAndLostDeliveryReceipt(t *testing.T) {
	d := fixture()
	d.w.Items[0].Focused = true
	d.w.Items[0].Value = "Monday"
	s := Session{Driver: d, Review: func(context.Context, Review) bool { return true }}
	s.Start(false)
	defer s.Stop()
	for _, want := range []string{"edit_not_verified", "delivery_unknown"} {
		r := s.Step(t.Context(), step{Op: "observe"})
		r = s.Step(t.Context(), step{Op: "replace", Old: "Monday", Text: "Friday", Frame: r.Frame})
		if !strings.HasPrefix(r.Status, want) || r.Frame != "" {
			t.Fatalf("unsafe result: %+v", r)
		}
		d.fail = true
	}
}

func TestDeliveryRequiresEveryKeyboardAction(t *testing.T) {
	const good = `{"selected_path":"ax_press","attempts":[{"path":"ax_press","succeeded":true}]}`
	const bad = `{"selected_path":"ax_press","attempts":[{"path":"ax_press","succeeded":false}]}`
	if delivered("input.typeText", []byte(strings.ReplaceAll(good, "ax_press", "noop"))) {
		t.Fatal("no-op receipt accepted")
	}
	if !delivered("input.typeText", []byte(good)) || delivered("input.typeText", []byte(bad)) {
		t.Fatal("single action receipt")
	}
	for _, tc := range []struct {
		actions string
		ok      bool
	}{{good, false}, {good + "," + bad, false}, {good + "," + good, true}} {
		if delivered("input.performKeyboardInputs", []byte(`{"actions":[`+tc.actions+`]}`)) != tc.ok {
			t.Fatal(tc)
		}
	}
}

func TestComputerLiveObservationAndIdleExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := fixture()
		s := Session{Driver: d}
		s.Start(true)
		defer s.Stop()
		synctest.Wait()
		time.Sleep(510 * time.Millisecond)
		synctest.Wait()
		s.lane.Lock()
		first := d.reads
		d.w.Items[0].Label = "New subject"
		s.lane.Unlock()
		if first != 1 {
			t.Fatalf("expected one local sample, got %d", first)
		}
		time.Sleep(500 * time.Millisecond)
		synctest.Wait()
		r := s.Step(t.Context(), step{Op: "observe"})
		s.lane.Lock()
		second := d.reads
		d.w.ID++
		s.lane.Unlock()
		if second != 2 || r.Status != "observed" || r.Items[0].Label != "New subject" {
			t.Fatalf("expected latest sample without an extra read, got %+v after %d reads", r, second)
		}
		r = s.Step(t.Context(), step{Op: "highlight", Target: 1, Frame: r.Frame})
		if !strings.HasPrefix(r.Status, "screen_changed") || d.actions != 0 {
			t.Fatal("highlight used a stale window")
		}
		time.Sleep(3*time.Minute + time.Second)
		synctest.Wait()
		if s.Active() || s.cached.ID != 0 || s.window.ID != 0 {
			t.Fatal("background sampling kept the session or screen alive")
		}
		reads := d.reads
		time.Sleep(time.Second)
		if d.reads != reads {
			t.Fatal("sampling continued after expiry")
		}
	})
}

func TestComputerCancelledRequestPreservesNextAction(t *testing.T) {
	d := fixture()
	s := Session{Driver: d, Review: func(context.Context, Review) bool { return true }}
	s.Start(false)
	defer s.Stop()
	ctx, cancel := context.WithCancel(t.Context())
	r := s.Step(t.Context(), step{Op: "observe"})
	cancel()
	if got := s.Step(ctx, step{Op: "observe"}); got.Status != "interrupted" || d.reads != 1 {
		t.Fatal("late observation read a window")
	}
	if got := s.Step(t.Context(), step{Op: "highlight", Frame: r.Frame, Target: 1}); got.Status != "highlighted" {
		t.Fatal("cancelled observation consumed the active turn's frame")
	}
}

func TestComputerSpeechIsNotARefusal(t *testing.T) {
	d := fixture()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := Session{Driver: d, Review: func(context.Context, Review) bool { cancel(); return false }}
	s.Start(false)
	defer s.Stop()
	r := s.Step(ctx, step{Op: "observe"})
	r = s.Step(ctx, step{Op: "click", Target: 1, Frame: r.Frame})
	if r.Status != "interrupted" || d.actions != 0 {
		t.Fatalf("speech interruption became %q with %d actions", r.Status, d.actions)
	}
}

func TestAnnotationHasNoInputAuthority(t *testing.T) {
	d := fixture()
	s := Session{Driver: d, Review: func(context.Context, Review) bool { t.Fatal("unexpected input"); return false }}
	s.Start(false)
	defer s.Stop()
	r := s.Step(t.Context(), step{Op: "observe"})
	for _, p := range []step{{Op: "note", Target: 1, Text: "Here", Color: "yellow", Background: "black"}, {Op: "circle", Target: 1}, {Op: "arrow", Target: 1}, {Op: "clear"}} {
		p.Frame = r.Frame
		r = s.Step(t.Context(), p)
		if r.Frame == "" {
			t.Fatal(p.Op, r.Status)
		}
	}
	for _, p := range []step{{Op: "note", Target: 2, Text: "x", Color: "unsupported"}, {Op: "clear", Target: 2}, {Op: "circle", Target: 1, Text: "send"}, {Op: "arrow", Target: 99}, {Op: "click", Target: 1, Background: "red"}} {
		if _, ok := proposal(d.w, p); ok {
			t.Fatal("accepted", p)
		}
	}
}

func TestCancelWhilePacing(t *testing.T) {
	d := fixture()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := Session{Driver: d, Review: func(context.Context, Review) bool { return true }, Pace: func() time.Duration { cancel(); return time.Second }}
	s.Start(false)
	defer s.Stop()
	r := s.Step(ctx, step{Op: "observe"})
	r = s.Step(ctx, step{Op: "double_click", Target: 1, Frame: r.Frame})
	if r.Status != "interrupted" || d.actions != 0 {
		t.Fatal(r.Status, d.actions)
	}
}

func TestFilteredViewRechecksWholeWindow(t *testing.T) {
	d := fixture()
	for id := 3; id <= 75; id++ {
		d.w.Items = append(d.w.Items, Item{ID: id, Label: "Other"})
	}
	d.w.Items[74].Label = "Long list target"
	s := Session{Driver: d, Review: func(_ context.Context, r Review) bool {
		if r.Detail != "Long list target" {
			t.Fatal(r)
		}
		d.w.Items[65].Label = "Changed outside selection"
		return true
	}}
	s.Start(false)
	defer s.Stop()
	r := s.Step(t.Context(), step{Op: "observe"})
	if len(r.Items) != 64 {
		t.Fatal(len(r.Items))
	}
	r = s.Step(t.Context(), step{Op: "observe", Query: "LIST TARGET"})
	if len(r.Items) != 1 || r.Items[0].ID != 1 || d.w.Items[74].ID != 75 {
		t.Fatal(r)
	}
	r = s.Step(t.Context(), step{Op: "click", Frame: r.Frame, Target: 1})
	if !strings.HasPrefix(r.Status, "user_takeover") || d.actions != 0 {
		t.Fatal(r.Status)
	}
}

func TestWindowCaptureReview(t *testing.T) {
	d := fixture()
	allow, saved := false, false
	s := Session{Driver: d, Review: func(_ context.Context, r Review) bool { return allow }, Capture: func(_ context.Context, w Window, video bool) (string, error) {
		if !video || w.ID != d.w.ID {
			t.Fatal(w.ID)
		}
		saved = true
		return "Downloads/clip.mov", nil
	}}
	s.Start(false)
	defer s.Stop()
	record := func() Result {
		r := s.Step(t.Context(), step{Op: "observe"})
		return s.Step(t.Context(), step{Op: "record", Frame: r.Frame})
	}
	if r := record(); saved || !strings.HasPrefix(r.Status, "declined") {
		t.Fatal(r.Status)
	}
	allow = true
	if r := record(); !saved || r.Frame != "" || !strings.HasPrefix(r.Status, "saved: Downloads/clip.mov") || d.actions != 0 {
		t.Fatal(r.Status)
	}
}

func TestChangeDuringHoldInvalidatesApprovedTarget(t *testing.T) {
	d := fixture()
	s := Session{Driver: d, Review: func(context.Context, Review) bool { return true }}
	s.Start(false)
	defer s.Stop()
	r := s.Step(t.Context(), step{Op: "observe"})
	ctx := inputgate.With(t.Context(), func(context.Context) (bool, error) {
		d.w.Items[1].Label = "Other"
		return true, nil
	})
	r = s.Step(ctx, step{Op: "click", Target: 2, Frame: r.Frame})
	if d.actions != 0 || !strings.HasPrefix(r.Status, "user_takeover") {
		t.Fatal("granted stale approval", r)
	}
}

func TestAutomaticViewCannotStartOrRenewSharing(t *testing.T) {
	d := fixture()
	s := Session{Driver: d}
	for _, live := range []bool{false, true} {
		s.Start(live)
		s.mu.Lock()
		before := s.last
		s.mu.Unlock()
		r := s.Step(t.Context(), step{Op: "prime"})
		s.mu.Lock()
		after := s.last
		s.mu.Unlock()
		s.Stop()
		if (r.Frame != "") != live || before != after || (!live && d.reads != 0) {
			t.Fatalf("unexpected view for live=%v: %+v", live, r)
		}
	}
}

func TestPointReferenceIsReboundLocally(t *testing.T) {
	d := fixture()
	s := Session{Driver: d}
	s.Start(false)
	defer s.Stop()
	view := s.Step(t.Context(), step{Op: "observe", Query: "Send"})
	marked := s.Step(t.Context(), step{Op: "circle", Target: 1, Frame: view.Frame})
	if marked.LastPoint != 1 {
		t.Fatal("missing mark", marked)
	}
	next := s.Step(t.Context(), step{Op: "observe"})
	if next.LastPoint != 2 || next.Frame == marked.Frame {
		t.Fatal("reused filtered ordinal or frame", next)
	}
	d.w.ID++
	changed := s.Step(t.Context(), step{Op: "observe"})
	if changed.LastPoint != 0 {
		t.Fatal("point escaped its window")
	}
}

func TestNoteContrast(t *testing.T) {
	for _, c := range [][3]string{{"yellow", "yellow", "black"}, {"", "yellow", "black"}, {"", "white", "black"}, {"", "blue", "white"}, {"white", "blue", "white"}, {"black", "green", "black"}, {"black", "black", "white"}} {
		if got := noteInk(c[0], c[1]); got != c[2] {
			t.Errorf("ink %q on %q = %q", c[0], c[1], got)
		}
	}
}

type slowRead struct{ *desktop }

func (d *slowRead) Read(ctx context.Context) (Window, error) {
	time.Sleep(time.Second)
	return d.desktop.Read(ctx)
}

func TestSlowReadLeavesGapBeforeNextSample(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &slowRead{fixture()}
		s := Session{Driver: d}
		s.Start(true)
		defer s.Stop()
		synctest.Wait()
		time.Sleep(1600 * time.Millisecond)
		synctest.Wait()
		if !s.lane.TryLock() {
			t.Fatal("queued another slow sample immediately")
		}
		defer s.lane.Unlock()
		if d.reads != 1 {
			t.Fatalf("reads=%d", d.reads)
		}
	})
}

func TestColoredHighlightUsesLocalOverlay(t *testing.T) {
	w := Window{ID: 1, Items: []Item{{ID: 1, Label: "Control"}}}
	var ops []step
	driver := AUV{Annotate: func(_ context.Context, _ Window, p step) error {
		ops = append(ops, p)
		return nil
	}}
	mark := step{Op: "highlight", Target: 1, Color: "red", Reset: true}
	if err := driver.Invoke(t.Context(), w, mark); err != nil || len(ops) != 2 || ops[0].Op != "clear" || ops[1] != mark {
		t.Fatalf("overlay %+v %v", ops, err)
	}
	driver.Annotate = nil
	mark.Reset = false
	if err := driver.Invoke(t.Context(), w, mark); err == nil {
		t.Fatal("lost requested color with no renderer")
	}
	if _, ok := proposal(w, step{Op: "click", Target: 1, Color: "red"}); ok {
		t.Fatal("input accepted styling")
	}
}

func TestVerifyOnlyReviewedField(t *testing.T) {
	original := fixture().w
	original.Items[0].Focused = true
	original.Items[0].ID = 2
	before := project(original, "subject")
	if before.Items[0].ID != 1 {
		t.Fatal("projection failed")
	}
	field := original.Items[0]
	field.Value = "Draft"
	for _, tc := range []struct {
		name   string
		change func(*Item)
		ok     bool
	}{
		{"unfiltered id", func(*Item) {}, true},
		{"other label", func(it *Item) { it.Label = "Recipient" }, false},
		{"other location", func(it *Item) { it.Y++ }, false},
		{"dirty document border", func(it *Item) { it.Y++; it.H-- }, true},
		{"size change", func(it *Item) { it.Y += 2; it.H -= 2 }, false},
		{"other role", func(it *Item) { it.Role = "AXTextArea" }, false},
		{"truncated", func(it *Item) { it.Truncated = true }, false},
		{"lost focus", func(it *Item) { it.Focused = false }, false},
		{"other value", func(it *Item) { it.Value = "draft" }, false},
	} {
		got := field
		tc.change(&got)
		for _, id := range []int{0, 1} {
			if verifiedEdit(before, Window{Items: []Item{got}}, id, "Draft") != tc.ok {
				t.Errorf("%s target %d", tc.name, id)
			}
		}
	}
	if verifiedEdit(before, Window{Items: []Item{field, field}}, 1, "Draft") {
		t.Fatal("ambiguous focus")
	}
}

type readbackDriver struct {
	*desktop
	slow  bool
	after func(int, *Window)
}

func (d *readbackDriver) Read(ctx context.Context) (Window, error) {
	if d.slow {
		time.Sleep(25 * time.Millisecond)
	}
	w, err := d.desktop.Read(ctx)
	if d.after != nil && d.actions > 0 {
		d.after(d.reads-3, &w)
	}
	return w, err
}

func TestReadbackWaitsForConsistentChange(t *testing.T) {
	for _, mode := range []string{"settled", "animation", "unchanged", "other window", "edit", "slow", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				d := &readbackDriver{desktop: fixture(), slow: mode == "slow"}
				s := Session{Driver: d, Review: func(context.Context, Review) bool { return true }}
				s.Start(false)
				defer s.Stop()
				p := step{Op: "click", Target: 1}
				want, reads := 180*time.Millisecond, 5
				status := "input_delivered:"
				switch mode {
				case "settled":
					want = 90 * time.Millisecond
				case "animation":
					reads = 6
					d.after = func(n int, w *Window) { w.Items[1].X += n }
				case "unchanged":
					d.w.Items[0].Focused = true
					status = "input_delivered but no visible change"
				case "other window":
					d.after = func(n int, w *Window) { w.ID++ }
					status = "input_delivered: new window"
				case "edit":
					p.Op, p.Text = "type", "Reviewed"
					d.w.Items[0].Focused = true
					reads, status = 4, "edit_verified"
				case "slow":
					want, reads = 255*time.Millisecond, 4
				case "cancel":
					d.after = func(n int, w *Window) { cancel() }
					want, reads, status = 45*time.Millisecond, 4, "interrupted"
				}
				p.Frame = s.Step(ctx, step{Op: "observe"}).Frame
				start := time.Now()
				r := s.Step(ctx, p)
				if !strings.HasPrefix(r.Status, status) || d.actions != 1 || d.reads != reads || time.Since(start) != want {
					t.Fatalf("status %q, %d reads, %d actions, %s", r.Status, d.reads, d.actions, time.Since(start))
				}
				if mode == "animation" && r.Items[1].X != 263 || mode == "cancel" && r.Frame != "" {
					t.Fatal("released an unstable or interrupted view")
				}
			})
		})
	}
}

func TestTextInputRequiresUniqueFocusInFullWindow(t *testing.T) {
	for _, mode := range []string{"read only", "ambiguous focus", "multiline", "insert only"} {
		t.Run(mode, func(t *testing.T) {
			d := fixture()
			d.w.Items[0].Focused = true
			p := step{Op: "type", Target: 1, Text: "next"}
			switch mode {
			case "read only":
				d.w.Items[0].ReadOnly = true
			case "ambiguous focus":
				d.w.Items[1].Focused = true
			case "multiline":
				p.Text = "next\nline"
			case "insert only":
				d.w.Items[0].InsertOnly = true
				d.w.Items[0].Value = "prior"
				p.Op, p.Old = "replace", "prior"
			}
			s := Session{Driver: d, Review: func(context.Context, Review) bool { t.Fatal("invalid edit reached approval"); return true }}
			s.Start(false)
			defer s.Stop()
			p.Frame = s.Step(t.Context(), step{Op: "observe", Query: "Subject"}).Frame
			if r := s.Step(t.Context(), p); !strings.HasPrefix(r.Status, "invalid_step:") || r.Frame != "" || d.actions != 0 {
				t.Fatal(r, d.actions)
			}
		})
	}
}

func TestVerifyWrappedParagraph(t *testing.T) {
	w := fixture().w
	field := &w.Items[0]
	field.InsertOnly, field.Focused, field.Role = true, true, "AXTextArea"
	if _, ok := proposal(w, step{Op: "type", Text: "New paragraph"}); !ok {
		t.Fatal("empty insertion was blocked")
	}
	for _, tc := range []struct {
		name   string
		change func(*Item)
		ok     bool
	}{
		{"two lines", func(*Item) {}, true},
		{"three lines", func(it *Item) { it.H += field.H }, true},
		{"fractional", func(it *Item) { it.H++ }, false},
		{"four lines", func(it *Item) { it.H *= 2 }, false},
		{"wider", func(it *Item) { it.W++ }, false},
		{"moved", func(it *Item) { it.Y++ }, false},
		{"other text", func(it *Item) { it.Value = "Different" }, false},
		{"whole document", func(it *Item) { it.InsertOnly = false }, false},
	} {
		after := *field
		after.H *= 2
		after.Value = "New paragraph"
		tc.change(&after)
		if verifiedEdit(w, Window{Items: []Item{after}}, 1, "New paragraph") != tc.ok {
			t.Error(tc.name)
		}
	}
}

func TestFilteredApprovalIncludesSelectionAndDetectsChange(t *testing.T) {
	for _, key := range []bool{false, true} {
		d := fixture()
		d.w.Items = []Item{
			{ID: 1, Role: "AXButton", Label: "Open"},
			{ID: 2, Role: "table cell", Label: "Video", X: 160, Y: 20, H: 24, Selected: true},
			{ID: 3, Role: "table cell", Label: "Demo.mp4", X: 10, Y: 20, H: 24, Selected: true},
			{ID: 4, Role: "table cell", Label: "Shader.mp4", X: 10, Y: 44, H: 24},
		}
		s := Session{Driver: d, Review: func(ctx context.Context, r Review) bool {
			want := "Open · Demo.mp4"
			if key {
				want = "return · Demo.mp4"
			}
			if r.Detail != want {
				t.Fatalf("got %q", r.Detail)
			}
			d.w.Items[2].Selected = false
			d.w.Items[3].Selected = true
			return true
		}}
		s.Start(false)
		r := s.Step(t.Context(), step{Op: "observe", Query: "Open"})
		if len(r.Items) != 1 {
			t.Fatal(r)
		}
		p := step{Op: "click", Frame: r.Frame, Target: 1}
		if key {
			p = step{Op: "key", Key: "return", Frame: r.Frame}
		}
		if got := s.Step(t.Context(), p); !strings.HasPrefix(got.Status, "user_takeover") || d.actions != 0 {
			t.Fatal(got)
		}
		s.Stop()
	}
	if got := selectionContext([]Item{{Role: "AXRow", Label: "Bad\nname", Selected: true}, {Role: "AXRow", Label: "One", Selected: true}, {Role: "AXRow", Label: "Two", Selected: true}}); got != "One …" {
		t.Fatal(got)
	}
}

func TestControlArrowReviewMatchesAUV(t *testing.T) {
	w := Window{ID: 91, App: "Reader"}
	for _, direction := range []string{"left", "right"} {
		p := protocol.ComputerStep{Op: "key", Key: "control_" + direction}
		r, ok := proposal(w, p)
		argv := arguments(w, p, "private")
		if !ok || r.Detail != "ctrl + "+direction || argv[2] != "input.pressKeys" || !slices.Equal(argv[len(argv)-4:], []string{"--target", "window:91", "ctrl", direction}) {
			t.Fatal(r, argv)
		}
		p.Target = 1
		if _, ok := proposal(w, p); ok {
			t.Fatal("target accepted for key")
		}
	}
	if _, ok := proposal(w, protocol.ComputerStep{Op: "key", Key: "ctrl+left"}); ok {
		t.Fatal("arbitrary key string accepted")
	}
}

func TestSlowSelectionWaitsForDetailOnlyWhileSharing(t *testing.T) {
	for _, mode := range []string{"new", "existing", "protected", "switched", "off", "revoked", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				lease := uint64(1)
				d := &readbackDriver{desktop: fixture(), slow: true}
				d.w.Items[1].Selected = mode == "existing"
				d.w.NoPreview = mode == "protected"
				d.after = func(n int, w *Window) {
					w.Items[1].Selected = true
					if mode == "switched" {
						w.Title = "Other document"
					}
					if mode == "revoked" {
						lease = 2
					}
					if n == 2 {
						w.Items[0].Label = "Updated detail"
						if mode == "cancel" {
							cancel()
						}
					}
				}
				s := Session{Driver: d, Review: func(context.Context, Review) bool { return true }, Sharing: func() uint64 { return lease }}
				s.Start(mode != "off")
				defer s.Stop()
				frame := s.Step(ctx, step{Op: "observe"}).Frame
				got := s.Step(ctx, step{Op: "click", Target: 2, Frame: frame})
				if d.actions != 1 {
					t.Fatalf("got %d actions", d.actions)
				}
				switch mode {
				case "new":
					if d.reads != 5 || len(got.Items) == 0 || got.Items[0].Label != "Updated detail" {
						t.Fatal(d.reads, got)
					}
				case "cancel":
					if d.reads != 5 || got.Status != "interrupted" || got.Frame != "" {
						t.Fatal(d.reads, got)
					}
				default:
					if d.reads != 4 {
						t.Fatal("unexpected extra read", d.reads)
					}
				}
			})
		})
	}
}
