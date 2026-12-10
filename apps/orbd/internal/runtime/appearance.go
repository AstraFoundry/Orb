package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/orbstyle"
	"orb.local/core/realtime"
)

// The two voice tools of ADR 028: Orb's face for a moment, and its look.
const (
	toolExpress       = "express"
	toolSetAppearance = "set_appearance"

	expressDefault = 4 * time.Second
	expressLongest = 20 * time.Second
	sequenceBeats  = 8
)

// appearanceTools lets Orb show how it feels and change how it looks. The
// enums come from the orbstyle contract, so a new expression or material
// reaches the model without touching this file.
func (e *engine) appearanceTools() map[string]realtime.ToolHandler {
	enum := func(values []string, description string) map[string]any {
		return map[string]any{"type": "string", "enum": values, "description": description}
	}
	level := func(description string) map[string]any {
		return map[string]any{"type": "integer", "minimum": 0, "maximum": 100, "description": description}
	}
	return map[string]realtime.ToolHandler{
		toolExpress: {
			Tool: realtime.Tool{
				Name: toolExpress,
				Description: "Show a feeling on your face for a moment, and optionally play a gesture, as a person would while talking. " +
					"Call it together with what you say, never instead of saying it, and only when the feeling is real: delight at good news, surprise, sympathy, a playful wink. Your face already follows listening, thinking and speaking on its own. " +
					"For a little performance (a reaction that changes, a celebration), give sequence instead: up to 8 beats played in order.",
				Parameters: map[string]any{
					"type": "object", "additionalProperties": false,
					"properties": map[string]any{
						"expression": enum(orbstyle.Names(orbstyle.Expressions), "The face to make."),
						"gesture":    enum(orbstyle.Names(orbstyle.Gestures), "A movement to play once."),
						"seconds":    map[string]any{"type": "number", "minimum": 1, "maximum": 20, "description": "How long to hold the face; 4 if omitted."},
						"intensity":  map[string]any{"type": "number", "minimum": 0.2, "maximum": 1, "description": "How strongly; 1 if omitted."},
						"sequence": map[string]any{
							"type": "array", "maxItems": sequenceBeats, "description": "Beats played in order; replaces expression and gesture.",
							"items": map[string]any{
								"type": "object", "additionalProperties": false, "required": []string{"seconds"},
								"properties": map[string]any{
									"expression": enum(orbstyle.Names(orbstyle.Expressions), "The face for this beat."),
									"gesture":    enum(orbstyle.Names(orbstyle.Gestures), "A movement played as the beat starts."),
									"seconds":    map[string]any{"type": "number", "minimum": 0.3, "maximum": 6, "description": "How long the beat lasts."},
								},
							},
						},
					},
				},
			},
			Run: e.express,
		},
		toolSetAppearance: {
			Tool: realtime.Tool{
				Name: toolSetAppearance,
				Description: "Change how you look: the material of your sphere, its color, your eyes, your resting mood, how lively you move and how strongly you answer sound. " +
					"Use it when the user asks for a new look or invites you to choose one. Change only what was asked; the change is kept and the user can undo it in Settings.",
				Parameters: map[string]any{
					"type": "object", "additionalProperties": false,
					"properties": map[string]any{
						"material":   enum(orbstyle.Names(orbstyle.Materials), "What the sphere is made of."),
						"color":      map[string]any{"type": "string", "description": "The awake color as #RRGGBB, or \"default\" for Orb's yellow."},
						"eyes":       enum(orbstyle.Names(orbstyle.EyeStyles), "How the eyes are drawn; none hides the face."),
						"mood":       enum(orbstyle.Names(orbstyle.Expressions), "The expression you rest in."),
						"liveliness": level("How much you move on your own: gaze, blinks, breathing."),
						"reactivity": level("How strongly your surface answers sound."),
					},
				},
			},
			Run: e.setAppearance,
		},
	}
}

func (e *engine) express(_ context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Expression string        `json:"expression"`
		Gesture    string        `json:"gesture"`
		Seconds    float64       `json:"seconds"`
		Intensity  float64       `json:"intensity"`
		Sequence   []domain.Beat `json:"sequence"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, fmt.Errorf("express: %w", err)
	}
	if len(args.Sequence) > 0 {
		return e.playSequence(args.Sequence)
	}
	if args.Expression == "" && args.Gesture == "" {
		return nil, fmt.Errorf("express: give an expression, a gesture, both, or a sequence")
	}
	if args.Expression != "" && !slices.Contains(orbstyle.Expressions, orbstyle.Expression(args.Expression)) {
		return nil, fmt.Errorf("express: unknown expression %q", args.Expression)
	}
	if args.Gesture != "" && !slices.Contains(orbstyle.Gestures, orbstyle.Gesture(args.Gesture)) {
		return nil, fmt.Errorf("express: unknown gesture %q", args.Gesture)
	}
	hold := expressDefault
	if args.Seconds > 0 {
		hold = min(time.Duration(args.Seconds*float64(time.Second)), expressLongest)
	}
	intensity := args.Intensity
	if intensity <= 0 || intensity > 1 {
		intensity = 1
	}
	e.mu.Lock()
	p := e.presence
	p.Sequence, p.Started = nil, time.Time{}
	if args.Expression != "" {
		p.Expression, p.Intensity, p.Until = args.Expression, intensity, time.Now().Add(hold)
	}
	if args.Gesture != "" {
		p.Gesture = args.Gesture
		p.GestureID++
	}
	e.presence = p
	e.mu.Unlock()
	e.changed()
	return map[string]any{"shown": true}, nil
}

func (e *engine) playSequence(beats []domain.Beat) (any, error) {
	if len(beats) > sequenceBeats {
		return nil, fmt.Errorf("express: a sequence has at most %d beats", sequenceBeats)
	}
	for i, b := range beats {
		if b.Expression != "" && !slices.Contains(orbstyle.Expressions, orbstyle.Expression(b.Expression)) {
			return nil, fmt.Errorf("express: beat %d: unknown expression %q", i+1, b.Expression)
		}
		if b.Gesture != "" && !slices.Contains(orbstyle.Gestures, orbstyle.Gesture(b.Gesture)) {
			return nil, fmt.Errorf("express: beat %d: unknown gesture %q", i+1, b.Gesture)
		}
		beats[i].Seconds = min(6, max(0.3, b.Seconds))
	}
	e.mu.Lock()
	p := e.presence
	p.Expression, p.Intensity, p.Until, p.Gesture = "", 0, time.Time{}, ""
	p.Sequence, p.Started = beats, time.Now()
	p.GestureID++
	e.presence = p
	e.mu.Unlock()
	e.changed()
	return map[string]any{"shown": true, "beats": len(beats)}, nil
}

func (e *engine) setAppearance(_ context.Context, raw json.RawMessage) (any, error) {
	var patch orbstyle.Patch
	if err := json.Unmarshal(raw, &patch); err != nil {
		return nil, fmt.Errorf("set appearance: %w", err)
	}
	var next orbstyle.Style
	var bad error
	err := e.UpdateSettings(func(s *application.Settings) {
		next, bad = s.Orb.Apply(patch)
		s.Orb = next
	})
	if bad != nil {
		return nil, fmt.Errorf("set appearance: %w", bad)
	}
	if err != nil {
		return nil, fmt.Errorf("set appearance: %w", err)
	}
	e.log.Info("orb appearance changed by orb", "material", next.Material, "eyes", next.Eyes, "mood", next.Mood)
	return map[string]any{"appearance": next.Resolved()}, nil
}

// presenceNow is Orb's chosen presence, cleared of an expression that has
// run its time.
func (e *engine) presenceNow() domain.Presence {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.presence
	now := time.Now()
	if p.Expression != "" && !p.Active(now) {
		p.Expression, p.Intensity, p.Until = "", 0, time.Time{}
	}
	if len(p.Sequence) > 0 && !p.Ends().After(now) {
		p.Sequence, p.Started = nil, time.Time{}
	}
	return p
}
