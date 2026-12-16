package computer

import "testing"

func TestLeftLabelIsOnlyAnObservationHint(t *testing.T) {
	a := Item{ID: 1, Role: "AXStaticText", Label: "City:", X: 14, Y: 9, W: 34, H: 12}
	b := Item{ID: 2, Role: "AXTextField", Label: "text", X: 50, Y: 6, W: 72, H: 18}
	items := []Item{a, b}
	hinted := fieldHints(items, "")
	if hinted[1].LeftLabel != a.Label || !hinted[1].Empty || hinted[1].Label != b.Label || items[1] != b {
		t.Fatal(hinted)
	}
	second := a
	second.ID = 3
	if adjacentLabel(append(items, second), b) != "" {
		t.Fatal("ambiguous association")
	}
	for _, change := range []func(*Item){
		func(i *Item) { i.Y = 24 },
		func(i *Item) { i.X = 18 },
		func(i *Item) { i.X = -20 },
		func(i *Item) { i.Role = "AXButton" },
		func(i *Item) { i.Truncated = true },
	} {
		c := a
		change(&c)
		if adjacentLabel([]Item{c, b}, b) != "" {
			t.Fatal(c)
		}
	}
}

func TestFieldHintsRequireCompleteReadback(t *testing.T) {
	fields := []Item{
		{Role: "AXTextField", Truncated: true},
		{Role: "AXTextField", ReadOnly: true},
		{Role: "AXTextField", Value: "x"},
		{Role: "AXTextArea", Value: "one", Focused: true, SelectedText: "one", SelectionStyle: "bold"},
	}
	out := fieldHints(fields, "normal")
	for i := range fields[:3] {
		if out[i] != fields[i] {
			t.Fatal(out[i])
		}
	}
	if out[3].StyleBefore != "normal" || fields[3].StyleBefore != "" || fieldHints(fields, "")[3].StyleBefore != "" {
		t.Fatal(out)
	}
}

func TestOnlyCompactAreaHasAdjacentLabelHint(t *testing.T) {
	items := []Item{{Role: "label", ID: 1, Label: "Caption", X: 2, Y: 9, W: 48, H: 16}, {Role: "AXTextArea", ID: 2, X: 54, Y: 2, W: 310, H: 32}}
	if fieldHints(items, "")[1].LeftLabel != "Caption" {
		t.Fatal("missing caption")
	}
	items[1].H = 140
	if fieldHints(items, "")[1].LeftLabel != "" {
		t.Fatal("paragraph received a field hint")
	}
}

func TestRowCaptionsNeedTwoButtonsAndOneUnobstructedLabel(t *testing.T) {
	items := []Item{
		{ID: 1, Role: "AXStaticText", Label: "From", X: 10, Y: 10, W: 32, H: 15},
		{ID: 2, Role: "AXButton", Label: "Blue", X: 190, Y: 5, W: 80, H: 28},
		{ID: 3, Role: "AXStaticText", Label: "To", X: 10, Y: 45, W: 32, H: 15},
		{ID: 4, Role: "AXButton", Label: "Blue", X: 190, Y: 40, W: 80, H: 28},
	}
	got := fieldHints(items, "")
	if got[1].LeftLabel != "From" || got[3].LeftLabel != "To" || got[1].Label != "Blue" || got[1].Empty || items[1].LeftLabel != "" {
		t.Fatal(got)
	}
	if buttonRowLabel(items[:2], items[1]) != "" {
		t.Fatal("isolated button")
	}
	for _, change := range []func([]Item){
		func(a []Item) { a[3].X++ }, func(a []Item) { a[0].Truncated = true }, func(a []Item) { a[0].X -= 52 },
		func(a []Item) { a[0].VisualOnly = true }, func(a []Item) { a[1].ReadOnly = true }, func(a []Item) { a[0].Role = "AXCheckBox" },
		func(a []Item) { a[2].Y = 14 }, func(a []Item) { a[2].Y = 17; a[2].Role = "AXComboBox"; a[2].X = 85 },
	} {
		copyItems := append([]Item(nil), items...)
		change(copyItems)
		if fieldHints(copyItems, "")[1].LeftLabel != "" {
			t.Fatal(copyItems)
		}
	}
}
