package proactive

import (
	"context"
	"errors"
	"slices"
	"strings"

	"orb.local/core/domain"
)

// Subscriptions are triggers the Main Agent arms for itself (ADR 024): a
// daily digest of the goals in play, a watch on a folder a goal depends on,
// a note when a session finishes. The agent decides to subscribe and to
// unsubscribe; the user sees them on the Triggers page and may remove them.

// SubscriptionKinds are what the agent may subscribe to. Screen and audio
// monitors stay the user's to set.
var SubscriptionKinds = []domain.TriggerKind{
	domain.TriggerSchedule, domain.TriggerSession, domain.TriggerWatchPath, domain.TriggerWatchURL,
}

// MaxSubscriptions caps how many subscriptions the agent keeps at once.
const MaxSubscriptions = 8

// ErrSubscription is a subscription the scheduler refuses; its text is for
// the agent.
var ErrSubscription = errors.New("subscription refused")

// Subscribe arms a subscription the agent asked for.
func (s *Scheduler) Subscribe(ctx context.Context, kind domain.TriggerKind, spec, name, instruction string) (domain.Trigger, error) {
	if !slices.Contains(SubscriptionKinds, kind) {
		return domain.Trigger{}, errors.Join(ErrSubscription, errors.New("subscribe to a schedule, a session event, a path or a URL"))
	}
	if len(s.Subscriptions()) >= MaxSubscriptions {
		return domain.Trigger{}, errors.Join(ErrSubscription, errors.New("you hold the most subscriptions allowed; unsubscribe from one first"))
	}
	rule := Rule{
		Trigger: domain.Trigger{Kind: kind, Spec: strings.TrimSpace(spec), Name: clip(strings.TrimSpace(name), 60),
			Instruction: strings.TrimSpace(instruction), ByOrb: true},
		Subscription: true,
	}
	tr, err := s.create(ctx, rule, true)
	if err != nil {
		return domain.Trigger{}, errors.Join(ErrSubscription, err)
	}
	return tr, nil
}

// Unsubscribe removes one of the agent's subscriptions; it never removes a
// trigger the user set.
func (s *Scheduler) Unsubscribe(ctx context.Context, id domain.TriggerID) error {
	s.mu.Lock()
	rule, ok := s.state.Rules[id]
	s.mu.Unlock()
	if !ok || !rule.Subscription {
		return errors.Join(ErrSubscription, errors.New("no subscription of yours has that id"))
	}
	return s.Delete(ctx, id)
}

// Subscriptions lists the agent's subscriptions, oldest first.
func (s *Scheduler) Subscriptions() []domain.Trigger {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []domain.Trigger
	for _, rule := range s.state.Rules {
		if rule.Subscription {
			out = append(out, rule.Trigger)
		}
	}
	slices.SortFunc(out, func(a, b domain.Trigger) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out
}
