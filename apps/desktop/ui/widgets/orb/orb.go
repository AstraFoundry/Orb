// Package orb draws Orb itself: a solid ball that is paper while the
// microphone is closed and yellow while Orb listens, whose surface answers
// the sound of both voices, and the moons that circle it, one for each
// session a mounted agent is working on.
//
// Motion follows Sunbeam's figure rules: nothing moves without input. The
// surface moves only with real sound (rising within 40 ms, settling over
// 240 ms); a moon circles only while its agent works, which is a real wait;
// the thinking sweep runs only while Orb prepares a reply.
package orb

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/theme"
)

// Moon is a session circling the Orb.
type Moon struct {
	Key     string  // the session's ID
	Initial string  // the agent's initial, drawn on the moon
	Label   string  // accessible name: agent and task
	Working bool    // circles while true
	Waiting bool    // a permission or question waits on the user
	Done    bool    // finished and not yet looked at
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
	// Compact draws no moons and no halo, for the voice bar.
	Compact bool
}

type moonState struct {
	angle float64
	last  time.Time
}

type figureState struct {
	energy  float32
	bands   [6]float32
	last    time.Time
	moons   map[string]*moonState
	hovered string
	start   time.Time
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
		return &figureState{moons: map[string]*moonState{}, start: time.Now()}
	})

	awakeTarget := float32(1)
	if props.Phase == domain.VoiceOff || props.Phase == "" {
		awakeTarget = 0
	}
	awake := box.AnimateTo("awake", awakeTarget, ui.Animation{Spring: ui.SpringOptions{Duration: 700 * time.Millisecond}})
	thinkTarget := float32(0)
	if props.Phase == domain.VoiceThinking {
		thinkTarget = 1
	}
	think := box.AnimateTo("think", thinkTarget, ui.Animation{Duration: 420 * time.Millisecond, Ease: theme.EaseInOut})
	reduce := c.Preferences().ReduceMotion

	geometry := func(r ui.Rect, now time.Time) (cx, cy, radius float32, moons []placedMoon) {
		cx, cy = r.X+r.W/2, r.Y+r.H/2
		radius = size / 2
		if props.Compact {
			return
		}
		cy = r.Y + r.H*0.46
		orbitA := float64(size) * 0.82
		for i, m := range props.Moons {
			ms := st.moons[m.Key]
			if ms == nil {
				ms = &moonState{angle: math.Pi*0.15 + float64(i)*2*math.Pi/float64(max(len(props.Moons), 1)), last: now}
				st.moons[m.Key] = ms
			}
			if m.Working && !reduce {
				dt := now.Sub(ms.last).Seconds()
				if dt > 0 && dt < 0.5 {
					ms.angle += dt * 2 * math.Pi / 16
				}
			}
			ms.last = now
			depth := math.Sin(ms.angle)
			mx := cx + float32(math.Cos(ms.angle)*orbitA)
			my := cy + float32(math.Sin(ms.angle)*orbitA*tilt) - size*0.04
			scale := float32(0.86 + 0.14*depth)
			moons = append(moons, placedMoon{Moon: m, x: mx, y: my, r: size * 0.095 * scale, depth: depth})
		}
		return
	}

	box.Draw(func(p *ui.Painter, r ui.Rect) {
		now := p.Now()
		lv := application.Levels{}
		if props.Levels != nil {
			lv = props.Levels()
		}
		st.follow(lv, props.Phase, now)
		cx, cy, radius, moons := geometry(r, now)

		if !props.Compact {
			halo(p, t, cx, cy+radius*1.06, radius)
		}
		for _, m := range moons {
			if m.depth < 0 {
				drawMoon(p, t, m, st.hovered == m.Key)
			}
		}
		span := radius * 1.12
		values := sphere.NewValues()
		values.Float(uTime, float32(now.Sub(st.start).Seconds())).
			Float(uAwake, awake).
			Float(uEnergy, st.energy).
			Float(uThink, think).
			Floats(uBands, st.bands[:]...).
			Color(uPaper, t.OrbPaper).
			Color(uPaperShade, t.OrbShade).
			Color(uLit, t.OrbLit).
			Color(uLitShade, t.OrbDeep)
		sphere.Draw(p, ui.Rect{X: cx - span, Y: cy - span, W: span * 2, H: span * 2}, shader.Options{Values: values})
		for _, m := range moons {
			if m.depth >= 0 {
				drawMoon(p, t, m, st.hovered == m.Key)
			}
		}
		if st.moving(props, think) {
			p.AnimationFrame()
		}
	})

	box.HitTest(func(x, y float32, r ui.Rect) bool {
		cx, cy, radius, moons := geometry(r, time.Now())
		st.hovered = ""
		for i := len(moons) - 1; i >= 0; i-- {
			m := moons[i]
			if dx, dy := x-m.x, y-m.y; dx*dx+dy*dy <= (m.r+6)*(m.r+6) {
				st.hovered = m.Key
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
		if props.OnToggle != nil {
			props.OnToggle()
		}
	})
	return box
}

type placedMoon struct {
	Moon
	x, y, r float32
	depth   float64
}

// follow eases the drawn level toward the live one: up within ~40 ms, down
// over ~240 ms, so speech reads and silence settles.
func (st *figureState) follow(lv application.Levels, phase domain.VoicePhase, now time.Time) {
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
}

// moving reports whether the figure needs another frame.
func (st *figureState) moving(props Props, think float32) bool {
	if st.energy > 0.002 || think > 0.001 {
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

// halo is the soft contact shadow under the ball: two faint rings of scrim.
func halo(p *ui.Painter, t theme.Tokens, cx, cy, radius float32) {
	strength := float32(0.10)
	if t.Dark {
		strength = 0.32
	}
	w, h := radius*1.5, radius*0.2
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

func drawMoon(p *ui.Painter, t theme.Tokens, m placedMoon, hovered bool) {
	r := m.r
	if hovered {
		r *= 1.12
	}
	span := r * 1.12
	values := sphere.NewValues()
	values.Float(uAwake, 0).
		Color(uPaper, t.Card).
		Color(uPaperShade, t.OrbShade).
		Color(uLit, t.OrbLit).
		Color(uLitShade, t.OrbDeep)
	sphere.Draw(p, ui.Rect{X: m.x - span, Y: m.y - span, W: span * 2, H: span * 2}, shader.Options{Values: values})
	if m.Initial != "" {
		span := ui.Span{Text: m.Initial, Size: r * 0.95, Weight: 600, Color: t.Text.Alpha(0.72)}
		w, h := p.MeasureText(0, span)
		p.RichText(m.x-w/2, m.y-h/2, 0, span)
	}
	// One mark at most: a waiting dot in warning, or a done tick.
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

func clamp01(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
