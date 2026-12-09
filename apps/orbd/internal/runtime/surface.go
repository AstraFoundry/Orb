package runtime

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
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
	contract "orb.local/core/surface"
	"orb.local/core/task"
	"orb.local/orbd/infrastructure/store"
	"orb.local/orbd/infrastructure/surface"
)

func evidenceChecker(
	ctx context.Context,
	st *store.Store,
	timeline interface {
		Timeline(domain.SessionID) ([]domain.Entry, error)
	},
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
			if entries, err := timeline.Timeline(ref.SessionID); err == nil && len(entries) > 0 {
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
	if err := indexGoalTasks(ctx, idx, detail); err != nil {
		return err
	}
	return nil
}

func indexGoalTasks(ctx context.Context, idx contextindex.Index, detail surface.Detail) error {
	if detail.Kind != contract.Goal || detail.Tasks == nil {
		return nil
	}
	goalID := detail.ID
	for _, branch := range detail.Tasks.Tasks {
		if branch.ID == "" {
			continue
		}
		var files []string
		for _, ref := range branch.Artifacts {
			if ref != "" && !strings.Contains(ref, "://") && !slices.Contains(files, ref) {
				files = append(files, ref)
			}
		}
		if err := idx.Upsert(ctx, contextindex.Record{
			ID:        "goal-task:" + goalID + ":" + string(branch.ID),
			Kind:      contextindex.KindGoal,
			Title:     branch.Title,
			Body:      branch.Outcome,
			Files:     files,
			Evidence:  contextindex.EvidenceRef{GoalID: goalID, SessionID: string(branch.SessionID), FilePaths: files},
			UpdatedAt: branch.UpdatedAt,
		}); err != nil {
			return err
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

type taskSubmitter interface {
	Submit(ctx context.Context, objective string, origin task.Origin, opts task.SubmitOptions) (task.Task, error)
}

type taskResultSource interface {
	Get(id task.ID) (task.Task, bool)
	Subscribe(fn func(task.Event)) (unsubscribe func())
}

// surfaceReplyHandler sends every human comment, answer, and review request
// to the superagent as an unpinned task. @mentions are not routing addresses.
func surfaceReplyHandler(manager taskSubmitter, surfaces *surface.Store) func(context.Context, surface.Target, string, string) error {
	return func(ctx context.Context, target surface.Target, text, mentionAgent string) error {
		if manager == nil {
			return nil
		}
		_ = mentionAgent
		info, _ := surface.ReplyInfoFromContext(ctx)
		goalID, postID := replyGoal(surfaces, target)
		objective := replyObjective(goalID, postID, info, text)
		submitted, err := manager.Submit(ctx, objective, task.FromClient, task.SubmitOptions{
			Owner:          owner,
			ConversationID: string(target.Kind) + ":" + target.ID,
		})
		if err != nil {
			return err
		}
		if submitted.Joined {
			if watch, ok := manager.(taskResultSource); ok && surfaces != nil {
				watchJoinedReply(watch, surfaces, target, info, submitted.ID)
			}
		}
		return nil
	}
}

// watchJoinedReply posts the in-flight task's result into the joining
// comment's thread. The running task only knows the first caller's comment.
func watchJoinedReply(tasks taskResultSource, surfaces *surface.Store, target surface.Target, info surface.ReplyInfo, id task.ID) {
	var stop func()
	var once sync.Once
	deliver := func(receipt task.Task) {
		if receipt.ID != id || !receipt.State.Terminal() {
			return
		}
		once.Do(func() {
			postJoinedReply(surfaces, target, info, receipt)
			if stop != nil {
				stop()
			}
		})
	}
	stop = tasks.Subscribe(func(ev task.Event) {
		if ev.Kind == "result" || ev.Kind == "state" {
			deliver(ev.Task)
		}
	})
	if current, ok := tasks.Get(id); ok {
		deliver(current)
	}
}

func postJoinedReply(surfaces *surface.Store, target surface.Target, info surface.ReplyInfo, receipt task.Task) {
	text := strings.TrimSpace(receipt.Result)
	switch receipt.State {
	case task.Failed:
		text = strings.TrimSpace(receipt.Error)
	case task.Cancelled:
		text = "The task was cancelled."
	}
	if text == "" {
		return
	}
	comment := domain.FeedComment{Role: domain.CommentExecutor, Text: text, ParentID: info.CommentID}
	opts := contract.AddCommentOptions{}
	if info.Review {
		comment.Role = domain.CommentReviewer
		opts.UserTriggered = true
	}
	if _, err := surfaces.AddComment(target, comment, opts); err != nil {
		slog.Debug("joined surface reply was not posted", "task_id", receipt.ID)
	}
}

func replyGoal(surfaces *surface.Store, target surface.Target) (goalID, postID string) {
	if target.Kind == contract.Goal {
		return target.ID, ""
	}
	postID = target.ID
	if surfaces == nil {
		return "", postID
	}
	detail, err := surfaces.Detail(target)
	if err != nil {
		return "", postID
	}
	return string(detail.GoalID), postID
}

func replyObjective(goalID, postID string, info surface.ReplyInfo, text string) string {
	text = strings.TrimSpace(text)
	ref := replyRefs(goalID, postID, info)
	switch {
	case info.Review:
		return "Have the deliverables of goal " + goalOrPost(goalID, postID) + " reviewed. You choose the reviewer. The review is read-only and stops at depth 1: report verifiable issues, or a clean check, and do not reply to another agent. " + ref + "\n" + text
	case info.AskID != "":
		return "The user answered on goal " + goalOrPost(goalID, postID) + ". Reply as Orb. " + ref + "\n" + text
	default:
		return "The user wrote on goal " + goalOrPost(goalID, postID) + ". Reply as Orb. The user is not addressing a sub-agent. " + ref + "\n" + text
	}
}

func goalOrPost(goalID, postID string) string {
	if goalID != "" {
		return goalID
	}
	if postID != "" {
		return postID
	}
	return "this goal"
}

func replyRefs(goalID, postID string, info surface.ReplyInfo) string {
	var parts []string
	if goalID != "" {
		parts = append(parts, "goal="+goalID)
	}
	if postID != "" {
		parts = append(parts, "post="+postID)
	}
	if info.CommentID != "" {
		parts = append(parts, "comment="+info.CommentID)
	}
	if info.AskID != "" {
		parts = append(parts, "ask="+info.AskID)
	}
	return strings.Join(parts, " ")
}
