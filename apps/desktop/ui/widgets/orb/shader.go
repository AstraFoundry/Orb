package orb

import "github.com/egoist/mygo/ui/shader"

// sphere paints one ceramic ball, lit by a softbox at the viewer's upper
// left, as Orb's app icon is: a wrapped diffuse that deepens to an amber
// core, a warm band along the terminator where light scatters under the
// glaze, a cream rim from the room, and the softbox itself reflected in the
// glaze as a crisp rounded window.
//
// Awake turns the paper ball yellow. While it wakes, Ripple carries the
// yellow across the surface from WakeAt, the point the user touched. Tilt
// turns the ball and its light toward the pointer; Press settles it; Lift
// raises it under the pointer. Sound moves its outline: each band raises a
// slow harmonic, so speech reads as the surface answering.
var sphere = shader.MustCompile(`package main

var Time float
var Awake float
var Ripple float
var WakeAt vec2
var Energy float
var Think float
var Bands [6]float
var Tilt vec2
var Press float
var Lift float
var Bounce vec2
var BounceAmt float
var Paper vec4
var PaperMid vec4
var PaperCore vec4
var Lit vec4
var LitMid vec4
var LitCore vec4
var Cream vec4

func roundedBox(q vec2, b vec2, rad float) float {
	d := abs(q) - b + vec2(rad)
	return length(max(d, vec2(0))) + min(max(d.x, d.y), 0.0) - rad
}

func Fragment(dst vec4, pos vec2) vec4 {
	size := rectSize()
	c := size / 2
	base := min(size.x, size.y) * 0.5 / 1.12
	d := pos - c
	dist := length(d)
	ang := atan2(d.y, d.x)

	wave := 0.0
	for i := 0; i < 6; i++ {
		k := float(i) + 2.0
		wave += Bands[i] * sin(ang*k + Time*(0.5+0.23*float(i)) + float(i)*1.9) / k
	}
	r := base * (1.0 + 0.03*Energy + 0.045*wave - 0.035*Press + 0.022*Lift)

	aa := 1.0 / pixelScale()
	cover := 1.0 - smoothstep(r-aa, r+aa, dist)
	if cover <= 0.0 {
		return vec4(0)
	}

	p := d / r
	z := sqrt(max(0.0, 1.0-dot(p, p)))
	n := normalize(vec3(p.x-Tilt.x*0.16*z, p.y-Tilt.y*0.16*z, z))
	l := normalize(vec3(-0.48+Tilt.x*0.22, -0.70+Tilt.y*0.22, 0.78))
	ndl := dot(n, l)
	diffuse := pow(clamp((ndl+0.22)/1.22, 0.0, 1.0), 1.35)
	term := exp(-pow((ndl-0.05)/0.22, 2.0))

	// Blend as light does (in linear terms), so the lit side stays yellow
	// and only the turned-away side deepens.
	lightness := pow(diffuse, 0.5)
	litCol := mix(LitCore.rgb, Lit.rgb, lightness)
	litCol = mix(litCol, LitMid.rgb, 0.42*term)
	paperCol := mix(PaperCore.rgb, Paper.rgb, lightness)
	paperCol = mix(paperCol, PaperMid.rgb, 0.25*term)

	dw := length(p - WakeAt)
	lit := Awake * smoothstep(dw-0.4, dw+0.02, Ripple*2.6)
	col := mix(paperCol, litCol, lit)
	face := mix(Paper.rgb, Lit.rgb, lit)

	// light the moons get from the awake Orb beside them
	col += LitMid.rgb * BounceAmt * pow(clamp(dot(n.xy, Bounce), 0.0, 1.0), 1.4) * 0.55

	rim := pow(1.0-z, 2.6) * clamp(p.x*0.85+p.y*0.25, 0.0, 1.0)
	col += Cream.rgb * rim * (0.22 + 0.3*lit)

	h := normalize(l + vec3(0, 0, 1))
	ndh := clamp(dot(n, h), 0.0, 1.0)
	ca := cos(-0.66)
	sa := sin(-0.66)
	o := vec2(p.x-h.x*0.92, p.y-h.y*0.92)
	q := vec2(o.x*ca-o.y*sa, o.x*sa+o.y*ca)
	box := roundedBox(q, vec2(0.22, 0.10), 0.09)
	edge := 1.2 * aa / r
	window := (1.0 - smoothstep(-edge, edge, box)) * (0.55 + 0.45*smoothstep(0.22, -0.22, q.x)) * sqrt(z)
	spec := (0.14*pow(ndh, 12.0) + 0.72*window) * (0.42 + 0.58*lit)
	col += vec3(1.0, 0.985, 0.95) * spec

	sweep := smoothstep(0.82, 1.0, sin(n.x*2.6-n.y*1.2+Time*1.8))
	col = mix(col, face+vec3(0.05), sweep*Think*0.3)

	col *= 0.84 + 0.16*z
	return vec4(clamp(col, vec3(0), vec3(1)), 1) * cover
}
`)

var (
	uTime      = sphere.Uniform("Time")
	uAwake     = sphere.Uniform("Awake")
	uRipple    = sphere.Uniform("Ripple")
	uWakeAt    = sphere.Uniform("WakeAt")
	uEnergy    = sphere.Uniform("Energy")
	uThink     = sphere.Uniform("Think")
	uBands     = sphere.Uniform("Bands")
	uTilt      = sphere.Uniform("Tilt")
	uPress     = sphere.Uniform("Press")
	uLift      = sphere.Uniform("Lift")
	uBounce    = sphere.Uniform("Bounce")
	uBounceAmt = sphere.Uniform("BounceAmt")
	uPaper     = sphere.Uniform("Paper")
	uPaperMid  = sphere.Uniform("PaperMid")
	uPaperCore = sphere.Uniform("PaperCore")
	uLit       = sphere.Uniform("Lit")
	uLitMid    = sphere.Uniform("LitMid")
	uLitCore   = sphere.Uniform("LitCore")
	uCream     = sphere.Uniform("Cream")
)
