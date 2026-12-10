package surface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"orb.local/core/domain"
	contract "orb.local/core/surface"
)

func serve(handler http.Handler, method, path, body, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	out := httptest.NewRecorder()
	handler.ServeHTTP(out, req)
	return out
}

func TestSurfaceHTTPAndWebSocket(t *testing.T) {
	store := testStore(t, t.TempDir(), StoreOptions{})
	target := Target{Kind: contract.Goal, ID: "goal-a"}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	server := &Server{Store: store, Token: "host-token", Context: ctx}
	if out := serve(server, "GET", "/surface/goals", "", ""); out.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET: %d %s", out.Code, out.Body)
	}
	if out := serve(server, "GET", "/surface/goals?token=host-token", "", ""); out.Code != http.StatusOK || strings.TrimSpace(out.Body.String()) != "[]" {
		t.Fatalf("empty list: %d %s", out.Code, out.Body)
	}
	endpoint := httptest.NewServer(server)
	defer endpoint.Close()
	wsURL := "ws" + strings.TrimPrefix(endpoint.URL, "http") + "/surface/ws"
	if conn, res, err := websocket.Dial(ctx, wsURL, nil); err == nil || res == nil || res.StatusCode != http.StatusUnauthorized {
		if conn != nil {
			conn.CloseNow()
		}
		t.Fatalf("unauthenticated WebSocket: %v %v", res, err)
	}
	conn, _, err := websocket.Dial(ctx, wsURL+"?token=host-token", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	create(t, store, target, goalXML)
	var update Update
	if err := wsjson.Read(ctx, conn, &update); err != nil || update.Target != target || update.Type != "document" {
		t.Fatalf("live update: %+v %v", update, err)
	}
	out := serve(server, "GET", "/surface/goals/goal-a", "", "host-token")
	var detail Detail
	if err := json.Unmarshal(out.Body.Bytes(), &detail); out.Code != http.StatusOK || err != nil || detail.Headline != "Goal" || len(detail.Document.Blocks) != 2 {
		t.Fatalf("detail: %d %s %v", out.Code, out.Body, err)
	}
	if err := store.WriteAsset(target, "assets/widget.html", []byte("<p>Measurements</p>")); err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []string{"assets", "sandbox"} {
		out := serve(server, "GET", "/surface/"+prefix+"/goals/goal-a/widget.html", "", "host-token")
		if out.Code != http.StatusOK || out.Header().Get("Content-Security-Policy") != assetCSP ||
			out.Header().Get("Content-Type") != "text/html; charset=utf-8" {
			t.Fatalf("asset %s: %d %v", prefix, out.Code, out.Header())
		}
	}
}

func TestSoftDeleteRoute(t *testing.T) {
	dir := t.TempDir()
	store := testStore(t, dir, StoreOptions{})
	create(t, store, Target{Kind: contract.Post, ID: "post-a"}, postXML)
	create(t, store, Target{Kind: contract.Goal, ID: "goal-a"}, goalXML)
	server := &Server{Store: store, Token: "host-token"}
	if out := serve(server, http.MethodDelete, "/surface/posts/post-a", "", "host-token"); out.Code != http.StatusOK {
		t.Fatalf("delete post: %d %s", out.Code, out.Body)
	}
	if out := serve(server, http.MethodDelete, "/surface/goals/goal-a", "", "host-token"); out.Code != http.StatusOK {
		t.Fatalf("delete goal: %d %s", out.Code, out.Body)
	}
	if out := serve(server, http.MethodGet, "/surface/posts", "", "host-token"); out.Code != http.StatusOK || strings.TrimSpace(out.Body.String()) != "[]" {
		t.Fatalf("post list after delete: %d %s", out.Code, out.Body)
	}
	if out := serve(server, http.MethodGet, "/surface/goals", "", "host-token"); out.Code != http.StatusOK || strings.TrimSpace(out.Body.String()) != "[]" {
		t.Fatalf("goal list after delete: %d %s", out.Code, out.Body)
	}
	reopened := &Server{Store: testStore(t, dir, StoreOptions{}), Token: "host-token"}
	if out := serve(reopened, http.MethodGet, "/surface/posts", "", "host-token"); out.Code != http.StatusOK || strings.TrimSpace(out.Body.String()) != "[]" {
		t.Fatalf("post list after reopen: %d %s", out.Code, out.Body)
	}
	if out := serve(reopened, http.MethodGet, "/surface/goals", "", "host-token"); out.Code != http.StatusOK || strings.TrimSpace(out.Body.String()) != "[]" {
		t.Fatalf("goal list after reopen: %d %s", out.Code, out.Body)
	}
	if out := serve(reopened, http.MethodPost, "/surface/posts/post-a/restore", "", "host-token"); out.Code != http.StatusOK {
		t.Fatalf("restore post: %d %s", out.Code, out.Body)
	}
	if out := serve(reopened, http.MethodPost, "/surface/goals/goal-a/restore", "", "host-token"); out.Code != http.StatusOK {
		t.Fatalf("restore goal: %d %s", out.Code, out.Body)
	}
	if out := serve(reopened, http.MethodGet, "/surface/posts", "", "host-token"); out.Code != http.StatusOK || !strings.Contains(out.Body.String(), "post-a") {
		t.Fatalf("post list after restore: %d %s", out.Code, out.Body)
	}
	if out := serve(reopened, http.MethodGet, "/surface/goals", "", "host-token"); out.Code != http.StatusOK || !strings.Contains(out.Body.String(), "goal-a") {
		t.Fatalf("goal list after restore: %d %s", out.Code, out.Body)
	}
}

func TestSurfaceArchiveRoutes(t *testing.T) {
	store := testStore(t, t.TempDir(), StoreOptions{})
	create(t, store, Target{Kind: contract.Post, ID: "post-a"}, postXML)
	create(t, store, Target{Kind: contract.Goal, ID: "goal-a"}, goalXML)
	server := &Server{Store: store, Token: "host-token"}
	for _, path := range []string{"/surface/posts/post-a/archive", "/surface/goals/goal-a/archive"} {
		if out := serve(server, http.MethodPost, path, "", "host-token"); out.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, out.Code, out.Body)
		}
	}
	if out := serve(server, http.MethodGet, "/surface/posts", "", "host-token"); strings.TrimSpace(out.Body.String()) != "[]" {
		t.Fatalf("post list after archive: %s", out.Body)
	}
	if out := serve(server, http.MethodGet, "/surface/goals", "", "host-token"); !strings.Contains(out.Body.String(), `"status":"archived"`) {
		t.Fatalf("goal list after archive: %s", out.Body)
	}
	for _, path := range []string{"/surface/posts?archived=1", "/surface/goals?archived=1"} {
		if out := serve(server, http.MethodGet, path, "", "host-token"); !strings.Contains(out.Body.String(), "-a") {
			t.Fatalf("%s: %s", path, out.Body)
		}
	}
	if out := serve(server, http.MethodGet, "/surface/goals/goal-a/archive", "", "host-token"); out.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET archive: %d", out.Code)
	}
	for _, path := range []string{"/surface/posts/post-a/unarchive", "/surface/goals/goal-a/unarchive"} {
		if out := serve(server, http.MethodPost, path, "", "host-token"); out.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, out.Code, out.Body)
		}
	}
	if out := serve(server, http.MethodGet, "/surface/posts", "", "host-token"); !strings.Contains(out.Body.String(), "post-a") {
		t.Fatalf("post list after unarchive: %s", out.Body)
	}
	if out := serve(server, http.MethodGet, "/surface/posts?archived=1", "", "host-token"); strings.TrimSpace(out.Body.String()) != "[]" {
		t.Fatalf("archived posts after unarchive: %s", out.Body)
	}
}

func TestSurfaceAnswersAndAgentReplies(t *testing.T) {
	store := testStore(t, t.TempDir(), StoreOptions{})
	target := Target{Kind: contract.Post, ID: "post-a"}
	doc := create(t, store, target, postXML)
	executor, err := store.AddComment(target, domain.FeedComment{Role: domain.CommentExecutor, Text: "Tests passed"}, contract.AddCommentOptions{})
	if err != nil {
		t.Fatal(err)
	}
	type reply struct{ text, agent string }
	var replies []reply
	server := &Server{Store: store, Token: "host-token", OnReply: func(ctx context.Context, got Target, text, agent string) error {
		if got != target {
			t.Fatalf("unexpected reply target: %+v", got)
		}
		info, ok := ReplyInfoFromContext(ctx)
		if !ok || (agent == "" && info.AskID != "next") ||
			(agent != "" && (info.CommentID == "" || info.ParentID != executor.ID || info.Snapshot != 2)) {
			t.Fatalf("unexpected reply source: %+v", info)
		}
		replies = append(replies, reply{text, agent})
		return nil
	}}
	answerPath := "/surface/posts/post-a/answers/next"
	for _, step := range []struct {
		body string
		code int
	}{
		{`{"value":"unknown"}`, http.StatusBadRequest},
		{`{"value":"wait","status":"draft"}`, http.StatusOK},
		{`{"value":"review"}`, http.StatusOK},
		{`{"value":"review"}`, http.StatusOK},
		{`{"value":"wait"}`, http.StatusConflict},
	} {
		if out := serve(server, "POST", answerPath, step.body, "host-token"); out.Code != step.code {
			t.Fatalf("answer: %d %s", out.Code, out.Body)
		}
	}
	text := "@Codex check the results"
	body, err := json.Marshal(map[string]string{"parentId": executor.ID, "text": text})
	if err != nil {
		t.Fatal(err)
	}
	commentPath := "/surface/posts/post-a/comments"
	req := httptest.NewRequest("POST", commentPath+"?token=host-token", strings.NewReader(string(body)))
	req.Header.Set("Origin", "https://external.example")
	blocked := httptest.NewRecorder()
	server.ServeHTTP(blocked, req)
	if blocked.Code != http.StatusForbidden {
		t.Fatalf("accepted foreign-origin write: %d", blocked.Code)
	}
	if out := serve(server, "POST", commentPath, string(body), "host-token"); out.Code != http.StatusCreated {
		t.Fatalf("comment: %d %s", out.Code, out.Body)
	}
	if len(replies) != 2 || replies[0] != (reply{"Answer to next: review", ""}) || replies[1] != (reply{text, "Codex"}) {
		t.Fatalf("unexpected dispatches: %+v", replies)
	}
	ask, _ := doc.Block("next")
	if _, err := store.PatchDocument(target, []contract.BlockPatch{
		{ID: "next", Revision: ask.Revision(), XML: `<ask><option value="wait">Wait</option></ask>`},
	}); err == nil {
		t.Fatal("patch removed a submitted answer")
	}
	if _, err := store.SettleAnswer(target, "next", "Finished review."); err != nil {
		t.Fatal(err)
	}
	reopened, err := store.Detail(target)
	if err != nil || reopened.Answers["next"].Status != contract.AnswerSettled || len(reopened.Comments.Threads[0].Comments) != 2 {
		t.Fatalf("interaction state: %+v %v", reopened, err)
	}
}
