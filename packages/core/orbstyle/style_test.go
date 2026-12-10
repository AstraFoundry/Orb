package orbstyle

import (
	"errors"
	"math"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func TestPatchChecksEveryValue(t *testing.T) {
	var s Style
	next, err := s.Apply(Patch{Material: ptr("Glass"), Color: ptr("7c5cff"), Eyes: ptr("round"), Mood: ptr("happy"), Liveliness: ptr(80)})
	if err != nil {
		t.Fatal(err)
	}
	if next.Material != Glass || next.Color != "#7C5CFF" || next.Eyes != Round || next.Mood != Happy || next.Liveliness != 80 {
		t.Fatalf("style = %+v", next)
	}
	for _, bad := range []Patch{{Material: ptr("lava")}, {Color: ptr("red")}, {Mood: ptr("furious")}, {Reactivity: ptr(140)}} {
		got, err := next.Apply(bad)
		if !errors.Is(err, ErrInvalid) || got != next {
			t.Fatalf("patch %+v: %v, style %+v", bad, err, got)
		}
	}
	back, _ := next.Apply(Patch{Color: ptr("default")})
	if back.Color != "" {
		t.Fatalf("default color = %q", back.Color)
	}
	r := Style{}.Resolved()
	if r.Material != Ceramic || r.Eyes != Capsule || r.Mood != Neutral || r.Liveliness != DefaultLiveliness {
		t.Fatalf("resolved = %+v", r)
	}
}

func TestRampKeepsHueAndDeepens(t *testing.T) {
	c, ok := Parse("#3B93F0")
	if !ok {
		t.Fatal("parse")
	}
	r := RampOf(c)
	if !(r.Lit.Luminance() > r.Mid.Luminance() && r.Mid.Luminance() > r.Core.Luminance()) {
		t.Fatalf("ramp does not deepen: %+v", r)
	}
	h0, _, _ := toHSL(r.Lit)
	h2, _, _ := toHSL(r.Core)
	if d := math.Abs(h0 - h2); d > 0.06 && d < 0.94 {
		t.Fatalf("core drifted in hue: %v → %v", h0, h2)
	}
}
