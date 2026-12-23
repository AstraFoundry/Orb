package cascade

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// The script supplies the veto. This tests evidence isolation and delivery,
// not whether a real language model would recognize a false limitation.
func TestWithheldStyleDraftUsesSameEvidenceWithoutDispatch(t *testing.T) {
	const unsupported = "Only the current colors are supported."
	const answer = "I couldn't produce a new palette, so the artwork is unchanged."
	for _, excluded := range [][]string{nil, {"teal"}} {
		m := &scriptModel{script: [][]llm.Delta{
			{{Text: unsupported, Done: true}}, {{Text: `{"decision":"withhold"}`, Done: true}},
			{{Text: answer, Done: true}}, {{Text: `{"decision":"release"}`, Done: true}},
		}}
		r := &response{previous: &canvasPlan{contours: `{"strokes":[{"color":"orange","path":"private"},{"color":"green","path":"private"}]}`},
			drawing: &canvasPlan{Edit: "recolor", paletteLimits: paletteLimits{Excluded: excluded}}, styleIssue: "unchanged",
			evidence: &taskEvidence{Attempts: []taskAttempt{{Status: "failed", Rejected: &rejectedTravel{"c1", "b1", targetOccupied}}}}}
		s := &session{active: r, provider: &Provider{model: m}, cfg: realtime.Config{Language: "en"}}
		var spoken, shown strings.Builder
		_, err := s.drawingDeclined(t.Context(), r, llm.Message{Role: "user", Content: "Make the banner easier to read."}, func(_ realtime.EventKind, text string) { shown.WriteString(text) }, func(text string) error { spoken.WriteString(text); return nil })
		calls := m.requests()
		if err != nil || spoken.String() != answer || shown.String() != answer || len(calls) != 4 {
			t.Fatal(err, shown.String(), len(calls))
		}
		for i, c := range calls {
			if len(c.Tools) != i%2 || i%2 == 1 && c.Tools[0].Name != "review_draft" || c.WindowPreview != nil {
				t.Fatal(i)
			}
			data := c.Messages[1].Content
			var evidence struct {
				Style struct {
					Source    []string `json:"source_colors"`
					Supported []string `json:"supported_colors"`
					Allowed   []string `json:"allowed_destinations"`
					Issue     string   `json:"issue"`
				} `json:"style_not_submitted"`
			}
			if json.Unmarshal([]byte(data), &evidence) != nil || evidence.Style.Issue != "unchanged" ||
				!slices.Equal(evidence.Style.Source, []string{"orange", "green"}) || !slices.Equal(evidence.Style.Supported, ink.Colors()) ||
				slices.Contains(evidence.Style.Allowed, "teal") != (len(excluded) == 0) ||
				strings.Contains(data, "private") || strings.Contains(data, "c1") || i != 1 && strings.Contains(data, unsupported) {
				t.Fatal(i, data)
			}
		}
	}
}

func TestConfirmedStyleIsIndependentOfSpeculativeTarget(t *testing.T) {
	m := &scriptModel{reportScript: [][]llm.Delta{{{Text: "The colors are now teal and orange.", Done: true}}}}
	s := &session{provider: &Provider{model: m}}
	report := effectReport{Language: "en", Request: "Make both surfaces purple.", Effect: drawingEffect{Action: "recolor", BeforeColors: []string{"orange", "teal"}, Colors: []string{"teal", "orange"}}}
	_, err := s.drawingCaption(t.Context(), llm.Message{}, effectPrompt, report, func(realtime.EventKind, string) {}, func(string) error { return nil })
	if err != nil || len(m.reports) != 1 || len(m.reportReviews) != 1 {
		t.Fatal(err)
	}
	for _, req := range []llm.Request{m.reports[0], m.reportReviews[0]} {
		data := req.Messages[1].Content
		if strings.Contains(data, "purple") || !strings.Contains(data, `"applied_palette":["teal","orange"]`) || !strings.Contains(data, `"previous_colors":["orange","teal"]`) {
			t.Fatal(data)
		}
	}
}

func TestOnlyValidatedPlanningEvidenceFollowsStyleFailure(t *testing.T) {
	for _, submitted := range []bool{false, true} {
		s := &session{provider: &Provider{}}
		s.continuation.generation = 1
		r := &response{generation: 1, input: "Update the label.", styleIssue: "invalid_proposal",
			previous: &canvasPlan{Color: "blue", contours: `{"points":["private"]}`},
			drawing:  &canvasPlan{Edit: "recolor", paletteLimits: paletteLimits{Kept: []string{"red"}}},
			result:   &drawingResult{"ink", "failed", "unresolved_style"}}
		if submitted {
			r.canvasCall = "private"
		}
		s.rememberDrawing(r)
		r.drawing.Kept[0] = "private"
		payload := r.evidence.passive().context()
		if strings.Contains(payload, "private") || strings.Contains(payload, `"issue":"invalid_proposal"`) == submitted || strings.Contains(payload, `"protected_sources":["red"]`) == submitted {
			t.Fatal(payload)
		}
	}
}
