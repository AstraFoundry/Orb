package proactive

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"orb.local/core/domain"
	"orb.local/core/perception"
)

const (
	MonitorChunk       = 2 * time.Second
	AudioSampleRate    = 16000
	audioBytes         = 2 * AudioSampleRate * 2
	repeatCooldown     = 3 * time.Second
	maxWaitPlayback    = 30 * time.Second
	maxMonitorFailures = 3
)

type MonitorOptions struct {
	Repeat  bool
	Narrate bool
}

type Clip struct {
	PCM    []byte   // 16 kHz, mono PCM16 LE
	Images [][]byte // 1 fps, at most 720p
}

type MonitorRequest struct {
	ID          domain.TriggerID
	Instruction string
	Clip        Clip
}

type Evaluator interface {
	Evaluate(context.Context, MonitorRequest) (string, error)
}

// Narration fillers and perception wrappers, from Qwen-Live-Harness
// proactive/monitor-protocol.ts. Event evidence keeps the model's words.
var (
	narrationFiller = regexp.MustCompile(`(?i)^(?:好的|嗯+|收到(?:了)?|okay|ok|got\s+it)[\s，,。.!！?？、:：;；~～-]*`)
	narrationSeen   = regexp.MustCompile(`(?i)^(?:我(?:刚刚|刚才|现在)?(?:看到|看见|注意到|发现|听到|听见)(?:了)?|i\s+(?:can\s+)?(?:see|saw|hear|heard|noticed|notice|observed|observe))[\s，,。.!！?？、:：;；~～-]*`)
	narrationLead   = regexp.MustCompile(`^[\s，,。.!！?？、:：;；~～-]+`)
	narrationSpace  = regexp.MustCompile(`\s+`)
)

// ParseMonitorAction ports monitor-protocol.ts. narrate selects continuous
// narration ("always"): filler and perception wrappers are removed before
// duplicate suppression. A proposed function call has no execution capability
// and does not count as evidence of a cleared event.
func ParseMonitorAction(raw string, narrate bool) (text string, clear bool, err error) {
	action := strings.TrimSpace(raw)
	reply, isReply := strings.CutPrefix(action, "Reply:")
	proposal, isProposal := strings.CutPrefix(action, "Func_call:")
	switch {
	case action == "wait":
		return "", true, nil
	case isReply && strings.TrimSpace(reply) != "":
		text = strings.TrimSpace(reply)
		if narrate {
			text = normalizeNarration(text)
			if text == "" {
				return "", false, nil
			}
		}
		return clip(text, 500), false, nil
	case isProposal && strings.TrimSpace(proposal) != "":
		return "", false, nil
	default:
		return "", false, errors.New("monitor returned an invalid action")
	}
}

func normalizeNarration(value string) string {
	normalized := strings.TrimSpace(value)
	for range 4 {
		next := narrationLead.ReplaceAllString(narrationSeen.ReplaceAllString(narrationFiller.ReplaceAllString(normalized, ""), ""), "")
		if next == normalized {
			break
		}
		normalized = next
	}
	return strings.TrimSpace(narrationSpace.ReplaceAllString(normalized, " "))
}

func isMonitor(kind domain.TriggerKind) bool {
	return kind == domain.TriggerMonitorScreen || kind == domain.TriggerMonitorAudio
}

type frame struct {
	at   time.Time
	data []byte
}

// Media holds one current clip. The daemon feeds it from the authenticated
// host's microphone path and clears it when that path closes.
type Media struct {
	mu      sync.Mutex
	pcm     []byte
	audioAt time.Time
	frames  []frame
}

func (m *Media) Audio(pcm []byte, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.audioAt.IsZero() && at.Sub(m.audioAt) > 250*time.Millisecond {
		m.pcm = nil
	}
	if len(pcm) >= audioBytes {
		m.pcm = append(m.pcm[:0], pcm[len(pcm)-audioBytes:]...)
	} else {
		overflow := max(0, len(m.pcm)+len(pcm)-audioBytes)
		m.pcm = append(slices.Delete(m.pcm, 0, overflow), pcm...)
	}
	m.audioAt = at
}

func (m *Media) ClearAudio() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pcm, m.audioAt = nil, time.Time{}
}

func (m *Media) screen(data []byte, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.frames) > 0 {
		gap := at.Sub(m.frames[len(m.frames)-1].at)
		if gap < perception.LiveInterval {
			return
		}
		if gap > MonitorChunk {
			m.frames = nil
		}
	}
	if len(m.frames) == 2 {
		m.frames = m.frames[1:]
	}
	m.frames = append(m.frames, frame{at: at, data: slices.Clone(data)})
}

func (m *Media) take(now time.Time) (audio, vision Clip) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.pcm) == audioBytes && now.Sub(m.audioAt) <= time.Second {
		audio.PCM = m.pcm
		m.pcm = nil
	}
	if len(m.frames) == 2 && now.Sub(m.frames[1].at) <= MonitorChunk {
		vision.Images = [][]byte{m.frames[0].data, m.frames[1].data}
		m.frames = nil
	}
	return audio, vision
}

type monitorState struct {
	sync.Mutex
	generation Rule
	busy       bool
	failures   int
	armedAt    time.Time
}

func (s *Scheduler) RunMonitors(ctx context.Context, screen perception.Screen, media *Media, evaluator Evaluator) {
	if media == nil || evaluator == nil {
		return
	}
	state := make(map[domain.TriggerID]*monitorState)
	var workers sync.WaitGroup
	if screen != nil {
		workers.Go(func() { s.captureMonitorScreen(ctx, screen, media) })
	}
	defer workers.Wait()
	ticker := time.NewTicker(MonitorChunk)
	defer ticker.Stop()
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			now := s.Now()
			audio, vision := media.take(now)
			snapshot := s.Snapshot()
			for id, monitor := range state {
				rule := snapshot.Rules[id]
				if !rule.Trigger.Enabled || !isMonitor(rule.Trigger.Kind) {
					delete(state, id)
				} else if !monitor.sameGeneration(rule) {
					delete(state, id)
				}
			}
			for id, rule := range snapshot.Rules {
				if !rule.Trigger.Enabled || !isMonitor(rule.Trigger.Kind) {
					continue
				}
				monitor := state[id]
				if monitor == nil {
					state[id] = &monitorState{generation: rule, armedAt: now}
					continue
				}
				evidence := audio
				if rule.Trigger.Kind == domain.TriggerMonitorScreen {
					evidence = vision
				}
				if !monitor.admit(snapshot.Feed, rule, now, evidence) {
					continue
				}
				workers.Go(func() { s.evaluate(ctx, evaluator, monitor, rule, evidence) })
			}
		}
	}
}

func (s *Scheduler) captureMonitorScreen(ctx context.Context, screen perception.Screen, media *Media) {
	ticker := time.NewTicker(perception.LiveInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case at := <-ticker.C:
			hasScreenMonitor := false
			for _, rule := range s.Snapshot().Rules {
				if rule.Trigger.Enabled && rule.Trigger.Kind == domain.TriggerMonitorScreen {
					hasScreenMonitor = true
					break
				}
			}
			if !hasScreenMonitor {
				continue
			}
			capture, cancel := context.WithTimeout(ctx, perception.LiveInterval)
			data, err := screen.Snapshot(capture, perception.CaptureOptions{MaxHeight: perception.LiveHeight})
			cancel()
			if err == nil && len(data) != 0 {
				media.screen(data, at)
			}
		}
	}
}

func (m *monitorState) sameGeneration(rule Rule) bool {
	m.Lock()
	defer m.Unlock()
	return m.generation.Revision == rule.Revision
}

func (m *monitorState) admit(feed []domain.FeedItem, rule Rule, now time.Time, evidence Clip) bool {
	m.Lock()
	defer m.Unlock()
	if m.busy || now.Sub(m.armedAt) < MonitorChunk || (len(evidence.PCM) == 0 && len(evidence.Images) == 0) {
		return false
	}
	last := rule.Trigger.LastFired
	if now.Before(rule.CooldownUntil) || now.Sub(last) < repeatCooldown {
		return false
	}
	for _, item := range slices.Backward(feed) {
		if item.TriggerID == rule.Trigger.ID && item.CreatedAt.Equal(last) {
			if !item.Spoken && item.ResolvedAt.IsZero() && now.Sub(last) < maxWaitPlayback+repeatCooldown {
				return false
			}
			break
		}
	}
	m.busy = true
	return true
}

func (s *Scheduler) evaluate(ctx context.Context, evaluator Evaluator, m *monitorState, rule Rule, evidence Clip) {
	// busy stays set for the whole evaluation, including a panic in inference.
	// The monitor lock is not held while the model runs.
	defer func() {
		m.Lock()
		m.busy = false
		m.Unlock()
	}()
	evaluate, cancel := context.WithTimeout(ctx, 15*time.Second)
	instruction := fmt.Sprintf("Monitor this condition: %s\nIf a reply is warranted: %s", rule.Trigger.Spec, rule.Trigger.Instruction)
	if rule.Monitor.Narrate {
		instruction += "\nNarrate only meaningful changes, briefly and in the user's language."
	}
	raw, err := evaluator.Evaluate(evaluate, MonitorRequest{ID: rule.Trigger.ID, Instruction: instruction, Clip: evidence})
	cancel()
	if ctx.Err() != nil {
		return
	}
	m.Lock()
	defer m.Unlock()
	var summary string
	var clear bool
	if err == nil {
		summary, clear, err = ParseMonitorAction(raw, rule.Monitor.Narrate)
	}
	if err != nil {
		m.failures++
		if m.failures >= maxMonitorFailures {
			s.report(s.disableMonitor(ctx, rule))
		}
		return
	}
	m.failures = 0
	if rule.AwaitingClear {
		if clear {
			s.report(s.rearmMonitor(ctx, rule))
		}
		return
	}
	if summary == "" || (rule.Monitor.Narrate && summary == rule.Trigger.LastOutcome) {
		return
	}
	if err := s.fire(ctx, rule, s.Now(), summary, ""); err != nil {
		s.report(err)
		return
	}
}

func (s *Scheduler) rearmMonitor(ctx context.Context, expected Rule) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := expected.Trigger.ID
	if s.state.Rules[id] != expected {
		return nil
	}
	expected.AwaitingClear = false
	next := s.clone()
	next.Rules[id] = expected
	return s.save(ctx, next)
}

func (s *Scheduler) disableMonitor(ctx context.Context, expected Rule) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := expected.Trigger.ID
	if s.state.Rules[id] != expected {
		return nil
	}
	expected.Trigger.Enabled = false
	expected.Trigger.LastFired = s.Now()
	expected.Trigger.LastOutcome = "The monitor stopped after repeated evaluation errors."
	next := s.clone()
	next.Rules[id] = expected
	next.Feed = addFeed(next.Feed, expected.Trigger, expected.Trigger.LastOutcome, domain.FeedBrief)
	return s.save(ctx, next)
}
