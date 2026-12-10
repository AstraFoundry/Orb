package orb

import "github.com/egoist/mygo/ui/shader"

// sphere paints one ball, lit by a softbox at the viewer's upper left, as
// Orb's app icon is: a wrapped diffuse that deepens to its core, a warm
// band along the terminator where light scatters under the glaze, a cream
// rim from the room, and the softbox reflected as a crisp rounded window.
//
// Finish and Finish2 make the material (ADR 028) from numbers, not
// branches, so a new material is a new row in materials: gloss, roughness,
// scatter and rim; then metal (the room reflected, tinted by the body),
// pearl (a thin-film shimmer toward the rim), glass (a clear shell round a
// glowing core) and matte (a fine grain).
//
// Awake turns the paper ball to its color. While it wakes, Ripple carries
// the color across the surface from WakeAt, the point the user touched.
// Tilt turns the ball and its light toward the pointer; Press settles it;
// Lift raises it under the pointer. Sound moves its outline: each band
// raises a slow harmonic, so speech reads as the surface answering.
// Body.x squashes and stretches it from where it stands.
//
// The face is two eyes in the plane that touches the ball where Orb
// looks (FaceDir, with FaceRight and FaceDown spanning it, rolled; Face.w
// shows it), so they wrap round it as it turns. Face.z carries the
// squash's width, so no pixel computes what is the same for all. Each eye is a rounded box (EyeX0: center and half size), whose
// top lid tilts, lower lid rises into an arch, and which can become a
// heart (EyeX1: roundness, slope, arch, heart), bent when shut (EyeX2.x).
// The eyes are inlaid under the glaze: deep in the body's own color, or
// lit from within on glass.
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
var BlushColor vec4
var Finish vec4
var Finish2 vec4
var Body vec4
var Face vec4
var FaceDir vec3
var FaceRight vec3
var FaceDown vec3
var EyeL0 vec4
var EyeL1 vec4
var EyeL2 vec4
var EyeR0 vec4
var EyeR1 vec4
var EyeR2 vec4

func roundedBox(q vec2, b vec2, rad float) float {
	d := abs(q) - b + vec2(rad)
	return length(max(d, vec2(0))) + min(max(d.x, d.y), 0.0) - rad
}

func dot2(v vec2) float {
	return dot(v, v)
}

// heart is Inigo Quilez's exact heart: tip at the origin, top near y 1.
func heart(p vec2) float {
	p.x = abs(p.x)
	if p.y+p.x > 1.0 {
		return sqrt(dot2(p-vec2(0.25, 0.75))) - sqrt(2.0)/4.0
	}
	return sqrt(min(dot2(p-vec2(0.0, 1.0)), dot2(p-0.5*max(p.x+p.y, 0.0)))) * sign(p.x-p.y)
}

func eye(q vec2, e0 vec4, e1 vec4, e2 vec4, inner float) float {
	p := q - e0.xy
	w := e0.z
	h := e0.w
	nx := clamp(p.x/w, -1.0, 1.0)
	p.y += e2.x * (1.0 - nx*nx)
	d := roundedBox(p, vec2(w, h), e1.x*min(w, h))
	xi := p.x * inner
	d = max(d, -h+abs(e1.y)*w*0.9+e1.y*xi*0.9-p.y)
	// the lower lid's arch: a tall ellipse rising from below, wider than
	// the eye, its top at h while the lid is flat
	if e1.z > 0.0 {
		rx := w * 1.15
		ry := h * 2.0
		hc := vec2(0, h-1.75*e1.z*h+ry)
		lq := (p - hc) / vec2(rx, ry)
		d = max(d, (1.0-length(lq))*min(rx, ry))
	}
	if e1.w > 0.001 {
		sz := max(w, h) * 2.1
		hp := vec2(p.x, -p.y)/sz + vec2(0, 0.55)
		d = mix(d, heart(hp)*sz, e1.w)
	}
	return d
}

func grain(p vec2) float {
	return fract(sin(dot(p, vec2(12.9898, 78.233))) * 43758.5453)
}

func Fragment(dst vec4, pos vec2) vec4 {
	size := rectSize()
	c := size / 2
	base := min(size.x, size.y) * 0.5 / 1.22
	sy := 1.0 + Body.x
	sx := Face.z
	d := pos - c
	d = vec2(d.x/sx, (d.y+base*(sy-1.0))/sy)
	dist := length(d)
	ang := atan2(d.y, d.x)

	wave := 0.0
	for i := 0; i < 6; i++ {
		k := float(i) + 2.0
		wave += Bands[i] * sin(ang*k+Time*(0.5+0.23*float(i))+float(i)*1.9) / k
	}
	r := base * (1.0 + 0.03*Energy + 0.045*wave - 0.035*Press + 0.022*Lift + 0.05*Body.y)

	aa := 1.0 / pixelScale()
	cover := 1.0 - smoothstep(r-aa, r+aa, dist)
	if cover <= 0.0 {
		return vec4(0)
	}

	gloss := Finish.x
	rough := Finish.y
	metal := Finish2.x
	pearl := Finish2.y
	glass := Finish2.z
	matte := Finish2.w

	p := d / r
	z := sqrt(max(0.0, 1.0-dot(p, p)))
	n := normalize(vec3(p.x-Tilt.x*0.16*z, p.y-Tilt.y*0.16*z, z))
	l := normalize(vec3(-0.48+Tilt.x*0.22, -0.70+Tilt.y*0.22, 0.78))
	ndl := dot(n, l)
	diffuse := pow(clamp((ndl+0.22)/1.22, 0.0, 1.0), 1.35)
	term := exp(-pow((ndl-0.05)/0.22, 2.0))

	// Blend as light does, so the lit side keeps its color and only the
	// turned-away side deepens.
	lightness := pow(diffuse, 0.5)
	litCol := mix(LitCore.rgb, Lit.rgb, lightness)
	litCol = mix(litCol, LitMid.rgb, 0.42*term*Finish.z)
	paperCol := mix(PaperCore.rgb, Paper.rgb, lightness)
	paperCol = mix(paperCol, PaperMid.rgb, 0.25*term*Finish.z)

	dw := length(p - WakeAt)
	lit := Awake * smoothstep(dw-0.4, dw+0.02, Ripple*2.6)
	col := mix(paperCol, litCol, lit)
	face := mix(Paper.rgb, Lit.rgb, lit)
	core := mix(PaperCore.rgb, LitCore.rgb, lit)
	mid := mix(PaperMid.rgb, LitMid.rgb, lit)

	// metal: the room reflected, tinted by the body
	if metal > 0.0 {
		rv := vec3(0, 0, -1) + 2.0*n.z*n
		sky := smoothstep(0.35, -0.5, rv.y)
		hz := (rv.y + 0.08) * 5.0
		env := mix(mix(core, mid, 0.45), face*1.06, sky) + Cream.rgb*0.35*exp(-hz*hz)
		col = mix(col, env, metal*0.85)
	}

	// glass: a clear shell round a core that glows, brighter as Orb hears
	if glass > 0.0 {
		glow := face * (0.3 + 0.85*exp(-dot(p, p)*2.4)) * (0.75 + 0.35*Energy + 0.4*Body.y)
		fz := 1.0 - z
		shell := mix(mid*0.6, glow, 0.8) + Cream.rgb*fz*fz*fz*0.55
		col = mix(col, shell, glass)
	}

	// moons take light from the awake Orb beside them
	col += LitMid.rgb * BounceAmt * pow(clamp(dot(n.xy, Bounce), 0.0, 1.0), 1.4) * 0.55
	// the table's warm bounce under the ball
	col += mid * 0.1 * max(n.y, 0.0) * (1.0 - metal)

	rim := pow(1.0-z, 2.6) * clamp(p.x*0.85+p.y*0.25, 0.0, 1.0)
	col += Cream.rgb * rim * (0.22 + 0.3*lit) * Finish.w

	// pearl: a thin film that shifts hue toward the rim
	if pearl > 0.0 {
		film := 0.5 + 0.5*cos(6.2831*(vec3(0.0, 0.33, 0.67)+1.25*(1.0-z)+0.35*n.x-0.2*n.y))
		col = mix(col, col*(0.82+0.36*film), pearl*0.5*(0.25+0.75*(1.0-z)))
	}

	// the face
	g := vec3(p.x, p.y, z)
	facing := dot(g, FaceDir)
	uv := vec2(dot(g, FaceRight), dot(g, FaceDown))
	shown := Face.w * smoothstep(0.08, 0.32, facing)
	if shown > 0.001 && abs(uv.x) < 0.75 && abs(uv.y) < 0.5 {
		dl := eye(uv, EyeL0, EyeL1, EyeL2, 1.0)
		dr := eye(uv, EyeR0, EyeR1, EyeR2, -1.0)
		de := min(dl, dr)
		ew := 1.4 * aa / r / max(facing, 0.25)
		inside := (1.0 - smoothstep(-ew, ew, de)) * shown

		ink := core * 0.28
		light := mix(face, vec3(1.0), 0.72)
		eyeCol := mix(ink, light, glass)
		// deeper toward the eye's middle, as an inlay is
		eyeCol *= 0.82 + 0.18*smoothstep(-0.06, 0.0, de)
		// a glint of the softbox in each eye
		gl := 0.0
		if EyeL0.w > 0.05 {
			gl = max(gl, 1.0-smoothstep(0.0, 0.25*EyeL0.z, length(uv-EyeL0.xy-vec2(-0.32*EyeL0.z, -0.5*EyeL0.w))))
		}
		if EyeR0.w > 0.05 {
			gl = max(gl, 1.0-smoothstep(0.0, 0.25*EyeR0.z, length(uv-EyeR0.xy-vec2(-0.32*EyeR0.z, -0.5*EyeR0.w))))
		}
		eyeCol += vec3(1.0, 0.98, 0.94) * gl * 0.55 * (1.0 - glass*0.6)
		col = mix(col, eyeCol, inside)

		// excitement and love light the eyes from within
		halo := exp(-max(de, 0.0)*28.0) * Body.z * shown * (1.0 - inside)
		col += face * halo * 0.35

		// warmth under the eyes
		bl := exp(-dot2((vec2(abs(uv.x), uv.y)-vec2(0.37, 0.16))/vec2(0.11, 0.06)))
		col = mix(col, BlushColor.rgb, Body.w*bl*0.38*shown)
	}

	h := normalize(l + vec3(0, 0, 1))
	ndh := clamp(dot(n, h), 0.0, 1.0)
	ca := cos(-0.66)
	sa := sin(-0.66)
	o := vec2(p.x-h.x*0.92, p.y-h.y*0.92)
	q := vec2(o.x*ca-o.y*sa, o.x*sa+o.y*ca)
	box := roundedBox(q, vec2(0.22, 0.10)*(1.0+rough), 0.09+0.06*rough)
	edge := 1.2*aa/r + rough*0.1
	window := (1.0 - smoothstep(-edge, edge, box)) * (0.55 + 0.45*smoothstep(0.22, -0.22, q.x)) * sqrt(z)
	spec := (0.14*pow(ndh, 12.0) + 0.72*window*(1.0-0.55*rough)) * (0.42 + 0.58*lit) * gloss
	col += vec3(1.0, 0.985, 0.95) * spec
	// the clear coat catches the room toward the rim
	z2 := (1.0 - z) * (1.0 - z)
	col += Cream.rgb * z2 * z2 * 0.1 * gloss

	sweep := smoothstep(0.82, 1.0, sin(n.x*2.6-n.y*1.2+Time*1.8))
	col = mix(col, face+vec3(0.05), sweep*Think*0.3)

	col *= 0.84 + 0.16*z
	if matte > 0.0 {
		col *= 1.0 + (grain(floor(pos*pixelScale()))-0.5)*0.07*matte
	}
	return vec4(clamp(col, vec3(0), vec3(1)), 1) * cover
}
`)

var (
	uTime       = sphere.Uniform("Time")
	uAwake      = sphere.Uniform("Awake")
	uRipple     = sphere.Uniform("Ripple")
	uWakeAt     = sphere.Uniform("WakeAt")
	uEnergy     = sphere.Uniform("Energy")
	uThink      = sphere.Uniform("Think")
	uBands      = sphere.Uniform("Bands")
	uTilt       = sphere.Uniform("Tilt")
	uPress      = sphere.Uniform("Press")
	uLift       = sphere.Uniform("Lift")
	uBounce     = sphere.Uniform("Bounce")
	uBounceAmt  = sphere.Uniform("BounceAmt")
	uPaper      = sphere.Uniform("Paper")
	uPaperMid   = sphere.Uniform("PaperMid")
	uPaperCore  = sphere.Uniform("PaperCore")
	uLit        = sphere.Uniform("Lit")
	uLitMid     = sphere.Uniform("LitMid")
	uLitCore    = sphere.Uniform("LitCore")
	uCream      = sphere.Uniform("Cream")
	uBlushColor = sphere.Uniform("BlushColor")
	uFinish     = sphere.Uniform("Finish")
	uFinish2    = sphere.Uniform("Finish2")
	uBody       = sphere.Uniform("Body")
	uFace       = sphere.Uniform("Face")
	uFaceDir    = sphere.Uniform("FaceDir")
	uFaceRight  = sphere.Uniform("FaceRight")
	uFaceDown   = sphere.Uniform("FaceDown")
	uEyeL0      = sphere.Uniform("EyeL0")
	uEyeL1      = sphere.Uniform("EyeL1")
	uEyeL2      = sphere.Uniform("EyeL2")
	uEyeR0      = sphere.Uniform("EyeR0")
	uEyeR1      = sphere.Uniform("EyeR1")
	uEyeR2      = sphere.Uniform("EyeR2")
)
