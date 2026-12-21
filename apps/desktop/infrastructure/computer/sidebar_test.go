package computer

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"orb.local/core/protocol"
)

func settingsWindow() Window {
	return Window{ID: 91, App: "com.apple.systempreferences", Title: "Battery", Name: "Settings", W: 800, H: 700, Items: []Item{
		{ID: 1, Role: "AXRow", Label: "Wi‑Fi", Sidebar: true, NativeSelect: true, X: 5, Y: 50, W: 180, H: 24},
		{ID: 2, Role: "AXRow", Label: "Battery", Sidebar: true, Selected: true, X: 5, Y: 120, W: 180, H: 24},
		{ID: 3, Role: "AXStaticText", Label: "Charging", X: 245, Y: 60, W: 280, H: 24},
	}}
}

func TestSettingsSidebarSettlesOnPaneNotSelection(t *testing.T) {
	for _, fault := range []string{"", "old detail", "changed target", "new focus", "dialog", "another window", "takeover", "wrong row"} {
		t.Run(fault, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				current := settingsWindow()
				reviews, writes, reads := 0, 0, 0
				var generation uint64
				driver := AUV{Path: "/no/coordinate/click"}
				driver.Observe = func(ctx context.Context) (Window, error) {
					w := current
					w.Items = slices.Clone(current.Items)
					if writes > 0 {
						reads++
						w.Items[0].Selected = true
						w.Items[1].Selected = false
						if reads > 1 && fault != "old detail" {
							w.Title = "Wi‑Fi"
							w.Items[2] = Item{ID: 3, Role: "AXSwitch", Label: "Wi‑Fi", Value: "on"}
						}
						switch fault {
						case "another window":
							w.ID++
						case "takeover":
							generation++
						case "wrong row":
							w.Items[0].Selected = false
						}
					}
					return w, nil
				}
				driver.PressButton = func(_ context.Context, w Window, it Item) error {
					if it.Label != "Wi‑Fi" || it.Role != "AXRow" || !it.NativeSelect {
						t.Fatal(it)
					}
					writes++
					return nil
				}
				s := Session{Driver: driver, InputGeneration: func() uint64 { return generation }, Review: func(_ context.Context, r Review) bool {
					reviews++
					current.Items[2].Label = "Charged"
					switch fault {
					case "changed target":
						current.Items[0].Label = "VPN"
					case "new focus":
						current.Items[2].Focused = true
					case "dialog":
						current.Dialog = true
					}
					return r.Detail == "Wi‑Fi"
				}}
				s.Start(false)
				defer s.Stop()
				ob := s.Step(t.Context(), step{Op: "observe", Query: "wifi"})
				if ob.Status != "observed" || len(ob.Items) != 1 || ob.Items[0].Label != "Wi‑Fi" {
					t.Fatal(ob)
				}
				out := s.Step(t.Context(), step{Op: "click", Target: 1, Frame: ob.Frame})
				if reviews != 1 || writes > 1 {
					t.Fatal(reviews, writes)
				}
				switch fault {
				case "":
					if out.Status != protocol.PaneOpened || out.Diagnostic != "pane_open" || reads != 2 || len(out.Items) != 3 || out.Items[2].Value != "on" || writes != 1 {
						t.Fatal(out, reads, writes)
					}
				case "changed target", "new focus", "dialog":
					if out.Diagnostic == "" || writes != 0 || out.Frame != "" {
						t.Fatal(out, writes)
					}
				default:
					if out.Diagnostic != "pane_pending" || out.Frame != "" || writes != 1 {
						t.Fatal(out)
					}
				}
			})
		})
	}
}

func TestSettingsBackgroundReadsAreDeclinable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := fixture()
		var attempts atomic.Int32
		s := Session{
			Driver: d, Sharing: func() uint64 { return 1 },
			Front: func(_ context.Context, w Window) bool { return w.ID == d.w.ID },
			BackgroundRead: func(ctx context.Context) (Window, error) {
				attempts.Add(1)
				if d.w.App == "com.apple.systempreferences" {
					return Window{}, errors.New("passive read declined")
				}
				return d.Read(ctx)
			},
		}
		s.Start(true)
		defer s.Stop()
		synctest.Wait()
		time.Sleep(510 * time.Millisecond)
		synctest.Wait()
		if s.cached.ID != d.w.ID || d.reads != 1 {
			t.Fatal("ordinary live read missing")
		}
		// Change the app without changing the physical input generation
		// between the last sample and prime.
		d.w = settingsWindow()
		got := s.Step(t.Context(), step{Op: "prime"})
		if got.App != d.w.App || got.Frame == "" || d.reads != 2 {
			t.Fatal(got, d.reads)
		}
		s.LiveCapture = func(context.Context, Window) ([]byte, error) { t.Error("unexpected picture"); return nil, nil }
		s.mu.Lock()
		s.latest = livePicture{image: []byte{1}, started: time.Now()}
		s.mu.Unlock()
		if s.LiveFrame(t.Context()) != nil || d.reads != 2 {
			t.Fatal("read previous picture via foreground path")
		}
		time.Sleep(3 * time.Second)
		synctest.Wait()
		if attempts.Load() < 5 || d.reads != 2 || s.cached.ID != 0 || len(s.latest.image) > 0 {
			t.Fatal(attempts.Load(), d.reads, s.cached)
		}
		s.Review = func(context.Context, Review) bool {
			n := attempts.Load()
			time.Sleep(2 * time.Second)
			synctest.Wait()
			if attempts.Load() <= n || d.reads != 3 {
				t.Fatal("review bypassed passive read policy", attempts.Load(), d.reads)
			}
			return false
		}
		refused := s.Step(t.Context(), step{Op: "click", Target: 1, Frame: got.Frame})
		if !strings.HasPrefix(refused.Status, "declined_or_expired") || d.actions != 0 {
			t.Fatal(refused)
		}
	})
}

func TestOffscreenSettingsPaneUsesOnlyReviewedMenu(t *testing.T) {
	for _, fault := range []string{"", "changed menu", "wrong window", "dialog", "old title", "wrong selection", "declined", "press failed"} {
		t.Run(fault, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				initial := settingsWindow()
				menu := Item{ID: 1, Role: "AXMenuItem", Label: "Wi‑Fi", NativeSelect: true}
				initial.Items[0] = menu
				for _, bad := range []step{
					{Op: "double_click", Target: 1}, {Op: "right_click", Target: 1}, {Op: "scroll_down", Target: 1},
					{Op: "drag", Target: 2, To: 1}, {Op: "drag", Target: 1, To: 2}, {Op: "circle", Target: 1},
				} {
					if _, ok := proposal(initial, bad); ok {
						t.Fatal("accepted spatial target", bad)
					}
				}
				presses, reviews := 0, 0
				driver := AUV{Path: "/no/fallback"}
				driver.Observe = func(context.Context) (Window, error) {
					w := initial
					w.Items = slices.Clone(w.Items)
					if presses > 0 {
						w = settingsWindow()
						if fault != "old title" {
							w.Title = menu.Label
						}
						if fault != "wrong selection" {
							w.Items[0].Selected = true
							w.Items[1].Selected = false
						}
					}
					return w, nil
				}
				driver.PressButton = func(_ context.Context, w Window, it Item) error {
					if it != menu || reviews != 1 {
						t.Fatal(it, reviews)
					}
					presses++
					if fault == "press failed" {
						return errors.New("press failed")
					}
					return nil
				}
				s := Session{Driver: driver, Review: func(_ context.Context, r Review) bool {
					reviews++
					if r.Detail != menu.Label || r.Op != "click" {
						t.Fatal(r)
					}
					initial.Items[2].Label = "Refreshing"
					switch fault {
					case "changed menu":
						initial.Items[0].Label = "VPN"
					case "wrong window":
						initial.ID++
					case "dialog":
						initial.Dialog = true
					}
					return fault != "declined"
				}}
				s.Start(false)
				defer s.Stop()
				ob := s.Step(t.Context(), step{Op: "observe"})
				out := s.Step(t.Context(), step{Op: "click", Target: 1, Frame: ob.Frame})
				if reviews != 1 || (out.Status == protocol.PaneOpened) != (fault == "") {
					t.Fatal(out, reviews)
				}
				want := 1
				switch fault {
				case "changed menu", "wrong window", "dialog", "declined":
					want = 0
				}
				if presses != want {
					t.Fatal("native presses", presses, want)
				}
			})
		})
	}
}
