package runtime

import (
	"testing"

	"orb.local/core/domain"
	contract "orb.local/core/surface"
	"orb.local/orbd/infrastructure/surface"
)

func TestExternalResolveSettlesDecisionAsk(t *testing.T) {
	store, err := surface.NewStore(t.TempDir(), surface.StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	source := []byte(`<post topic="feed:item-9" kind="brief" rank="blocking"><headline>Allow the write</headline><ask id="decision" recommend="allow"><option value="allow">Allow</option><option value="deny">Deny</option></ask></post>`)
	if _, err := store.PutTopicPost("feed:item-9", source, ""); err != nil {
		t.Fatal(err)
	}
	settler := &feedSettler{store: store}
	settler.Note("item-9", "")
	settler.Note("item-9", "allow")
	settler.Note("item-9", "")
	settler.Flush()
	detail, err := store.PostByTopic("feed:item-9")
	if err != nil {
		t.Fatal(err)
	}
	answer := detail.Answers[surface.DecisionAskID]
	if answer.Status != contract.AnswerSettled || answer.Value != "allow" || answer.Note != "Done." {
		t.Fatalf("answer = %+v", answer)
	}
}

func TestDismissSettleThenChosenValue(t *testing.T) {
	store, err := surface.NewStore(t.TempDir(), surface.StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	source := []byte(`<post topic="feed:item-3" kind="idea" rank="quiet"><headline>Arm the check</headline><ask id="decision" recommend="arm"><option value="arm">Arm</option></ask></post>`)
	if _, err := store.PutTopicPost("feed:item-3", source, ""); err != nil {
		t.Fatal(err)
	}
	settler := &feedSettler{store: store}
	settler.Note(domain.FeedID("item-3"), "")
	settler.Flush()
	detail, err := store.PostByTopic("feed:item-3")
	if err != nil {
		t.Fatal(err)
	}
	if detail.Answers[surface.DecisionAskID].Status != contract.AnswerSettled || detail.Answers[surface.DecisionAskID].Value != "" {
		t.Fatalf("dismiss = %+v", detail.Answers[surface.DecisionAskID])
	}
	settler.Note(domain.FeedID("item-3"), "arm")
	settler.Flush()
	detail, err = store.PostByTopic("feed:item-3")
	if err != nil {
		t.Fatal(err)
	}
	if detail.Answers[surface.DecisionAskID].Value != "arm" {
		t.Fatalf("filled = %+v", detail.Answers[surface.DecisionAskID])
	}
}
