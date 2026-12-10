package orbstyle

import (
	"math"
	"strconv"
)

// RGB is a color in 0–1 sRGB.
type RGB struct{ R, G, B float64 }

// Parse reads #RRGGBB.
func Parse(hex string) (RGB, bool) {
	if !hexColor.MatchString(hex) {
		return RGB{}, false
	}
	v, err := strconv.ParseUint(hex[1:], 16, 32)
	if err != nil {
		return RGB{}, false
	}
	return RGB{float64(v>>16&255) / 255, float64(v>>8&255) / 255, float64(v&255) / 255}, true
}

// Ramp is the three tones a lit ball needs from one color: the lit face,
// the terminator band where light scatters under the glaze, and the core
// turned away from the light.
type Ramp struct{ Lit, Mid, Core RGB }

// RampOf derives the ramp from a color as a painter would: the terminator
// is deeper and a little warmer, the core much deeper and more saturated.
// It keeps the hue, so any color reads as the same material.
func RampOf(c RGB) Ramp {
	h, s, l := toHSL(c)
	mid := fromHSL(math.Mod(h-0.018+1, 1), math.Min(1, s*1.08+0.04), l*0.74)
	core := fromHSL(math.Mod(h-0.035+1, 1), math.Min(1, s*1.12+0.06), l*0.42)
	return Ramp{Lit: c, Mid: mid, Core: core}
}

// Luminance is the relative luminance, for picking ink on a color.
func (c RGB) Luminance() float64 {
	lin := func(v float64) float64 {
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

func toHSL(c RGB) (h, s, l float64) {
	mx := math.Max(c.R, math.Max(c.G, c.B))
	mn := math.Min(c.R, math.Min(c.G, c.B))
	l = (mx + mn) / 2
	if mx == mn {
		return 0, 0, l
	}
	d := mx - mn
	if l > 0.5 {
		s = d / (2 - mx - mn)
	} else {
		s = d / (mx + mn)
	}
	switch mx {
	case c.R:
		h = (c.G - c.B) / d
		if c.G < c.B {
			h += 6
		}
	case c.G:
		h = (c.B-c.R)/d + 2
	default:
		h = (c.R-c.G)/d + 4
	}
	return h / 6, s, l
}

func fromHSL(h, s, l float64) RGB {
	if s == 0 {
		return RGB{l, l, l}
	}
	q := l * (1 + s)
	if l >= 0.5 {
		q = l + s - l*s
	}
	p := 2*l - q
	hue := func(t float64) float64 {
		t = math.Mod(t+1, 1)
		switch {
		case t < 1.0/6:
			return p + (q-p)*6*t
		case t < 0.5:
			return q
		case t < 2.0/3:
			return p + (q-p)*(2.0/3-t)*6
		}
		return p
	}
	return RGB{hue(h + 1.0/3), hue(h), hue(h - 1.0/3)}
}
