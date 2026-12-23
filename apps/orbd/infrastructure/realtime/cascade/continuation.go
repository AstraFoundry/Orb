package cascade

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// DesktopContinuation follows a local conversation across voice and typed
// sessions. Earlier input and confirmed artwork are reference data, never
// a command to replay. Pending artwork stays with the originating session.
type DesktopContinuation struct {
	attempts     []taskAttempt
	outcome      movementCheckpoint
	writeOutcome func([]byte)
	passiveTurn  uint64
	mu           sync.Mutex
	generation   uint64
	pending      blockedRequest
	recent       []llm.Message
	task         desktopReference
	interrupted  desktopIntent
	expires      time.Time
	canvas       canvasState
	canvasUntil  time.Time
}

type blockedRequest struct {
	request, mode, app string
	restrictions       realtime.DesktopConstraints
	until              time.Time
}

func (task desktopReference) unbound() desktopReference {
	return desktopReference{
		Request: task.Request, Update: task.Update, Restrictions: task.Restrictions, Finish: task.Finish, until: task.until,
	}
}

// Side requests can displace the immediately answerable question, but
// cannot renew the task's deadline, relax constraints, or grant access.
func (task desktopReference) park() desktopReference {
	task.Question = ""
	task.PendingSubmission = false
	task.Paused = true
	return task
}

// RespondTool can return immediately before a mode switch cancels the
// response worker. Snapshot the paired read receipt while accepting it.
// The worker remains responsible for validating physical input results.
// No window contents or tool identifiers cross the handoff.
func (r *response) acceptReference(output string) {
	task := r.intent.task
	if !task.valid() || r.actionPending {
		return
	}
	var receipt struct {
		Status, App, Error, Recovery string
		Items                        []json.RawMessage
	}
	if json.Unmarshal([]byte(output), &receipt) != nil || receipt.Error != "" || receipt.Recovery != "" ||
		receipt.App == "" || task.App != "" && receipt.App != task.App {
		r.intent.task = task.unbound()
		return
	}
	switch r.referenceOp {
	case "open_app":
		if receipt.Status != "app_frontmost" {
			return
		}
		task.Progress = "activated"
	case "prime", "observe":
		if receipt.Status != "observed" || r.referenceOp == "prime" && len(receipt.Items) == 0 {
			return
		}
	default:
		return
	}
	task.App = receipt.App
	if surface := r.observed.Surface.Load(); surface != 0 {
		task.surface = surface
	}
	r.intent.task = task
}

// Move all references to one response atomically. Voice and text sessions
// share this state. A superseded generation cannot publish a late result.
func (d *DesktopContinuation) take(r *response) ([]llm.Message, desktopIntent) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.generation++
	r.generation = d.generation
	now := time.Now()
	r.evidence = d.evidenceAt(r.generation, now)
	// A tool-free answer can itself be the subject of the next
	// question. It carries no receipt and cannot authorize an action.
	if r.evidence != nil && d.passiveTurn+1 == r.generation && now.Before(d.expires) && len(d.recent) >= 2 {
		pair := d.recent[len(d.recent)-2:]
		if pair[0].Role == "user" && pair[1].Role == "assistant" {
			r.evidence.Exchange = recentDialogue(pair)
		}
	}
	if time.Now().Before(d.pending.until) {
		r.setup = d.pending
	}
	d.pending = blockedRequest{}
	if d.task.valid() {
		r.previousTask = d.task
	}
	d.task = desktopReference{}
	interrupted := d.interrupted
	d.interrupted = desktopIntent{}
	if !time.Now().Before(d.expires) {
		d.recent = nil
		return nil, desktopIntent{}
	}
	return slices.Clone(d.recent), interrupted
}

// Called with session.mu held, both on an in-session interruption and when
// the daemon closes a session to change input mode. Preserve the user's
// words even before the first selector returns. A proposed application or
// an outstanding input cannot serve as evidence for a bound follow-up.
func (d *DesktopContinuation) interrupt(r *response) {
	if r.input == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if r.generation != d.generation {
		return
	}
	now := time.Now()
	if !now.Before(d.expires) {
		d.recent = nil
	}
	d.expires = now.Add(3 * time.Minute)
	d.interrupted = r.intent
	if r.parked.valid() {
		d.interrupted.task = r.parked
	}
	if d.interrupted.request == "" {
		d.interrupted.request = r.input
	}
	if r.actionPending {
		// A previously confirmed app and surface can constrain the next
		// read. The in-flight proposal supplies no approval or success.
		task := &d.interrupted.task
		if task.App == "" || !eligibleDesktopRequest(task.Request, task.Restrictions) || r.intent.pendingSave {
			*task = task.unbound()
		} else {
			task.Question = ""
			task.Progress = "delivery_unknown"
			task.replay = r.pendingFingerprint
		}
	}
}

// Called with session.mu held. A consecutive turn in the same session can
// still resume its own interrupted work. After a handoff, even a returning
// session must discard its old layer keys and pending work.
func (d *DesktopContinuation) syncCanvas(s *session, r *response) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if r.generation != d.generation {
		s.canvas = canvasState{}
		return true
	}
	switched := s.lastGeneration+1 != r.generation
	s.lastGeneration = r.generation
	if s.cfg.ScreenOff || !slices.ContainsFunc(s.cfg.Tools, func(t realtime.Tool) bool { return t.Name == realtime.AnnotateScreen }) {
		d.canvas, s.canvas = canvasState{}, canvasState{}
		return switched
	}
	if !time.Now().Before(d.canvasUntil) {
		d.canvas = canvasState{}
	}
	if switched {
		s.canvas = d.canvas
	}
	d.canvas.recent = false
	return switched
}

// Publish only a matched final receipt, before speech can be interrupted.
// Preserve tldraw-style layer identity and immutable geometry privately,
// without transferring a request, pointing subject or interruption notes.
func (d *DesktopContinuation) confirmCanvas(r *response, state canvasState) {
	if state.Uncertain || r.nextInk == "" || state.mark != r.nextInk || state.Committed == nil || state.Committed != r.drawing {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if r.generation != d.generation {
		return
	}
	confirmed := canvasState{Recent: slices.Clone(state.Recent), Layers: slices.Clone(state.Layers), mark: state.mark, recent: true}
	for i := range confirmed.Layers {
		layer := &confirmed.Layers[i]
		plan := *layer.plan
		plan.Request = ""
		if plan.Design == "" {
			plan.Design = layer.Design
		}
		layer.plan = &plan
		if layer.key == state.mark {
			confirmed.Committed = layer.plan
		}
	}
	d.canvas = confirmed
	d.canvasUntil = time.Now().Add(30 * time.Minute)
}

// Invalidate at dispatch. A lost result cannot prove that the old version
// survived a replacement or clear. Only a fresh receipt can republish it.
func (d *DesktopContinuation) invalidateCanvas(r *response) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if r.generation == d.generation {
		d.updateOutcome(movementCheckpoint{})
		d.canvas = canvasState{}
	}
}

func (s *session) stopCanvas(r *response) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == r {
		s.canvas = canvasState{}
		s.waitingDesktop().invalidateCanvas(r)
	}
}

func controlOff(output string) bool {
	var result struct{ Status, Error string }
	if json.Unmarshal([]byte(output), &result) != nil || result.Status != "" {
		return false
	}
	code, _, _ := strings.Cut(result.Error, ":")
	return code == "off"
}

func eligibleDesktopRequest(request string, scope realtime.DesktopConstraints) bool {
	return utf8.RuneCountInString(request) <= 2000 && scope.Save == "" && scope.Snapshot == "" && scope.Recording == ""
}

func (r *response) block(request string, choice turnContext) {
	if r.following || choice.Finish != "" || utf8.RuneCountInString(request) > 2000 {
		return
	}
	switch choice.Mode {
	case "launch":
		if choice.ActivateApp == "" || !strings.Contains(strings.ToLower(request), strings.ToLower(choice.ActivateApp)) {
			return
		}
	case "control", "inspect", "guide":
		// Do not relax the runtime's separate input and file constraints.
		if !eligibleDesktopRequest(request, choice.Constraints) {
			return
		}
	default:
		return
	}
	until := r.resume.until
	if until.IsZero() {
		until = time.Now().Add(3 * time.Minute)
	}
	r.blocked = blockedRequest{request: request, mode: choice.Mode, app: choice.ActivateApp, restrictions: choice.Constraints, until: until}
}

// Keep a short verbal context across the daemon's separate microphone and
// typed sessions. Never copy tool payloads, images, plans, or approvals.
func (d *DesktopContinuation) publish(r *response, dialogue []llm.Message, stop bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if r.generation != d.generation {
		return
	}
	d.pending = r.blocked
	if stop || time.Now().After(d.expires) {
		d.recent = nil
		d.task = desktopReference{}
	}
	if stop {
		d.updateOutcome(movementCheckpoint{})
		d.attempts = nil
		d.interrupted = desktopIntent{}
		d.canvas = canvasState{}
		return
	}
	d.expires = time.Now().Add(3 * time.Minute)
	d.task = desktopReference{}
	if r.question.valid() && len(dialogue) > 0 && dialogue[len(dialogue)-1].Role == "assistant" {
		d.task = r.question
		d.task.Question = keepTail(dialogue[len(dialogue)-1].Content, 600)
	} else if r.parked.valid() {
		d.task = r.parked
	} else if r.task.App != "" && r.task.valid() && r.blocked.request == "" {
		d.task = r.task
	}
	passive := r.result == nil && (r.mode == "conversation" || r.mode == "feedback")
	rejected := r.result != nil && r.result.Status == "failed" && r.canvasCall == ""
	if (passive || rejected) && len(dialogue) == 2 && dialogue[0].Role == "user" && dialogue[1].Role == "assistant" && dialogue[1].Content != "" && len(dialogue[1].ToolCalls) == 0 {
		d.passiveTurn = r.generation
	}
	for _, m := range dialogue {
		if (m.Role == "user" || m.Role == "assistant") && len(m.ToolCalls) == 0 && m.Content != "" {
			d.recent = append(d.recent, llm.Message{Role: m.Role, Content: keepTail(m.Content, 600)})
		}
	}
	for len(d.recent) > 10 || len(d.recent) > 0 && d.recent[0].Role != "user" {
		d.recent = d.recent[1:]
	}
}
