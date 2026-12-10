package orb

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"orb.local/core/domain"
	"orb.local/core/orbstyle"
	"orb.local/desktop/ui/shared/theme"
)

// finish is a material as the shader takes it.
type finish struct {
	gloss, rough, scatter, rim float32
	metal, pearl, glass, matte float32
}

// materials are the finishes of the orbstyle vocabulary; every material
// has one.
var materials = map[orbstyle.Material]finish{
	orbstyle.Ceramic: {gloss: 1, scatter: 1, rim: 1},
	orbstyle.Glass:   {gloss: 1.15, scatter: 0.3, rim: 1.3, glass: 1},
	orbstyle.Pearl:   {gloss: 0.75, rough: 0.45, scatter: 0.8, rim: 1.2, pearl: 1},
	orbstyle.Metal:   {gloss: 1.3, rough: 0.12, rim: 0.5, metal: 1},
	orbstyle.Clay:    {gloss: 0.06, rough: 1, scatter: 0.7, rim: 0.35, matte: 1},
}

func finishOf(m orbstyle.Material) finish {
	if f, ok := materials[m]; ok {
		return f
	}
	return materials[orbstyle.Ceramic]
}

// faceState is the face's memory between frames: the spring, the gestures
// playing, and the last gesture Orb asked for.
type faceState struct {
	spring    faceSpring
	playing   []playing
	gesture   uint64
	beat      int // the sequence beat whose gesture last played
	seen      bool
	wasAwake  bool
	lastFrame float64
}

type playing struct {
	g     gesture
	start float64
}

// faceInput is what decides the face for a frame.
type faceInput struct {
	t          float64 // seconds since the figure appeared
	phase      domain.VoicePhase
	style      orbstyle.Style // resolved
	presence   domain.Presence
	now        time.Time
	energy     float64
	pointer    [2]float64 // where the pointer is, when hasPointer
	hasPointer bool
	glance     [2]float64
	reduce     bool
}

// target is the face Orb holds for its phase, its mood, and the
// expression it chose.
func target(in faceInput) Face {
	if in.phase == domain.VoiceOff || in.phase == "" {
		return styled(asleep, in.style.Eyes)
	}
	f := faceOf(in.style.Mood)
	switch in.phase {
	case domain.VoiceListening:
		f = Mix(f, faceOf(orbstyle.Attentive), 0.3)
	case domain.VoiceHearing:
		f = Mix(f, faceOf(orbstyle.Attentive), 0.8)
		f.GazeX, f.GazeY = 0, -0.04
	case domain.VoiceThinking:
		f = Mix(f, faceOf(orbstyle.Thinking), 0.85)
	}
	if in.presence.Active(in.now) {
		w := in.presence.Intensity
		if w <= 0 {
			w = 1
		}
		f = Mix(f, faceOf(orbstyle.Expression(in.presence.Expression)), min(1, w))
	}
	if _, beat, ok := in.presence.Step(in.now); ok && beat.Expression != "" {
		f = faceOf(orbstyle.Expression(beat.Expression))
	}
	return styled(f, in.style.Eyes)
}

// styled reshapes a face's eyes to the profile's eye style, before the
// spring, so a new style morphs in.
func styled(f Face, eyes orbstyle.Eyes) Face {
	switch eyes {
	case orbstyle.Round:
		for _, e := range []*Eye{&f.L, &f.R} {
			r := math.Sqrt(e.W*e.H) * 1.08
			e.W, e.H, e.Round = r, r, 1
		}
	case orbstyle.Visor:
		f.L.X += eyeSpacing
		f.R.X -= eyeSpacing
		for _, e := range []*Eye{&f.L, &f.R} {
			e.W, e.H, e.Round = 0.34, e.H*0.42, 0.9
			e.Heart = 0
		}
	}
	return f
}

// frame decides the face and its motion, and whether it still moves.
func (s *faceState) frame(in faceInput) (Face, Motion, bool) {
	dt := in.t - s.lastFrame
	if dt <= 0 || dt > 0.25 {
		dt = 1.0 / 60
	}
	s.lastFrame = in.t
	awake := in.phase != domain.VoiceOff && in.phase != ""
	if !s.seen {
		s.gesture, s.seen, s.wasAwake = in.presence.GestureID, true, awake
		s.beat = 1 << 30 // a sequence already under way plays on without replaying its gestures
		if i, _, ok := in.presence.Step(in.now); ok {
			s.beat = i
		}
	}
	play := func(name string) {
		if g, ok := gestures[orbstyle.Gesture(name)]; ok && !in.reduce {
			s.playing = append(s.playing, playing{g, in.t})
		}
	}
	if in.presence.GestureID != s.gesture {
		s.gesture, s.beat = in.presence.GestureID, -1
		if len(in.presence.Sequence) == 0 {
			play(in.presence.Gesture)
		}
	}
	if i, beat, ok := in.presence.Step(in.now); ok && i != s.beat {
		s.beat = i
		play(beat.Gesture)
	}
	if awake && !s.wasAwake && !in.reduce {
		// waking: a small hop as the eyes open
		s.playing = append(s.playing, playing{gesture{0.5, bounce(0.05)}, in.t})
	}
	s.wasAwake = awake

	moving := s.spring.step(target(in), dt, in.reduce)
	f := fromVec(s.spring.pos)
	var m Motion
	if in.reduce {
		s.playing = s.playing[:0]
		return f, m, moving
	}
	if awake {
		lively := float64(in.style.Liveliness) / 100
		m = Life(in.t, lively, in.glance)
		moving = moving || Busy(in.t, lively)
		if in.hasPointer {
			m.GazeX, m.GazeY = in.pointer[0]*0.9, in.pointer[1]*0.75
		}
	}
	if _, _, ok := in.presence.Step(in.now); ok {
		moving = true
	}
	kept := s.playing[:0]
	for _, p := range s.playing {
		u := (in.t - p.start) / p.g.seconds
		if u >= 1 {
			continue
		}
		m = m.add(p.g.at(max(0, u)))
		kept = append(kept, p)
	}
	s.playing = kept
	if len(kept) > 0 {
		moving = true
	}
	switch in.phase {
	case domain.VoiceSpeaking:
		m.Squash += 0.035 * in.energy
		f.L.H *= 1 + 0.08*in.energy
		f.R.H *= 1 + 0.08*in.energy
	case domain.VoiceHearing:
		f.L.H *= 1 + 0.12*in.energy
		f.R.H *= 1 + 0.12*in.energy
	}
	if f.Bob > 0.02 {
		b := math.Abs(math.Sin(2 * math.Pi * 4.2 * in.t))
		m.Jump += 0.035 * f.Bob * b
		m.Squash += 0.03 * f.Bob * (b - 0.5)
		moving = true
	}
	return f, m, moving
}

// nextBeat is how long until the face next moves on its own, or 0 when
// it never does.
func (s *faceState) nextBeat(in faceInput) time.Duration {
	if in.reduce || in.phase == domain.VoiceOff || in.phase == "" {
		return 0
	}
	next := NextBeat(in.t, float64(in.style.Liveliness)/100)
	if math.IsInf(next, 1) {
		return 0
	}
	return time.Duration(max(0.016, next-in.t) * float64(time.Second))
}

// eyeValues are an eye's uniforms, with the frame's blink added to its lid.
func eyeValues(e Eye, side, blink float64) (e0, e1, e2 [4]float32) {
	lid := min(1, max(0, e.Lid+blink))
	h := e.H*(1-lid) + 0.022*lid
	cx := side*eyeSpacing + e.X
	cy := eyeRestY + e.Y + (e.H-h)*0.55
	e0 = [4]float32{float32(cx), float32(cy), float32(e.W), float32(h)}
	e1 = [4]float32{float32(e.Round), float32(e.Slope * (1 - lid)), float32(max(0, e.Smile) * (1 - lid)), float32(e.Heart)}
	e2 = [4]float32{float32(e.Smile * lid * e.H * 0.5)}
	return
}

// setFace writes the face, its motion and the material into the values.
// shown is 0 for no face (the moons, or the eyes style none).
func setFace(v *shader.Values, f Face, m Motion, shown float32, tilt [2]float32) {
	yaw := (f.GazeX+m.GazeX)*0.5 + m.Yaw + float64(tilt[0])*0.2
	pitch := (f.GazeY+m.GazeY)*0.42 + float64(tilt[1])*0.15
	dir, right, down := faceBasis(yaw, pitch, f.Roll+m.Roll)
	squash := f.Squash + m.Squash
	v.Vec4(uFace, 0, 0, float32(1/math.Sqrt(max(1+squash, 0.2))), shown).
		Vec3(uFaceDir, dir[0], dir[1], dir[2]).
		Vec3(uFaceRight, right[0], right[1], right[2]).
		Vec3(uFaceDown, down[0], down[1], down[2])
	l0, l1, l2 := eyeValues(f.L, -1, m.Lid)
	r0, r1, r2 := eyeValues(f.R, 1, m.Lid)
	v.Vec4(uEyeL0, l0[0], l0[1], l0[2], l0[3]).Vec4(uEyeL1, l1[0], l1[1], l1[2], l1[3]).Vec4(uEyeL2, l2[0], l2[1], l2[2], l2[3])
	v.Vec4(uEyeR0, r0[0], r0[1], r0[2], r0[3]).Vec4(uEyeR1, r1[0], r1[1], r1[2], r1[3]).Vec4(uEyeR2, r2[0], r2[1], r2[2], r2[3])
	v.Vec4(uBody, float32(squash), float32(m.Pulse), float32(max(f.Glow, m.Pulse*0.8)), float32(f.Blush))
}

// faceBasis is where the face looks, from its turn and tilt, and the two
// directions that span its plane, rolled: x right and y down, z toward
// the viewer.
func faceBasis(yaw, pitch, roll float64) (dir, right, down [3]float32) {
	d := [3]float64{math.Sin(yaw) * math.Cos(pitch), math.Sin(pitch), math.Cos(yaw) * math.Cos(pitch)}
	r := [3]float64{d[2], 0, -d[0]}
	if l := math.Hypot(r[0], r[2]); l > 1e-6 {
		r[0], r[2] = r[0]/l, r[2]/l
	} else {
		r = [3]float64{1, 0, 0}
	}
	dn := [3]float64{d[1]*r[2] - d[2]*r[1], d[2]*r[0] - d[0]*r[2], d[0]*r[1] - d[1]*r[0]}
	c, s := math.Cos(roll), math.Sin(roll)
	for i := range 3 {
		dir[i] = float32(d[i])
		right[i] = float32(c*r[i] + s*dn[i])
		down[i] = float32(-s*r[i] + c*dn[i])
	}
	return
}

func setFinish(v *shader.Values, f finish) {
	v.Vec4(uFinish, f.gloss, f.rough, f.scatter, f.rim).Vec4(uFinish2, f.metal, f.pearl, f.glass, f.matte)
}

// palette sets the ball's colors: paper asleep, and awake the profile's
// color, or Sunbeam yellow, each with its terminator and core; and the
// room's cream.
func palette(v *shader.Values, t theme.Tokens, style orbstyle.Style) {
	lit, mid, deep := t.OrbLit, t.OrbAmber, t.OrbDeep
	if c, ok := orbstyle.Parse(style.Color); ok {
		r := orbstyle.RampOf(c)
		lit, mid, deep = Color(r.Lit), Color(r.Mid), Color(r.Core)
	}
	v.Color(uPaper, t.OrbPaper).
		Color(uPaperMid, t.OrbPaperMid).
		Color(uPaperCore, t.OrbShade).
		Color(uLit, lit).
		Color(uLitMid, mid).
		Color(uLitCore, deep).
		Color(uCream, t.OrbCream).
		Color(uBlushColor, t.Danger)
}

// Color is a profile color as the UI draws it.
func Color(c orbstyle.RGB) ui.Color {
	b := func(x float64) uint8 { return uint8(math.Round(min(1, max(0, x)) * 255)) }
	return ui.RGB(b(c.R), b(c.G), b(c.B))
}
