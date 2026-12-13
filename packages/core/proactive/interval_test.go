package proactive

import (
	"testing"
	"time"

	"orb.local/core/domain"
)

func TestIntervalIsASchedule(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	next, err := nextFire(Rule{Trigger: domain.Trigger{Kind: domain.TriggerSchedule, Spec: "every 15m"}}, now, true)
	if err != nil {
		t.Fatal(err)
	}
	if !next.Equal(now.Add(15 * time.Minute)) {
		t.Fatalf("next %s", next)
	}
	if _, err := nextFire(Rule{Trigger: domain.Trigger{Kind: domain.TriggerSchedule, Spec: "every 10s"}}, now, true); err == nil {
		t.Fatal("sub-minute interval was accepted")
	}
}
