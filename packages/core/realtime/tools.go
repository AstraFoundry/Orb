package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"orb.local/core/task"
)

// ErrScreenOff is a known local prerequisite. Unknown adapter errors
// stay private, including any user-controlled error text.
var ErrScreenOff = errors.New("screen viewing is off")

// ToolHandler implements an optional frontend tool with a configuration-owned schema.
type ToolHandler struct {
	DiscardPreview func()        `json:"-"`
	WindowPreview  WindowPreview `json:"-"`
	Tool           Tool
	Run            func(context.Context, json.RawMessage) (any, error)
}

func frontendTools(tasks bool, language string) []Tool {
	field := func(description string) map[string]any {
		return map[string]any{"type": "string", "description": description}
	}
	schema := func(required []string, properties map[string]any) map[string]any {
		if properties == nil {
			properties = map[string]any{}
		}
		s := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
		if len(required) > 0 {
			s["required"] = required
		}
		return s
	}
	tools := []Tool{
		{ToolCurrentTime, "Get the current local time and timezone.", schema(nil, nil)},
		{ToolRest, "Stop listening and speaking once this exchange is finished. Say at most one short closing sentence first, then call this. Use it only when you have nothing further to hear or say.", schema(nil, nil)},
		{ToolWake, "Start listening and speaking. Call this when a timer, reminder, or result needs you to talk and you are quiet, then speak.", schema(nil, nil)},
		{ToolPostNote, "Put a long answer in Home history. say is the one or two sentences for the home stage and for speech. body is the full note. Do not speak or show body.", schema([]string{"say", "body"}, map[string]any{
			"say":  field("One or two short sentences to speak and show on the home stage."),
			"body": field("The full note, in plain sentences. This is what the Feed shows."),
		})},
	}
	if !tasks {
		return tools
	}
	id := field("The task ID from the task receipt.")
	return append(tools,
		Tool{ToolSpawnThinking, spawnThinkingDescription(language), schema([]string{"objective", "worker"}, map[string]any{
			"objective": field("One self-contained objective preserving every user constraint and requested deliverable."),
			"worker":    field("For an explicit assignment or independent review, give the requested coding agent name, or any if unspecified. For ordinary planning use auto."),
		})},
		Tool{ToolUpdateTask, "Steer work already running, or answer its pending question, when the user gives new instructions for that work.", schema([]string{"task_id", "instruction"}, map[string]any{"task_id": id, "instruction": field("The user's follow-up in natural language."), "input_request_id": field("The exact pending input request, if known.")})},
		Tool{ToolTaskStatus, "Read handed-off work's current status and result before you say how it is going.", schema([]string{"task_id"}, map[string]any{"task_id": id})},
		Tool{ToolCancelTask, "Stop handed-off work the user explicitly asked to stop and clearly identified.", schema([]string{"task_id"}, map[string]any{"task_id": id})},
		Tool{ToolRespondPermission, "Relay the user's explicit current-turn decision for a pending permission.", schema([]string{"decision"}, map[string]any{
			"permission_id": field("The exact permission ID. Omit only when exactly one request is pending."),
			"decision":      map[string]any{"type": "string", "enum": []string{"task", "always", "reject"}},
		})},
	)
}

func spawnThinkingDescription(language string) string {
	lead := `Hand work to your Main Agent, which plans it and runs it on the coding agents on this Mac (your hands): reading or changing files and repositories, running commands, looking things up on the web or on this Mac, research, and anything that takes more than a moment. Always call this for independent reviews or code reviews, even when only text is allowed. Set worker to any for an unspecified reviewer. Use it for explicit assignments. A product name on the screen is not an assignment. Never delegate operation of the current desktop or use a worker to bypass a local review. Returns a receipt: accepted is started, not done.

Say one short preamble, once, then call the tool. These are examples, not a list to read out:`
	if chinese(language) {
		return lead + `
- 我这就去办。
- 我让手下去查一下。`
	}
	return lead + `
- I'll get on that now.
- Let me have a look.`
}

type toolRequest struct {
	Event
	limits                       TurnLimits
	origin                       task.Origin
	dialogue                     string
	currentWords                 string
	haveUserInput                bool
	guidanceOnly                 bool
	overlayOnly, replacePriorInk bool
	inspectionOnly               bool
	keyboardOnly                 bool
	capture                      CaptureRequest
	saveRequested                bool
	multiStep                    bool
	turnID                       uint64
	permissions                  map[string]bool
	consent                      *permissionReceipt
	queuedAt                     time.Time
}

// ToolTurn is the user turn a voice tool is answering, when there is one.
// Page tools use it to refuse writes outside a typed or spoken reply.
type ToolTurn struct {
	currentWords                 string
	ResponseID, CallID           string
	GuidanceOnly                 bool
	OverlayOnly, ReplacePriorInk bool
	DisplayDrawing, ClearDisplay bool
	ExpectedApp                  string
	ContinueApp                  bool
	RequestedApp                 string
	PriorInk                     string
	InkPreview                   bool
	InspectionOnly               bool
	KeyboardOnly                 bool
	Capture                      CaptureRequest
	SaveRequested                bool
	MultiStep                    bool
	User                         bool
	ID                           uint64
}

type toolTurnKey struct{}

// MatchesUserText checks the proposed search terms against this turn alone.
// Never derive this evidence from a tool result, a summary or an older turn.
func (turn ToolTurn) MatchesUserText(text string) bool {
	normalize := func(s string) string {
		return strings.ToLower(strings.Join(strings.Fields(s), " "))
	}
	terms := normalize(text)
	return turn.User && terms != "" && strings.Contains(normalize(turn.currentWords), terms)
}

// WithToolTurn attaches the turn a tool handler is serving.
func WithToolTurn(ctx context.Context, turn ToolTurn) context.Context {
	return context.WithValue(ctx, toolTurnKey{}, turn)
}

// ToolTurnFrom reports the turn attached by the voice runtime.
func ToolTurnFrom(ctx context.Context) (ToolTurn, bool) {
	turn, ok := ctx.Value(toolTurnKey{}).(ToolTurn)
	return turn, ok
}

// One explicit decision resolves one request. A repeated call in that user turn
// receives the original receipt instead of selecting a new pending request.
type permissionReceipt struct {
	id    string
	grant task.Grant
	value map[string]any
}

func (r *Runtime) runTool(ctx context.Context, call toolRequest) string {
	result, err := r.executeTool(ctx, call)
	if err != nil {
		result = map[string]string{"error": err.Error()}
	}
	out, err := json.Marshal(result)
	if err != nil {
		return `{"error":"Could not encode the tool result."}`
	}
	if len(out) > 32768 {
		return `{"error":"The tool result is too large for voice."}`
	}
	return string(out)
}

// Use the complete envelope before shortening a summary for plugins.
// An article about errors is still a successful read.
func toolSucceeded(raw string) bool {
	var fields map[string]json.RawMessage
	if !json.Valid([]byte(raw)) {
		return false
	}
	if json.Unmarshal([]byte(raw), &fields) != nil {
		return true
	}
	if failure, ok := fields["error"]; ok && string(failure) != "null" && string(failure) != `""` && string(failure) != "false" {
		return false
	}
	return string(fields["ok"]) != "false" && string(fields["success"]) != "false"
}

const AnnotateScreen = "annotate_screen"

// A model can propose an action before the speech transcript arrives.
// Await the final user words before any desktop capture or operation.
func requiresFinalWords(name string) bool {
	switch name {
	case ToolSpawnThinking, ToolUpdateTask, ToolCancelTask, "look_at_screen", "computer_step", AnnotateScreen:
		return true
	}
	return false
}

func (r *Runtime) executeTool(ctx context.Context, call toolRequest) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, errors.New("The voice turn was interrupted.")
	}
	// A provider can request a handoff before the final transcript. A
	// timeout waiting for those words cannot grant the missing authority.
	if call.origin == task.FromVoice && !call.haveUserInput && requiresFinalWords(call.Tool) {
		return nil, errors.New("No final voice instruction was received. Do not act.")
	}
	if !call.limits.Allows(call.Tool) {
		return nil, errors.New("The user did not authorize this tool. Respect the current request without delegating or replaying earlier actions.")
	}
	args := json.RawMessage(strings.TrimSpace(call.Arguments))
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	limit := 16384
	if call.Tool == AnnotateScreen {
		limit = 22 << 10 // A 20 KiB ink path plus its enclosing object.
	}
	if call.Tool == ToolPostNote {
		limit = 96 << 10
	}
	if len(args) > limit || args[0] != '{' || !json.Valid(args) {
		return nil, errors.New("Invalid tool arguments.")
	}
	if handler, ok := r.options.OptionalTools[call.Tool]; ok {
		// Cascade binds a revision to a locally generated mark. Ignore text
		// heuristics and provider-supplied IDs on this path.
		if r.contextSelector && call.Tool == AnnotateScreen {
			call.replacePriorInk = call.PriorInk != ""
		} else {
			call.PriorInk = ""
		}
		if !r.contextSelector || call.Tool != "computer_step" {
			call.RequestedApp = ""
			call.ExpectedApp = ""
		}
		ctx = WithToolTurn(ctx, ToolTurn{
			currentWords: call.currentWords,
			RequestedApp: call.RequestedApp, ContinueApp: call.RequestedApp != "" && call.ContinueApp, ExpectedApp: call.ExpectedApp,
			ResponseID: call.ResponseID, CallID: call.CallID,
			PriorInk:     call.PriorInk,
			InkPreview:   call.InkPreview && r.contextSelector && call.Tool == AnnotateScreen,
			User:         call.haveUserInput && (call.origin == task.FromVoice || call.origin == task.FromTyped),
			ID:           call.turnID,
			GuidanceOnly: call.guidanceOnly,
			OverlayOnly:  call.overlayOnly, ReplacePriorInk: call.replacePriorInk,
			InspectionOnly: call.inspectionOnly,
			KeyboardOnly:   call.keyboardOnly,
			Capture:        call.capture,
			SaveRequested:  call.saveRequested,
			MultiStep:      call.multiStep,
		})
		out, err := handler.Run(ctx, args)
		// Qwen Live Harness distinguishes business outcomes from dispatch
		// failures. Only a typed local outcome may request setup in Orb.
		if call.Tool == "look_at_screen" && errors.Is(err, ErrScreenOff) {
			return map[string]string{"error": "Screen viewing is off.", "setup": "computer_use"}, nil
		}
		if err != nil {
			return nil, errors.New("The tool could not finish.")
		}
		return out, nil
	}
	switch call.Tool {
	case ToolRest, ToolWake:
		return r.setPresence(call.Tool == ToolWake)
	case ToolPostNote:
		return r.postNote(ctx, args)
	}
	if call.Tool == ToolCurrentTime {
		now := time.Now()
		zone, _ := now.Zone()
		return map[string]string{"time": now.Format(time.RFC3339), "timezone": zone}, nil
	}
	if r.tasks == nil {
		return nil, errors.New("That tool is unavailable.")
	}
	var input struct {
		Objective    string     `json:"objective"`
		Worker       string     `json:"worker"`
		TaskID       task.ID    `json:"task_id"`
		Instruction  string     `json:"instruction"`
		InputID      string     `json:"input_request_id"`
		PermissionID string     `json:"permission_id"`
		Decision     task.Grant `json:"decision"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return nil, errors.New("Invalid tool arguments.")
	}
	switch call.Tool {
	case ToolSpawnThinking:
		objective := strings.TrimSpace(input.Objective)
		if call.origin == "" || objective == "" {
			return nil, errors.New("A task objective is required.")
		}
		worker := strings.TrimSpace(input.Worker)
		if strings.EqualFold(worker, "auto") {
			worker = ""
		}
		if worker != "" && !strings.EqualFold(worker, "any") {
			// Only a known product may constrain scheduling. Do not copy
			// arbitrary model output into a trusted worker hint.
			found := false
			for _, name := range r.options.Profile.Hands {
				if strings.EqualFold(name, worker) {
					worker, found = name, true
					break
				}
			}
			if !found {
				// A guessed or misheard product calls for clarification.
				// Only a known, unavailable agent can request its settings.
				for _, names := range [][]string{r.options.Profile.SigningIn, r.options.Profile.Unavailable} {
					for _, name := range names {
						if strings.EqualFold(name, worker) {
							return map[string]string{"error": "The requested coding agent is not ready.", "setup": "agents"}, nil
						}
					}
				}
				return nil, errors.New("The requested coding agent is not ready.")
			}
		}
		t, err := r.tasks.Submit(ctx, objective, call.origin, task.SubmitOptions{RequiredWorker: worker, Owner: r.options.Owner, ConversationID: r.options.ConversationID, Cwd: r.options.Cwd, Conversation: call.dialogue})
		if err != nil {
			return nil, errors.New("The task could not be accepted.")
		}
		return map[string]any{"task_id": t.ID, "state": t.State, "accepted": true, "worker_confirmed": false}, nil
	case ToolRespondPermission:
		if !call.haveUserInput || call.consent == nil {
			return nil, errors.New("Ask the user for a decision first.")
		}
		return r.permission(ctx, input.PermissionID, input.Decision, call)
	case ToolUpdateTask, ToolTaskStatus, ToolCancelTask:
		t, ok := r.tasks.Get(input.TaskID)
		if !ok || t.Owner != r.options.Owner {
			return nil, errors.New("That task was not found.")
		}
		switch call.Tool {
		case ToolTaskStatus:
			return map[string]any{"task_id": t.ID, "state": t.State, "activity": bound(t.Activity, 500), "result": bound(t.Result, 6000), "error": bound(t.Error, 500), "artifacts": t.Artifacts}, nil
		case ToolCancelTask:
			if call.origin == "" {
				return nil, errors.New("A user request is required.")
			}
			if err := r.tasks.Cancel(ctx, t.ID); err != nil {
				return nil, errors.New("The task could not be cancelled.")
			}
		case ToolUpdateTask:
			if call.origin == "" {
				return nil, errors.New("A user request is required.")
			}
			instruction := strings.TrimSpace(input.Instruction)
			if instruction == "" {
				return nil, errors.New("An instruction is required.")
			}
			if t.Input != nil && (input.InputID == "" || input.InputID == t.Input.ID) {
				if err := r.tasks.RespondInput(ctx, t.ID, t.Input.ID, instruction); err != nil {
					return nil, errors.New("The answer could not be delivered.")
				}
			} else if input.InputID != "" {
				return nil, errors.New("That input request is no longer pending.")
			} else if err := r.tasks.Update(ctx, t.ID, instruction); err != nil {
				return nil, errors.New("The task could not be updated.")
			}
		}
		return map[string]task.ID{"task_id": t.ID}, nil
	default:
		return nil, errors.New("That tool is unavailable.")
	}
}

func (r *Runtime) permission(ctx context.Context, id string, grant task.Grant, call toolRequest) (any, error) {
	if grant != task.GrantTask && grant != task.GrantAlways && grant != task.GrantReject {
		return nil, errors.New("Choose task, always, or reject.")
	}
	receipt := call.consent
	if receipt.id != "" {
		if (id == "" || id == receipt.id) && grant == receipt.grant {
			return receipt.value, nil
		}
		return nil, errors.New("Ask the user for another permission decision.")
	}
	var pending []task.Task
	for _, t := range r.tasks.List() {
		if t.Owner != r.options.Owner || (t.ConversationID != "" && t.ConversationID != r.options.ConversationID) || t.State.Terminal() || t.Permission == nil {
			continue
		}
		if id == "" || t.Permission.ID == id {
			pending = append(pending, t)
		}
	}
	if len(pending) != 1 || !call.permissions[pending[0].Permission.ID] {
		return nil, errors.New("Specify a permission that was pending when the user spoke.")
	}
	t := pending[0]
	if err := r.tasks.RespondPermission(ctx, t.ID, t.Permission.ID, grant); err != nil {
		return nil, errors.New("The permission decision could not be delivered.")
	}
	receipt.id = t.Permission.ID
	receipt.grant = grant
	receipt.value = map[string]any{"task_id": t.ID, "permission_id": t.Permission.ID, "decision": grant}
	return receipt.value, nil
}

func (r *Runtime) setPresence(awake bool) (any, error) {
	if r.options.OnPresence == nil {
		return nil, errors.New("That tool is unavailable.")
	}
	r.options.OnPresence(awake)
	if awake {
		return map[string]bool{"awake": true}, nil
	}
	return map[string]bool{"resting": true}, nil
}

func (r *Runtime) postNote(ctx context.Context, args json.RawMessage) (any, error) {
	if r.options.OnNote == nil {
		return nil, errors.New("That tool is unavailable.")
	}
	var input struct {
		Say  string `json:"say"`
		Body string `json:"body"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return nil, errors.New("Invalid tool arguments.")
	}
	body := strings.TrimSpace(input.Body)
	if body == "" {
		return nil, errors.New("A note needs text.")
	}
	if len(body) > 64<<10 {
		return nil, errors.New("The note is too long.")
	}
	say := strings.TrimSpace(input.Say)
	if say == "" {
		say, _ = StageCaption(body)
	}
	if caption, overflow := StageCaption(say); overflow != "" && caption != "" {
		say = caption
	}
	if err := r.options.OnNote(ctx, say, body); err != nil {
		return nil, errors.New("The note could not be posted.")
	}
	return map[string]any{"posted": true, "say": say}, nil
}

func bound(s string, n int) string {
	rs := []rune(strings.TrimSpace(s))
	if len(rs) > n {
		rs = rs[:n]
	}
	return string(rs)
}
