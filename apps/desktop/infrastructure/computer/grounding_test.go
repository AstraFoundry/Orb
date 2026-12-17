package computer

import (
	"bytes"
	"context"
	"image"
	"image/draw"
	"image/jpeg"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
)

func drawing(t *testing.T, width int, ink bool) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, width, 500))
	if ink {
		draw.Draw(img, image.Rect(253, 74, 262, 85), image.White, image.Point{}, draw.Src)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestIconUsesOneVisibleCropAndCurrentConsent(t *testing.T) {
	for _, m := range []string{"pictured", "none", "blank", "oversize", "corrupt", "hidden-destination", "revoked", "during-review", "reobserve", "changed", "pixels", "mark-pixels"} {
		t.Run(m, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := fixture()
				d.w.Items[1].VisualOnly = true
				d.w.Items[1].Label = "Toolbar · Icon at 37%, 16%"
				if m == "hidden-destination" {
					d.w.Items[0].VisualOnly = true
				}
				ctx := t.Context()
				var lease uint64 = 1
				reviews := 0
				s := Session{Driver: d, Sharing: func() uint64 { return lease }, Review: func(context.Context, Review) bool {
					reviews++
					if m == "during-review" {
						lease += 2
					}
					return true
				}}
				s.Start(true)
				defer s.Stop()
				r := s.Step(ctx, step{Op: "observe"})
				if r.Items[1].Icon == "" || s.window.Items[1].Icon != "" || d.w.Items[1].Icon != "" {
					t.Fatal("ephemeral key not isolated")
				}
				if m != "none" {
					data := drawing(t, 700, m != "blank")
					if m == "oversize" {
						data = drawing(t, 1281, true)
					}
					if m == "corrupt" {
						data = []byte("broken")
					}
					captures := 0
					view := s.Preview(ctx, r.Frame, func(context.Context, Window) ([]byte, error) {
						captures++
						if captures > 1 && (m == "pixels" || m == "mark-pixels") {
							return drawing(t, 700, false), nil
						}
						return data, nil
					})
					if m == "pictured" {
						cfg, err := jpeg.DecodeConfig(bytes.NewReader(view))
						if err != nil || cfg.Width != 700 || cfg.Height != 596 || s.picturedIcons != 2 || r.Items[1].Icon != "A" {
							t.Fatal("wrong icon appendix")
						}
					}
				}
				action := step{Op: "click", Target: 2, Frame: r.Frame}
				switch m {
				case "mark-pixels":
					action.Op = "highlight"
				case "hidden-destination":
					action.Op, action.To = "drag", 1
				case "revoked":
					lease += 2
				case "changed":
					d.w.Items[1].X++
				case "reobserve":
					action.Frame = s.Step(ctx, step{Op: "observe"}).Frame
				}
				s.Step(ctx, action)
				s.Step(ctx, action)
				want, approved := 0, 0
				if m == "pictured" {
					want, approved = 1, 1
				}
				if m == "during-review" || m == "pixels" {
					approved = 1
				}
				if d.actions != want || reviews != approved {
					t.Fatalf("actions=%d reviews=%d", d.actions, reviews)
				}
			})
		})
	}
}

func TestCrowdedProjectionKeepsActiveItemsAndNearbyRows(t *testing.T) {
	all := make([]Item, 120)
	for i := range all {
		all[i] = Item{ID: i + 1, Role: "AXStaticText", X: 400, Y: i * 20, W: 10, H: 10}
	}
	all[63].Selected = true
	all[83] = Item{ID: 84, Role: "AXTextField", Focused: true, Label: "Find", X: 20, Y: 16, W: 120, H: 20}
	all[84] = Item{ID: 85, Role: "label", Label: "Match", X: 45, Y: 55, W: 104, H: 15}
	all[85].Role, all[85].Label = "AXPopUpButton", "Format"
	all[92].VisualOnly, all[92].Label = true, "Toolbar"
	pristine := slices.Clone(all)
	view := visibleItems(all)
	if len(view) != 64 || !view[63].Selected || !slices.Equal(all, pristine) || !slices.Equal(view, visibleItems(all)) {
		t.Fatal("unstable or destructive projection")
	}
	for i, it := range view {
		if it.ID != i+1 {
			t.Fatalf("ID mismatch at %d", i)
		}
	}
	for _, name := range []string{"Find", "Match", "Format", "Toolbar"} {
		if !slices.ContainsFunc(view, func(it Item) bool { return it.Label == name }) {
			t.Fatal(name)
		}
	}
	filtered := project(Window{Items: all}, "Toolbar")
	if len(filtered.Items) != 1 || filtered.Items[0].ID != 1 || !filtered.Items[0].VisualOnly {
		t.Fatal("filtered search lost control")
	}
}

func TestScrollUsesEnclosingPaneAndWindow(t *testing.T) {
	w := fixture().w
	w.Items = append(w.Items,
		Item{Role: "scroll pane", X: 100, Y: 50, W: 350, H: 300},
		Item{Role: "AXScrollArea", X: 220, Y: 92, W: 130, H: 100},
		Item{Role: "AXScrollArea", X: 12, Y: 110, W: 22, H: 14},
		Item{Role: "AXTextArea", X: 240, Y: 100, W: 90, H: 40},
	)
	if ScrollDelta(w, 2, "scroll_down") != 75 || ScrollDelta(w, 1, "scroll_up") != -375 || ScrollDelta(w, 0, "scroll_down") != 0 || ScrollDelta(w, 2, "click") != 0 {
		t.Fatal("bad scroll scope")
	}
	if !strings.Contains(strings.Join(arguments(w, step{Op: "scroll_up", Target: 2}, "dir"), " "), "--dy -75 ") {
		t.Fatal("incorrect AUV pixel delta")
	}
	w.Items[5].Truncated = true
	if ScrollDelta(w, 2, "scroll_down") != 30 {
		t.Fatal("long text ignored")
	}
	w.H = 1050
	if ScrollDelta(w, 1, "scroll_down") != 480 {
		t.Fatal("uncapped scroll")
	}
}

func TestSpinRequiresAnExactWholeDecimal(t *testing.T) {
	for _, p := range [][2]string{{"0", "0.00"}, {"-0.0", "0"}, {"-2", "-2.000"}} {
		if !sameDecimal(p[0], p[1]) {
			t.Fatalf("format variation %q", p)
		}
	}
	for _, bad := range []string{"2e0", "2%", "2/1", " 2", "1.", "", strings.Repeat("2", 13)} {
		if sameDecimal(bad, bad) {
			t.Fatalf("accepted invalid %q", bad)
		}
	}
	d := fixture()
	field := &d.w.Items[0]
	field.Role, field.Label, field.Value, field.Focused = "AXSpinButton", "Amount", "100.0", true
	p := step{Op: "replace", Target: 1, Old: "100", Text: "2.0"}
	if r, ok := proposal(d.w, p); !ok || r.Detail != "2.0" {
		t.Fatal("not a whole replacement")
	}
	for _, change := range []func(*Item, *step){
		func(_ *Item, q *step) { q.Old = "1" },
		func(_ *Item, q *step) { q.Text = "2%" },
		func(_ *Item, q *step) { q.Op, q.Old = "type", "" },
		func(i *Item, _ *step) { i.InsertOnly = true },
		func(i *Item, _ *step) { i.Focused = false },
		func(i *Item, _ *step) { i.ReadOnly = true },
	} {
		it, q := *field, p
		change(&it, &q)
		if _, ok := proposal(Window{Items: []Item{it}}, q); ok {
			t.Fatalf("unsafe edit %+v %+v", it, q)
		}
	}
	after, _ := d.Read(t.Context())
	after.Items[0].Value = "2"
	if !verifiedEdit(d.w, after, 1, p.Text) {
		t.Fatal("same decimal rejected")
	}
	after.Items[0].Value = "20"
	if verifiedEdit(d.w, after, 1, p.Text) {
		t.Fatal("inferred a decimal scale")
	}
	after.Items[0].Value, after.Items[0].Label = "2", "Different"
	if verifiedEdit(d.w, after, 1, p.Text) {
		t.Fatal("different field accepted")
	}
	after.Items[0].Role, after.Items[0].Label = "AXTextField", field.Label
	field.Role = "AXTextField"
	if verifiedEdit(d.w, after, 1, p.Text) {
		t.Fatal("ordinary text changed")
	}
	field.Role = "AXSpinButton"
	var detail string
	s := Session{Driver: d, Review: func(_ context.Context, r Review) bool { detail = r.Detail; return false }}
	s.Start(false)
	defer s.Stop()
	p.Frame = s.Step(t.Context(), step{Op: "observe"}).Frame
	s.Step(t.Context(), p)
	if detail != "Amount · 100.0 → 2.0" || d.actions != 0 {
		t.Fatalf("unexpected review %q", detail)
	}
}

func TestDropdownRequiresVisibleCropAndLeavesSwitchUntouched(t *testing.T) {
	for _, mode := range []string{"pictured", "none", "blank", "revoked", "ambiguous", "moved", "type"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := fixture()
				d.w.Items[0] = Item{ID: 1, Role: "check box", Label: "Show details", Value: "on", X: 100, Y: 110, W: 130, H: 34}
				const label = "Dropdown at 47.1%, 17.4%"
				d.w.Items[1] = Item{ID: 2, Role: "AXPopUpButton", Label: label, X: 260, Y: 110, W: 180, H: 34, VisualOnly: true, Focused: true}
				hint, detail := "Show details", label+" · Show details"
				if mode == "ambiguous" {
					d.w.Items = append(d.w.Items, Item{ID: 3, Role: "label", Label: "Other", X: 220, Y: 110, W: 20, H: 20})
					hint, detail = "", label
				}
				var lease uint64 = 1
				var reviews int
				s := Session{Driver: d, Sharing: func() uint64 { return lease }, Review: func(_ context.Context, r Review) bool {
					reviews++
					if r.Detail != detail {
						t.Fatal(r)
					}
					if mode == "revoked" {
						lease += 2
					}
					if mode == "moved" {
						d.w.Items[0].Y += 100
					}
					return true
				}}
				s.Start(true)
				defer s.Stop()
				view := s.Step(t.Context(), step{Op: "observe"})
				got := view.Items[1]
				if got.Label != label || got.LeftLabel != hint || got.Empty || got.Icon != "A" || d.w.Items[1].LeftLabel != "" {
					t.Fatal(view)
				}
				if mode != "none" {
					s.Preview(t.Context(), view.Frame, func(context.Context, Window) ([]byte, error) { return drawing(t, 700, mode != "blank"), nil })
				}
				click := step{Op: "click", Target: 2, Frame: view.Frame}
				if mode == "type" {
					click.Op, click.Text = "type", "Other"
				}
				result := s.Step(t.Context(), click)
				want, approvals := 0, 0
				switch mode {
				case "pictured", "ambiguous":
					want, approvals = 1, 1
				case "revoked", "moved":
					approvals = 1
				}
				if d.actions != want || reviews != approvals || d.w.Items[0].Value != "on" {
					t.Fatalf("actions=%d approvals=%d result=%+v", d.actions, reviews, result)
				}
			})
		})
	}
}

func TestWideDropdownAppendixStaysBounded(t *testing.T) {
	w := fixture().w
	w.Items = make([]Item, 17)
	for i := range w.Items {
		w.Items[i] = Item{ID: i + 1, Role: "AXPopUpButton", VisualOnly: true, X: 260, Y: 110, W: 180, H: 34}
	}
	w.Items = iconKeys(w.Items)
	preview, mask := iconPreview(drawing(t, 700, true), w)
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(preview))
	if err != nil || cfg.Width != 1280 || cfg.Height != 596 || mask != 0xffff || w.Items[16].Icon != "" {
		t.Fatal(cfg, err, mask)
	}
}
