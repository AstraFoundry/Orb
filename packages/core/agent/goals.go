package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"orb.local/core/domain"
	"orb.local/core/goal"
	"orb.local/core/llm"
)

const (
	maxGoalViews    = 8
	maxBranchViews  = 12
	maxRequestViews = 4
)

var openGoalTool = llm.Tool{
	Name:        "open_goal",
	Description: "Open a goal for a new outcome. Returns goal_id. Check active_goals first and attach instead when this request serves an existing goal.",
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
	Description: "Attribute the current request to an existing goal that already pursues the same outcome.",
	Parameters: map[string]any{
		"type": "object", "additionalProperties": false,
		"required": []string{"goal_id"},
		"properties": map[string]any{
			"goal_id": map[string]string{"type": "string", "description": "Active goal to fold this request into."},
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
			"goal_id":     map[string]string{"type": "string", "description": "Goal opened or attached in this run."},
			"branch": map[string]any{
				"type": "object", "additionalProperties": false,
				"required":    []string{"title"},
				"description": "The branch of the goal this assignment carries out. Pass task_id to continue an existing branch.",
				"properties": map[string]any{
					"title":      map[string]string{"type": "string", "description": "What this branch delivers."},
					"parent_id":  map[string]string{"type": "string", "description": "Branch this one splits off from."},
					"depends_on": map[string]any{"type": "array", "items": map[string]string{"type": "string"}, "description": "Branches that must finish first."},
					"task_id":    map[string]string{"type": "string", "description": "Continue this existing branch."},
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
	ID      string `json:"id"`
	Title   string `json:"title"`
	Status  string `json:"status"`
	Outcome string `json:"outcome,omitempty"`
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
	views := make([]goalView, 0, len(goals))
	for _, g := range goals {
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
				Outcome: limit(task.Outcome, 300),
			})
		}
		for _, req := range goal.RecentRequests(g.Requests, maxRequestViews) {
			view.Requests = append(view.Requests, requestView{Text: limit(req.Text, 240), At: req.At})
		}
		views = append(views, view)
	}
	return views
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
	return encodeTool(map[string]any{"goal_id": string(id), "attached": true})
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

func (r *run) prepareBranch(ctx context.Context, job assignment) (assignment, string, error) {
	if r.goals == nil {
		return job, "", nil
	}
	deps := splitIDs(job.DependsOn)
	var depends []domain.GoalTaskID
	if deps != nil {
		depends = make([]domain.GoalTaskID, len(deps))
		for i, id := range deps {
			depends[i] = domain.GoalTaskID(id)
		}
	}
	if job.TaskID != "" {
		existing, err := r.goals.Get(ctx, r.owner, domain.GoalID(job.GoalID))
		if err != nil {
			if text, ok := goalToolText(err); ok {
				return job, text, nil
			}
			return job, "", err
		}
		found := false
		for _, task := range existing.Tasks {
			if string(task.ID) == job.TaskID {
				found = true
				break
			}
		}
		if !found {
			return job, "That branch does not exist on the goal.", nil
		}
	}
	saved, err := r.goals.UpsertTask(ctx, r.owner, domain.GoalTask{
		ID:        domain.GoalTaskID(job.TaskID),
		GoalID:    domain.GoalID(job.GoalID),
		ParentID:  domain.GoalTaskID(job.ParentID),
		Title:     job.BranchTitle,
		Status:    domain.GoalTaskRunning,
		Activity:  "Working",
		DependsOn: depends,
		AgentID:   domain.AgentID(job.Agent),
		SessionID: domain.SessionID(job.SessionID),
	})
	if err != nil {
		if text, ok := goalToolText(err); ok {
			return job, text, nil
		}
		return job, "", err
	}
	job.TaskID = string(saved.ID)
	return job, "", nil
}

func (r *run) finishBranch(job assignment, result dispatchResult) {
	if r.goals == nil || job.GoalID == "" || job.TaskID == "" {
		return
	}
	task := domain.GoalTask{
		ID: domain.GoalTaskID(job.TaskID), GoalID: domain.GoalID(job.GoalID),
		AgentID: domain.AgentID(job.Agent),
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
