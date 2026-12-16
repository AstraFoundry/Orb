//go:build linux && orbqta && orbbench

package runtime

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"orb.local/core/inputgate"
	"orb.local/core/protocol"
	"orb.local/desktop/infrastructure/computer"
)

// Use the regular AT-SPI and XTest driver. The only test actions are
// two opposite arrow keys on a disposable desktop. Compare observed focus and
// counts independently of the delivery status.
type navigationProbe struct {
	*nativeTrial
	sent atomic.Int32
}

func (d *navigationProbe) Invoke(ctx context.Context, w computer.Window, p protocol.ComputerStep) error {
	if p.Op != "key" || (p.Key != "left" && p.Key != "right" && p.Key != "down" && p.Key != "up") {
		return fmt.Errorf("unexpected navigation")
	}
	d.sent.Add(1)
	start := time.Now()
	err := d.nativeTrial.Invoke(ctx, w, p)
	fmt.Println("DISPATCH_MS", time.Since(start).Milliseconds())
	return err
}

func TestNativeTakeover(t *testing.T) {
	if os.Getenv("ORB_BENCH_NAVIGATION") != "1" || os.Getenv("ORB_TEST_DISPLAY") == "" || os.Getenv("ORB_TEST_DISPLAY") != os.Getenv("DISPLAY") {
		t.Skip("requires an isolated navigation test display")
	}
	ctx := t.Context()
	l := &lane{web: helper(ctx, "desktop.py")}
	defer l.web.close()
	n := &navigationProbe{nativeTrial: &nativeTrial{exercise: &exercise{lane: l}}}
	var generation atomic.Uint64
	s := &n.desktop
	s.InputGeneration = generation.Load
	s.Driver = n
	s.Review = func(ctx context.Context, r computer.Review) bool {
		if ctx.Err() != nil || r.Op != "key" {
			return false
		}
		s.ApproveInput()
		return true
	}
	s.Start(false)
	defer s.Stop()
	move := func() time.Time {
		pointer := func() ([]byte, error) {
			return exec.CommandContext(ctx, "xdotool", "getmouselocation", "--shell").Output()
		}
		old, err := pointer()
		if err != nil || exec.CommandContext(ctx, "xdotool", "mousemove_relative", "--", "2", "0").Run() != nil {
			return time.Time{}
		}
		after, err := pointer()
		if err != nil || string(old) == string(after) {
			return time.Time{}
		}
		// Linux supplies a controlled event after verifying real motion.
		// This tests the host response, not macOS event detection.
		moved := time.Now()
		generation.Add(1)
		return moved
	}
	view := s.Step(ctx, protocol.ComputerStep{Op: "observe"})
	if view.Frame == "" {
		t.Fatal("observation failed", view.Status)
	}
	forward, back := "right", "left"
	if os.Getenv("ORB_BENCH_VERTICAL") == "1" {
		forward, back = "down", "up"
	}
	for _, trial := range []string{"handoff", forward, back} {
		p := protocol.ComputerStep{Op: "key", Key: trial, Frame: view.Frame}
		if trial == "handoff" {
			p.Key = forward
		}
		before := n.sent.Load()
		run := ctx
		var event chan time.Time
		if trial == "handoff" {
			event = make(chan time.Time, 1)
			if os.Getenv("ORB_BENCH_PACING") == "1" {
				s.Pace = func() time.Duration {
					time.AfterFunc(75*time.Millisecond, func() { event <- move() })
					return 550 * time.Millisecond
				}
			} else {
				run = inputgate.With(ctx, func(context.Context) (bool, error) {
					event <- move()
					return false, nil
				})
			}
		}
		start := time.Now()
		result := s.Step(run, p)
		finished := time.Now()
		s.Pace = nil
		elapsed := finished.Sub(start)
		sent := n.sent.Load() - before
		fmt.Println("STEP", trial, "elapsed_ms", elapsed.Milliseconds(), "sent", sent, "status", result.Status)
		if trial == "handoff" {
			if sent != 0 || !strings.HasPrefix(result.Status, "user_takeover_or_screen_changed") {
				t.Fatal("handoff failed")
			}
			select {
			case moved := <-event:
				if moved.IsZero() || finished.Before(moved) {
					t.Fatal("no verified move")
				}
				fmt.Println("STOP_US", finished.Sub(moved).Microseconds())
			case <-time.After(time.Second):
				t.Fatal("no motion event")
			}
			fresh := s.Step(ctx, protocol.ComputerStep{Op: "observe"})
			fmt.Println("STABLE_TREE", view.Surface == fresh.Surface && reflect.DeepEqual(view.Items, fresh.Items))
			if fresh.Frame == "" || fresh.Surface != view.Surface {
				t.Fatal("window lost")
			}
			view = fresh
			continue
		}
		if sent != 1 || !strings.HasPrefix(result.Status, "input_delivered") || result.Surface != view.Surface {
			t.Fatal("navigation was not delivered")
		}
		// An independent later observation checks for a premature read.
		time.Sleep(350 * time.Millisecond)
		fresh := s.Step(ctx, protocol.ComputerStep{Op: "observe"})
		stable := fresh.Surface == result.Surface && reflect.DeepEqual(fresh.Items, result.Items)
		fmt.Println("READBACK", trial, "changed", !reflect.DeepEqual(view.Items, result.Items), "stable", stable)
		if !stable || fresh.Frame == "" {
			t.Fatal("readback did not settle")
		}
		view = fresh
	}
}
