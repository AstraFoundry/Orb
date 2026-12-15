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
	"orb.local/core/gateway"
	"orb.local/core/goal"
	"orb.local/core/llm"
	"orb.local/core/project"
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

// fileGoalTool files a goal in a project and tags it (ADR 023).
var fileGoalTool = llm.Tool{
	Name: "file_goal",
	Description: "File a goal in a project and set its tags. A project is a lasting thing the user cares about (a product, a move, a trip), not a repository: it may span several repositories or none. " +
		"Reuse a name from projects when the goal belongs there; name a new project only for a new pursuit. Tags are topics across projects, at most 4 per goal, from the tags vocabulary; add a new tag only when none fits. " +
		"Give source (a folder the project's work happens in) and icon (an image file you saw in that folder that marks the project) when you know them. " +
		"When no image marks it (a trip, a move, or a repository without one), give glyph and color instead.",
	Parameters: map[string]any{
		"type": "object", "additionalProperties": false,
		"required": []string{"goal_id"},
		"properties": map[string]any{
			"goal_id": map[string]string{"type": "string", "description": "Goal to file."},
			"project": map[string]string{"type": "string", "description": "Project name, in the user's language."},
			"tags":    map[string]any{"type": "array", "items": map[string]string{"type": "string"}, "description": "Topic tags such as area:voice; replaces the goal's tags."},
			"source":  map[string]string{"type": "string", "description": "Absolute folder the project's work happens in; later goals there join the project."},
			"icon":    map[string]string{"type": "string", "description": "Absolute path of an image file you found that marks the project."},
			"glyph":   map[string]any{"type": "string", "enum": project.Glyphs, "description": "When no image marks the project: the library icon that fits it best."},
			"color":   map[string]string{"type": "string", "description": "With glyph: the project's color as #RRGGBB, chosen to suit it and to differ from the other projects."},
		},
	},
}

// lookInFolderTool lists a folder, so the agent finds what a project is
// and what marks it itself.
var lookInFolderTool = llm.Tool{
	Name:        "look_in_folder",
	Description: "List files and folders under a folder of the user's work, read-only. Use it to see what a project is and to find the image that marks it.",
	Parameters: map[string]any{
		"type": "object", "additionalProperties": false,
		"required": []string{"path"},
		"properties": map[string]any{
			"path":  map[string]string{"type": "string", "description": "Absolute folder path."},
			"depth": map[string]any{"type": "integer", "minimum": 1, "maximum": 3, "description": "How many levels to list; 1 by default."},
		},
	},
}

// readTextFileTool reads the start of a small text file.
var readTextFileTool = llm.Tool{
	Name:        "read_text_file",
	Description: "Read the start of a small text file in a folder of the user's work, read-only, such as a README or a manifest that names the project.",
	Parameters: map[string]any{
		"type": "object", "additionalProperties": false,
		"required": []string{"path"},
		"properties": map[string]any{
			"path": map[string]string{"type": "string", "description": "Absolute file path."},
		},
	},
}

// mergeTagsTool folds a synonym into the tag that stays.
var mergeTagsTool = llm.Tool{
	Name:        "merge_tags",
	Description: "Fold one tag into another for every goal, when two tags mean the same topic. The old spelling keeps resolving to the tag that stays.",
	Parameters: map[string]any{
		"type": "object", "additionalProperties": false,
		"required": []string{"from", "into"},
		"properties": map[string]any{
			"from": map[string]string{"type": "string", "description": "Tag to retire."},
			"into": map[string]string{"type": "string", "description": "Tag that stays."},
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
			"model":       map[string]string{"type": "string", "description": "Exact model ID from this agent's models list. Omit for the default on new work, or to retain a continued session's model. Use a fresh session to change models."},
			"instruction": map[string]string{"type": "string", "description": "The requested work and the essential context for this assignment."},
			"session_id":  map[string]string{"type": "string", "description": "Resume the session already bound to this branch. Requires branch.task_id. Omit for a fresh session."},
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
	Project  string        `json:"project,omitempty"`
	Tags     []string      `json:"tags,omitempty"`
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
	Agent     string   `json:"agent,omitempty"`
	SessionID string   `json:"session_id,omitempty"`
	Model     string   `json:"model,omitempty"`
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
		Status: string(g.Status), Project: g.Project, Tags: g.Tags,
	}
	tasks := g.Tasks
	if len(tasks) > maxBranchViews {
		tasks = tasks[:maxBranchViews]
	}
	for _, task := range tasks {
		view.Branches = append(view.Branches, branchView{
			ID: string(task.ID), Title: limit(task.Title, 120), Status: string(task.Status),
			Outcome: limit(task.Outcome, 300), DependsOn: idStrings(task.DependsOn), Attempt: task.Attempt,
			Agent: string(task.AgentID), SessionID: string(task.SessionID), Model: task.Model,
		})
	}
	for _, req := range goal.RecentRequests(g.Requests, maxRequestViews) {
		view.Requests = append(view.Requests, requestView{Text: limit(req.Text, 240), At: req.At})
	}
	return view
}

func isGoalTool(name string) bool {
	switch name {
	case openGoalTool.Name, attachGoalTool.Name, mergeGoalsTool.Name, fileGoalTool.Name, mergeTagsTool.Name,
		lookInFolderTool.Name, readTextFileTool.Name:
		return true
	}
	return false
}

// filer is the goal book's filing side, when it has one.
func (r *run) filer() (goal.Filer, bool) {
	f, ok := r.goals.(goal.Filer)
	return f, ok
}

// openGoalSchema adds project and tags to open_goal when goals can be filed.
func openGoalSchema(filing bool) llm.Tool {
	if !filing {
		return openGoalTool
	}
	tool := openGoalTool
	tool.Description += " Name its project (and tags) so it is filed at once."
	tool.Parameters = map[string]any{
		"type": "object", "additionalProperties": false,
		"required": []string{"title", "brief"},
		"properties": map[string]any{
			"title":   map[string]string{"type": "string", "description": "Short name of the outcome."},
			"brief":   map[string]string{"type": "string", "description": "Why this goal exists."},
			"project": map[string]string{"type": "string", "description": "Project the goal belongs to; reuse a name from projects."},
			"tags":    map[string]any{"type": "array", "items": map[string]string{"type": "string"}, "description": "Topic tags from the tags vocabulary."},
		},
	}
	return tool
}

func (r *run) fileGoal(ctx context.Context, raw string) (string, error) {
	f, ok := r.filer()
	if !ok {
		return encodeTool(map[string]string{"error": "Filing is unavailable."})
	}
	var input struct {
		GoalID  string    `json:"goal_id"`
		Project string    `json:"project"`
		Tags    *[]string `json:"tags"`
		Source  string    `json:"source"`
		Icon    string    `json:"icon"`
		Glyph   string    `json:"glyph"`
		Color   string    `json:"color"`
	}
	if err := decodeObject(raw, &input); err != nil || strings.TrimSpace(input.GoalID) == "" {
		return encodeTool(map[string]string{"error": "Name the goal to file."})
	}
	req := goal.FileRequest{Project: input.Project, Source: strings.TrimSpace(input.Source), Icon: strings.TrimSpace(input.Icon),
		Glyph: input.Glyph, Color: input.Color}
	if input.Tags != nil {
		req.Tags = append([]string{}, *input.Tags...)
	}
	filed, err := f.FileGoal(ctx, r.owner, domain.GoalID(strings.TrimSpace(input.GoalID)), req)
	if err != nil {
		return encodeTool(map[string]string{"error": filingError(err)})
	}
	return encodeTool(map[string]any{"goal_id": string(filed.ID), "project": filed.Project, "tags": filed.Tags})
}

func (r *run) lookInFolder(ctx context.Context, raw string) (string, error) {
	if r.folders == nil {
		return encodeTool(map[string]string{"error": "Folders are unavailable."})
	}
	var input struct {
		Path  string `json:"path"`
		Depth int    `json:"depth"`
	}
	if err := decodeObject(raw, &input); err != nil || strings.TrimSpace(input.Path) == "" {
		return encodeTool(map[string]string{"error": "Name an absolute folder."})
	}
	entries, err := r.folders.List(ctx, strings.TrimSpace(input.Path), min(max(input.Depth, 1), 3))
	if err != nil {
		return encodeTool(map[string]string{"error": err.Error()})
	}
	return encodeTool(map[string]any{"entries": entries})
}

func (r *run) readTextFile(ctx context.Context, raw string) (string, error) {
	if r.folders == nil {
		return encodeTool(map[string]string{"error": "Folders are unavailable."})
	}
	var input struct {
		Path string `json:"path"`
	}
	if err := decodeObject(raw, &input); err != nil || strings.TrimSpace(input.Path) == "" {
		return encodeTool(map[string]string{"error": "Name an absolute file."})
	}
	text, err := r.folders.ReadText(ctx, strings.TrimSpace(input.Path))
	if err != nil {
		return encodeTool(map[string]string{"error": err.Error()})
	}
	return encodeTool(map[string]any{"text": text})
}

func (r *run) mergeTags(ctx context.Context, raw string) (string, error) {
	f, ok := r.filer()
	if !ok {
		return encodeTool(map[string]string{"error": "Filing is unavailable."})
	}
	var input struct {
		From string `json:"from"`
		Into string `json:"into"`
	}
	if err := decodeObject(raw, &input); err != nil {
		return encodeTool(map[string]string{"error": "Name both tags."})
	}
	if err := f.MergeTag(ctx, r.owner, input.From, input.Into); err != nil {
		return encodeTool(map[string]string{"error": filingError(err)})
	}
	return encodeTool(map[string]any{"merged": true})
}

// filingError is a filing failure the model can act on: the registry's own
// sentence for a refused name or tag, a plain one otherwise.
func filingError(err error) string {
	if errors.Is(err, project.ErrInvalid) {
		return strings.TrimPrefix(err.Error(), project.ErrInvalid.Error()+": ")
	}
	if errors.Is(err, goal.ErrNotFound) {
		return "That goal does not exist."
	}
	return "Filing failed."
}

// unfiledView is a goal not yet in a project and where its work runs.
type unfiledView struct {
	GoalID string `json:"goal_id"`
	Folder string `json:"folder"`
}

// vocabulary is the project names and tags the model reuses, and the goals
// it still has to file.
func vocabulary(ctx context.Context, book goal.Book, owner string) (projects, tags []string, unfiled []unfiledView) {
	f, ok := book.(goal.Filer)
	if !ok {
		return nil, nil, nil
	}
	v, err := f.Vocabulary(ctx, owner)
	if err != nil {
		slog.Warn("goal vocabulary", "err", err)
		return nil, nil, nil
	}
	for id, folder := range v.Unfiled {
		unfiled = append(unfiled, unfiledView{GoalID: string(id), Folder: folder})
	}
	slices.SortFunc(unfiled, func(a, b unfiledView) int { return strings.Compare(a.GoalID, b.GoalID) })
	if len(unfiled) > 8 {
		unfiled = unfiled[:8]
	}
	return v.Projects, v.Tags, unfiled
}

// filing reports whether the goal book can file goals.
func (r *run) filing() bool {
	_, ok := r.filer()
	return r.goals != nil && ok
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
	case fileGoalTool.Name:
		return r.fileGoal(ctx, call.Arguments)
	case mergeTagsTool.Name:
		return r.mergeTags(ctx, call.Arguments)
	case lookInFolderTool.Name:
		return r.lookInFolder(ctx, call.Arguments)
	case readTextFileTool.Name:
		return r.readTextFile(ctx, call.Arguments)
	default:
		return encodeTool(map[string]string{"error": "Unknown goal tool."})
	}
}

func (r *run) openGoal(ctx context.Context, raw string) (string, error) {
	var input struct {
		Title   string   `json:"title"`
		Brief   string   `json:"brief"`
		Project string   `json:"project"`
		Tags    []string `json:"tags"`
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
		if err := r.goals.Attach(ctx, r.owner, existing.ID, r.goalRequest()); err != nil {
			return goalToolError(err)
		}
		r.opened[existing.ID] = true
		return r.withBranches(ctx, existing.ID, map[string]any{
			"goal_id":  string(existing.ID),
			"existing": true,
			"reason":   "A goal for this outcome already exists; its branches and results are in active_goals.",
		})
	}
	opened, err := r.goals.OpenRequest(ctx, r.owner, input.Title, input.Brief, r.goalRequest())
	if err != nil {
		return goalToolError(err)
	}
	r.opened[opened.ID] = true
	out := map[string]any{"goal_id": string(opened.ID)}
	if f, ok := r.filer(); ok && (strings.TrimSpace(input.Project) != "" || len(input.Tags) > 0) {
		var tags []string
		if len(input.Tags) > 0 {
			tags = input.Tags
		}
		if filed, err := f.FileGoal(ctx, r.owner, opened.ID, goal.FileRequest{Project: input.Project, Tags: tags}); err != nil {
			out["filing_error"] = filingError(err)
		} else {
			out["project"], out["tags"] = filed.Project, filed.Tags
		}
	}
	return encodeTool(out)
}

// goalRequest is the request a goal records: the user's own words when the
// objective wraps them (a comment), and where they asked.
func (r *run) goalRequest() domain.GoalRequest {
	t := r.execution.Task
	text := t.Request
	if text == "" {
		text = r.objective
	}
	return domain.GoalRequest{Text: text, TaskID: string(t.ID), Conversation: t.ConversationID}
}

func (r *run) attachGoal(ctx context.Context, raw string) (string, error) {
	var input struct {
		GoalID string `json:"goal_id"`
	}
	if err := decodeObject(raw, &input); err != nil || strings.TrimSpace(input.GoalID) == "" {
		return encodeTool(map[string]string{"error": "Name the goal to attach this request to."})
	}
	id := domain.GoalID(strings.TrimSpace(input.GoalID))
	err := r.goals.Attach(ctx, r.owner, id, r.goalRequest())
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
		TaskID:       domain.GoalTaskID(job.TaskID),
		Title:        job.BranchTitle,
		ParentID:     domain.GoalTaskID(job.ParentID),
		DependsOn:    dependIDs(job),
		Agent:        domain.AgentID(job.Agent),
		SessionID:    domain.SessionID(job.SessionID),
		NewSessionID: domain.SessionID(job.NewSessionID),
		Model:        job.Model,
		Instruction:  job.Instruction,
		Rerun:        job.Rerun,
		Receipt:      string(r.execution.Task.ID),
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
	case errors.Is(result.err, gateway.ErrBusy):
		task.Status = domain.GoalTaskQueued
		task.Activity = "Waiting for the session to become available"
	case errors.Is(result.err, gateway.ErrModel):
		task.Status = domain.GoalTaskFailed
		task.Outcome = "This agent could not use the requested model."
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
