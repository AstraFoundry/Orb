package orb

import (
	"math"

	"orb.local/core/orbstyle"
)

// The face (ADR 028) is two eyes painted on the ball, in the plane that
// touches it where Orb looks: it turns with the gaze and wraps round the
// ball, so a glance or a spin reads as a head turning, not a sticker
// sliding. Its design follows the open recreations of xAI's Grok
// companion (jeremy-prt/bloub, iduu/grokbot-animation) and the robot-eye
// libraries (FluxGarage RoboEyes, esp32-eyes): one parametric eye whose
// presets are expressions, blended rather than swapped; a clock-free life
// layer (blinks and glances as pure functions of time); and one-shot
// gestures on top. It adds what those lack: eyes on a lit 3D surface,
// spring morphs that overshoot, and a vocabulary that is data, so an
// expression or a gesture is one table entry.

// Eye is one eye in face units, where the ball's radius is 1.
type Eye struct {
	X, Y  float64 // offset from the eye's rest place
	W, H  float64 // half width and half height
	Round float64 // corner roundness, 0 square to 1 a capsule
	// Slope tilts the top lid: positive lowers the inner corner (anger,
	// resolve), negative the outer (sorrow).
	Slope float64
	Lid   float64 // the top lid's closing, 0 open to 1 shut
	// Smile raises the lower lid into an arch, 0 to 1; a shut eye bends
	// up with it (^), or down below 0 (‿).
	Smile float64
	Heart float64 // the eye's morph into a heart, 0 to 1
}

// Face is a whole expression.
type Face struct {
	L, R Eye
	// GazeX and GazeY turn the face, -1 to 1: right and down are positive.
	GazeX, GazeY float64
	Roll         float64 // radians, clockwise
	Squash       float64 // the ball's stretch: positive is taller
	Blush        float64 // warmth under the eyes, 0 to 1
	Glow         float64 // the eyes' light, 0 to 1
	Bob          float64 // a quick up-and-down while held (laughter), 0 to 1
}

// The rest place and size of an eye.
const (
	eyeSpacing = 0.29
	eyeRestY   = -0.03
)

var restEye = Eye{W: 0.085, H: 0.19, Round: 1}

func both(e Eye) Face { return Face{L: e, R: e} }

// expressions are the faces of the orbstyle vocabulary. Every expression
// in orbstyle.Expressions has one; TestEveryExpressionHasAFace keeps it so.
var expressions = map[orbstyle.Expression]Face{
	orbstyle.Neutral:   both(restEye),
	orbstyle.Attentive: withGaze(both(Eye{W: 0.095, H: 0.215, Round: 1}), 0, -0.06),
	orbstyle.Happy:     both(Eye{W: 0.1, H: 0.17, Round: 1, Smile: 0.88}),
	orbstyle.Laughing: func() Face {
		f := both(Eye{W: 0.11, H: 0.14, Round: 1, Smile: 1, Y: -0.01})
		f.Bob, f.Squash, f.GazeY = 1, 0.03, -0.12
		return f
	}(),
	orbstyle.Excited: func() Face {
		f := both(Eye{W: 0.105, H: 0.235, Round: 1, Y: -0.02})
		f.Squash, f.Glow, f.Bob, f.GazeY = 0.05, 0.7, 0.35, -0.1
		return f
	}(),
	orbstyle.Surprised: func() Face {
		f := both(Eye{W: 0.13, H: 0.13, Round: 1, Y: -0.05})
		f.Squash = 0.07
		return f
	}(),
	orbstyle.Curious: func() Face {
		f := Face{L: Eye{W: 0.1, H: 0.225, Round: 1, Y: -0.02}, R: Eye{W: 0.085, H: 0.16, Round: 1, Lid: 0.22}}
		f.Roll, f.GazeX = 0.16, 0.22
		return f
	}(),
	orbstyle.Confused: func() Face {
		f := Face{L: Eye{W: 0.09, H: 0.2, Round: 1, Slope: -0.45, Y: -0.03}, R: Eye{W: 0.08, H: 0.15, Round: 0.8, Lid: 0.35, Slope: 0.25}}
		f.Roll, f.GazeY = -0.14, -0.18
		return f
	}(),
	orbstyle.Thinking: func() Face {
		f := Face{L: Eye{W: 0.085, H: 0.18, Round: 1, Lid: 0.15}, R: Eye{W: 0.085, H: 0.16, Round: 1, Lid: 0.3, Slope: 0.2}}
		f.GazeX, f.GazeY = 0.42, -0.42
		return f
	}(),
	orbstyle.Proud: func() Face {
		f := both(Eye{W: 0.095, H: 0.17, Round: 1, Lid: 0.42, Smile: 0.35})
		f.GazeY, f.Squash = -0.16, 0.04
		return f
	}(),
	orbstyle.Shy: func() Face {
		f := both(Eye{W: 0.08, H: 0.14, Round: 1, Smile: 0.4})
		f.GazeX, f.GazeY, f.Blush, f.Squash = -0.32, 0.42, 1, -0.03
		return f
	}(),
	orbstyle.Sad: func() Face {
		f := both(Eye{W: 0.085, H: 0.17, Round: 1, Slope: -0.55, Lid: 0.25, Y: 0.03})
		f.GazeY, f.Squash = 0.32, -0.06
		return f
	}(),
	orbstyle.Determined: both(Eye{W: 0.095, H: 0.17, Round: 0.85, Slope: 0.55, Lid: 0.18}),
	orbstyle.Unimpressed: func() Face {
		f := both(Eye{W: 0.1, H: 0.16, Round: 0.7, Lid: 0.55})
		f.GazeX = 0.3
		return f
	}(),
	orbstyle.Suspicious: func() Face {
		f := Face{L: Eye{W: 0.1, H: 0.15, Round: 0.8, Lid: 0.58, Slope: 0.35}, R: Eye{W: 0.1, H: 0.15, Round: 0.8, Lid: 0.5}}
		f.GazeX = -0.42
		return f
	}(),
	orbstyle.Sleepy: func() Face {
		f := both(Eye{W: 0.09, H: 0.16, Round: 1, Lid: 0.8})
		f.GazeY, f.Squash = 0.18, -0.04
		return f
	}(),
	orbstyle.Love: func() Face {
		f := both(Eye{W: 0.12, H: 0.12, Round: 1, Heart: 1, Y: -0.02})
		f.Blush, f.Glow, f.Bob = 0.7, 0.6, 0.15
		return f
	}(),
	orbstyle.Wink: func() Face {
		f := Face{L: Eye{W: 0.095, H: 0.2, Round: 1}, R: Eye{W: 0.1, H: 0.16, Round: 1, Lid: 1, Smile: 0.6}}
		f.Roll, f.Squash = -0.1, 0.03
		return f
	}(),
}

// asleep is the face while the microphone is closed: eyes shut in a
// content arc, so a closed microphone reads as a closed face.
var asleep = func() Face {
	f := both(Eye{W: 0.09, H: 0.16, Round: 1, Lid: 1, Smile: -0.4, Y: 0.01})
	f.GazeY, f.Squash = 0.12, -0.02
	return f
}()

func withGaze(f Face, x, y float64) Face {
	f.GazeX, f.GazeY = x, y
	return f
}

// faceOf is an expression's face; an unknown one is neutral.
func faceOf(e orbstyle.Expression) Face {
	if f, ok := expressions[e]; ok {
		return f
	}
	return expressions[orbstyle.Neutral]
}

// faceN is the number of values a face has; vec and fromVec agree on
// their order.
const faceN = 2*9 + 7

func (e Eye) put(v []float64) {
	v[0], v[1], v[2], v[3], v[4], v[5], v[6], v[7], v[8] = e.X, e.Y, e.W, e.H, e.Round, e.Slope, e.Lid, e.Smile, e.Heart
}

func eyeFrom(v []float64) Eye {
	return Eye{X: v[0], Y: v[1], W: v[2], H: v[3], Round: v[4], Slope: v[5], Lid: v[6], Smile: v[7], Heart: v[8]}
}

func (f Face) vec() (v [faceN]float64) {
	f.L.put(v[0:9])
	f.R.put(v[9:18])
	v[18], v[19], v[20], v[21], v[22], v[23], v[24] = f.GazeX, f.GazeY, f.Roll, f.Squash, f.Blush, f.Glow, f.Bob
	return
}

func fromVec(v [faceN]float64) Face {
	return Face{L: eyeFrom(v[0:9]), R: eyeFrom(v[9:18]), GazeX: v[18], GazeY: v[19], Roll: v[20], Squash: v[21], Blush: v[22], Glow: v[23], Bob: v[24]}
}

// Mix blends two faces, t from 0 (a) to 1 (b).
func Mix(a, b Face, t float64) Face {
	va, vb := a.vec(), b.vec()
	for i := range va {
		va[i] += (vb[i] - va[i]) * t
	}
	return fromVec(va)
}

// Motion is what the life layer and gestures add to a face for a frame.
type Motion struct {
	GazeX, GazeY float64
	Yaw          float64 // extra turn of the face round the ball, radians
	Roll         float64
	Squash       float64
	Jump         float64 // the ball's rise, in radii
	Lid          float64 // added to both lids (a blink)
	Pulse        float64 // the ball's swell and the eyes' glow, 0 to 1
}

func (m Motion) add(o Motion) Motion {
	return Motion{m.GazeX + o.GazeX, m.GazeY + o.GazeY, m.Yaw + o.Yaw, m.Roll + o.Roll, m.Squash + o.Squash, m.Jump + o.Jump, max(m.Lid, o.Lid), max(m.Pulse, o.Pulse)}
}

// gesture is a one-shot movement: how long it lasts, and its motion at u,
// 0 to 1 through it.
type gesture struct {
	seconds float64
	at      func(u float64) Motion
}

// gestures are the movements of the orbstyle vocabulary; every gesture in
// orbstyle.Gestures has one.
var gestures = map[orbstyle.Gesture]gesture{
	orbstyle.Nod: {0.75, func(u float64) Motion {
		return Motion{GazeY: 0.38 * math.Sin(2*math.Pi*2*u) * (1 - u), Squash: -0.03 * math.Sin(2*math.Pi*2*u) * (1 - u)}
	}},
	orbstyle.Shake: {0.85, func(u float64) Motion {
		return Motion{GazeX: 0.5 * math.Sin(2*math.Pi*3*u) * (1 - u)}
	}},
	orbstyle.Bounce: {0.8, bounce(0.24)},
	orbstyle.Hop:    {0.55, func(u float64) Motion { return bounce(0.12)(math.Mod(u*2, 1)) }},
	orbstyle.Tilt: {1.3, func(u float64) Motion {
		env := smooth(0, 0.22, u) * (1 - smooth(0.72, 1, u))
		return Motion{Roll: 0.38 * env, GazeX: 0.12 * env}
	}},
	orbstyle.Spin: {1.15, func(u float64) Motion {
		return Motion{Yaw: 2 * math.Pi * easeInOut(u), Jump: 0.08 * math.Sin(math.Pi*u), Squash: 0.04 * math.Sin(math.Pi*u)}
	}},
	orbstyle.Wiggle: {0.95, func(u float64) Motion {
		w := math.Sin(2*math.Pi*4*u) * (1 - u)
		return Motion{Roll: 0.24 * w, Squash: 0.03 * math.Abs(w)}
	}},
	orbstyle.Pulse: {0.65, func(u float64) Motion { return Motion{Pulse: math.Sin(math.Pi * u)} }},
	orbstyle.LookAround: {1.9, func(u float64) Motion {
		env := math.Sin(math.Pi * u)
		return Motion{GazeX: 0.62 * math.Sin(2*math.Pi*u) * env, GazeY: -0.22 * math.Sin(4*math.Pi*u) * env}
	}},
	orbstyle.Blink: {0.2, func(u float64) Motion { return Motion{Lid: blinkCurve(u * 0.2)} }},
}

// bounce is a jump with anticipation and landing: the ball squats, rises
// stretched, and squats again as it lands.
func bounce(height float64) func(u float64) Motion {
	return func(u float64) Motion {
		switch {
		case u < 0.16:
			s := math.Sin(math.Pi * u / 0.16)
			return Motion{Squash: -0.13 * s}
		case u < 0.82:
			v := (u - 0.16) / 0.66
			return Motion{Jump: height * 4 * v * (1 - v), Squash: 0.09 * (1 - v) * (1 - v), GazeY: -0.1 * math.Sin(math.Pi*v)}
		default:
			s := math.Sin(math.Pi * (u - 0.82) / 0.18)
			return Motion{Squash: -0.1 * s}
		}
	}
}

// blinkCurve is a blink's lid at d seconds into it: shut in 70 ms, open
// again over 110 ms, as eyes do.
func blinkCurve(d float64) float64 {
	switch {
	case d < 0 || d >= 0.18:
		return 0
	case d < 0.07:
		return easeOut(d / 0.07)
	default:
		return 1 - easeInOut((d-0.07)/0.11)
	}
}

// Life is the face's own motion at t seconds, a pure function of time:
// blinks, and glances that hold before the next. lively runs from 0 (only
// blinks, rarely) to 1. glance, when non-zero, is a direction Orb looks
// toward now and then, as at a goal waiting on the user.
func Life(t, lively float64, glance [2]float64) Motion {
	var m Motion
	period := blinkPeriod(lively)
	k := math.Floor(t / period)
	for j := k - 1; j <= k; j++ {
		for _, at := range blinksIn(j, period) {
			m.Lid = max(m.Lid, blinkCurve(t-at))
		}
	}
	if lively <= 0 {
		return m
	}
	sp := glancePeriod(lively)
	g := math.Floor(t / sp)
	start := g*sp + hash(int64(g), 3)*sp*0.55
	prev, next := glanceTarget(int64(g)-1, lively, glance), glanceTarget(int64(g), lively, glance)
	if t < start {
		m.GazeX, m.GazeY = prev[0], prev[1]
		return m
	}
	u := easeOut(min(1, (t-start)/0.14))
	m.GazeX = prev[0] + (next[0]-prev[0])*u
	m.GazeY = prev[1] + (next[1]-prev[1])*u
	// a small settle as the glance lands
	m.Squash = 0.012 * math.Sin(math.Pi*min(1, (t-start)/0.3)) * lively
	return m
}

// NextBeat is when the life layer next moves after t: the face draws
// nothing between beats.
func NextBeat(t, lively float64) float64 {
	period := blinkPeriod(lively)
	next := math.Inf(1)
	k := math.Floor(t / period)
	for j := k; j <= k+1; j++ {
		for _, at := range blinksIn(j, period) {
			if at > t {
				next = min(next, at)
			}
		}
	}
	if lively > 0 {
		sp := glancePeriod(lively)
		for g := math.Floor(t / sp); g <= math.Floor(t/sp)+1; g++ {
			if at := g*sp + hash(int64(g), 3)*sp*0.55; at > t {
				next = min(next, at)
			}
		}
	}
	return next
}

// Busy reports whether a beat is under way at t: a blink, or a glance
// still landing. The figure draws every frame while it is.
func Busy(t, lively float64) bool {
	period := blinkPeriod(lively)
	k := math.Floor(t / period)
	for j := k - 1; j <= k; j++ {
		for _, at := range blinksIn(j, period) {
			if d := t - at; d >= 0 && d < 0.18 {
				return true
			}
		}
	}
	if lively <= 0 {
		return false
	}
	sp := glancePeriod(lively)
	g := math.Floor(t / sp)
	d := t - (g*sp + hash(int64(g), 3)*sp*0.55)
	return d >= 0 && d < 0.3
}

func blinkPeriod(lively float64) float64  { return 5.2 - 2.2*lively }
func glancePeriod(lively float64) float64 { return 5.5 - 3*lively }

// blinksIn are the blinks of period j: one at a random moment, and now and
// then a second right after it.
func blinksIn(j, period float64) []float64 {
	at := j*period + 0.3 + hash(int64(j), 1)*(period-0.8)
	if hash(int64(j), 2) < 0.2 {
		return []float64{at, at + 0.27}
	}
	return []float64{at}
}

func glanceTarget(g int64, lively float64, glance [2]float64) [2]float64 {
	r := hash(g, 4)
	switch {
	case r < 0.35:
		return [2]float64{}
	case r < 0.6 && (glance[0] != 0 || glance[1] != 0):
		return [2]float64{glance[0] * 0.7, glance[1] * 0.7}
	}
	reach := 0.36 * lively
	return [2]float64{(hash(g, 5)*2 - 1) * reach, (hash(g, 6)*2 - 1) * reach * 0.6}
}

// hash is a stable random number in [0, 1) for a beat and a salt
// (splitmix64), so the life layer needs no state and no clock of its own.
func hash(k, salt int64) float64 {
	x := uint64(k)*0x9E3779B97F4A7C15 + uint64(salt)*0xBF58476D1CE4E5B9
	x ^= x >> 30
	x *= 0xBF58476D1CE4E5B9
	x ^= x >> 27
	x *= 0x94D049BB133111EB
	x ^= x >> 31
	return float64(x>>11) / float64(1<<53)
}

// faceSpring moves the drawn face toward its target as a spring that
// overshoots a little, so a new expression lands with weight.
type faceSpring struct {
	pos, vel [faceN]float64
	ready    bool
}

const (
	springStiffness = 210.0
	springDamping   = 2 * 0.68 * 14.49 // 0.68 of critical (2·√k)
)

// step advances the spring by dt seconds and reports whether it still moves.
func (s *faceSpring) step(target Face, dt float64, instant bool) bool {
	goal := target.vec()
	if !s.ready || instant {
		s.pos, s.vel, s.ready = goal, [faceN]float64{}, true
		return false
	}
	moving := false
	for dt > 0 {
		h := min(dt, 1.0/120)
		dt -= h
		for i := range s.pos {
			a := springStiffness*(goal[i]-s.pos[i]) - springDamping*s.vel[i]
			s.vel[i] += a * h
			s.pos[i] += s.vel[i] * h
		}
	}
	for i := range s.pos {
		if math.Abs(goal[i]-s.pos[i]) > 0.0015 || math.Abs(s.vel[i]) > 0.01 {
			moving = true
		} else {
			s.pos[i], s.vel[i] = goal[i], 0
		}
	}
	return moving
}

func smooth(a, b, x float64) float64 {
	t := min(1, max(0, (x-a)/(b-a)))
	return t * t * (3 - 2*t)
}

func easeOut(t float64) float64 { return 1 - (1-t)*(1-t)*(1-t) }

func easeInOut(t float64) float64 {
	if t < 0.5 {
		return 4 * t * t * t
	}
	return 1 - math.Pow(-2*t+2, 3)/2
}
