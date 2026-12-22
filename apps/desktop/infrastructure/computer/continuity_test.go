package computer

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"orb.local/core/protocol"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestComposingRevokesReviewAndFrame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := fixture()
		s := Session{Driver: d}
		s.Start(true)
		defer s.Stop()
		started := make(chan struct{})
		s.Review = func(ctx context.Context, _ Review) bool { close(started); <-ctx.Done(); return true }
		frame := s.Step(t.Context(), step{Op: "observe"}).Frame
		ctx, cancel := s.WithControl(t.Context())
		defer cancel()
		done := make(chan Result, 1)
		go func() { done <- s.Step(t.Context(), step{Op: "click", Frame: frame, Target: 1}) }()
		<-started
		if !s.SetComposing(true) || s.SetComposing(true) {
			t.Fatal("draft transition")
		}
		<-ctx.Done()
		<-done
		reads := d.reads
		time.Sleep(time.Second)
		if !s.Active() || !s.InputChanged() || d.actions != 0 || d.reads != reads || s.Step(t.Context(), step{Op: "observe"}).Frame != "" {
			t.Fatal("draft allowed reads or action")
		}
		s.SetComposing(false)
		s.Step(t.Context(), step{Op: "click", Frame: frame, Target: 1})
		if d.actions != 0 || s.Step(t.Context(), step{Op: "observe"}).Frame == "" {
			t.Fatal("draft revived old action or blocked a fresh read")
		}
		s.SetComposing(true)
		s.Stop()
		if s.Composing() {
			t.Fatal("draft crossed sessions")
		}
	})
}

func TestSampleCursorAndSpeechPreparation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 4, 3)), nil); err != nil {
			t.Fatal(err)
		}
		d := fixture()
		s := Session{Driver: d, Sharing: func() uint64 { return 1 }, Front: func(context.Context, Window) bool { return true }, LiveCapture: func(context.Context, Window) ([]byte, error) { return buf.Bytes(), nil }}
		s.Start(true)
		defer s.Stop()
		s.WarmWindow()
		synctest.Wait()
		first := s.NextSample(t.Context(), protocol.FrameCursor{})
		if first.Sequence != 1 || first.Lease != 1 || s.frame != "" || first.CapturedMS != time.Now().UnixMilli() {
			t.Fatal("no immediate passive sample")
		}
		s.WarmWindow()
		synctest.Wait()
		before := time.Now()
		second := s.NextSample(t.Context(), first.FrameCursor)
		if second.Sequence != 2 || time.Since(before) != 500*time.Millisecond {
			t.Fatal("stale or repeated sample")
		}
		time.Sleep(1600 * time.Millisecond)
		latest := s.NextSample(t.Context(), second.FrameCursor)
		if latest.Sequence != 5 {
			t.Fatal("sample backlog", latest.Sequence)
		}
		done := make(chan protocol.ScreenSnapshot, 1)
		go func() { done <- s.NextSample(t.Context(), latest.FrameCursor) }()
		synctest.Wait()
		s.SetComposing(true)
		s.SetComposing(false)
		if len((<-done).Image) != 0 {
			t.Fatal("wait crossed draft boundary")
		}
	})
}

type interruptedEditor struct {
	*desktop
	fail   bool
	mutate func(*Window)
}

func (d interruptedEditor) Invoke(_ context.Context, _ Window, _ step) error {
	d.actions++
	d.mutate(&d.w)
	if d.fail {
		return errors.New("lost completion")
	}
	return nil
}

func TestEditProgressOnUncertainDelivery(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Window)
		bytes  int
	}{
		{"prefix", func(*Window) {}, len("Ω🌗")},
		{"complete", func(w *Window) { w.Items[0].Value += "x" }, len("Ω🌗x")},
		{"truncated", func(w *Window) { w.Items[0].Truncated = true }, 0},
		{"protected", func(w *Window) { w.NoPreview = true }, 0},
		{"other window", func(w *Window) { w.ID++ }, 0},
		{"other field", func(w *Window) { w.Items[0].Label = "other" }, 0},
		{"different", func(w *Window) { w.Items[0].Value = "xyz" }, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, fail := range []bool{true, false} {
				d := interruptedEditor{fixture(), fail, func(w *Window) { w.Items[0].Value = "Ω🌗"; tc.change(w) }}
				d.w.Items[0].Focused = true
				s := Session{Driver: d, Review: func(context.Context, Review) bool { return true }}
				s.Start(false)
				view := s.Step(t.Context(), step{Op: "observe"})
				out := s.Step(t.Context(), step{Op: "type", Frame: view.Frame, Text: "Ω🌗x"})
				s.Stop()
				if d.actions != 1 || fail && !strings.HasPrefix(out.Status, "delivery_unknown") {
					t.Fatal("retried or treated an error as success", out.Status)
				}
				if !fail && tc.name == "complete" && out.Status == "edit_verified" {
					continue
				}
				if out.ObservedBytes != tc.bytes || out.Frame != "" || len(out.Items) != 0 {
					t.Fatalf("unsafe progress: %s %d", out.Status, out.ObservedBytes)
				}
			}
		})
	}
}
func TestEditProgressSelectionBoundaries(t *testing.T) {
	w := fixture().w
	f := &w.Items[0]
	f.Role, f.Focused, f.RangeEditable, f.Value = "AXTextArea", true, true, "left\nold\nright"
	p := step{Op: "replace", Old: "old", Text: "new"}
	after := w
	after.Items = slices.Clone(w.Items)
	after.Items[0].Value = "left\nne\nright"
	if observedPrefix(w, after, p) != 2 {
		t.Fatal("missing bounded progress")
	}
	after.Items[0].Value = "left\nne"
	if observedPrefix(w, after, p) != 0 {
		t.Fatal("lost suffix counted as progress")
	}
}

func TestComposingStopsIndependentDrawingWithoutEnablingControl(t *testing.T) {
	var s Session
	ctx, cancel := s.WithControl(t.Context())
	defer cancel()
	if !s.SetComposing(true) || ctx.Err() == nil || s.Active() {
		t.Fatal("standalone paint survived")
	}
	next, release := s.WithControl(t.Context())
	defer release()
	if next.Err() == nil {
		t.Fatal("unsubmitted draft granted work")
	}
	if !s.SetComposing(false) || s.Active() || ctx.Err() == nil {
		t.Fatal("clearing draft resumed control")
	}
}
