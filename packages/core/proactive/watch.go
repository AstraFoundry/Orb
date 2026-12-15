package proactive

import (
	"context"
	"errors"
	"time"

	"orb.local/core/domain"
)

func (s *Scheduler) runWatches(ctx context.Context) {
	ticker := time.NewTicker(s.WatchEvery)
	defer ticker.Stop()
	for ctx.Err() == nil {
		s.report(s.pollWatches(ctx))
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
}

func (s *Scheduler) pollWatches(ctx context.Context) error {
	var errs error
	for id, rule := range s.Snapshot().Rules {
		tr := rule.Trigger
		if !tr.Enabled || s.Allowed != nil && !s.Allowed(tr.ID) || (tr.Kind != domain.TriggerWatchURL && tr.Kind != domain.TriggerWatchPath) {
			continue
		}
		hash, excerpt, err := s.Watcher.Fingerprint(ctx, tr.Kind, tr.Spec)
		switch {
		case err != nil:
			errs = errors.Join(errs, err)
		case hash == "" || hash == rule.Fingerprint:
		case rule.Fingerprint == "":
			s.mu.Lock()
			if s.state.Rules[id] == rule {
				next := s.clone()
				rule.Fingerprint = hash
				next.Rules[id] = rule
				errs = errors.Join(errs, s.save(ctx, next))
			}
			s.mu.Unlock()
		default:
			errs = errors.Join(errs, s.fire(ctx, rule, s.Now(), excerpt, hash))
		}
	}
	return errs
}
