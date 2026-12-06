package orb

import "github.com/egoist/mygo/ui/shader"

// sphere paints one solid ball lit from the viewer's upper left, as
// Sunbeam's demonstration figures are: paper that turns toward shade, with a
// soft top light and a faint outline where the face turns away. Awake mixes
// the paper to Sunbeam yellow, the Orb's one lit part. Sound moves its edge:
// each band of the level raises a slow harmonic of the outline, so speech
// reads as the surface answering and silence settles it to a round ball.
var sphere = shader.MustCompile(`package main

var Time float
var Awake float
var Energy float
var Think float
var Bands [6]float
var Paper vec4
var PaperShade vec4
var Lit vec4
var LitShade vec4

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
	r := base * (1.0 + 0.03*Energy + 0.045*wave)

	aa := 1.0 / pixelScale()
	cover := 1.0 - smoothstep(r-aa, r+aa, dist)
	if cover <= 0.0 {
		return vec4(0)
	}

	p := d / r
	z := sqrt(max(0.0, 1.0-dot(p, p)))
	n := normalize(vec3(p.x, p.y, z))
	l := normalize(vec3(-0.5, -0.62, 0.6))
	diffuse := clamp(dot(n, l), 0.0, 1.0)

	face := mix(Paper.rgb, Lit.rgb, Awake)
	shade := mix(PaperShade.rgb, LitShade.rgb, Awake)
	col := mix(shade, face, 0.28+0.72*smoothstep(0.0, 0.85, diffuse))

	h := normalize(l + vec3(0, 0, 1))
	spec := pow(clamp(dot(n, h), 0.0, 1.0), 56.0)
	col = mix(col, vec3(1.0, 0.985, 0.94), spec*(0.34-0.18*Awake))

	sweep := smoothstep(0.82, 1.0, sin(n.x*2.6 - n.y*1.2 + Time*1.8))
	col = mix(col, face+vec3(0.06), sweep*Think*0.35)

	rim := smoothstep(0.78, 1.0, length(p))
	col = mix(col, shade, rim*0.18)

	return vec4(col, 1) * cover
}
`)

var (
	uTime       = sphere.Uniform("Time")
	uAwake      = sphere.Uniform("Awake")
	uEnergy     = sphere.Uniform("Energy")
	uThink      = sphere.Uniform("Think")
	uBands      = sphere.Uniform("Bands")
	uPaper      = sphere.Uniform("Paper")
	uPaperShade = sphere.Uniform("PaperShade")
	uLit        = sphere.Uniform("Lit")
	uLitShade   = sphere.Uniform("LitShade")
)
