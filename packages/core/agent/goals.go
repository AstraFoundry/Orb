package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"orb.local/core/domain"
	"orb.local/core/goal"
	"orb.local/core/llm"
)

const (
	maxGoalViews     = 8
	maxBranchViews   = 12
	maxRequestViews  = 4
	maxRecentGoals   = 4
	recentGoalWindow = 24 * time.Hour
)

var openGoalTool = llm.Tool{
	Name:        "open_goal",
	Description: "Open a goal for a new outcome. Returns goal_id. An active or recent goal with the same title is reused instead of created. A reused goal lists its current branches.",
	Parameters: map[string]any{
		"type": "object", "additionalProperties": false,
		"required": []string{"title", "brief"},
		"properties": map[string]any{
			"title": map[string]string{"type": "string", "description": "Short name of the outcome."},
			"brief": map[string]string{"type": "string", "description": "Why this goal exists."},
		},
	},
}

var attachGoalTool = llm.Tool{
	Name:        "attach_goal",
	Description: "Attribute the current request to an existing goal that already pursues the same outcome, including a recent completed goal. The result lists that goal's current branches; reuse one of those titles when it is the same work.",
	Parameters: map[string]any{
		"type": "object", "additionalProperties": false,
		"required": []string{"goal_id"},
		"properties": map[string]any{
			"goal_id": map[string]string{"type": "string", "description": "Active or recent goal to fold this request into."},
		},
	},
}

var mergeGoalsTool = llm.Tool{
	Name:        "merge_goals",
	Description: "Move the requests and branches of duplicate goals into one goal and archive the sources.",
	Parameters: map[string]any{
		"type": "object", "additionalProperties": false,
		"required": []string{"into", "from"},
		"properties": map[string]any{
			"into": map[string]string{"type": "string", "description": "Goal that keeps the requests and branches."},
			"from": map[string]any{"type": "array", "items": map[string]string{"type": "string"}, "description": "Goals to merge and archive."},
		},
	},
}

func dispatchSchema(withGoal bool) llm.Tool {
	if !withGoal {
		return dispatchTool
	}
	tool := dispatchTool
	tool.Description = "Assign one branch of a goal to a mounted agent and collect its final report. Open or attach the goal in this run first."
	tool.Parameters = map[string]any{
		"type": "object", "additionalProperties": false,
		"required": []string{"agent", "instruction", "goal_id", "branch"},
		"properties": map[string]any{
			"agent":       map[string]string{"type": "string", "description": "ID of a ready mounted agent."},
			"instruction": map[string]string{"type": "string", "description": "The requested work and the essential context for this assignment."},
			"session_id":  map[string]string{"type": "string", "description": "Known Orb project session to continue, if needed."},
			"goal_id":     map[string]string{"type": "string", "description": "Goal opened or attached in this run. A branch id of that goal is accepted."},
			"branch": map[string]any{
				"type": "object", "additionalProperties": false,
				"required":    []string{"title"},
				"description": "The branch of the goal this assignment carries out. Pass task_id to continue an existing branch. Set rerun only to redo a finished branch.",
				"properties": map[string]any{
					"title":      map[string]string{"type": "string", "description": "What this branch delivers."},
					"parent_id":  map[string]string{"type": "string", "description": "Branch this one splits off from."},
					"depends_on": map[string]any{"type": "array", "items": map[string]string{"type": "string"}, "description": "Branches that must finish first. Pass a branch id or its title."},
					"task_id":    map[string]string{"type": "string", "description": "Continue this existing branch."},
					"rerun":      map[string]any{"type": "boolean", "description": "Redo a finished branch only when the user asked to redo it."},
				},
			},
		},
	}
	return tool
}

type goalView struct {
	ID       string        `json:"id"`
	Title    string        `json:"title"`
	Brief    string        `json:"brief"`
	Status   string        `json:"status"`
	Branches []branchView  `json:"branches,omitempty"`
	Requests []requestView `json:"requests,omitempty"`
}

type branchView struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Status    string   `json:"status"`
	Outcome   string   `json:"outcome,omitempty"`
	DependsOn []string `json:"depends_on,omitempty"`
	Attempt   int      `json:"attempt,omitempty"`
}

type requestView struct {
	Text string    `json:"text"`
	At   time.Time `json:"at,omitempty"`
}

func goalSnapshot(ctx context.Context, book goal.Book, owner string) []goalView {
	if book == nil {
		return nil
	}
	goals, err := book.ListActive(ctx, owner)
	if err != nil {
		slog.Warn("list active goals", "err", err)
		return nil
	}
	if len(goals) > maxGoalViews {
		goals = goals[:maxGoalViews]
	}
	seen := make(map[domain.GoalID]bool, len(goals))
	views := make([]goalView, 0, len(goals))
	for _, g := range goals {
		seen[g.ID] = true
		views = append(views, goalToView(g))
	}
	recent, err := book.ListRecent(ctx, owner, time.Now().UTC().Add(-recentGoalWindow))
	if err != nil {
		slog.Warn("list recent goals", "err", err)
		return views
	}
	added := 0
	for _, g := range recent {
		if seen[g.ID] {
			continue
		}
		if added >= maxRecentGoals {
			break
		}
		seen[g.ID] = true
		views = append(views, goalToView(g))
		added++
	}
	return views
}

func goalToView(g domain.Goal) goalView {
	view := goalView{
		ID: string(g.ID), Title: limit(g.Title, 120), Brief: limit(g.Brief, 400),
		Status: string(g.Status),
	}
	tasks := g.Tasks
	if len(tasks) > maxBranchViews {
		tasks = tasks[:maxBranchViews]
	}
	for _, task := range tasks {
		view.Branches = append(view.Branches, branchView{
			ID: string(task.ID), Title: limit(task.Title, 120), Status: string(task.Status),
			Outcome: limit(task.Outcome, 300), DependsOn: idStrings(task.DependsOn), Attempt: task.Attempt,
		})
	}
	for _, req := range goal.RecentRequests(g.Requests, maxRequestViews) {
		view.Requests = append(view.Requests, requestView{Text: limit(req.Text, 240), At: req.At})
	}
	return view
}

func isGoalTool(name string) bool {
	return name == openGoalTool.Name || name == attachGoalTool.Name || name == mergeGoalsTool.Name
}

func (r *run) execGoalTool(ctx context.Context, call llm.ToolCall) (string, error) {
	if r.goals == nil {
		return encodeTool(map[string]string{"error": "Goals are unavailable."})
	}
	switch call.Name {
	case openGoalTool.Name:
		return r.openGoal(ctx, call.Arguments)
	case attachGoalTool.Name:
		return r.attachGoal(ctx, call.Arguments)
	case mergeGoalsTool.Name:
		return r.mergeGoals(ctx, call.Arguments)
	default:
		return encodeTool(map[string]string{"error": "Unknown goal tool."})
	}
}

func (r *run) openGoal(ctx context.Context, raw string) (string, error) {
	var input struct {
		Title string `json:"title"`
		Brief string `json:"brief"`
	}
	if err := decodeObject(raw, &input); err != nil {
		return encodeTool(map[string]string{"error": "Invalid goal arguments."})
	}
	if strings.TrimSpace(input.Title) == "" || strings.TrimSpace(input.Brief) == "" {
		return encodeTool(map[string]string{"error": "Give the goal a title and a brief."})
	}
	existing, found, err := r.sameOutcome(ctx, input.Title)
	if err != nil {
		return goalToolError(err)
	}
	if found {
		if err := r.goals.Attach(ctx, r.owner, existing.ID, domain.GoalRequest{
			Text: r.objective, TaskID: string(r.execution.Task.ID),
		}); err != nil {
			return goalToolError(err)
		}
		r.opened[existing.ID] = true
		return r.withBranches(ctx, existing.ID, map[string]any{
			"goal_id":  string(existing.ID),
			"existing": true,
			"reason":   "A goal for this outcome already exists; its branches and results are in active_goals.",
		})
	}
	opened, err := r.goals.Open(ctx, r.owner, input.Title, input.Brief, r.objective)
	if err != nil {
		return goalToolError(err)
	}
	r.opened[opened.ID] = true
	return encodeTool(map[string]string{"goal_id": string(opened.ID)})
}

func (r *run) attachGoal(ctx context.Context, raw string) (string, error) {
	var input struct {
		GoalID string `json:"goal_id"`
	}
	if err := decodeObject(raw, &input); err != nil || strings.TrimSpace(input.GoalID) == "" {
		return encodeTool(map[string]string{"error": "Name the goal to attach this request to."})
	}
	id := domain.GoalID(strings.TrimSpace(input.GoalID))
	err := r.goals.Attach(ctx, r.owner, id, domain.GoalRequest{
		Text: r.objective, TaskID: string(r.execution.Task.ID),
	})
	if err != nil {
		return goalToolError(err)
	}
	r.opened[id] = true
	return r.withBranches(ctx, id, map[string]any{"goal_id": string(id), "attached": true})
}

type branchBrief struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Status  string `json:"status"`
	Outcome string `json:"outcome,omitempty"`
}

func (r *run) withBranches(ctx context.Context, id domain.GoalID, payload map[string]any) (string, error) {
	branches, err := r.currentBranches(ctx, id)
	if err != nil {
		return goalToolError(err)
	}
	payload["branches"] = branches
	return encodeTool(payload)
}

func (r *run) currentBranches(ctx context.Context, id domain.GoalID) ([]branchBrief, error) {
	g, err := r.goals.Get(ctx, r.owner, id)
	if err != nil {
		return nil, err
	}
	out := make([]branchBrief, 0, len(g.Tasks))
	for _, task := range g.Tasks {
		out = append(out, branchBrief{
			ID: string(task.ID), Title: limit(task.Title, 120), Status: string(task.Status),
			Outcome: limit(task.Outcome, 300),
		})
	}
	return out, nil
}

func (r *run) mergeGoals(ctx context.Context, raw string) (string, error) {
	var input struct {
		Into string   `json:"into"`
		From []string `json:"from"`
	}
	if err := decodeObject(raw, &input); err != nil || strings.TrimSpace(input.Into) == "" || len(input.From) == 0 {
		return encodeTool(map[string]string{"error": "Name the goal to keep and the goals to merge into it."})
	}
	from := make([]domain.GoalID, 0, len(input.From))
	for _, id := range input.From {
		id = strings.TrimSpace(id)
		if id == "" {
			return encodeTool(map[string]string{"error": "Name the goal to keep and the goals to merge into it."})
		}
		from = append(from, domain.GoalID(id))
	}
	merged, err := r.goals.Merge(ctx, r.owner, domain.GoalID(strings.TrimSpace(input.Into)), from)
	if err != nil {
		return goalToolError(err)
	}
	r.opened[merged.ID] = true
	archived := make([]string, len(from))
	for i, id := range from {
		archived[i] = string(id)
	}
	return encodeTool(map[string]any{"goal_id": string(merged.ID), "archived": archived})
}

// sameOutcome finds an active goal, or a settled goal from the last 24 hours,
// whose title matches after FoldTitle. Active goals win over recent ones.
func (r *run) sameOutcome(ctx context.Context, title string) (domain.Goal, bool, error) {
	folded := goal.FoldTitle(title)
	if folded == "" {
		return domain.Goal{}, false, nil
	}
	active, err := r.goals.ListActive(ctx, r.owner)
	if err != nil {
		return domain.Goal{}, false, fmt.Errorf("list active goals: %w", err)
	}
	if g, ok := newestTitled(active, folded); ok {
		return g, true, nil
	}
	recent, err := r.goals.ListRecent(ctx, r.owner, time.Now().UTC().Add(-recentGoalWindow))
	if err != nil {
		return domain.Goal{}, false, fmt.Errorf("list recent goals: %w", err)
	}
	g, ok := newestTitled(recent, folded)
	return g, ok, nil
}

func newestTitled(goals []domain.Goal, folded string) (domain.Goal, bool) {
	var best domain.Goal
	found := false
	for _, g := range goals {
		if goal.FoldTitle(g.Title) != folded {
			continue
		}
		if !found || newerGoal(g, best) {
			best = g
			found = true
		}
	}
	return best, found
}

func newerGoal(a, b domain.Goal) bool {
	if a.UpdatedAt.Equal(b.UpdatedAt) {
		return a.ID < b.ID
	}
	return a.UpdatedAt.After(b.UpdatedAt)
}

// resolveGoalID accepts a branch id in goal_id when that branch belongs to a
// goal this run opened or attached.
func (r *run) resolveGoalID(ctx context.Context, job assignment) assignment {
	if r.goals == nil || job.GoalID == "" || r.opened[domain.GoalID(job.GoalID)] {
		return job
	}
	ids := make([]domain.GoalID, 0, len(r.opened))
	for id := range r.opened {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		g, err := r.goals.Get(ctx, r.owner, id)
		if err != nil {
			continue
		}
		for _, task := range g.Tasks {
			if string(task.ID) == job.GoalID {
				job.GoalID = string(id)
				return job
			}
		}
	}
	return job
}

func (r *run) rejectDispatch(job assignment) string {
	if r.goals == nil {
		return ""
	}
	if job.GoalID == "" || !r.opened[domain.GoalID(job.GoalID)] {
		return "Open or attach a goal first."
	}
	if strings.TrimSpace(job.BranchTitle) == "" && job.TaskID == "" {
		return "Name the branch to dispatch, or pass task_id to continue one."
	}
	return ""
}

func (r *run) admitJob(ctx context.Context, job assignment) (goal.Admission, string, error) {
	if r.goals == nil {
		return goal.Admission{Verdict: goal.VerdictStart}, "", nil
	}
	adm, err := r.goals.Admit(ctx, r.owner, domain.GoalID(job.GoalID), goal.BranchRequest{
		TaskID:      domain.GoalTaskID(job.TaskID),
		Title:       job.BranchTitle,
		ParentID:    domain.GoalTaskID(job.ParentID),
		DependsOn:   dependIDs(job),
		Agent:       domain.AgentID(job.Agent),
		SessionID:   domain.SessionID(job.SessionID),
		Instruction: job.Instruction,
		Rerun:       job.Rerun,
		Receipt:     string(r.execution.Task.ID),
	}, r.receiptLive)
	if err == nil {
		return adm, "", nil
	}
	if errors.Is(err, goal.ErrNotFound) && job.TaskID != "" && strings.Contains(err.Error(), "branch") {
		return goal.Admission{}, "That branch does not exist on the goal.", nil
	}
	if text, ok := goalToolText(err); ok {
		return goal.Admission{}, text, nil
	}
	return goal.Admission{}, "", err
}

func (r *run) receiptLive(receipt string) bool {
	if receipt == "" || r.execution == nil {
		return false
	}
	if receipt == string(r.execution.Task.ID) {
		return true
	}
	for _, item := range r.execution.Tasks() {
		if string(item.ID) == receipt && !item.State.Terminal() {
			return true
		}
	}
	return false
}

func (r *run) finishBranch(job assignment, result dispatchResult) {
	if r.goals == nil || job.GoalID == "" || job.TaskID == "" {
		return
	}
	task := domain.GoalTask{
		ID: domain.GoalTaskID(job.TaskID), GoalID: domain.GoalID(job.GoalID),
		AgentID: domain.AgentID(job.Agent), Attempt: job.Attempt,
	}
	switch {
	case result.err == nil:
		task.Status = domain.GoalTaskDone
		task.Outcome = limit(result.outcome.Text, 2000)
		task.Artifacts = result.outcome.Artifacts
		task.SessionID = domain.SessionID(result.outcome.SessionID)
	case errors.Is(result.err, context.Canceled):
		task.Status = domain.GoalTaskCancelled
		task.Outcome = "The work was cancelled."
	default:
		task.Status = domain.GoalTaskFailed
		task.Outcome = "The agent did not produce a final result."
		if result.outcome.SessionID != "" {
			task.SessionID = domain.SessionID(result.outcome.SessionID)
		}
	}
	if _, err := r.goals.UpsertTask(context.Background(), r.owner, task); err != nil {
		if errors.Is(err, goal.ErrStale) {
			slog.Debug("skip stale goal branch result", "branch", job.TaskID, "attempt", job.Attempt)
			return
		}
		slog.Warn("record goal branch", "err", err)
	}
}

func goalToolError(err error) (string, error) {
	if text, ok := goalToolText(err); ok {
		return encodeTool(map[string]string{"error": text})
	}
	return "", err
}

func goalToolText(err error) (string, bool) {
	switch {
	case err == nil:
		return "", true
	case errors.Is(err, goal.ErrNotFound):
		return "That goal was not found.", true
	case errors.Is(err, goal.ErrArchived):
		return "That goal is archived.", true
	case errors.Is(err, goal.ErrInvalid):
		return "That goal request is invalid.", true
	default:
		return "", false
	}
}

func encodeTool(payload any) (string, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode goal tool result: %w", err)
	}
	return string(data), nil
}

func dependIDs(job assignment) []domain.GoalTaskID {
	if !job.HasDepends {
		return nil
	}
	parts := splitIDs(job.DependsOn)
	if parts == nil {
		return []domain.GoalTaskID{}
	}
	out := make([]domain.GoalTaskID, len(parts))
	for i, id := range parts {
		out[i] = domain.GoalTaskID(id)
	}
	return out
}

func idStrings(ids []domain.GoalTaskID) []string {
	if len(ids) == 0 {
		return nil
	}
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = string(id)
	}
	return out
}

func splitIDs(joined string) []string {
	if strings.TrimSpace(joined) == "" {
		return nil
	}
	parts := strings.Split(joined, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
