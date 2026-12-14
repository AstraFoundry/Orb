package voiceguard

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"orb.local/core/application"
)

// Guard serializes enrollment, model installation and policy publication.
// An unpublished policy means block capture (including on startup failure).
type Guard struct {
	mu        sync.Mutex
	dir, file string
	newMic    func() application.AudioDuplex
	notify    func()
	state     application.VoiceGuardStatus
	current   *policy
	saved     policy
	cancel    context.CancelFunc
	done      chan struct{}
	enrolling bool
	retry     func()
}

func New(dir string, newMic func() application.AudioDuplex) *Guard {
	g := &Guard{dir: filepath.Join(dir, "models", "voiceguard"), file: filepath.Join(dir, "voiceprints.json"), newMic: newMic}
	g.Retry()
	return g
}

func (g *Guard) OnChange(fn func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.notify = fn
}

// The notification only schedules a redraw. It must not call back into Guard.
func (g *Guard) changed() {
	if g.notify != nil {
		g.notify()
	}
}

func (g *Guard) Status() application.VoiceGuardStatus {
	g.mu.Lock()
	defer g.mu.Unlock()
	st := g.state
	st.Wake, st.Restricted = g.saved.Wake, g.saved.Restricted
	for _, p := range g.saved.Profiles {
		st.Profiles = append(st.Profiles, p.Voiceprint)
	}
	return st
}

// Retry repeats a failed model setup or reloads a policy from disk.
func (g *Guard) Retry() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.cancel != nil {
		return
	}
	if g.retry != nil {
		g.retry()
		return
	}
	var p policy
	data, err := os.ReadFile(g.file)
	if err == nil {
		err = json.Unmarshal(data, &p)
		if err == nil && !p.valid() {
			err = errors.New("invalid voiceprint data")
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("read voice protection settings", "err", err)
		g.current = nil
		g.state.Problem = application.GuardLoad
		g.changed()
		return
	}
	g.saved = p
	g.state.Problem = ""
	if !p.Restricted && !p.Wake {
		g.current = &p
		g.changed()
		return
	}
	g.begin(p, false, false)
}

func (p policy) valid() bool {
	if p.Model != speaker {
		return false
	}
	last := 0
	for _, v := range p.Profiles {
		if v.ID <= last || similarity(v.Vector, v.Vector) < 0.99 {
			return false
		}
		last = v.ID
	}
	return true
}

func (g *Guard) Remove(id int) {
	g.changeProfiles(func(p *policy) {
		p.Profiles = slices.DeleteFunc(p.Profiles, func(v profile) bool { return v.ID == id })
	})
}

func (g *Guard) Trust(id int, trusted bool) {
	g.changeProfiles(func(p *policy) {
		for i, v := range p.Profiles {
			if v.ID == id {
				p.Profiles[i].Trusted = trusted
			}
		}
	})
}

// Deletion and revocation must work offline, even after a model reset.
func (g *Guard) changeProfiles(change func(*policy)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.cancel != nil || g.state.Problem == application.GuardLoad {
		return
	}
	p := g.saved
	p.Profiles = slices.Clone(p.Profiles)
	change(&p)
	if problem := g.persist(&p); problem != "" {
		g.state.Problem = problem
	} else {
		g.saved = p
		g.retry = nil
		g.state.Awakened = false
		if g.current != nil {
			g.current = &p
			g.state.Problem = ""
		} else {
			g.state.Problem = application.GuardModel
		}
	}
	g.changed()
}

func (g *Guard) RequireTrusted(on bool) { g.edit(func(p *policy) { p.Restricted = on }) }

func (g *Guard) RequireWake(on bool) { g.edit(func(p *policy) { p.Wake = on }) }

func (g *Guard) edit(change func(*policy)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.cancel != nil || g.state.Problem == application.GuardLoad {
		return
	}
	p := g.saved
	p.Profiles = slices.Clone(p.Profiles)
	change(&p)
	g.begin(p, false, true)
}

func (g *Guard) Record() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.cancel != nil || g.state.Active || g.state.Problem == application.GuardLoad {
		return
	}
	g.begin(g.saved, true, true)
}

func (g *Guard) Cancel() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.cancel != nil {
		g.cancel()
	}
}

func (g *Guard) Close() {
	g.mu.Lock()
	done := g.done
	if g.cancel != nil {
		g.cancel()
	}
	g.mu.Unlock()
	if done != nil {
		<-done
	}
}

func (g *Guard) begin(p policy, record, save bool) {
	if record && g.state.Active {
		g.state.Problem = application.GuardMic
		g.changed()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	g.retry = nil
	g.cancel = cancel
	g.enrolling = record
	g.done = make(chan struct{})
	g.state.Preparing = true
	g.state.Awakened = false
	g.state.Problem = ""
	// Keep the old restriction in force if a change is cancelled.
	prior := g.current
	g.current = nil
	g.changed()
	go func(done chan struct{}) {
		defer cancel()
		defer close(done)
		problem := g.configure(ctx, &p, record, save)
		g.mu.Lock()
		defer g.mu.Unlock()
		g.state.Preparing = false
		g.state.Recording = false
		g.state.Seconds = 0
		g.cancel = nil
		g.enrolling = false
		if problem == "" {
			g.saved = p
			g.current = &p
		} else {
			g.current = prior
			if ctx.Err() == nil || prior == nil {
				g.state.Problem = problem
				if problem == application.GuardModel {
					g.retry = func() { g.begin(p, record, save) }
				}
			}
		}
		g.changed()
	}(g.done)
}

func (g *Guard) configure(ctx context.Context, p *policy, record, save bool) application.VoiceGuardProblem {
	if err := prepare(ctx, g.dir, record || p.Restricted, p.Wake); err != nil {
		if ctx.Err() == nil {
			slog.Warn("prepare voice protection", "err", err)
		}
		return application.GuardModel
	}
	if record {
		vector, problem := g.capture(ctx)
		if problem != "" {
			return problem
		}
		id := 1
		if n := len(p.Profiles); n > 0 {
			id = p.Profiles[n-1].ID + 1
		}
		p.Profiles = append(slices.Clone(p.Profiles), profile{application.Voiceprint{ID: id, Trusted: true}, vector})
		p.Restricted = true
	}
	if ctx.Err() != nil {
		return application.GuardModel
	}
	if save {
		return g.persist(p)
	}
	return ""
}

func (g *Guard) persist(p *policy) application.VoiceGuardProblem {
	p.Model = speaker
	data, err := json.Marshal(p)
	if err == nil {
		err = writePrivate(g.file, data)
	}
	if err != nil {
		slog.Warn("save voiceprints", "err", err)
		return application.GuardSave
	}
	return ""
}

func (g *Guard) capture(ctx context.Context) ([]float32, application.VoiceGuardProblem) {
	n, err := openEngine(g.dir, true, false)
	if err != nil {
		slog.Warn("prepare enrollment", "err", err)
		return nil, application.GuardModel
	}
	defer n.close()
	mic := g.newMic()
	defer mic.Stop()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	frames := make(chan []float32, 50)
	if err = mic.Start(ctx, func(pcm []float32) {
		select {
		case frames <- slices.Clone(pcm):
		case <-ctx.Done():
		}
	}); err != nil {
		return nil, application.GuardMic
	}
	g.mu.Lock()
	g.state.Preparing = false
	g.state.Recording = true
	g.changed()
	g.mu.Unlock()
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	var sample []float32
	for len(sample) < rate*5 {
		select {
		case <-ctx.Done():
			return nil, application.GuardMic
		case <-timer.C:
			return nil, application.GuardSample
		case pcm := <-frames:
			if !n.speech(pcm) {
				continue
			}
			before := len(sample) / rate
			sample = append(sample, pcm...)
			if sec := len(sample) / rate; sec > before {
				g.mu.Lock()
				g.state.Seconds = sec
				g.changed()
				g.mu.Unlock()
			}
		}
	}
	a, b := n.embed(sample[:len(sample)/2]), n.embed(sample[len(sample)/2:])
	if !(similarity(a, b) >= threshold) {
		return nil, application.GuardSample
	}
	v := n.embed(sample)
	if !(similarity(v, v) >= 0.99) {
		return nil, application.GuardSample
	}
	return v, ""
}

// Stream is owned by one duplex device. Finish only after capture stops.
type Stream struct {
	guard   *Guard
	send    func([]float32)
	current *policy
	filter  *filter
}

func (g *Guard) Open(send func([]float32)) (*Stream, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.enrolling || g.state.Active {
		return nil, errors.New("The microphone is already in use.")
	}
	g.state.Active = true
	g.changed()
	return &Stream{guard: g, send: send}, nil
}

func (s *Stream) Feed(pcm []float32) {
	g := s.guard
	g.mu.Lock()
	p := g.current
	g.mu.Unlock()
	if s.current != p {
		if s.filter != nil {
			s.filter.close()
			s.filter = nil
		}
		s.current = p
		if p != nil && (p.Restricted || p.Wake) {
			n, err := openEngine(g.dir, p.Restricted, p.Wake)
			if err != nil {
				slog.Warn("load voice protection", "err", err)
				g.mu.Lock()
				if g.current == p {
					g.state.Problem = application.GuardModel
					g.current = nil
					g.changed()
				}
				g.mu.Unlock()
				return
			}
			s.filter = &filter{engine: n, policy: *p, send: s.send, awake: func(on bool) {
				g.mu.Lock()
				defer g.mu.Unlock()
				if g.current == p {
					g.state.Awakened = on
					g.changed()
				}
			}}
		}
	}
	switch {
	case p == nil:
		s.send(quiet[:])
	case s.filter == nil:
		s.send(pcm)
	case len(pcm) == frame:
		s.filter.feed(pcm)
	}
}

func (s *Stream) Finish() {
	if s.filter != nil {
		s.filter.close()
	}
	g := s.guard
	g.mu.Lock()
	defer g.mu.Unlock()
	g.state.Active = false
	g.state.Awakened = false
	g.changed()
}
