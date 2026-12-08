package surface

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"orb.local/core/domain"
	contract "orb.local/core/surface"
)

func TestDecisionAnswerRunsActionOnce(t *testing.T) {
	store := testStore(t, t.TempDir(), StoreOptions{})
	var calls []string
	server := &Server{Store: store, Token: "host-token", Context: context.Background(), OnAsk: func(_ context.Context, _ Target, askID, value string) (bool, error) {
		calls = append(calls, askID+":"+value)
		return true, nil
	}}
	event, ok := proactiveNotice(domain.FeedItem{
		ID: "perm-1", Kind: domain.FeedNeedsYou, Title: "Allow the write",
		Actions: []domain.FeedAction{
			{ID: "deny", Label: "Deny"},
			{ID: "allow", Label: "Allow", Kind: domain.FeedApprove, Primary: true},
		},
	})
	if !ok {
		t.Fatal("notice skipped")
	}
	detail, err := (&PostComposer{Store: store}).Compose(context.Background(), event)
	if err != nil {
		t.Fatal(err)
	}
	path := "/surface/posts/" + detail.Target.ID + "/answers/" + DecisionAskID
	out := serve(server, http.MethodPost, path, `{"value":"allow"}`, "host-token")
	var answer contract.AskAnswer
	if err := json.Unmarshal(out.Body.Bytes(), &answer); out.Code != http.StatusOK || err != nil ||
		answer.Status != contract.AnswerSettled || answer.Value != "allow" {
		t.Fatalf("answer: %d %s %v", out.Code, out.Body, err)
	}
	again := serve(server, http.MethodPost, path, `{"value":"allow"}`, "host-token")
	if again.Code != http.StatusOK {
		t.Fatalf("repeat: %d %s", again.Code, again.Body)
	}
	if len(calls) != 1 || calls[0] != DecisionAskID+":allow" {
		t.Fatalf("action calls = %v", calls)
	}
	conflict := serve(server, http.MethodPost, path, `{"value":"deny"}`, "host-token")
	if conflict.Code != http.StatusConflict {
		t.Fatalf("other choice: %d %s", conflict.Code, conflict.Body)
	}
	if len(calls) != 1 {
		t.Fatalf("acted again: %v", calls)
	}
}

func TestDecisionDraftDoesNotAct(t *testing.T) {
	store := testStore(t, t.TempDir(), StoreOptions{})
	acted := false
	server := &Server{Store: store, Token: "host-token", Context: context.Background(), OnAsk: func(context.Context, Target, string, string) (bool, error) {
		acted = true
		return true, nil
	}}
	detail, err := (&PostComposer{Store: store}).Compose(context.Background(), ComposeEvent{
		ID: "1", TopicKey: "feed:item-1", Headline: "Check CI", Text: "Each morning.",
		Kind: domain.PostIdea, Rank: domain.FeedQuiet,
		Ask: &ComposeAsk{ID: DecisionAskID, Recommend: "arm", Options: []AskOption{{Value: "arm", Label: "Arm"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	out := serve(server, http.MethodPost, "/surface/posts/"+detail.Target.ID+"/answers/"+DecisionAskID, `{"value":"arm","status":"draft"}`, "host-token")
	if out.Code != http.StatusOK || acted {
		t.Fatalf("draft acted=%v %d %s", acted, out.Code, out.Body)
	}
}
