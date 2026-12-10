package goal

import (
	"testing"

	"orb.local/core/domain"
)

func TestFollowUpsLeaveOutTheOpeningRequestAndThisGoalsComments(t *testing.T) {
	requests := []domain.GoalRequest{
		{Text: "Fix the upload race."},
		{Text: "Also add a regression test.", Conversation: "voice-1"},
		{Text: "Like this, please.", Conversation: "goal:g1"},
		{Text: "Track the ACP outage too.", Conversation: "post:p9"},
		{Text: "The user wrote on goal g1. Reply as Orb."},
		{Text: "  "},
	}
	got := FollowUps("g1", requests)
	if len(got) != 2 || got[0].Text != "Also add a regression test." || got[1].Text != "Track the ACP outage too." {
		t.Fatalf("follow-ups = %+v", got)
	}
	if kind, id := FollowUpSource(got[1]); kind != "post" || id != "p9" {
		t.Fatalf("source = %s %s", kind, id)
	}
	if kind, _ := FollowUpSource(got[0]); kind != "" {
		t.Fatalf("a conversation has no source, got %s", kind)
	}
}
