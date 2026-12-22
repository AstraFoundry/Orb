package cascade

import (
	"context"
	"errors"
	"strings"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// Keep the result independent of speech, raw tool output and executable
// layer keys. Like Skydive's command feedback, this describes one command
// and grants no authority to retry it (ADR 054).
type drawingResult struct {
	Operation string `json:"operation"`
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"`
}

// Bind the immutable submission and retire replay authority together,
// under session.mu. Only a matched final receipt can republish the layer.
func (s *session) dispatchDrawing(r *response, call string, sketch *inkStream) {
	r.canvasCall = call
	if sketch != nil && sketch.display != nil && r.drawing != nil {
		r.contours, r.pathDigest = sketch.contours, sketch.pathDigest
		resolved := *r.drawing
		resolved.projected, resolved.label = sketch.projected, sketch.label
		resolved.Palette = sketch.palette
		resolved.objects, resolved.focusID = sketch.objects, sketch.focusID
		r.drawing = &resolved
		r.nextInk = sketch.display.ID
		r.canvasSeq, r.repaired = sketch.seq, sketch.repairAttempted
	}
	s.canvas.Pending = nil
	s.canvas.Uncertain = true
	s.canvas.InterruptedLayer = 0
	s.waitingDesktop().invalidateCanvas(r)
}

// Called with session.mu held. An interruption during speech cannot
// overwrite a terminal result, even when it arrives before history.
func (s *session) resolveDrawing(r *response, status, reason string) {
	if r.result != nil {
		return
	}
	op := "ink"
	if r.drawing == nil && r.nextInk == "" {
		op = "clear"
	}
	r.result = &drawingResult{op, status, reason}
	s.canvas.last = r.result
}

func (s *session) interruptDrawing(r *response) {
	if r.canvasCall != "" {
		s.resolveDrawing(r, "unknown", "missing_receipt")
	} else if r.drawing != nil && r.drawing == s.canvas.Pending {
		s.resolveDrawing(r, "cancelled", "interrupted")
	}
}

func (s *session) drawingFailure(r *response, err error, rejection *geometryRejection) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active != r || r.result != nil || r.drawing != s.canvas.Pending {
		return
	}
	reason := "generation"
	s.canvas.Interruption = "generation"
	if errors.Is(err, errDrawingProtocol) {
		reason = "invalid_call"
		if rejection != nil {
			reason = rejection.reason
			r.canvasSeq, r.repaired = rejection.previews, rejection.repaired
		}
		s.canvas.Interruption = "validation"
	}
	s.resolveDrawing(r, "failed", reason)
}

func (s *session) traceDrawing(r *response) {
	if s.provider == nil || s.provider.TraceDrawing == nil {
		return
	}
	s.mu.Lock()
	result, previews, repaired, call := r.result, r.canvasSeq, r.repaired, r.canvasCall
	s.mu.Unlock()
	if result != nil {
		s.provider.TraceDrawing(r.id, call, result.Operation, result.Status, result.Reason, previews, repaired)
	}
}

// Display commands consume only their own terminal receipt. They never
// enter the general pointing shortcut or send raw host errors to a model.
func (s *session) drawingReply(ctx context.Context, r *response, request llm.Message, choice turnContext, caption func(string, any) ([]llm.Message, error), event func(realtime.EventKind, string), speak func(string) error) ([]llm.Message, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	lang := application.Language(s.cfg.Language)
	line := application.Phrase(lang, "I couldn't confirm the drawing.", "我没能确认绘图结果。")
	if r.result != nil && r.result.Status == "confirmed" {
		if r.result.Operation == "clear" {
			return caption("The host confirmed clearing the drawing overlay. Acknowledge just the removal of the drawings in one short sentence in the user's language. Do not discuss windows, files or other actions.", map[string]string{"language": s.cfg.Language})
		}
		line = choice.Caption
		if strings.TrimSpace(line) == "" && r.drawing.Design == "" {
			line = s.pointCue()
		}
		if strings.TrimSpace(line) == "" {
			return caption("The host confirmed this drawing. Give a short natural reveal naming the subject and change in the language of the user's request. Use a noun phrase. No promises, introductions or claims about current visibility.", r.drawing)
		}
	} else if choice.Mode == "clear" {
		line = application.Phrase(lang, "I couldn't confirm the drawings were cleared.", "我没能确认画面是否已经清空。")
	}
	event(realtime.ResponseText, line)
	return []llm.Message{request, {Role: "assistant", Content: line}}, speak(line)
}
