package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"orb.local/core/domain"
	"slices"
	"strings"

	"orb.local/core/contextindex"
	"orb.local/core/gateway"
	"orb.local/core/goal"
	"orb.local/core/llm"
	"orb.local/core/task"
)

const maxRounds = 8

// Memory retrieves the active library's standing preferences and relevant facts.
type Memory interface {
	Retrieve(context.Context, string) (string, error)
}

// Sessions reads known Orb session bindings by agent ID.
type Sessions interface {
	Sessions(agentID string) []gateway.SessionBinding
}

type Config struct {
	Model    llm.Model
	Gateway  gateway.Gateway
	Sessions Sessions
	Memory   Memory
	// ContextIndex recalls Orb's own turns, entries, tools, diffs, goals, and feed posts.
	// A nil index leaves the Main Agent without search_context and read_evidence.
	ContextIndex contextindex.Index
	// Goals is the book of outcomes the superagent owns. A nil book leaves
	// dispatch_agent without goal tools, for callers that do not keep goals.
	Goals goal.Book
	// Perception supplies observations for the given owner and conversation.
	Perception func(owner, conversationID string) string
	// Subscriptions lets the Main Agent subscribe itself to schedules and
	// events, such as a daily digest, and cancel them (ADR 024). Nil leaves
	// it without subscribe and unsubscribe.
	Subscriptions Subscriptions
	// Folders lets the Main Agent look in a project's folders to name the
	// project and find its icon itself (ADR 023). Nil leaves it without
	// look_in_folder and read_text_file.
	Folders Folders
}

// Subscriptions are the triggers the Main Agent keeps for itself. A fired
// subscription comes back as a task whose objective is its instruction.
type Subscriptions interface {
	Subscribe(ctx context.Context, kind domain.TriggerKind, spec, name, instruction string) (domain.Trigger, error)
	Unsubscribe(ctx context.Context, id domain.TriggerID) error
	Subscriptions() []domain.Trigger
}

// Folders is a read-only view of the user's folders. The adapter decides
// which folders it serves and how much.
type Folders interface {
	// List returns the entries under dir, depth levels deep (1 to 3).
	List(ctx context.Context, dir string, depth int) ([]FolderEntry, error)
	// ReadText returns the start of a small text file.
	ReadText(ctx context.Context, path string) (string, error)
}

// FolderEntry is one file or folder a listing found.
type FolderEntry struct {
	Path string `json:"path"`
	Dir  bool   `json:"dir,omitempty"`
	Size int64  `json:"size,omitempty"`
}

type Agent struct {
	config  Config
	planner planner
}

func New(config Config) (*Agent, error) {
	if config.Model == nil || config.Gateway == nil {
		return nil, errors.New("the Main Agent requires a model and agent gateway")
	}
	return &Agent{config: config}, nil
}

var _ task.Worker = (*Agent)(nil).Run

// Run is the task.Config.Worker for unpinned tasks admitted by spawn_thinking.
func (a *Agent) Run(ctx context.Context, execution *task.Execution) (task.Result, error) {
	run := a.prepare(ctx, execution)
	defer run.releaseLeases()
	required := execution.Options.RequiredWorker != ""
	if required && len(run.agents) == 0 {
		return task.Result{}, errors.New("the requested coding agent is unavailable")
	}
	reminded := false
	request := llm.Request{Messages: run.messages, Tools: agentTools(run.agents, run.index, run.goals != nil, run.filing(), run.folders != nil, run.subs != nil), MaxTokens: 4096}
	for round := range maxRounds + 1 {
		if round == maxRounds {
			execution.Finalize()
			request.Tools = nil
		}
		message, err := complete(ctx, a.config.Model, request)
		if err != nil {
			return task.Result{}, err
		}
		if len(message.ToolCalls) == 0 {
			if strings.TrimSpace(message.Content) == "" {
				return task.Result{}, errors.New("the Main Agent returned an empty result")
			}
			// The voice receipt only admits the task. A model's own answer,
			// an attached branch or a historical replay cannot attest a new review.
			if required && !run.attempted && !reminded && round < maxRounds {
				reminded = true
				request.Messages = slices.Clone(request.Messages)
				request.Messages[0].Content += "\nAn independent report is still missing. Call dispatch_agent for the requested assignment now. Do not answer it yourself."
				continue
			}
			if required && !run.verified {
				return task.Result{}, errors.New("the requested worker did not return an independent report")
			}
			if run.attempted && !run.succeeded {
				return task.Result{}, errors.New("no dispatched agent produced a final result")
			}
			execution.Finalize()
			return task.Result{Text: strings.TrimSpace(message.Content), Artifacts: run.artifacts}, nil
		}
		if len(request.Tools) == 0 {
			return task.Result{}, errors.New("the Main Agent called a tool during final synthesis")
		}
		request.Messages = append(request.Messages, message)
		results, err := run.dispatch(ctx, message.ToolCalls)
		if err != nil {
			return task.Result{}, err
		}
		request.Messages = append(request.Messages, results...)
	}
	return task.Result{}, errors.New("the Main Agent reached its planning limit")
}

func complete(ctx context.Context, model llm.Model, request llm.Request) (llm.Message, error) {
	streamCtx, stop := context.WithCancel(ctx)
	defer stop()
	stream, err := model.Stream(streamCtx, request)
	if err != nil {
		return llm.Message{}, fmt.Errorf("start Main Agent completion: %w", err)
	}
	var text strings.Builder
	message := llm.Message{Role: "assistant"}
	for {
		select {
		case <-ctx.Done():
			return llm.Message{}, ctx.Err()
		case delta, ok := <-stream:
			if !ok {
				if err := ctx.Err(); err != nil {
					return llm.Message{}, err
				}
				return llm.Message{}, errors.New("the Main Agent stream ended before completion")
			}
			if delta.Err != nil {
				return llm.Message{}, fmt.Errorf("stream Main Agent completion: %w", delta.Err)
			}
			text.WriteString(delta.Text)
			message.ToolCalls = append(message.ToolCalls, delta.ToolCalls...)
			if delta.ProviderState != nil {
				message.ProviderState = delta.ProviderState
			}
			if delta.Done {
				message.Content = text.String()
				return message, ctx.Err()
			}
		}
	}
}

func agentTools(agents map[string]bool, index contextindex.Index, goals, filing, folders, subs bool) []llm.Tool {
	var tools []llm.Tool
	if goals {
		tools = append(tools, openGoalSchema(filing), attachGoalTool, mergeGoalsTool)
		if filing {
			tools = append(tools, fileGoalTool, mergeTagsTool)
			if folders {
				tools = append(tools, lookInFolderTool, readTextFileTool)
			}
		}
	}
	if subs {
		tools = append(tools, subscribeTool, unsubscribeTool)
	}
	if len(agents) > 0 {
		tools = append(tools, dispatchSchema(goals))
	}
	if index != nil {
		tools = append(tools, searchContextTool, readEvidenceTool)
	}
	if len(tools) == 0 {
		return nil
	}
	return tools
}

func limit(text string, maxRunes int) string {
	for i := range text {
		if maxRunes == 0 {
			return text[:i] + "…"
		}
		maxRunes--
	}
	return text
}

func memoryContext(ctx context.Context, memory Memory, objective string) string {
	if memory == nil {
		return ""
	}
	text, err := memory.Retrieve(ctx, objective)
	if err != nil {
		slog.Warn("Main Agent memory retrieval failed")
		return ""
	}
	return limit(text, 16000)
}
