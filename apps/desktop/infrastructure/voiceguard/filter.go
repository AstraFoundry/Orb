// Package voiceguard filters echo-cancelled microphone audio on the Mac,
// before any local or remote voice provider can act on a speech onset.
package voiceguard

import (
	"math"

	"orb.local/core/application"
	"orb.local/desktop/infrastructure/audio"
)

const (
	rate      = audio.CaptureRate
	frame     = audio.CaptureFrame
	dimension = 192
	threshold = 0.45
)

var quiet [frame]float32

type engine interface {
	speech([]float32) bool
	embed([]float32) []float32
	keyword([]float32) int
	close()
}

type profile struct {
	application.Voiceprint
	Vector []float32
}

type policy struct {
	Model            string
	Restricted, Wake bool
	Profiles         []profile
}

func similarity(a, b []float32) float64 {
	if len(a) != dimension || len(b) != dimension {
		return 0
	}
	var dot, aa, bb float64
	for i, x := range a {
		y := b[i]
		dot += float64(x) * float64(y)
		aa += float64(x) * float64(x)
		bb += float64(y) * float64(y)
	}
	if aa == 0 || bb == 0 {
		return 0
	}
	return dot / math.Sqrt(aa*bb)
}

func (p policy) matches(v []float32) bool {
	for _, ref := range p.Profiles {
		if ref.Trusted && similarity(v, ref.Vector) >= threshold {
			return true
		}
	}
	return false
}

// A filter belongs to one capture session and one immutable policy. Keep
// probationary audio here, before even provisional ducking is possible.
type filter struct {
	engine
	policy
	send                func([]float32)
	awake               func(bool)
	pre, block, history []float32
	gap, armed          int
	queue               [][]float32
	head                int
	admitted, blocked   bool
	startedAwake        bool
}

const (
	preRoll    = rate / 5
	window     = rate * 12 / 10
	wakeWindow = 2 * rate
	endGap     = rate * 3 / 10
)

func (f *filter) feed(pcm []float32) {
	// One output per capture tick, even while checking a speaker. This keeps
	// cloud endpoint timers and the cascade's 20 ms VAD clock in sync.
	if f.queue == nil {
		delay := window
		if f.Wake {
			delay = wakeWindow
		}
		f.queue = make([][]float32, delay/frame)
	}
	f.classify(pcm)
	out := f.queue[f.head]
	if out == nil {
		out = quiet[:]
	}
	f.queue[f.head] = nil
	f.head = (f.head + 1) % len(f.queue)
	f.send(out)
}

func (f *filter) classify(pcm []float32) {
	speech := f.speech(pcm)
	// A request that begins within the wake window can finish later.
	if speech && len(f.block) == 0 && !f.admitted && !f.blocked {
		f.startedAwake = f.armed > 0
	}
	// Count elapsed capture time, including any rejected speech.
	if f.armed > 0 {
		f.armed -= len(pcm)
		if f.armed <= 0 {
			f.awake(false)
		}
	}
	if !speech && len(f.block) == 0 && !f.admitted && !f.blocked {
		f.pre = append(f.pre, pcm...)
		if len(f.pre) > preRoll {
			f.pre = f.pre[len(f.pre)-preRoll:]
		}
		return
	}
	if speech {
		f.gap = 0
	} else {
		f.gap += len(pcm)
	}
	if !f.blocked {
		f.block = append(f.block, f.pre...)
		f.pre = nil
		f.block = append(f.block, pcm...)
		limit := window
		if f.Wake && !f.admitted && !f.startedAwake {
			limit = wakeWindow
		}
		if f.gap >= endGap || len(f.block) >= limit {
			f.release()
		}
	}
	if f.gap >= endGap {
		f.block = nil
		f.history = nil
		f.admitted = false
		f.blocked = false
		f.gap = 0
	}
}

func (f *filter) release() {
	pending := f.block
	f.block = nil

	// Re-verify on long utterances. The last fraction of a window needs
	// context from the preceding accepted audio, never a previous utterance.
	sample := pending[:max(0, len(pending)-f.gap)]
	if f.Restricted {
		if len(sample) < rate*3/4 && f.admitted {
			sample = append(f.history, sample...)
		}
		if len(sample) < rate*2/5 || !f.matches(f.embed(sample)) {
			f.blocked = true
			return
		}
		f.history = append([]float32(nil), sample[max(0, len(sample)-rate):]...)
	}
	if f.Wake && !f.admitted {
		if f.startedAwake {
			f.armed = 0
			f.awake(false)
		} else {
			at := f.keyword(pending)
			if at == 0 {
				f.blocked = true
				return
			}
			// A wake phrase followed by a pause arms one more verified
			// utterance. A continuous command keeps its onset intact.
			if f.gap >= endGap && len(pending)-f.gap <= at+rate/10 {
				f.armed = 6 * rate
				f.awake(true)
				return
			}
		}
	}
	f.admitted = true
	// The latest capture belongs one slot before the read head.
	start := f.head + len(f.queue) - len(pending)/frame
	for i := 0; i < len(pending)/frame; i++ {
		f.queue[(start+i)%len(f.queue)] = pending[i*frame : (i+1)*frame]
	}
}
