package plugin

import (
	"testing"
	"time"

	"orb.local/core/domain"
)

func TestDecidePolicy(t *testing.T) {
	base := Proposal{Passed: true, UserAsked: true, Mode: domain.SelfImproveAsk}
	if d, why := Decide(base); d != ProposalAsk || why != "" {
		t.Fatalf("ask: %v %s", d, why)
	}
	base.Mode = domain.SelfImproveAuto
	if d, _ := Decide(base); d != ProposalShip {
		t.Fatalf("auto user-asked ships, got %v", d)
	}
	base.NewPlugin = true
	if d, _ := Decide(base); d != ProposalAsk {
		t.Fatalf("new plugin is asked, got %v", d)
	}
	base.NewPlugin = false
	base.NewPermission = true
	if d, _ := Decide(base); d != ProposalAsk {
		t.Fatalf("new permission is asked, got %v", d)
	}
	own := Proposal{Passed: true, Initiative: true, Mode: domain.SelfImproveOff}
	if d, _ := Decide(own); d != ProposalRefuse {
		t.Fatalf("off refuses initiative, got %v", d)
	}
	own.Mode = domain.SelfImproveAuto
	own.ProposalsToday = ProposalsPerDay
	if d, why := Decide(own); d != ProposalRefuse || why == "" {
		t.Fatalf("cap: %v %s", d, why)
	}
	own.ProposalsToday = 0
	own.Proactive = true
	if d, why := Decide(own); d != ProposalRefuse || why == "" {
		t.Fatalf("proactive: %v %s", d, why)
	}
	own.Proactive = false
	own.Evidence = "corrections:2"
	own.DeclinedEvidence = "corrections:2"
	if d, _ := Decide(own); d != ProposalRefuse {
		t.Fatalf("same evidence after not-now, got %v", d)
	}
	own.Evidence = "corrections:4"
	if d, _ := Decide(own); d != ProposalShip {
		t.Fatalf("changed evidence under auto ships, got %v", d)
	}
	own.Passed = false
	if d, _ := Decide(own); d != ProposalRefuse {
		t.Fatalf("failed eval, got %v", d)
	}
}

func TestRegressionAndWindow(t *testing.T) {
	if !Regressed(0.10, 0.13, 0, LowerBetter) {
		t.Fatal("30% worse correction rate should regress")
	}
	if Regressed(0.10, 0.11, 0, LowerBetter) {
		t.Fatal("10% worse is inside the bar")
	}
	if !Regressed(0.80, 0.60, 0, HigherBetter) {
		t.Fatal("tool validity drop should regress")
	}
	if !Regressed(170, 100, 180, CloserBetter) {
		t.Fatal("reply length moved away from the stage")
	}
	start := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	if !WindowOpen(start, start.Add(time.Hour), WatchTurns) {
		t.Fatal("an hour is still inside 24h")
	}
	if !WindowOpen(start, start.Add(WatchFor+time.Hour), WatchTurns-1) {
		t.Fatal("30 turns outlast a day")
	}
	if WindowOpen(start, start.Add(WatchFor+time.Hour), WatchTurns) {
		t.Fatal("both bounds elapsed")
	}
}
