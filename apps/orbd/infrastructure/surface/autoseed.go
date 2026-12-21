package surface

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"orb.local/core/editorial"
)

// Like the alert budget, this is local research metadata, never a fetchable
// URL. The journal exposes no general meta accessor. Reset and forget clear
// research_checks, so record the opt-out after SetProfile under the same lock.
const (
	seedCheck  = "reader:auto-seed"
	seedOptOut = "opted-out"
)

func seedDigest(p editorial.Profile, text string) string {
	return editorial.Key(text + "\x00" + p.Instructions + "\x00" + strings.Join(p.Interests, "\x00"))
}

func (s *Store) seedStateLocked() (string, error) {
	last, _, err := s.options.Journal.LastCheck(seedCheck)
	if err != nil {
		return "", fmt.Errorf("read feed seed state: %w", err)
	}
	return last, nil
}

// seedLocked keeps the caller's revision. SetProfile checks it in the same
// transaction as the write, including when USER.md was slow to read.
func (s *Store) seedLocked(p editorial.Profile, text, last string) (editorial.Profile, bool, error) {
	db := s.options.Journal
	if last != "" && last == seedDigest(p, text) {
		return p, false, nil
	}
	plan := editorial.PlanAutoSeed(p, text, last == seedOptOut)
	if !plan.Seeded {
		return p, false, nil
	}
	p.Sources = plan.Sources
	// Never replace explicit interests, even if the reader already has six.
	p.Interests = slices.Clone(p.Interests)
	for _, topic := range plan.Interests {
		if len(p.Interests) >= 6 {
			break
		}
		if !slices.ContainsFunc(p.Interests, func(i string) bool { return strings.EqualFold(i, topic) }) {
			p.Interests = append(p.Interests, topic)
		}
	}
	next, err := db.SetProfile(p, false)
	if err != nil {
		return next, false, err
	}
	if err := db.RecordCheck(seedCheck, seedDigest(next, text), time.Now()); err != nil {
		return next, true, fmt.Errorf("record feed seed digest: %w", err)
	}
	slog.Info("feed seeded", "topics", len(plan.MatchedTopics), "sources", len(plan.Sources))
	return next, true, nil
}

func (s *Store) seedForScan(p editorial.Profile, read func() string) (editorial.Profile, error) {
	s.mu.Lock()
	last, err := s.seedStateLocked()
	s.mu.Unlock()
	if err != nil || last == seedOptOut {
		return p, err
	}
	text := read()
	s.mu.Lock()
	defer s.mu.Unlock()
	next, seeded, err := s.seedLocked(p, text, last)
	if errors.Is(err, editorial.ErrConflict) {
		// A preference save already scheduled a fresh scan. Do not use stale grants.
		return p, nil
	}
	if seeded {
		s.preferencesChanged(next)
	}
	return next, err
}

func hasCustomInstructions(p editorial.Profile) bool {
	return strings.TrimSpace(p.Instructions) != "" && !editorial.IsDefaultInstructions(p.Instructions)
}

// savePreferencesLocked folds an instruction edit and any new grants into
// one revision. Clearing an existing grant is never an instruction edit.
func (s *Store) savePreferencesLocked(p editorial.Profile, reset bool) (editorial.Profile, error) {
	db := s.options.Journal
	optIn := false
	if !reset && !p.Paused && len(p.Sources) == 0 && (p.Action == "" || p.Action == "refresh") && hasCustomInstructions(p) {
		current, err := db.Profile()
		if err != nil {
			return p, err
		}
		if len(current.Sources) == 0 && current.Instructions != p.Instructions {
			last, err := s.seedStateLocked()
			if err != nil {
				return p, err
			}
			if last == seedOptOut {
				optIn = true
				last = ""
			}
			if next, seeded, err := s.seedLocked(p, "", last); seeded || err != nil {
				return next, err
			}
		}
	}
	next, err := db.SetProfile(p, reset)
	// A style-only edit can opt back in before there is a matching topic.
	if err == nil && optIn {
		if err := db.RecordCheck(seedCheck, seedDigest(next, ""), time.Now()); err != nil {
			return next, fmt.Errorf("record feed seed digest: %w", err)
		}
	}
	if err == nil && (reset || p.Action == "forget") {
		if err := db.RecordCheck(seedCheck, seedOptOut, time.Now()); err != nil {
			return next, fmt.Errorf("record feed opt-out: %w", err)
		}
	}
	return next, err
}

// USER.md stays in local matching. Explicit Feed preferences apply to
// catalog sources just as they do to manually granted sources.
func (s *Store) draftContext(snap editorial.Snapshot, src, language, text string) ([]byte, error) {
	if hasCustomInstructions(snap.Profile) || len(snap.Profile.MutedTopics) > 0 ||
		!slices.ContainsFunc(editorial.Catalog(), func(c editorial.CatalogSource) bool { return c.URL == src }) {
		return contextFor(snap, src, language, text)
	}
	s.mu.Lock()
	last, err := s.seedStateLocked()
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if last != "" && last != seedOptOut {
		snap.Plan.Rules = nil
		snap.Profile.Interests = editorial.ExtractTopics(strings.Join(snap.Profile.Interests, "\n"))
	}
	return contextFor(snap, src, language, text)
}
