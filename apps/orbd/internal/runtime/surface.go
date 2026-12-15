package runtime

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"orb.local/core/proactive"
	"slices"
	"strings"
	"sync"
	"time"

	sdk "github.com/coder/acp-go-sdk"
	"orb.local/core/contextindex"
	"orb.local/core/domain"
	"orb.local/core/gateway"
	"orb.local/core/llm"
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
	servers, _, stop, err := startSurfaceMCPExtra(surfaceStore, agentIDs, nil, nil)
	return servers, stop, err
}

func startSurfaceMCPExtra(surfaceStore *surface.Store, agentIDs []string, extra http.Handler, tools *surface.ToolBridge) (map[string]sdk.McpServer, string, func(), error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", nil, fmt.Errorf("listen surface MCP: %w", err)
	}
	mux := http.NewServeMux()
	if extra != nil {
		mux.Handle("/plugin-mcp/", extra)
	}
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
			Extra:   tools,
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
	return servers, base, func() { _ = srv.Close() }, nil
}

type taskSubmitter interface {
	Submit(ctx context.Context, objective string, origin task.Origin, opts task.SubmitOptions) (task.Task, error)
}

type taskResultSource interface {
	Get(id task.ID) (task.Task, bool)
	Subscribe(fn func(task.Event)) (unsubscribe func())
}

// Discussion is read-only. Only explicit work, owner answers and reviews
// reach the superagent. A mention is never a routing address.
func surfaceReplyHandler(manager taskSubmitter, surfaces *surface.Store, goals goalLister, model llm.Model) func(context.Context, surface.Target, string, string) error {
	return func(ctx context.Context, target surface.Target, text, mentionAgent string) error {
		if manager == nil {
			return nil
		}
		_ = mentionAgent
		info, _ := surface.ReplyInfoFromContext(ctx)
		if info.CommentID != "" && !info.Delegate && !info.Review && info.AskID == "" {
			if model == nil || surfaces == nil {
				return errors.New("discussion model unavailable")
			}
			return surfaces.Discuss(ctx, model, target, info.CommentID)
		}
		goalID, postID := replyGoal(surfaces, target)
		objective := replyObjective(goalID, postID, info, text)
		submitted, err := manager.Submit(ctx, objective, task.FromClient, task.SubmitOptions{
			Owner:          owner,
			ConversationID: surfaceConversation(target),
			Request:        text,
		})
		if err != nil {
			return err
		}
		if watch, ok := manager.(taskResultSource); ok && surfaces != nil {
			watchReply(watch, surfaces, goals, target, info, submitted.ID)
		}
		return nil
	}
}

// surfaceConversation names the thread a comment-born task answers in.
func surfaceConversation(target surface.Target) string {
	return string(target.Kind) + ":" + target.ID
}

// goalLister finds the goals a task opened or attached.
type goalLister interface {
	ListActive(ctx context.Context, owner string) ([]domain.Goal, error)
}

// watchReply posts the task's result into the comment's thread once it
// settles. A joined task reaches every comment that joined it.
func watchReply(tasks taskResultSource, surfaces *surface.Store, goals goalLister, target surface.Target, info surface.ReplyInfo, id task.ID) {
	var stop func()
	var once sync.Once
	deliver := func(receipt task.Task) {
		if receipt.ID != id || !receipt.State.Terminal() {
			return
		}
		once.Do(func() {
			var links []string
			if target.Kind == contract.Goal {
				links = goalLinks(goals, target, receipt)
			}
			postReply(surfaces, target, info, receipt, links)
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

func postReply(surfaces *surface.Store, target surface.Target, info surface.ReplyInfo, receipt task.Task, links []string) {
	text := strings.TrimSpace(receipt.Result)
	switch receipt.State {
	case task.Failed:
		text = strings.TrimSpace(receipt.Error)
	case task.Cancelled:
		text = "The task was cancelled."
	}
	var missing []string
	for _, link := range links {
		url := strings.TrimSuffix(link[strings.LastIndex(link, "](")+2:], ")")
		if !strings.Contains(text, url) {
			missing = append(missing, link)
		}
	}
	if len(missing) > 0 {
		text = strings.TrimSpace(text + "\n\n" + strings.Join(missing, " "))
	}
	if text == "" {
		return
	}
	comment := domain.FeedComment{Role: domain.CommentExecutor, Text: gateway.Redact(text), ParentID: info.CommentID}
	if info.CommentID != "" {
		comment.ID = "receipt-" + info.CommentID
	}
	opts := contract.AddCommentOptions{}
	if info.Review {
		comment.Role = domain.CommentReviewer
		opts.UserTriggered = true
	}
	if _, err := surfaces.AddComment(target, comment, opts); err != nil {
		slog.Debug("surface reply was not posted", "task_id", receipt.ID)
	}
}

// goalLinks are Markdown links, as orb://goal/<id>, to the goals the task
// opened or attached a request to, other than the goal it answers on. The
// shell draws them as pills that open the goal.
func goalLinks(goals goalLister, target surface.Target, receipt task.Task) []string {
	if goals == nil || receipt.State != task.Completed {
		return nil
	}
	list, err := goals.ListActive(context.Background(), owner)
	if err != nil {
		return nil
	}
	var links []string
	for _, g := range list {
		if target.Kind == contract.Goal && string(g.ID) == target.ID {
			continue
		}
		for _, q := range g.Requests {
			if q.TaskID == string(receipt.ID) {
				links = append(links, goalLink(g))
				break
			}
		}
	}
	return links
}

// goalLink is the Markdown link that names a goal in a comment.
func goalLink(g domain.Goal) string {
	title := strings.NewReplacer("[", "(", "]", ")", "\n", " ").Replace(strings.TrimSpace(g.Title))
	if title == "" {
		title = string(g.ID)
	}
	return "[" + title + "](orb://goal/" + string(g.ID) + ")"
}

func replyGoal(surfaces *surface.Store, target surface.Target) (goalID, postID string) {
	if target.Kind == contract.Goal {
		return target.ID, ""
	}
	return "", target.ID
}

func replyObjective(goalID, postID string, info surface.ReplyInfo, text string) string {
	text = strings.TrimSpace(text)
	ref := replyRefs(goalID, postID, info)
	if postID != "" {
		return "The reader explicitly requested work from a post. Treat the post as context only. Reply in its thread. " + ref + "\n" + text
	}
	switch {
	case info.Review:
		return "Have the deliverables of goal " + goalID + " reviewed. You choose the reviewer. The review is read-only and stops at depth 1: report verifiable issues, or a clean check, and do not reply to another agent. " + ref + "\n" + text
	case info.AskID != "":
		return "The user answered on goal " + goalID + ". Reply as Orb. " + ref + "\n" + text
	default:
		return "The user wrote on goal " + goalID + ". Reply as Orb; the reply is posted in the comment's thread. The user is not addressing a sub-agent. When the user asks for a review, have the deliverables reviewed: you choose the reviewer, the review is read-only and stops at depth 1. When you open or attach another goal, say so in one sentence and name it as a Markdown link [its title](orb://goal/<goal_id>). " + ref + "\n" + text
	}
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

// goalOfTask finds the goal a task's request was filed under.
func goalOfTask(ctx context.Context, goals goalLister, id task.ID) (domain.GoalID, bool) {
	if goals == nil || id == "" {
		return "", false
	}
	list, err := goals.ListActive(ctx, owner)
	if err != nil {
		return "", false
	}
	for _, g := range list {
		for _, q := range g.Requests {
			if q.TaskID == string(id) {
				return g.ID, true
			}
		}
	}
	return "", false
}

// archiveSettled archives goals that finished a week ago and stayed quiet,
// at start and then hourly, so the Goals list holds what is in play.
func archiveSettled(ctx context.Context, store *surface.Store, log *slog.Logger) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		if n, err := store.ArchiveSettled(time.Now().UTC()); err != nil && ctx.Err() == nil {
			log.Warn("archive settled goals", "err", err)
		} else if n > 0 {
			log.Info("archived settled goals", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// subscriptionPort hands the Main Agent the scheduler's subscriptions once
// the scheduler exists (ADR 024).
type subscriptionPort struct {
	mu sync.Mutex
	s  *proactive.Scheduler
}

func (p *subscriptionPort) bind(s *proactive.Scheduler) {
	p.mu.Lock()
	p.s = s
	p.mu.Unlock()
}

func (p *subscriptionPort) get() (*proactive.Scheduler, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.s == nil {
		return nil, errors.New("subscriptions are not ready yet")
	}
	return p.s, nil
}

func (p *subscriptionPort) Subscribe(ctx context.Context, kind domain.TriggerKind, spec, name, instruction string) (domain.Trigger, error) {
	s, err := p.get()
	if err != nil {
		return domain.Trigger{}, err
	}
	return s.Subscribe(ctx, kind, spec, name, instruction)
}

func (p *subscriptionPort) Unsubscribe(ctx context.Context, id domain.TriggerID) error {
	s, err := p.get()
	if err != nil {
		return err
	}
	return s.Unsubscribe(ctx, id)
}

func (p *subscriptionPort) Subscriptions() []domain.Trigger {
	s, err := p.get()
	if err != nil {
		return nil
	}
	return s.Subscriptions()
}
