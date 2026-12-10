// Package orb draws Orb itself: a ball, ceramic unless its design profile
// says otherwise (ADR 028), that is paper while the microphone is closed
// and its color while Orb listens, whose surface answers the sound of both
// voices, with a face, and the moons that circle it, one for each session
// a mounted agent is working on.
//
// It answers the hand as a real object would: it turns toward the pointer
// and looks at it, rises a little under it, settles when pressed, and when
// it wakes the color spreads from the point that was touched and its eyes
// open. The face keeps its eyes shut while the microphone is closed; awake
// it follows the voice (attentive while it hears, glancing up while it
// thinks, lively while it speaks), Orb's resting mood, and the expressions
// and gestures Orb chooses. Its life moves in beats, a blink or a glance of
// a few hundred milliseconds, and nothing is drawn between them: the
// surface moves only with real sound (rising within 40 ms, settling over
// 240 ms), a moon circles only while its agent works, and the thinking
// sweep runs only while Orb prepares a reply.
package orb

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/orbstyle"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/theme"
)

// Moon is a goal circling the Orb.
type Moon struct {
	Key     string     // the goal's key
	Mark    icons.Mark // drawn on the moon when set
	Label   string     // accessible name: the goal
	Working bool       // a ring turns around it while true; the moon stays put
	Waiting bool       // a permission or question waits on the user
	Done    bool       // finished and not yet looked at
}

// Props configure one figure.
type Props struct {
	Size   float32
	Phase  domain.VoicePhase
	Levels func() application.Levels
	Moons  []Moon
	// Label names the Orb for assistive technology; its action toggles listening.
	Label    string
	OnToggle func()
	OnMoon   func(key string)
	// Hover, when set, receives the key of the moon under the pointer ("" for none).
	Hover *string
	// Compact draws no moons and no halo, for the voice bar and the pill.
	Compact bool
	// HideMoons shrinks the moons away, 0 showing them and 1 hiding them,
	// as the Orb flies from the stage to its dock.
	HideMoons float32
	// Style is the design profile; the zero value is Orb's own look.
	Style orbstyle.Style
	// Presence is the expression and gesture Orb chose for the moment.
	Presence domain.Presence
}

type figureState struct {
	energy  float32
	bands   [6]float32
	tilt    [2]float32
	lift    float32
	last    time.Time
	hovered string
	overOrb bool
	start   time.Time

	awake      bool
	wakeStart  time.Time
	wakeAt     [2]float32
	pendingAt  [2]float32
	hasPending bool

	face faceState
}

// tilt flattens the moons' orbit into an ellipse seen from slightly above.
const tilt = 0.26

// Figure builds the Orb at its size, with its moons around it.
func Figure(c *ui.Context, t theme.Tokens, props Props) ui.Element {
	size := props.Size
	w, h := size*1.9, size*1.32
	if props.Compact {
		w, h = size, size
	}
	box := ui.Box(c).Size(w, h)
	st := *ui.Local(box, "figure", func() *figureState {
		return &figureState{start: time.Now(), wakeAt: [2]float32{-0.5, -0.6}}
	})
	reduce := c.Preferences().ReduceMotion
	now := c.Now()

	awakeTarget := props.Phase != domain.VoiceOff && props.Phase != ""
	if awakeTarget && !st.awake {
		st.wakeStart = now
		st.wakeAt = [2]float32{-0.5, -0.6}
		if st.hasPending {
			st.wakeAt = st.pendingAt
		}
	}
	st.awake, st.hasPending = awakeTarget, false
	awake := box.AnimateTo("awake", b2f(awakeTarget), ui.Animation{Duration: 520 * time.Millisecond, Ease: theme.EaseInOut})
	if awakeTarget {
		awake = 1
	}
	think := box.AnimateTo("think", b2f(props.Phase == domain.VoiceThinking), ui.Animation{Duration: 420 * time.Millisecond, Ease: theme.EaseInOut})
	style := props.Style.Resolved()
	faceShown := box.AnimateTo("face", b2f(style.Eyes != orbstyle.NoFace), ui.Animation{Duration: 360 * time.Millisecond, Ease: theme.EaseInOut})
	react := float32(style.Reactivity) / orbstyle.DefaultReactivity

	geometry := func(r ui.Rect) (cx, cy, radius float32, moons []placedMoon) {
		cx, cy = r.X+r.W/2, r.Y+r.H/2
		radius = size / 2
		if props.Compact {
			return
		}
		cy = r.Y + r.H*0.46
		show := 1 - clamp01(props.HideMoons)
		if show <= 0 {
			return
		}
		orbitA := float64(size) * 0.82
		for i, m := range props.Moons {
			angle := moonAngle(i, len(props.Moons))
			depth := math.Sin(angle)
			mx := cx + float32(math.Cos(angle)*orbitA)
			my := cy + float32(math.Sin(angle)*orbitA*tilt) - size*0.04
			scale := float32(0.86 + 0.14*depth)
			moons = append(moons, placedMoon{Moon: m, x: mx, y: my, r: size * 0.1 * scale * show, depth: depth,
				dx: float32(math.Cos(angle)), dy: float32(math.Sin(angle) * tilt)})
		}
		return
	}

	// The pointer, in the box's own coordinates: which moon it is on, and
	// where it is relative to the ball.
	px, py, over := box.PointerPosition()
	cx, cy, radius, placed := geometry(ui.Rect{W: w, H: h})
	st.hovered, st.overOrb = "", false
	var tiltTarget [2]float32
	if over {
		for i := len(placed) - 1; i >= 0; i-- {
			m := placed[i]
			if dx, dy := px-m.x, py-m.y; dx*dx+dy*dy <= (m.r+6)*(m.r+6) {
				st.hovered = m.Key
				break
			}
		}
		nx, ny := (px-cx)/radius, (py-cy)/radius
		if st.hovered == "" && nx*nx+ny*ny <= 1 {
			st.overOrb = true
		}
		if l := float32(math.Hypot(float64(nx), float64(ny))); l > 0 {
			k := min(l, 1.6) / 1.6 / l
			tiltTarget = [2]float32{nx * k, ny * k}
		}
	}
	if props.Hover != nil {
		*props.Hover = st.hovered
	}
	press := box.AnimateTo("press", b2f(box.Pressed() && st.overOrb), ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0.45}})
	liftTarget := b2f(st.overOrb)

	box.Draw(func(p *ui.Painter, r ui.Rect) {
		now := p.Now()
		lv := application.Levels{}
		if props.Levels != nil {
			lv = props.Levels()
		}
		dt := st.follow(lv, props.Phase, now)
		ripple := float32(1)
		if !reduce && awakeTarget {
			ripple = float32(math.Min(1, now.Sub(st.wakeStart).Seconds()/0.75))
		}
		if reduce {
			st.tilt, st.lift = [2]float32{}, 0
		} else {
			k := 1 - float32(math.Exp(float64(-dt/0.12)))
			st.tilt[0] += (tiltTarget[0] - st.tilt[0]) * k
			st.tilt[1] += (tiltTarget[1] - st.tilt[1]) * k
			st.lift += (liftTarget - st.lift) * k
		}
		cx, cy, radius, moons := geometry(r)

		in := faceInput{
			t: now.Sub(st.start).Seconds(), phase: props.Phase, style: style, presence: props.Presence,
			now: now, energy: float64(st.energy), reduce: reduce,
		}
		if st.overOrb || (over && st.hovered == "") {
			in.pointer, in.hasPointer = [2]float64{float64(tiltTarget[0]), float64(tiltTarget[1])}, true
		}
		for _, m := range moons {
			if m.Waiting {
				in.glance = [2]float64{float64(m.dx), float64(m.dy) - 0.2}
				break
			}
		}
		face, motion, faceMoving := st.face.frame(in)
		jump := float32(motion.Jump) * radius

		if !props.Compact {
			halo(p, t, cx, cy+radius*1.06, radius, min(1, st.lift+float32(motion.Jump)*4))
		}
		for _, m := range moons {
			if m.depth < 0 {
				drawMoon(p, t, m, st.hovered == m.Key, awake, turn(now, reduce), style)
			}
		}
		span := radius * 1.22
		values := sphere.NewValues()
		values.Float(uTime, float32(in.t)).
			Float(uAwake, awake).
			Float(uRipple, ripple).
			Floats(uWakeAt, st.wakeAt[0], st.wakeAt[1]).
			Float(uEnergy, clamp01(st.energy*react)).
			Float(uThink, think).
			Floats(uBands, scaled(st.bands, react)...).
			Floats(uTilt, st.tilt[0], st.tilt[1]).
			Float(uPress, press).
			Float(uLift, st.lift).
			Float(uBounceAmt, 0)
		palette(values, t, style)
		setFinish(values, finishOf(style.Material))
		setFace(values, face, motion, faceShown, st.tilt)
		sphere.Draw(p, ui.Rect{X: cx - span, Y: cy - span - st.lift*2 - jump, W: span * 2, H: span * 2}, shader.Options{Values: values})
		for _, m := range moons {
			if m.depth >= 0 {
				drawMoon(p, t, m, st.hovered == m.Key, awake, turn(now, reduce), style)
			}
		}
		if faceMoving || (faceShown > 0 && faceShown < 1) {
			p.AnimationFrame()
		} else if wait := st.face.nextBeat(in); wait > 0 && faceShown > 0 {
			p.After(wait)
		}
		if st.moving(props, think, ripple, tiltTarget, liftTarget) {
			p.AnimationFrame()
		}
	})

	box.HitTest(func(x, y float32, r ui.Rect) bool {
		cx, cy, radius, moons := geometry(r)
		for i := len(moons) - 1; i >= 0; i-- {
			m := moons[i]
			if dx, dy := x-m.x, y-m.y; dx*dx+dy*dy <= (m.r+6)*(m.r+6) {
				return true
			}
		}
		dx, dy := x-cx, y-cy
		return dx*dx+dy*dy <= radius*radius
	})
	box.Cursor(ui.CursorPointer).Role(ui.RoleButton).Label(props.Label)
	box.OnClick(func() {
		if st.hovered != "" {
			if props.OnMoon != nil {
				props.OnMoon(st.hovered)
			}
			return
		}
		if over {
			st.pendingAt = [2]float32{(px - cx) / radius, (py - cy) / radius}
			st.hasPending = true
		}
		if props.OnToggle != nil {
			props.OnToggle()
		}
	})
	return box
}

// moonAngle places moon i of n on the orbit, where it stays: moons never
// circle, so each is where the pointer left it. They spread over the arc in
// front of the ball and beside it, from the right, a little behind, round to
// the left; none sits fully behind the ball.
func moonAngle(i, n int) float64 {
	if n <= 1 {
		return 0
	}
	return -0.25*math.Pi + 1.5*math.Pi*float64(i)/float64(n-1)
}

// turn is how far round a working moon's ring is, 0 to 1 every 1.2 s.
func turn(now time.Time, reduce bool) float32 {
	if reduce {
		return 0
	}
	return float32(now.UnixMilli()%1200) / 1200
}

func b2f(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

type placedMoon struct {
	Moon
	x, y, r float32
	depth   float64
	dx, dy  float32 // the moon's direction from the Orb, for its warm side
}

// follow eases the drawn level toward the live one: up within ~40 ms, down
// over ~240 ms, so speech reads and silence settles. It returns the frame's
// time step.
func (st *figureState) follow(lv application.Levels, phase domain.VoicePhase, now time.Time) float32 {
	dt := float32(now.Sub(st.last).Seconds())
	st.last = now
	if dt <= 0 || dt > 0.25 {
		dt = 1.0 / 60
	}
	src := lv.Mic
	if phase == domain.VoiceSpeaking {
		src = lv.Speaker
	}
	if phase == domain.VoiceOff {
		src = application.Meter{}
	}
	ease := func(cur, target float32) float32 {
		tau := float32(0.24)
		if target > cur {
			tau = 0.04
		}
		k := 1 - float32(math.Exp(float64(-dt/tau)))
		return cur + (target-cur)*k
	}
	st.energy = ease(st.energy, clamp01(src.Level*1.6))
	per := len(src.Bands) / len(st.bands)
	for i := range st.bands {
		var sum float32
		for j := 0; j < per; j++ {
			sum += src.Bands[i*per+j]
		}
		st.bands[i] = ease(st.bands[i], clamp01(sum/float32(per)*1.8))
	}
	return dt
}

// moving reports whether the figure needs another frame.
func (st *figureState) moving(props Props, think, ripple float32, tiltTarget [2]float32, liftTarget float32) bool {
	if st.energy > 0.002 || think > 0.001 || (ripple < 1 && st.awake) {
		return true
	}
	if abs32(st.tilt[0]-tiltTarget[0]) > 0.002 || abs32(st.tilt[1]-tiltTarget[1]) > 0.002 || abs32(st.lift-liftTarget) > 0.002 {
		return true
	}
	for _, b := range st.bands {
		if b > 0.002 {
			return true
		}
	}
	if props.Phase == domain.VoiceHearing || props.Phase == domain.VoiceSpeaking {
		return true
	}
	if !props.Compact {
		for _, m := range props.Moons {
			if m.Working {
				return true
			}
		}
	}
	return false
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// halo is the soft contact shadow under the ball: two faint rings of scrim,
// which spread and fade a little as the ball rises.
func halo(p *ui.Painter, t theme.Tokens, cx, cy, radius, lift float32) {
	strength := float32(0.11) * (1 - 0.25*lift)
	if t.Dark {
		strength = 0.34 * (1 - 0.25*lift)
	}
	w, h := radius*(1.5+0.06*lift), radius*0.2
	p.Transform(ui.Scaling(1, h/w), cx, cy, func() {
		p.FillRadialGradient(ui.Rect{X: cx - w, Y: cy - w, W: w * 2, H: w * 2}, ui.RadialGradient{
			Stops: []ui.GradientStop{
				{Color: t.Scrim.Alpha(strength), At: 0},
				{Color: t.Scrim.Alpha(strength * 0.35), At: 0.55},
				{Color: t.Scrim.Alpha(0), At: 1},
			},
			Radius: w,
		}, 0)
	})
}

func drawMoon(p *ui.Painter, t theme.Tokens, m placedMoon, hovered bool, awake, turning float32, style orbstyle.Style) {
	r := m.r
	if hovered {
		r *= 1.14
	}
	span := r * 1.22
	values := sphere.NewValues()
	values.Float(uAwake, 0).Float(uRipple, 1).
		Floats(uBounce, -m.dx, -m.dy).Float(uBounceAmt, awake)
	palette(values, t, style)
	setFinish(values, finishOf(orbstyle.Ceramic))
	values.Color(uPaper, t.MoonPaper)
	sphere.Draw(p, ui.Rect{X: m.x - span, Y: m.y - span, W: span * 2, H: span * 2}, shader.Options{Values: values})
	if m.Mark.SVG != nil {
		g := r * 1.02
		m.Mark.Draw(p, ui.Rect{X: m.x - g/2, Y: m.y - g/2, W: g, H: g}, t.Text)
	}
	// A working moon stays put; a short arc turns round it, as on the
	// goal's mark in the sidebar.
	if m.Working && !m.Waiting && r > 3 {
		ring := r + max(2, r*0.22)
		var track, arc ui.Path
		track.Circle(m.x, m.y, ring)
		p.StrokePath(&track, max(1, r*0.09), t.Border.Alpha(0.6))
		arc.Circle(m.x, m.y, ring)
		p.Transform(ui.Rotation(turning*360), m.x, m.y, func() {
			p.StrokePath(arc.Trim(0, 0.3), max(1.2, r*0.11), t.Text)
		})
	}
	// One mark at most: a waiting dot in warning, or a done dot.
	mark := r * 0.42
	mx, my := m.x+r*0.72, m.y-r*0.72
	switch {
	case m.Waiting:
		p.Fill(ui.Rect{X: mx - mark/2 - 1.5, Y: my - mark/2 - 1.5, W: mark + 3, H: mark + 3}, t.Canvas, mark)
		p.Fill(ui.Rect{X: mx - mark/2, Y: my - mark/2, W: mark, H: mark}, t.Warning, mark)
	case m.Done:
		p.Fill(ui.Rect{X: mx - mark/2 - 1.5, Y: my - mark/2 - 1.5, W: mark + 3, H: mark + 3}, t.Canvas, mark)
		p.Fill(ui.Rect{X: mx - mark/2, Y: my - mark/2, W: mark, H: mark}, t.Success, mark)
	}
}

// scaled is the bands at the profile's reactivity.
func scaled(bands [6]float32, k float32) []float32 {
	out := make([]float32, len(bands))
	for i, b := range bands {
		out[i] = clamp01(b * k)
	}
	return out
}

func clamp01(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
