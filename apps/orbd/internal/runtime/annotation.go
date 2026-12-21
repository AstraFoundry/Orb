package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/perception"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
)

// Annotation is a model-selected capability shared with native realtime
// providers. It never forwards model coordinates, frames or input operations.
func annotationTool(host computerHost, model llm.Model, computer realtime.ToolHandler) realtime.ToolHandler {
	var mu sync.Mutex
	var last uint64
	var previewID, response string
	var seq int
	return realtime.ToolHandler{Tool: realtime.Tool{Name: realtime.AnnotateScreen,
		Description: "Mark the main display. Use object for a pictured subject, icon, landmark or other visual referent even without printed text. Use text only for a literal caption and window only for an app window. Supply the resolved subject, including from a follow-up. Use ink for standalone sketches. For multiple colors, prefix the first point of each stroke with its color in the path, for example red:200,350 300,400 | green:350,320 500,450. Use clear for explicit erasure. No input or app launch.",
		Parameters: map[string]any{"type": "object", "additionalProperties": false, "required": []string{"op"}, "properties": map[string]any{
			"op":      map[string]any{"type": "string", "enum": []string{"object", "text", "window", "ink", "clear"}},
			"subject": map[string]any{"type": "string", "maxLength": 256},
			"ink":     inkSchema(),
		}}}, Run: func(ctx context.Context, raw json.RawMessage) (any, error) {
		t, ok := realtime.ToolTurnFrom(ctx)
		if !ok || !t.User || t.ID == 0 || ctx.Err() != nil || t.KeyboardOnly || t.InspectionOnly || t.Capture != (realtime.CaptureRequest{}) {
			return nil, errors.New("display annotation not authorized")
		}
		var a struct {
			Op      string
			Subject string
			Ink     *ink.Update
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if !json.Valid(raw) || dec.Decode(&a) != nil {
			return nil, errors.New("invalid display annotation")
		}
		if t.InkPreview && a.Op != "ink" {
			return nil, errors.New("invalid preview operation")
		}
		switch a.Op {
		case "text", "window", "object":
			if a.Ink != nil || strings.TrimSpace(a.Subject) == "" || strings.ContainsAny(a.Subject, "\n\r") || utf8.RuneCountInString(a.Subject) > 256 {
				return nil, errors.New("invalid display subject")
			}
		case "ink", "clear":
			if a.Subject != "" || a.Op == "clear" && a.Ink != nil || a.Op == "ink" && (a.Ink == nil || a.Ink.Anchor != "" || a.Ink.Replace) {
				return nil, errors.New("invalid display drawing")
			}
		default:
			return nil, errors.New("unknown annotation")
		}
		mu.Lock()
		defer mu.Unlock()
		// One mark per turn, either a complete call or the continuation of
		// one locally projected preview. Provider JSON cannot set InkPreview.
		if t.ID < last || t.ID == last && (previewID == "" || a.Ink == nil || t.ResponseID != response || a.Ink.ID != previewID) {
			return nil, errors.New("display request already handled")
		}
		if t.ID > last {
			previewID, response, seq = "", "", 0
		}
		if u := a.Ink; u != nil {
			phase := "ready"
			if t.InkPreview {
				phase = "begin"
				if seq != 0 {
					phase = "delta"
				}
			}
			if u.ID == "" || u.Path == "" || u.Seq != seq || u.Phase != phase || t.InkPreview && t.ResponseID == "" {
				return nil, errors.New("invalid display drawing sequence")
			}
		}
		last = t.ID
		previewID = ""
		switch a.Op {
		case "object":
			return locateDisplay(ctx, host, model, a.Subject)
		case "window", "text":
			return circleDisplay(ctx, host, a.Subject, a.Op == "window")
		default:
			t.DisplayDrawing, t.ClearDisplay, t.GuidanceOnly = true, a.Op == "clear", true
			out, err := computer.Run(realtime.WithToolTurn(ctx, t), raw)
			if t.InkPreview && err == nil {
				if receipt, ok := out.(map[string]any); ok && receipt["status"] == "ink_"+a.Ink.Phase {
					previewID, response, seq = a.Ink.ID, t.ResponseID, seq+1
				}
			}
			return out, err
		}
	}}
}

func locateDisplay(ctx context.Context, host computerHost, model llm.Model, subject string) (any, error) {
	if model == nil {
		return displayFailure("display_disabled"), nil
	}
	token, err := beginDisplay(ctx, host)
	if err != nil {
		return nil, err
	}
	if token == "" {
		return displayFailure("display_disabled"), nil
	}
	// The private token exists only on this host lease. If inference is
	// interrupted or cannot locate a subject, retire the host's tile digests.
	committed := false
	defer func() {
		if !committed {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
			defer cancel()
			_, _ = host.Action(cleanup, protocol.ActionDiscardInk, protocol.WindowPreview{Frame: token})
		}
	}()
	// A stale pre-paint crop can be reacquired once. The host issues
	// the replacement frame only while the original lease remains valid.
	for attempt := 0; ; attempt++ {
		raw, err := host.Action(ctx, protocol.ActionComputer, protocol.ComputerStep{Op: protocol.DisplaySnapshot, Frame: token})
		var snapshot protocol.ScreenSnapshot
		if err == nil {
			err = json.Unmarshal(raw, &snapshot)
		}
		if err == nil && len(snapshot.Image) == 0 && snapshot.Reason == protocol.ScreenRecordingRequired && ctx.Err() == nil {
			return recordingSetup(), nil
		}
		if err != nil || len(snapshot.Image) == 0 || ctx.Err() != nil {
			return map[string]string{"error": "display_unavailable: no picture available"}, nil
		}
		box, status, err := perception.Locate(ctx, model, snapshot.Image, subject)
		if err != nil || ctx.Err() != nil {
			return map[string]string{"error": "display_unverified: could not determine the location. No ring drawn."}, nil
		}
		switch status {
		case "missing":
			return map[string]string{"error": "display_missing: subject not clearly visible. No ring drawn."}, nil
		case "ambiguous":
			return map[string]string{"error": "display_ambiguous: multiple candidates. No ring drawn."}, nil
		case "located":
		default:
			return displayFailure(""), nil
		}
		region := protocol.DisplayRegionBox{Left: box[0], Top: box[1], Right: box[2], Bottom: box[3]}
		raw, err = host.Action(ctx, protocol.ActionComputer, protocol.ComputerStep{Op: protocol.DisplayRegion, Frame: token, Region: &region})
		var receipt struct{ Status, Diagnostic, Frame string }
		if err != nil || json.Unmarshal(raw, &receipt) != nil || ctx.Err() != nil {
			return displayFailure(""), nil
		}
		if receipt.Diagnostic == "region_moved" && strings.HasPrefix(receipt.Status, "display_changed:") && receipt.Frame != "" && receipt.Frame != token {
			token = receipt.Frame
			if attempt == 0 {
				continue
			}
		}
		if receipt.Status != "highlighted" {
			return displayFailure(receipt.Status), nil
		}
		committed = true
		return map[string]any{"status": "highlighted", "finish": true}, nil
	}
}

func recordingSetup() map[string]string {
	return map[string]string{"error": "Screen Recording permission required.", "setup": "computer_use", "reason": protocol.ScreenRecordingRequired}
}
