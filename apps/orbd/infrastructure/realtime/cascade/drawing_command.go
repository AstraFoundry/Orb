package cascade

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// Like Skydive's InkPreview and ready check (ADR 054), bind fragments
// to a command, compare typed content in order and leave the final
// projected prefix check to ink.Scene. A provider batch still produces
// one Orb mark. Only its first command owns a visible preview.
const (
	maxDrawingCalls = 32
	maxDrawingBytes = 40 << 10
)

type drawingPart struct {
	id   string
	data strings.Builder
}

func (s *session) drawingStream(ctx context.Context, r *response, choice turnContext) *inkStream {
	return &inkStream{
		layout: choice.Layout, repairAttempted: choice.gridDraft != nil,
		display: choice.displayStyle(), detail: choice.detail, grid: choice.grid,
		shapes: choice.usesShapes(), multicolor: choice.Color == "multicolor",
		connected: choice.Connected && !choice.usesShapes(),
		send: func(args string) string {
			_, receipt := s.localTool(ctx, r, realtime.Event{Tool: realtime.AnnotateScreen, Arguments: args})
			return receipt
		},
		progress: func(count int, repair bool) {
			s.mu.Lock()
			r.canvasSeq, r.repaired = count, repair
			s.mu.Unlock()
		},
	}
}

// Publish progress before waiting on another provider call. A user can
// interrupt that call before final validation or dispatch.
func (p *inkStream) recordProgress() {
	if p.progress != nil {
		p.progress(p.seq, p.repairAttempted)
	}
}

func (p *inkStream) appendDrawing(fragment llm.ToolCall) {
	if fragment.ID == "" || fragment.Name != p.tool() || len(fragment.Arguments) > maxDrawingBytes-p.received {
		p.invalid = true
		return
	}
	p.received += len(fragment.Arguments)
	if p.call == "" {
		p.call = fragment.ID
	}
	if p.call != fragment.ID {
		for _, part := range p.parts {
			if part.id == fragment.ID {
				part.data.WriteString(fragment.Arguments)
				return
			}
		}
		if len(p.parts) >= maxDrawingCalls-1 {
			p.invalid = true
			return
		}
		part := &drawingPart{id: fragment.ID}
		part.data.WriteString(fragment.Arguments)
		p.parts = append(p.parts, part)
		return
	}
	p.buf.WriteString(fragment.Arguments)
}

// An incomplete JSON envelope is never a typed prefix. In particular,
// a valid final call cannot launder duplicate fields in the stream.
// Style is fixed by the selector, outside both provider proposals.
func (p *inkStream) compatibleDraft(raw, final string) bool {
	if raw == final {
		return true // the final decoder still validates the entire proposal
	}
	if p.usesContours() {
		raw, final = p.grid.placementGeometry(raw), p.grid.placementGeometry(final)
		var a, b contourBatch
		if !llm.DecodeProposal([]byte(raw), &a, "strokes") || !llm.DecodeProposal([]byte(final), &b, "strokes") ||
			len(a.Strokes) == 0 || len(a.Strokes) > len(b.Strokes) || len(b.Strokes) > maxContours {
			return false
		}
		for i, record := range a.Strokes {
			// Projecting also validates nested records and their key sets.
			// Equal raster coordinates alone could hide a different tile
			// transform, symbol, fill, or editable object boundary.
			if _, ok := p.projectRecord(record); !ok {
				return false
			}
			if _, ok := p.projectRecord(b.Strokes[i]); !ok {
				return false
			}
			var left, right any
			if json.Unmarshal(record, &left) != nil || json.Unmarshal(b.Strokes[i], &right) != nil || !reflect.DeepEqual(left, right) {
				return false
			}
		}
		return true
	}
	if p.display.Tool == "text" {
		var a, b struct {
			X, Y *int
			Text string
		}
		return llm.DecodeProposal([]byte(raw), &a, "x", "y", "text") && llm.DecodeProposal([]byte(final), &b, "x", "y", "text") && reflect.DeepEqual(a, b)
	}
	var a, b struct{ Points []string }
	return llm.DecodeProposal([]byte(raw), &a, "points") && llm.DecodeProposal([]byte(final), &b, "points") &&
		len(a.Points) >= 2 && len(a.Points) <= len(b.Points) && slices.Equal(a.Points, b.Points[:len(a.Points)])
}

func (p *inkStream) matchesDrawing(call llm.ToolCall) bool {
	return !p.invalid && len(p.parts) == 0 && call.ID != "" && call.Name == p.tool() && len(call.Arguments) <= maxDrawingBytes &&
		(p.call == "" || p.call == call.ID && p.compatibleDraft(p.buf.String(), call.Arguments))
}

// Seal the provider batch before attempting any correction. A failed
// identity check, interrupted stream or rejected preview cannot authorize
// another inference. An empty, untouched draft can use the ordinary retry.
func (s *session) finishDrawing(ctx context.Context, req llm.Request, p *inkStream, calls []llm.ToolCall, done bool) ([]llm.ToolCall, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p.sealed {
		return nil, errDrawingProtocol
	}
	p.sealed = true
	count := len(calls)
	fail := func(reason string) ([]llm.ToolCall, error) {
		return nil, p.geometryError(ctx, reason, count)
	}
	// A nonstreaming adapter can close immediately after delivering a
	// complete call. Fragments always need an explicit terminal delta.
	if !done && (p.call != "" || count != 1) {
		return fail("stream_incomplete")
	}
	if p.invalid {
		return fail("invalid_preview")
	}
	if count == 0 && p.call != "" {
		return fail("missing_final_call")
	}
	if count > 1 {
		call, ok := p.combineGeometry(calls)
		if !ok {
			return fail("invalid_batch")
		}
		calls = []llm.ToolCall{call}
	}
	if !p.finishDisplay(calls) {
		if !done || !s.correctGeometry(ctx, req, p, calls) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return fail(p.rejection)
		}
	}
	return calls, ctx.Err()
}
