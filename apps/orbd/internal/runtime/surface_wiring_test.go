package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orb.local/core/contextindex"
	"orb.local/core/domain"
	"orb.local/core/gateway"
	contract "orb.local/core/surface"
	"orb.local/orbd/infrastructure/store"
	"orb.local/orbd/infrastructure/surface"
	"orb.local/orbd/internal/server"
)

func TestSurfaceWiringServerIndexEvidenceAndMCP(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	sessions, err := gateway.NewSessionRegistry(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := st.Legacy().SaveSession(domain.Session{
		ID:        "sess-real",
		AgentID:   "claude",
		Status:    domain.SessionIdle,
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendEntry("sess-real", domain.Entry{
		Seq:  1,
		Kind: domain.EntryAgent,
		Text: "Fixed worktree 竞态 in payment retry.",
		At:   now,
	}); err != nil {
		t.Fatal(err)
	}

	var surfaceStore *surface.Store
	surfaceStore, err = surface.NewStore(filepath.Join(dir, "surfaces"), surface.StoreOptions{
		EvidenceExists: evidenceChecker(ctx, st, st, sessions, nil, &surfaceStore),
	})
	if err != nil {
		t.Fatal(err)
	}

	var gotTarget surface.Target
	var gotText, gotMention string
	var gotInfo surface.ReplyInfo
	surfaceSrv := &surface.Server{
		Store:   surfaceStore,
		Token:   "host-secret-token",
		Context: ctx,
		OnReply: func(rctx context.Context, target surface.Target, text, mentionAgent string) error {
			gotTarget, gotText, gotMention = target, text, mentionAgent
			gotInfo, _ = surface.ReplyInfoFromContext(rctx)
			return nil
		},
	}
	daemonSrv := &server.Server{
		Surface: surfaceSrv,
		Token:   "host-secret-token",
		Context: ctx,
	}

	// 1. Unauthenticated /surface/posts must fail with 401; authenticated returns 200.
	unauthReq := httptest.NewRequest(http.MethodGet, "/surface/posts", nil)
	unauthRec := httptest.NewRecorder()
	daemonSrv.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth /surface/posts = %d", unauthRec.Code)
	}

	authReq := httptest.NewRequest(http.MethodGet, "/surface/posts", nil)
	authReq.Header.Set("Authorization", "Bearer host-secret-token")
	authRec := httptest.NewRecorder()
	daemonSrv.ServeHTTP(authRec, authReq)
	if authRec.Code != http.StatusOK {
		t.Fatalf("auth /surface/posts = %d %s", authRec.Code, authRec.Body.String())
	}

	// 2. orb-check rejects fabricated EvidenceRef and accepts real EvidenceRef.
	composer := &surface.PostComposer{
		Store: surfaceStore,
		OnIndexed: func(idxCtx context.Context, detail surface.Detail) error {
			return indexSurfaceDetail(idxCtx, st.ContextIndex(), detail)
		},
	}
	_, err = composer.Compose(ctx, surface.ComposeEvent{
		ID:       "bad-ev",
		TopicKey: "fake-topic",
		Headline: "Bad evidence",
		Text:     "Should fail.",
		EvidenceRefs: []domain.EvidenceRef{
			{SessionID: "sess-fake", EntryStart: 1, EntryEnd: 1},
		},
	})
	var checkErr *surface.CheckError
	if !errors.As(err, &checkErr) {
		t.Fatalf("expected CheckError for fabricated evidence, got %v", err)
	}

	detail, err := composer.Compose(ctx, surface.ComposeEvent{
		ID:       "good-ev",
		TopicKey: "payment-race",
		GoalID:   "goal-pay",
		Headline: "支付重试 worktree 竞态修复",
		Text:     "Resolved payment retry race cleanly across worktrees.",
		Why:      "Prevent flaky retry tests.",
		EvidenceRefs: []domain.EvidenceRef{
			{GoalID: "goal-pay", SessionID: "sess-real", EntryStart: 1, EntryEnd: 1, FilePaths: []string{"pay/retry.go"}},
		},
	})
	if err != nil {
		t.Fatalf("compose valid post: %v", err)
	}

	// 3. Indexed bilingual post is searchable via ContextIndex with valid EvidenceRef.
	for _, query := range []string{"payment", "支付重试", "竞态"} {
		hits, err := st.ContextIndex().Search(ctx, contextindex.Query{Text: query, Limit: 5})
		if err != nil || len(hits) == 0 {
			t.Fatalf("Search(%q) = %+v, %v", query, hits, err)
		}
		if hits[0].Record.Evidence.PostID != detail.ID || hits[0].Record.Evidence.GoalID != "goal-pay" {
			t.Fatalf("Search(%q) unexpected evidence: %+v", query, hits[0].Record.Evidence)
		}
	}

	// 4. Posting a comment with @claude through /surface/posts/<id>/comments invokes OnReply.
	commentBody, _ := json.Marshal(map[string]string{
		"text": "Please verify @claude before merge.",
	})
	commentReq := httptest.NewRequest(http.MethodPost, "/surface/posts/"+detail.ID+"/comments", bytes.NewReader(commentBody))
	commentReq.Header.Set("Authorization", "Bearer host-secret-token")
	commentReq.Header.Set("Content-Type", "application/json")
	commentRec := httptest.NewRecorder()
	daemonSrv.ServeHTTP(commentRec, commentReq)
	if commentRec.Code != http.StatusCreated {
		t.Fatalf("comment POST = %d %s", commentRec.Code, commentRec.Body.String())
	}
	if gotTarget != detail.Target || gotMention != "claude" || !strings.Contains(gotText, "@claude") || gotInfo.CommentID == "" {
		t.Fatalf("OnReply got target=%+v mention=%q text=%q info=%+v", gotTarget, gotMention, gotText, gotInfo)
	}

	// 5. Loopback surface MCP uses separate per-agent Bearer tokens and rejects host.Token.
	servers, stopMCP, err := startSurfaceMCP(surfaceStore, []string{"claude", "codex"})
	if err != nil {
		t.Fatal(err)
	}
	defer stopMCP()

	claudeMCP := servers["claude"].Http
	if claudeMCP == nil || len(claudeMCP.Headers) == 0 {
		t.Fatalf("missing MCP registration: %+v", servers["claude"])
	}
	agentToken := strings.TrimPrefix(claudeMCP.Headers[0].Value, "Bearer ")
	if agentToken == "" || agentToken == "host-secret-token" {
		t.Fatalf("agent token did not isolate from host token: %q", agentToken)
	}

	badMCPReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, claudeMCP.Url, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	badMCPReq.Header.Set("Authorization", "Bearer host-secret-token")
	badMCPResp, err := http.DefaultClient.Do(badMCPReq)
	if err != nil {
		t.Fatal(err)
	}
	badMCPResp.Body.Close()
	if badMCPResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("host token on agent MCP = %d, want 401", badMCPResp.StatusCode)
	}

	goodMCPReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, claudeMCP.Url, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"orb_surface_open","arguments":{"kind":"post","id":"`+detail.ID+`"}}}`))
	goodMCPReq.Header.Set("Authorization", "Bearer "+agentToken)
	goodMCPResp, err := http.DefaultClient.Do(goodMCPReq)
	if err != nil {
		t.Fatal(err)
	}
	defer goodMCPResp.Body.Close()
	if goodMCPResp.StatusCode != http.StatusOK {
		t.Fatalf("agent token on agent MCP = %d", goodMCPResp.StatusCode)
	}
	var rpcResp struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.NewDecoder(goodMCPResp.Body).Decode(&rpcResp); err != nil || rpcResp.Result.IsError || len(rpcResp.Result.Content) == 0 {
		t.Fatalf("agent MCP response = %+v, %v", rpcResp, err)
	}
	if !strings.Contains(rpcResp.Result.Content[0].Text, contract.Block{}.Tag) && !strings.Contains(rpcResp.Result.Content[0].Text, "existing") {
		t.Fatalf("expected existing post payload, got %s", rpcResp.Result.Content[0].Text)
	}
}
