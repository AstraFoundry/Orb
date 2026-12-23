package cascade

import (
	"strings"
	"unicode/utf8"

	"orb.local/core/llm"
)

// A prescribed change has no need for the drawing construction schema.
// Unlike delegation, a correction can supersede a failed local draft.
// Bind only to one confirmed collection. The member planner must still
// independently resolve and validate the change against the current request.
func (state *canvasState) memberLayer() int {
	if state == nil || state.Uncertain {
		return 0
	}
	layer := 0
	for _, l := range state.Layers {
		if l.key == "" || l.plan == nil || l.plan.objects == nil || len(l.plan.objects.Objects) == 0 {
			continue
		}
		if layer != 0 {
			return 0
		}
		layer = l.Number
	}
	return layer
}

func decodeTaskChoice(raw []byte, step, member int) (turnContext, error) {
	var m struct {
		Mode, Subject string
		Correction    *bool
	}
	if member > 0 && llm.DecodeProposal(raw, &m, "mode", "subject", "correction") && m.Mode == "member" && strings.TrimSpace(m.Subject) != "" && utf8.RuneCountInString(m.Subject) <= 256 {
		return turnContext{Mode: "ink", Edit: "edit_object", Layer: member, Design: m.Subject, Correction: m.Correction}, nil
	}
	return decodeSelection(raw, step)
}

// Selection failures can precede a tool call and even skip normal response
// generation on emergency stop. Never retain an undecoded command or raw
// provider error. This evidence cannot reinstate control or launch a retry.
func (s *session) recordSelectionFailure(r *response, pause string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active != r {
		return
	}
	a := taskAttempt{Stage: "selection", Operation: "request", Status: "failed", Cause: "unverified_selection", Detail: "The request could not be validated. Its requested change was never dispatched."}
	switch pause {
	case "unknown":
		a.Detail += " A safety pause was requested but stopping desktop control was not confirmed."
	case "confirmed":
		a.Detail += " Desktop control was paused for safety."
	}
	s.rememberAttempt(r, a)
}

// The ID must occur in the acknowledged delta, not just in the catalog.
// An unqualified boolean once let a new request cite an unrelated move.
func (task objectTask) confirmedMember(id int) bool {
	if id <= 0 || len(task.recent) == 0 {
		return false
	}
	effect := task.recent[len(task.recent)-1]
	if effect.Layer != task.plan.layer {
		return false
	}
	for _, m := range effect.Changes {
		if m.After != nil && m.After.ID == id && !m.Returned {
			for _, item := range task.catalog.Objects {
				if item.ID == id {
					return item == *m.After
				}
			}
		}
	}
	return false
}

func (e *taskEvidence) lastChangeFailed() bool {
	if e == nil {
		return false
	}
	for i := len(e.Attempts) - 1; i >= 0; i-- {
		a := e.Attempts[i]
		if memoryMode(a.Operation) || a.Operation == "post_note" || a.Operation == "delegate" || a.Operation == "desktop" {
			continue
		}
		return a.Status != "confirmed"
	}
	return false
}

// A fresh instruction can refer to the most recent change without being
// a complaint about it. The selection must describe a correction, or the
// receipt must itself document a repair. This only narrows a passive reply.
func (r *response) canReportPriorEdit(state *canvasState, recent []drawingEffect) bool {
	if !r.afterVisual || state.mark != r.priorInk || len(recent) == 0 {
		return false
	}
	last := recent[len(recent)-1]
	if r.correction != nil {
		return *r.correction
	}
	return last.Retired != nil || last.Restored
}
