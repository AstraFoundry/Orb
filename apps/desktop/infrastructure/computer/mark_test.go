package computer

import "testing"

func TestMarkFitsOnlyAnExactSingleLine(t *testing.T) {
	w := Window{Items: []Item{{ID: 1, Role: "section", Label: "Open now", X: 10, Y: 30, W: 640, H: 20}}}
	runs := []Item{{Role: "static", Label: "now", X: 84, Y: 31, W: 30, H: 18}, {Role: "static", Label: "Open", X: 40, Y: 31, W: 36, H: 18}}
	got := markWindow(w, 1, runs).Items[0]
	if got.X != 40 || got.W != 74 || w.Items[0].W != 640 {
		t.Fatal(got)
	}
	for _, bad := range []Item{{Label: "later", X: 84, Y: 31}, {Label: "now", X: 84, Y: 64}, {Label: "now", X: 530, Y: 31}} {
		bad.Role = "static"
		bad.W, bad.H = 30, 18
		runs[0] = bad
		if markWindow(w, 1, runs).Items[0] != w.Items[0] {
			t.Fatal("tightened ambiguous mark")
		}
	}
}
