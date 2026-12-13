package plugins

import (
	"fmt"
	"os"
	"strings"
	"time"

	"orb.local/core/domain"
	"orb.local/core/plugin"
)

// VoiceSample is one voice-session observation the watch can score.
type VoiceSample struct {
	Session    string
	Correction bool
	Barge      bool
	ReplyChars int
	FirstAudio time.Duration
	ToolOK     *bool
	SurfaceOK  *bool
	BranchOK   *bool
}

type signalWatch struct {
	Signal     string
	Baseline   float64
	Target     float64
	Started    time.Time
	Turns      int
	Values     []float64
	Generation int
}

type signalSample struct {
	Name    string
	Value   float64
	At      time.Time
	Session string
	Day     string
}

// NoteVoice records the signals a finished voice turn can support.
func (m *Manager) NoteVoice(sample VoiceSample) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	day := now.Format("2006-01-02")
	add := func(name string, value float64) {
		m.samples = append(m.samples, signalSample{Name: name, Value: value, At: now, Session: sample.Session, Day: day})
	}
	if sample.ReplyChars > 0 {
		add("reply_length", float64(sample.ReplyChars))
		barge := 0.0
		if sample.Barge {
			barge = 1
		}
		add("barge_in_rate", barge)
	}
	if sample.Correction {
		add("correction_rate", 1)
	} else if sample.ReplyChars > 0 {
		add("correction_rate", 0)
	}
	if sample.FirstAudio > 0 {
		add("time_to_first_audio", float64(sample.FirstAudio.Milliseconds()))
	}
	if sample.ToolOK != nil {
		v := 0.0
		if *sample.ToolOK {
			v = 1
		}
		add("tool_call_validity", v)
	}
	if sample.SurfaceOK != nil {
		v := 0.0
		if *sample.SurfaceOK {
			v = 1
		}
		add("surface_check", v)
	}
	if sample.BranchOK != nil {
		v := 0.0
		if *sample.BranchOK {
			v = 1
		}
		add("branch_success", v)
	}
	for _, w := range m.watches {
		w.Turns++
	}
}

// NoteSignal adds one reading of a named signal and rolls a watched
// generation back when it is more than 20% worse over at least 10 samples.
func (m *Manager) NoteSignal(name string, value float64) {
	if m == nil || name == "" {
		return
	}
	m.mu.Lock()
	now := m.now()
	m.samples = append(m.samples, signalSample{Name: name, Value: value, At: now, Day: now.Format("2006-01-02")})
	var hit domain.PluginID
	var why string
	for id, w := range m.watches {
		if w.Signal != name || !plugin.WindowOpen(w.Started, now, w.Turns) {
			continue
		}
		w.Values = append(w.Values, value)
		if len(w.Values) < plugin.WatchSamples {
			continue
		}
		dir, _ := plugin.SignalDirection(name)
		if !plugin.Regressed(w.Baseline, meanFloat(w.Values), w.Target, dir) {
			continue
		}
		hit = id
		why = fmt.Sprintf("%s got more than 20%% worse over %d samples.", strings.ReplaceAll(name, "_", " "), len(w.Values))
		delete(m.watches, id)
		break
	}
	m.mu.Unlock()
	if hit != "" {
		m.rollbackSignal(hit, why)
	}
}

// ArmWatch starts the post-live window for a generation.
func (m *Manager) ArmWatch(id domain.PluginID, generation int, signal string, baseline, target float64) {
	if m == nil || signal == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.armWatchAtLocked(id, generation, signal, baseline, target)
}

func (m *Manager) armWatchAtLocked(id domain.PluginID, generation int, signal string, baseline, target float64) {
	if m.watches == nil {
		m.watches = map[domain.PluginID]*signalWatch{}
	}
	m.watches[id] = &signalWatch{
		Signal: signal, Baseline: baseline, Target: target, Started: m.now(), Generation: generation,
	}
}

func (m *Manager) armWatchLocked(id domain.PluginID, n int, signal string, score *domain.EvalScore) {
	if signal == "" {
		return
	}
	m.armWatchAtLocked(id, n, signal, watchBaseline(signal, score), 180)
}

func watchBaseline(signal string, score *domain.EvalScore) float64 {
	if signal == "reply_length" {
		return 180
	}
	if score != nil && score.Baseline >= 0 && score.Total > 0 {
		return float64(score.Baseline) / float64(score.Total)
	}
	return 0
}

func (m *Manager) tickWatches() {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	for id, w := range m.watches {
		if !plugin.WindowOpen(w.Started, now, w.Turns) {
			delete(m.watches, id)
		}
	}
}

func (m *Manager) rollbackSignal(id domain.PluginID, why string) {
	m.mu.Lock()
	st := m.state.Plugins[id]
	prev := 0
	if live := m.running[id]; live != nil {
		prev = live.previous
	}
	if prev == 0 {
		for _, gen := range st.Generations {
			if gen.N > 0 && gen.N < st.Live && gen.N > prev {
				prev = gen.N
			}
		}
	}
	name := m.displayLocked(id)
	m.mu.Unlock()
	if prev > 0 {
		dir := m.archiveDir(id, prev)
		report := plugin.Check(os.DirFS(dir), m.env(id))
		if len(report.Problems) == 0 {
			if err := m.swapIn(id, prev, dir, report, domain.ChangeRollback, "Rolled back "+name, why); err == nil {
				m.mu.Lock()
				if len(m.changes) > 0 && m.changes[0].Plugin == id {
					m.changes[0].By = domain.PluginOrb
					m.changes[0].Why = why
				}
				_ = m.saveLocked()
				m.mu.Unlock()
				m.postRollback(id, name, why)
				return
			}
		}
	}
	m.postRollback(id, name, why)
}

func (m *Manager) postRollback(id domain.PluginID, name, why string) {
	m.mu.Lock()
	m.feed = append(m.feed, domain.FeedItem{
		ID: domain.FeedID("plugin-rollback-" + string(id)), Kind: domain.FeedWatch,
		Title: "Rolled back " + name, Body: why, Plugin: id, Source: "Plugins", CreatedAt: m.now(),
	})
	m.mu.Unlock()
	if m.hooks.Post != nil {
		body := fmt.Sprintf("<post version=\"1\" topic=\"plugin:%s\" kind=\"note\"><headline>Rolled back %s</headline><why>%s</why></post>", id, name, why)
		_ = m.hooks.Post("plugin:"+string(id), []byte(body))
	}
	m.touch()
}

func meanFloat(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	sum := 0.0
	for _, v := range vals {
		sum += v
	}
	return sum / float64(len(vals))
}

// SignalReport is the per-day and per-session reading of one signal.
type SignalReport struct {
	Name    string
	Day     map[string]float64
	Session map[string]float64
}

// Signals summarizes what the recorded samples can support.
func (m *Manager) Signals() []SignalReport {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	type agg struct {
		sum map[string]float64
		n   map[string]int
	}
	build := func(key func(signalSample) string) map[string]map[string]float64 {
		by := map[string]*agg{}
		for _, sample := range m.samples {
			bucket := key(sample)
			if bucket == "" {
				continue
			}
			item := by[sample.Name]
			if item == nil {
				item = &agg{sum: map[string]float64{}, n: map[string]int{}}
				by[sample.Name] = item
			}
			item.sum[bucket] += sample.Value
			item.n[bucket]++
		}
		out := map[string]map[string]float64{}
		for name, item := range by {
			out[name] = map[string]float64{}
			for bucket, n := range item.n {
				if n == 0 {
					continue
				}
				out[name][bucket] = item.sum[bucket] / float64(n)
			}
		}
		return out
	}
	days := build(func(s signalSample) string { return s.Day })
	sessions := build(func(s signalSample) string { return s.Session })
	names := []string{"correction_rate", "barge_in_rate", "reply_length", "time_to_first_audio", "tool_call_validity", "branch_success", "surface_check", "plugin_health"}
	var out []SignalReport
	for _, name := range names {
		if len(days[name]) == 0 && len(sessions[name]) == 0 {
			continue
		}
		out = append(out, SignalReport{Name: name, Day: days[name], Session: sessions[name]})
	}
	return out
}
