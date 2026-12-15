package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	contract "orb.local/core/surface"
	"orb.local/core/task"
	"orb.local/orbd/infrastructure/surface"
)

type recordedSubmit struct {
	objective string
	opts      task.SubmitOptions
}

func (s *recordedSubmit) Submit(_ context.Context, objective string, _ task.Origin, opts task.SubmitOptions) (task.Task, error) {
	s.objective = objective
	s.opts = opts
	return task.Task{ID: "reply-task"}, nil
}

func TestReplyRoutingIgnoresMentions(t *testing.T) {
	store, err := surface.NewStore(t.TempDir(), surface.StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	post := `<post goal="goal-pay" topic="pay"><headline>Retry</headline><why>The flake is in the retry.</why></post>`
	if _, err := store.CreateDocument(surface.Target{Kind: contract.Post, ID: "post-pay"}, []byte(post)); err != nil {
		t.Fatal(err)
	}
	recorded := &recordedSubmit{}
	server := &surface.Server{
		Store: store, Token: "host-token",
		OnReply: surfaceReplyHandler(recorded, store, nil, nil),
	}

	comment, _ := json.Marshal(map[string]any{"delegate": true, "text": "Please verify @claude before merge."})
	req := httptest.NewRequest(http.MethodPost, "/surface/posts/post-pay/comments", bytes.NewReader(comment))
	req.Header.Set("Authorization", "Bearer host-token")
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("comment: %d %s", rec.Code, rec.Body)
	}
	if recorded.opts.Agent != "" {
		t.Fatalf("mention pinned an agent: %+v", recorded.opts)
	}
	if strings.Contains(recorded.objective, "goal=") || !strings.Contains(recorded.objective, "post=post-pay") ||
		!strings.Contains(recorded.objective, "comment=") || !strings.Contains(recorded.objective, "explicitly requested work") {
		t.Fatalf("comment objective: %s", recorded.objective)
	}

	if _, err := store.CreateDocument(surface.Target{Kind: contract.Goal, ID: "goal-pay"}, []byte("<goal><headline>Payment verification</headline></goal>")); err != nil {
		t.Fatal(err)
	}
	review, _ := json.Marshal(map[string]string{"text": "@codex please review this against its evidence."})
	req = httptest.NewRequest(http.MethodPost, "/surface/goals/goal-pay/reviews", bytes.NewReader(review))
	req.Header.Set("Authorization", "Bearer host-token")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("review: %d %s", rec.Code, rec.Body)
	}
	if recorded.opts.Agent != "" {
		t.Fatalf("review pinned an agent: %+v", recorded.opts)
	}
	for _, phrase := range []string{"goal=goal-pay", "read-only", "depth 1", "You choose the reviewer"} {
		if !strings.Contains(recorded.objective, phrase) {
			t.Fatalf("review objective %q missing from %s", phrase, recorded.objective)
		}
	}
}
