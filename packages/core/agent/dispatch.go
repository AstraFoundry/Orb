package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"path/filepath"
	"strings"
	"sync"

	"orb.local/core/gateway"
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

type run struct {
	execution *task.Execution
	messages  []llm.Message
	agents    map[string]bool
	sessions  map[sessionKey]sessionView
	outcomes  map[sessionKey]gateway.Outcome
	reports   map[assignment]dispatchReport
	artifacts []task.Artifact
	attempted bool
	succeeded bool
}

type assignment struct {
	Agent       string `json:"agent"`
	Instruction string `json:"instruction"`
	SessionID   string `json:"session_id"`
}

type dispatchReport struct {
	Agent     string   `json:"agent,omitempty"`
	SessionID string   `json:"session_id,omitempty"`
	Result    string   `json:"result,omitempty"`
	Artifacts []string `json:"artifacts,omitempty"`
	Error     string   `json:"error,omitempty"`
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
	entries := make([]*batchEntry, len(calls))
	byAgent := make(map[string][]*batchEntry)
	prepared := make(map[assignment]*batchEntry)
	ids := make(map[string]bool)
	for index, call := range calls {
		if call.ID == "" || ids[call.ID] {
			return nil, errors.New("the Main Agent returned invalid tool call IDs")
		}
		ids[call.ID] = true
		job, problem := r.parse(call)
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
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	messages := make([]llm.Message, 0, len(calls))
	for index, entry := range entries {
		if prepared[entry.job] == entry {
			r.record(entry.job, entry.result)
			delete(prepared, entry.job)
		}
		data, _ := json.Marshal(entry.result.report)
		messages = append(messages, llm.Message{Role: "tool", ToolCallID: calls[index].ID, Content: string(data)})
	}
	return messages, nil
}

func (r *run) parse(call llm.ToolCall) (assignment, string) {
	var job assignment
	if call.Name != dispatchTool.Name || len(call.Arguments) > 32000 || !strings.HasPrefix(strings.TrimSpace(call.Arguments), "{") {
		return job, "Invalid dispatch request."
	}
	decoder := json.NewDecoder(strings.NewReader(call.Arguments))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&job) != nil || decoder.Decode(new(any)) != io.EOF {
		return assignment{}, "Invalid dispatch arguments."
	}
	job.Instruction = strings.TrimSpace(job.Instruction)
	if job.Instruction == "" || !r.agents[job.Agent] {
		return job, "Choose a ready agent and provide an instruction."
	}
	if job.SessionID != "" {
		key := sessionKey{job.Agent, job.SessionID}
		_, known := r.sessions[key]
		_, opened := r.outcomes[key]
		if !known && !opened {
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
	work := gateway.Work{SessionID: job.SessionID, Instruction: job.Instruction}
	key := sessionKey{job.Agent, job.SessionID}
	if job.SessionID == "" {
		work.Conversation = r.execution.Options.Conversation
	} else {
		work.Cwd = r.sessions[key].Cwd
		work.Continuation = r.outcomes[key].Continuation
	}
	outcome, err := r.execution.Dispatch(ctx, job.Agent, work)
	report := dispatchReport{Agent: job.Agent}
	if err != nil {
		report.Error = "The agent did not produce a final result."
	} else {
		report.SessionID, report.Result = outcome.SessionID, limit(outcome.Text, 12000)
		report.Artifacts = outcome.Artifacts
	}
	return dispatchResult{report: report, outcome: outcome, err: err}
}

func (r *run) record(job assignment, result dispatchResult) {
	r.attempted = true
	r.reports[job] = result.report
	if result.err != nil {
		return
	}
	r.succeeded = true
	outcome := result.outcome
	if outcome.SessionID != "" {
		key := sessionKey{job.Agent, outcome.SessionID}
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
