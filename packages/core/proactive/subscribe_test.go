package proactive

import (
	"errors"
	"testing"

	"orb.local/core/domain"
)

func TestSubscriptionsAreTheAgentsOwn(t *testing.T) {
	s, store, _ := setup(t)
	user, err := s.Create(t.Context(), Rule{Trigger: domain.Trigger{Kind: domain.TriggerSchedule, Spec: "0 9 * * *", Name: "Mine", Instruction: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	digest, err := s.Subscribe(t.Context(), domain.TriggerSchedule, "30 8 * * *", "Daily digest", "Report what changed in the goals in play.")
	if err != nil {
		t.Fatal(err)
	}
	if !digest.Enabled || !digest.ByOrb || digest.NextFire.IsZero() {
		t.Fatalf("digest = %+v", digest)
	}
	if !store.state.Rules[digest.ID].Subscription {
		t.Fatal("the subscription mark was not saved")
	}
	if _, err := s.Subscribe(t.Context(), domain.TriggerMonitorScreen, "x", "Watch", "y"); !errors.Is(err, ErrSubscription) {
		t.Fatal("a screen monitor was accepted as a subscription")
	}
	if err := s.Unsubscribe(t.Context(), user.ID); !errors.Is(err, ErrSubscription) {
		t.Fatal("the agent removed the user's trigger")
	}
	if got := s.Subscriptions(); len(got) != 1 || got[0].ID != digest.ID {
		t.Fatalf("subscriptions = %+v", got)
	}
	if err := s.Unsubscribe(t.Context(), digest.ID); err != nil {
		t.Fatal(err)
	}
	if len(s.Subscriptions()) != 0 {
		t.Fatal("unsubscribe left the subscription")
	}
}
