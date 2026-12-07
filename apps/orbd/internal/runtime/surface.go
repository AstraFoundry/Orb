package runtime

import (
	"context"
	"crypto/rand"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	sdk "github.com/coder/acp-go-sdk"
	"orb.local/core/contextindex"
	"orb.local/core/domain"
	"orb.local/core/gateway"
	"orb.local/core/proactive"
	contract "orb.local/core/surface"
	"orb.local/core/task"
	"orb.local/orbd/infrastructure/store"
	"orb.local/orbd/infrastructure/surface"
)

func evidenceChecker(
	ctx context.Context,
	st *store.Store,
	sessions *gateway.SessionRegistry,
	agents func() []gateway.Descriptor,
	surfaceStore **surface.Store,
) func(domain.EvidenceRef) bool {
	return func(ref domain.EvidenceRef) bool {
		if ref.EntryEnd < ref.EntryStart || ref.EntryStart < 0 {
			return false
		}
		if ref.SessionID == "" {
			if ref.GoalID != "" && surfaceStore != nil && *surfaceStore != nil {
				_, err := (*surfaceStore).Detail(surface.Target{Kind: contract.Goal, ID: string(ref.GoalID)})
				return err == nil
			}
			return false
		}
		if st != nil {
			idxRef := contextindex.EvidenceRef{
				GoalID:     string(ref.GoalID),
				SessionID:  string(ref.SessionID),
				EntryStart: ref.EntryStart,
				EntryEnd:   ref.EntryEnd,
				FilePaths:  ref.FilePaths,
			}
			if text, err := st.ContextIndex().ReadEvidence(ctx, idxRef); err == nil && strings.TrimSpace(text) != "" {
				return true
			}
			if entries, err := st.Timeline(ref.SessionID); err == nil && len(entries) > 0 {
				if ref.EntryStart == 0 && ref.EntryEnd == 0 {
					return true
				}
				for _, entry := range entries {
					if entry.Seq >= ref.EntryStart && entry.Seq <= ref.EntryEnd {
						return true
					}
				}
			}
		}
		if ref.EntryStart == 0 && ref.EntryEnd == 0 && sessions != nil && agents != nil {
			for _, desc := range agents() {
				for _, binding := range sessions.Sessions(desc.ID) {
					if binding.ID == string(ref.SessionID) {
						return true
					}
				}
			}
		}
		return false
	}
}

func indexSurfaceDetail(ctx context.Context, idx contextindex.Index, detail surface.Detail) error {
	if idx == nil {
		return nil
	}
	kind := contextindex.KindPost
	goalID := string(detail.GoalID)
	postID := detail.ID
	if detail.Kind == contract.Goal {
		kind = contextindex.KindGoal
		if goalID == "" {
			goalID = detail.ID
		}
		postID = ""
	}
	var body strings.Builder
	for _, block := range detail.Document.Blocks {
		if text := strings.TrimSpace(block.PlainText()); text != "" {
			if body.Len() > 0 {
				body.WriteByte('\n')
			}
			body.WriteString(text)
		}
	}
	files := collectRefFiles(detail.Document.EvidenceRefs())
	docEv := contextindex.EvidenceRef{
		GoalID:    goalID,
		PostID:    postID,
		FilePaths: files,
	}
	if err := idx.Upsert(ctx, contextindex.Record{
		ID:        string(kind) + ":" + detail.ID,
		Kind:      kind,
		Title:     detail.Headline,
		Body:      body.String(),
		Files:     files,
		Evidence:  docEv,
		UpdatedAt: detail.UpdatedAt,
	}); err != nil {
		return err
	}
	for _, thread := range detail.Comments.Threads {
		for _, comment := range thread.Comments {
			cFiles := collectRefFiles(comment.EvidenceRefs)
			cEv := contextindex.EvidenceRef{
				GoalID:    goalID,
				PostID:    postID,
				FilePaths: cFiles,
			}
			if len(comment.EvidenceRefs) > 0 {
				first := comment.EvidenceRefs[0]
				cEv.SessionID = string(first.SessionID)
				cEv.EntryStart = first.EntryStart
				cEv.EntryEnd = first.EntryEnd
			}
			if err := idx.Upsert(ctx, contextindex.Record{
				ID:        "comment:" + detail.ID + ":" + comment.ID,
				Kind:      contextindex.KindComment,
				Title:     detail.Headline,
				Body:      comment.Text,
				Files:     cFiles,
				Evidence:  cEv,
				UpdatedAt: comment.CreatedAt,
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

func collectRefFiles(refs []domain.EvidenceRef) []string {
	var files []string
	for _, ref := range refs {
		for _, path := range ref.FilePaths {
			if path != "" && !slices.Contains(files, path) {
				files = append(files, path)
			}
		}
	}
	return files
}

func proactiveFeedSource(ctx context.Context, sched *proactive.Scheduler) surface.ProactiveEvents {
	if sched == nil {
		return nil
	}
	return func(fn func(domain.FeedItem)) func() {
		done := make(chan struct{})
		var once sync.Once
		stop := func() {
			once.Do(func() { close(done) })
		}
		go func() {
			seen := make(map[domain.FeedID]struct{})
			for {
				changed := sched.Changed()
				for _, item := range sched.Snapshot().Feed {
					if item.ID == "" || !item.ResolvedAt.IsZero() {
						continue
					}
					if _, ok := seen[item.ID]; ok {
						continue
					}
					seen[item.ID] = struct{}{}
					fn(item)
				}
				select {
				case <-ctx.Done():
					return
				case <-done:
					return
				case <-changed:
				}
			}
		}()
		return stop
	}
}

func startSurfaceMCP(surfaceStore *surface.Store, agentIDs []string) (map[string]sdk.McpServer, func(), error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, nil, fmt.Errorf("listen surface MCP: %w", err)
	}
	mux := http.NewServeMux()
	servers := make(map[string]sdk.McpServer, len(agentIDs))
	base := "http://" + listener.Addr().String()
	for _, id := range agentIDs {
		if strings.TrimSpace(id) == "" {
			continue
		}
		tok := rand.Text()
		handler := &surface.MCPServer{
			Store:   surfaceStore,
			Token:   tok,
			AgentID: domain.AgentID(id),
		}
		endpoint := "/mcp/" + id
		mux.Handle(endpoint, handler)
		servers[id] = sdk.McpServer{
			Http: &sdk.McpServerHttpInline{
				Type: "http",
				Name: "orb-surface",
				Url:  base + endpoint,
				Headers: []sdk.HttpHeader{
					{Name: "Authorization", Value: "Bearer " + tok},
				},
			},
		}
	}
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
	}
	go func() { _ = srv.Serve(listener) }()
	return servers, func() { _ = srv.Close() }, nil
}

func surfaceReplyHandler(manager *task.Runtime, sessions *gateway.SessionRegistry) func(context.Context, surface.Target, string, string) error {
	return func(ctx context.Context, target surface.Target, text, mentionAgent string) error {
		if manager == nil {
			return nil
		}
		var meta string
		if info, ok := surface.ReplyInfoFromContext(ctx); ok {
			switch {
			case info.AskID != "":
				meta = fmt.Sprintf("ask=%s", info.AskID)
			case info.CommentID != "":
				meta = fmt.Sprintf("comment=%s snapshot=%d", info.CommentID, info.Snapshot)
			}
		}
		objective := fmt.Sprintf("Surface %s %s reply", target.Kind, target.ID)
		if meta != "" {
			objective += " (" + meta + ")"
		}
		objective += ": " + strings.TrimSpace(text)

		opts := task.SubmitOptions{
			Owner:          owner,
			ConversationID: string(target.Kind) + ":" + target.ID,
			Agent:          strings.ToLower(strings.TrimSpace(mentionAgent)),
		}
		if opts.Agent != "" && sessions != nil {
			if binding, ok := sessions.Coordinator(opts.Agent, owner); ok {
				opts.Cwd = binding.Cwd
			}
		}
		_, err := manager.Submit(ctx, objective, task.FromClient, opts)
		return err
	}
}
