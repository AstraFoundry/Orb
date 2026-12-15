package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"unicode"

	"orb.local/core/contextindex"
	"orb.local/core/domain"
	"orb.local/core/gateway"
	"orb.local/core/goal"
	"orb.local/core/llm"
	"orb.local/core/task"
)

const maxBatch = 8

var dispatchTool = llm.Tool{
	Name: "dispatch_agent", Description: "Assign one self-contained turn to a mounted agent and collect its final report.",
	Parameters: map[string]any{
		"type": "object", "additionalProperties": false,
		"required": []string{"agent", "instruction"},
		"properties": map[string]any{
			"agent":       map[string]string{"type": "string", "description": "ID of a ready mounted agent."},
			"instruction": map[string]string{"type": "string", "description": "The requested work and the essential context for this assignment."},
			"session_id":  map[string]string{"type": "string", "description": "Known Orb project session to continue, if needed."},
		},
	},
}

var searchContextTool = llm.Tool{
	Name:        "search_context",
	Description: "Search Orb's own turns, entries, tools, diffs, goals, and feed posts. Returns found false when nothing matches. Do not invent history.",
	Parameters: map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"query"},
		"properties": map[string]any{
			"query":      map[string]string{"type": "string", "description": "Natural-language search over local Orb records."},
			"kind":       map[string]any{"type": "string", "enum": []string{"turn", "entry", "tool", "diff", "goal", "post", "comment"}},
			"goal_id":    map[string]string{"type": "string", "description": "Optional goal filter."},
			"session_id": map[string]string{"type": "string", "description": "Optional session filter."},
			"limit":      map[string]any{"type": "integer", "description": "Maximum hits to return."},
		},
	},
}

var readEvidenceTool = llm.Tool{
	Name:        "read_evidence",
	Description: "Read the exact Orb span cited by a search_context hit. Returns found false when the span is missing. Do not invent history.",
	Parameters: map[string]any{
		"type": "object", "additionalProperties": false,
		"properties": map[string]any{
			"goal_id":     map[string]string{"type": "string"},
			"session_id":  map[string]string{"type": "string"},
			"post_id":     map[string]string{"type": "string"},
			"entry_start": map[string]any{"type": "integer"},
			"entry_end":   map[string]any{"type": "integer"},
			"file_paths":  map[string]any{"type": "array", "items": map[string]string{"type": "string"}},
		},
	},
}

type run struct {
	execution  *task.Execution
	messages   []llm.Message
	agents     map[string]bool
	sessions   map[sessionKey]sessionView
	outcomes   map[sessionKey]gateway.Outcome
	reports    map[assignment]dispatchReport
	artifacts  []task.Artifact
	index      contextindex.Index
	goals      goal.Book
	folders    Folders
	subs       Subscriptions
	planner    *planner
	leases     map[domain.GoalID]func()
	leaseOrder []domain.GoalID
	opened     map[domain.GoalID]bool
	owner      string
	objective  string
	attempted  bool
	succeeded  bool
	verified   bool
}

type assignment struct {
	Agent        string
	Instruction  string
	SessionID    string
	NewSessionID string
	Model        string
	GoalID       string
	BranchTitle  string
	ParentID     string
	TaskID       string
	DependsOn    string
	HasDepends   bool
	Rerun        bool
	Attempt      int
}

type dispatchReport struct {
	Agent     string   `json:"agent,omitempty"`
	Model     string   `json:"model,omitempty"`
	SessionID string   `json:"session_id,omitempty"`
	GoalID    string   `json:"goal_id,omitempty"`
	TaskID    string   `json:"task_id,omitempty"`
	Result    string   `json:"result,omitempty"`
	Artifacts []string `json:"artifacts,omitempty"`
	Error     string   `json:"error,omitempty"`
	Replayed  bool     `json:"replayed,omitempty"`
	Status    string   `json:"status,omitempty"`
	Reason    string   `json:"reason,omitempty"`
	WaitingOn []string `json:"waiting_on,omitempty"`
}

type dispatchResult struct {
	report  dispatchReport
	outcome gateway.Outcome
	err     error
}

type batchEntry struct {
	job    assignment
	result dispatchResult
}

func (r *run) dispatch(ctx context.Context, calls []llm.ToolCall) ([]llm.Message, error) {
	if len(calls) > maxBatch {
		return nil, errors.New("the Main Agent requested too many agent assignments in one turn")
	}
	if err := r.leasePlanning(ctx, calls); err != nil {
		return nil, err
	}
	ids := make(map[string]bool, len(calls))
	messages := make([]llm.Message, len(calls))
	var rest []llm.ToolCall
	var restAt []int
	for i, call := range calls {
		if call.ID == "" || ids[call.ID] {
			return nil, errors.New("the Main Agent returned invalid tool call IDs")
		}
		ids[call.ID] = true
		if r.subs != nil && (call.Name == subscribeTool.Name || call.Name == unsubscribeTool.Name) {
			messages[i] = llm.Message{Role: "tool", ToolCallID: call.ID, Content: r.execSubscription(ctx, call)}
			continue
		}
		if r.goals != nil && isGoalTool(call.Name) {
			content, err := r.execGoalTool(ctx, call)
			if err != nil {
				return nil, err
			}
			messages[i] = llm.Message{Role: "tool", ToolCallID: call.ID, Content: content}
			continue
		}
		rest = append(rest, call)
		restAt = append(restAt, i)
	}
	if len(rest) == 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return messages, nil
	}
	if r.index == nil || !hasContextCall(rest) {
		agentMessages, err := r.dispatchAgents(ctx, rest)
		if err != nil {
			return nil, err
		}
		r.releaseDispatched(ctx, rest)
		for i, message := range agentMessages {
			messages[restAt[i]] = message
		}
		return messages, nil
	}
	var agentCalls []llm.ToolCall
	var agentAt []int
	for i, call := range rest {
		if call.Name != searchContextTool.Name && call.Name != readEvidenceTool.Name {
			agentCalls = append(agentCalls, call)
			agentAt = append(agentAt, i)
			continue
		}
		content, err := r.execContextTool(ctx, call)
		if err != nil {
			return nil, err
		}
		messages[restAt[i]] = llm.Message{Role: "tool", ToolCallID: call.ID, Content: content}
	}
	if len(agentCalls) == 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return messages, nil
	}
	agentMessages, err := r.dispatchAgents(ctx, agentCalls)
	if err != nil {
		return nil, err
	}
	r.releaseDispatched(ctx, agentCalls)
	for i, message := range agentMessages {
		messages[restAt[agentAt[i]]] = message
	}
	return messages, nil
}

func hasContextCall(calls []llm.ToolCall) bool {
	for _, call := range calls {
		if call.Name == searchContextTool.Name || call.Name == readEvidenceTool.Name {
			return true
		}
	}
	return false
}

func (r *run) execContextTool(ctx context.Context, call llm.ToolCall) (string, error) {
	switch call.Name {
	case searchContextTool.Name:
		return r.searchContext(ctx, call.Arguments)
	case readEvidenceTool.Name:
		return r.readEvidence(ctx, call.Arguments)
	default:
		return "", errors.New("unknown context tool")
	}
}

func (r *run) searchContext(ctx context.Context, raw string) (string, error) {
	var input struct {
		Query     string `json:"query"`
		Kind      string `json:"kind"`
		GoalID    string `json:"goal_id"`
		SessionID string `json:"session_id"`
		Limit     int    `json:"limit"`
	}
	if err := decodeObject(raw, &input); err != nil || (input.Kind != "" && !contextindex.RecordKind(input.Kind).Valid()) {
		return encodeContext(contextindex.SearchResult(nil))
	}
	q := contextindex.Query{Text: input.Query, GoalID: input.GoalID, SessionID: input.SessionID, Limit: input.Limit}
	if input.Kind != "" {
		q.Kinds = []contextindex.RecordKind{contextindex.RecordKind(input.Kind)}
	}
	hits, err := r.index.Search(ctx, q)
	if err != nil {
		return "", fmt.Errorf("search local context: %w", err)
	}
	return encodeContext(contextindex.SearchResult(hits))
}

func (r *run) readEvidence(ctx context.Context, raw string) (string, error) {
	var input struct {
		GoalID     string   `json:"goal_id"`
		SessionID  string   `json:"session_id"`
		PostID     string   `json:"post_id"`
		EntryStart int      `json:"entry_start"`
		EntryEnd   int      `json:"entry_end"`
		FilePaths  []string `json:"file_paths"`
	}
	if err := decodeObject(raw, &input); err != nil {
		return encodeContext(contextindex.EvidenceResult(""))
	}
	text, err := r.index.ReadEvidence(ctx, contextindex.EvidenceRef{
		GoalID: input.GoalID, SessionID: input.SessionID, PostID: input.PostID,
		EntryStart: input.EntryStart, EntryEnd: input.EntryEnd, FilePaths: input.FilePaths,
	})
	if err != nil {
		return "", fmt.Errorf("read local evidence: %w", err)
	}
	return encodeContext(contextindex.EvidenceResult(limit(text, 12000)))
}

func decodeObject(raw string, dest any) error {
	raw = strings.TrimSpace(raw)
	if raw == "" || !strings.HasPrefix(raw, "{") {
		return errors.New("invalid context tool arguments")
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dest); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("invalid context tool arguments")
	}
	return nil
}

func encodeContext(payload any) (string, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode context tool result: %w", err)
	}
	return string(data), nil
}

func (r *run) dispatchAgents(ctx context.Context, calls []llm.ToolCall) ([]llm.Message, error) {
	if len(calls) > maxBatch {
		return nil, errors.New("the Main Agent requested too many agent assignments in one turn")
	}
	if r.goals != nil {
		return r.dispatchGated(ctx, calls)
	}
	entries := make([]*batchEntry, len(calls))
	byAgent := make(map[string][]*batchEntry)
	prepared := make(map[assignment]*batchEntry)
	ids := make(map[string]bool)
	for index, call := range calls {
		if call.ID == "" || ids[call.ID] {
			return nil, errors.New("the Main Agent returned invalid tool call IDs")
		}
		ids[call.ID] = true
		job, problem := r.parse(ctx, call)
		entry := &batchEntry{job: job}
		entries[index] = entry
		if problem != "" {
			entry.result.report.Error = problem
		} else if report, seen := r.reports[job]; seen {
			entry.result.report = report
		} else if duplicate := prepared[job]; duplicate != nil {
			entries[index] = duplicate
		} else {
			prepared[job] = entry
			byAgent[job.Agent] = append(byAgent[job.Agent], entry)
		}
	}
	// DeepSeek dispatches subordinate sessions independently. Keep submissions
	// to one port ordered because its coordinator may be shared.
	var workers sync.WaitGroup
	for _, jobs := range byAgent {
		workers.Go(func() {
			for _, entry := range jobs {
				entry.result = r.submit(ctx, entry.job)
			}
		})
	}
	workers.Wait()
	messages := make([]llm.Message, 0, len(calls))
	for index, entry := range entries {
		if prepared[entry.job] == entry {
			r.record(entry.job, entry.result)
			delete(prepared, entry.job)
		}
		data, _ := json.Marshal(entry.result.report)
		messages = append(messages, llm.Message{Role: "tool", ToolCallID: calls[index].ID, Content: string(data)})
	}
	// Record before returning so a cancelled turn does not leave a branch running.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return messages, nil
}

func (r *run) parse(ctx context.Context, call llm.ToolCall) (assignment, string) {
	var input struct {
		Agent       string `json:"agent"`
		Instruction string `json:"instruction"`
		SessionID   string `json:"session_id"`
		Model       string `json:"model"`
		GoalID      string `json:"goal_id"`
		Branch      *struct {
			Title     string    `json:"title"`
			ParentID  string    `json:"parent_id"`
			DependsOn *[]string `json:"depends_on"`
			TaskID    string    `json:"task_id"`
			Rerun     bool      `json:"rerun"`
		} `json:"branch"`
	}
	if call.Name != dispatchTool.Name || len(call.Arguments) > 32000 || !strings.HasPrefix(strings.TrimSpace(call.Arguments), "{") {
		return assignment{}, "Invalid dispatch request."
	}
	decoder := json.NewDecoder(strings.NewReader(call.Arguments))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		return assignment{}, "Invalid dispatch arguments."
	}
	job := assignment{
		Agent: input.Agent, Instruction: strings.TrimSpace(input.Instruction),
		SessionID: input.SessionID, GoalID: strings.TrimSpace(input.GoalID), Model: strings.TrimSpace(input.Model),
	}
	if input.Branch != nil {
		job.BranchTitle = strings.TrimSpace(input.Branch.Title)
		job.ParentID = strings.TrimSpace(input.Branch.ParentID)
		job.TaskID = strings.TrimSpace(input.Branch.TaskID)
		job.Rerun = input.Branch.Rerun
		if input.Branch.DependsOn != nil {
			job.HasDepends = true
			job.DependsOn = strings.Join(*input.Branch.DependsOn, ",")
		}
	}
	job = r.resolveGoalID(ctx, job)
	if job.Instruction == "" || !r.agents[job.Agent] {
		return job, "Choose a ready agent and provide an instruction."
	}
	if job.Model != "" && (r.goals == nil || len(job.Model) > 256 || strings.ContainsFunc(job.Model, unicode.IsControl)) {
		return job, "Choose a valid model ID for a goal branch."
	}
	if problem := r.rejectDispatch(job); problem != "" {
		return job, problem
	}
	if job.SessionID != "" {
		key := sessionKey{job.Agent, job.SessionID}
		if r.goals != nil {
			if job.TaskID == "" || job.Rerun || r.sessions[key].branchID != job.TaskID {
				return job, "Continue with the existing branch's own session and task ID, or omit the session to start fresh."
			}
			if job.Model != "" && job.Model != r.sessions[key].model {
				return job, "To change the model, start a fresh session for this branch."
			}
			return job, ""
		}
		_, known := r.sessions[key]
		_, opened := r.outcomes[key]
		if r.sessions[key].branchID != "" || (!known && !opened) {
			return job, "That session is unavailable for this agent."
		}
	}
	return job, ""
}

func (r *run) submit(ctx context.Context, job assignment) dispatchResult {
	if err := ctx.Err(); err != nil {
		return dispatchResult{err: err}
	}
	// deep-dive.md §7: a submitted subordinate turn yields admission. Later
	// calls are ignored once the receipt is already delegated.
	r.execution.Delegate()
	work := gateway.Work{SessionID: job.SessionID, NewSessionID: job.NewSessionID, Model: job.Model, Instruction: job.Instruction}
	if r.goals != nil {
		work.BranchID = job.TaskID
		work.GoalID = job.GoalID
	}
	key := sessionKey{job.Agent, job.SessionID}
	if job.SessionID == "" {
		work.Conversation = r.execution.Options.Conversation
	} else {
		work.Cwd = r.sessions[key].Cwd
		work.Continuation = r.outcomes[key].Continuation
	}
	outcome, err := r.execution.Dispatch(ctx, job.Agent, work)
	report := dispatchReport{Agent: job.Agent, GoalID: job.GoalID, TaskID: job.TaskID}
	if err != nil {
		report.Error = "The agent did not produce a final result."
		switch {
		case errors.Is(err, gateway.ErrModel):
			report.Error = "This agent could not use the requested model."
		case errors.Is(err, gateway.ErrBusy):
			report.Error = "That session is already in use."
		case errors.Is(err, gateway.ErrSession):
			report.Error = "That session is unavailable for this branch."
		case errors.Is(err, gateway.ErrUnsupported) && job.SessionID != "":
			report.Error = "This agent cannot restore that session. Omit the session ID to start fresh."
		}
	} else {
		report.Model = job.Model
		report.SessionID, report.Result = outcome.SessionID, limit(outcome.Text, 12000)
		report.Artifacts = outcome.Artifacts
	}
	return dispatchResult{report: report, outcome: outcome, err: err}
}

func (r *run) record(job assignment, result dispatchResult) {
	r.attempted = true
	r.finishBranch(job, result)
	if r.goals == nil {
		r.reports[job] = result.report
	}
	if result.err != nil {
		return
	}
	r.succeeded = true
	outcome := result.outcome
	if outcome.StopReason == "end_turn" && (strings.TrimSpace(outcome.Text) != "" || len(outcome.Artifacts) > 0) {
		r.verified = true
	}
	if outcome.SessionID != "" {
		key := sessionKey{job.Agent, outcome.SessionID}
		if job.NewSessionID != "" {
			r.sessions[key] = sessionView{ID: outcome.SessionID, branchID: job.TaskID, model: job.Model}
		}
		if outcome.Continuation == nil {
			outcome.Continuation = r.outcomes[key].Continuation
		}
		r.outcomes[key] = outcome
	}
	for _, ref := range outcome.Artifacts {
		if ref == "" {
			continue
		}
		seen := false
		for _, artifact := range r.artifacts {
			if artifact.Ref == ref {
				seen = true
				break
			}
		}
		if !seen {
			r.artifacts = append(r.artifacts, artifact(ref))
		}
	}
}

func artifact(ref string) task.Artifact {
	if parsed, err := url.Parse(ref); err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != "" {
		return task.Artifact{Kind: "link", Name: parsed.Host, Ref: ref}
	}
	return task.Artifact{Kind: "file", Name: filepath.Base(ref), Ref: ref}
}
