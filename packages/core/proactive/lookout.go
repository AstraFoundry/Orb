package proactive

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"orb.local/core/domain"
)

// LookoutObservation is a candidate finding backed by session evidence.
type LookoutObservation struct {
	TopicKey    string
	GoalID      domain.GoalID
	Title       string
	Summary     string
	Why         string
	Evidence    []domain.EvidenceRef
	Fingerprint string
}

// LookoutSource inspects existing state through read-only operations.
type LookoutSource interface {
	Inspect(ctx context.Context) ([]LookoutObservation, error)
}

// LookoutIdea is a quiet proposal for the feed composer.
type LookoutIdea struct {
	ID         string
	TopicKey   string
	GoalID     domain.GoalID
	Title      string
	Summary    string
	Why        string
	Evidence   []domain.EvidenceRef
	Kind       domain.PostKind
	Rank       domain.FeedRank
	ObservedAt time.Time
}

type LookoutConfig struct {
	Source   LookoutSource
	Enabled  func() bool
	Emit     func(context.Context, LookoutIdea) error
	Interval time.Duration
	Cooldown time.Duration
	Now      func() time.Time
	OnError  func(error)
}

// Lookout periodically turns verified observations into idea cards.
type Lookout struct {
	cfg     LookoutConfig
	mu      sync.Mutex
	emitted map[string]time.Time
}

func NewLookout(cfg LookoutConfig) (*Lookout, error) {
	if cfg.Source == nil || cfg.Emit == nil {
		return nil, errors.New("lookout requires an inspection source and idea emitter")
	}
	if cfg.Interval <= 0 {
		cfg.Interval = 15 * time.Minute
	}
	if cfg.Cooldown <= 0 {
		cfg.Cooldown = 2 * time.Hour
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Lookout{cfg: cfg, emitted: make(map[string]time.Time)}, nil
}

// RunOnce inspects the source once and returns inspection or emission errors.
// Invalid observations are reported through OnError and skipped.
func (l *Lookout) RunOnce(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cfg.Enabled != nil && !l.cfg.Enabled() {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	observations, err := l.cfg.Source.Inspect(ctx)
	if err != nil {
		return fmt.Errorf("inspect lookout source: %w", err)
	}
	now := l.cfg.Now()
	maps.DeleteFunc(l.emitted, func(_ string, expires time.Time) bool { return !now.Before(expires) })
	seen := make(map[string]bool, len(observations))
	var emitErr error
	for _, observation := range observations {
		if err := ctx.Err(); err != nil {
			return errors.Join(emitErr, err)
		}
		if err := validateLookoutObservation(observation); err != nil {
			l.report(err)
			continue
		}
		idea := lookoutIdea(observation, now)
		if _, coolingDown := l.emitted[idea.ID]; seen[idea.ID] || coolingDown {
			continue
		}
		seen[idea.ID] = true
		idea.Evidence = slices.Clone(idea.Evidence)
		for i := range idea.Evidence {
			idea.Evidence[i].FilePaths = slices.Clone(idea.Evidence[i].FilePaths)
		}
		if err := l.cfg.Emit(ctx, idea); err != nil {
			emitErr = errors.Join(emitErr, fmt.Errorf("emit lookout idea %s: %w", idea.ID, err))
			continue
		}
		l.emitted[idea.ID] = l.cfg.Now().Add(l.cfg.Cooldown)
	}
	return emitErr
}

// SetInterval changes how often Run patrols. The next tick uses it.
func (l *Lookout) SetInterval(d time.Duration) {
	if l == nil || d <= 0 {
		return
	}
	l.mu.Lock()
	l.cfg.Interval = d
	l.mu.Unlock()
}

func (l *Lookout) interval() time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cfg.Interval <= 0 {
		return 15 * time.Minute
	}
	return l.cfg.Interval
}

// Run starts the patrol on the first tick and stops when ctx is canceled.
func (l *Lookout) Run(ctx context.Context) {
	timer := time.NewTimer(l.interval())
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			err := l.RunOnce(ctx)
			if ctx.Err() == nil {
				l.report(err)
			}
			timer.Reset(l.interval())
		}
	}
}

func (l *Lookout) report(err error) {
	if err != nil && l.cfg.OnError != nil {
		l.cfg.OnError(err)
	}
}

func validateLookoutObservation(o LookoutObservation) error {
	if strings.TrimSpace(o.TopicKey) == "" || strings.TrimSpace(o.Title) == "" ||
		strings.TrimSpace(o.Summary) == "" || strings.TrimSpace(o.Why) == "" || len(o.Evidence) == 0 {
		return errors.New("lookout observation requires a topic, title, summary, why, and evidence")
	}
	for i, ref := range o.Evidence {
		session := string(ref.SessionID)
		if session == "" || strings.TrimSpace(session) != session || ref.EntryStart < 0 || ref.EntryEnd < ref.EntryStart {
			return fmt.Errorf("lookout observation has an invalid evidence reference at index %d", i)
		}
	}
	return nil
}

func lookoutIdea(o LookoutObservation, now time.Time) LookoutIdea {
	fingerprint := o.Fingerprint
	if fingerprint == "" {
		fingerprint = lookoutHash(o.TopicKey, o.Title, o.Summary)
	}
	return LookoutIdea{
		ID: "lookout-" + lookoutHash(o.TopicKey, fingerprint), TopicKey: o.TopicKey,
		GoalID: o.GoalID, Title: o.Title, Summary: o.Summary, Why: o.Why, Evidence: o.Evidence,
		Kind: domain.PostIdea, Rank: domain.FeedQuiet, ObservedAt: now,
	}
}

func lookoutHash(parts ...string) string {
	var data []byte
	for _, part := range parts {
		data = strconv.AppendQuote(data, part)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
