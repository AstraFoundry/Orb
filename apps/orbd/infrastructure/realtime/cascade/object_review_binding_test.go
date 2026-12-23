package cascade

import (
	"testing"

	"orb.local/core/llm"
)

// Only the reviewer selects the constraint. A second proposal must not
// shed it, even when the first proposal failed another check as well.
func TestObjectReviewPreservesBoundDestination(t *testing.T) {
	grid := gridFromGeometry(placementBase)
	before, ok := newObjectCatalog(iconLayout, grid)
	if !ok {
		t.Fatal("invalid fixture")
	}
	current, _, ok := before.apply(objectDelta{ID: 2, Cell: "b2"})
	if !ok {
		t.Fatal("missing reference")
	}
	last := drawingEffect{Layer: 2, Action: "translate", Animated: true, Changes: memberChanges(before.Objects, current.Objects, nil)}
	task := objectTask{catalog: current, plan: &canvasPlan{layer: 2}, recent: []drawingEffect{last}}
	const same = `{"reference":"same_cell","authority":"unconditional","decision":"accept"}`
	const independent = `{"reference":"independent","authority":"unconditional","decision":"accept"}`
	for _, tc := range []struct {
		name, first, verdict, revision, review, issue string
	}{
		{"refusal with edge mismatch", "b2", `{"authority":"unconditional","reference":"same_cell","decision":"target_occupied","required_edges":["right"]}`, "", "", targetOccupied},
		{"refusal with relation mismatch", "a1", `{"authority":"unconditional","reference":"same_cell","decision":"target_occupied"}`, "", "", targetOccupied},
		{"malformed refusal", "b2", `{"authority":"unconditional","reference":"invalid","decision":"target_occupied"}`, "", "", unverifiedChange},
		{"cannot drop shared position", "c1", same, "c2", independent, wrongEffect},
		{"cannot drop shared position after edge mismatch", "c1", `{"reference":"same_cell","authority":"unconditional","decision":"accept","required_edges":["top"]}`, "c2", independent, wrongEffect},
		{"cannot drop matched position after veto", "b2", `{"authority":"unconditional","reference":"same_cell","decision":"wrong_member"}`, "c2", independent, wrongEffect},
		{"repair to shared position", "c1", same, "b2", same, ""},
		{"authorized sharing", "b2", same, "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &scriptModel{objectVerdicts: []string{tc.verdict, tc.review}}
			for _, cell := range []string{tc.first, tc.revision} {
				m.script = append(m.script, []llm.Delta{{Done: true, Text: `{"id":4,"cell":"` + cell + `"}`}})
			}
			s := session{provider: &Provider{model: m}}
			sketch := &inkStream{grid: grid}
			patch, err := s.planObject(t.Context(), task.editRequest(2, nil), task, sketch)
			checks := 1
			if tc.revision != "" {
				checks++
			}
			if err != nil || patch.issue != tc.issue || (patch.next != nil) != (tc.issue == "") || len(m.requests()) != checks || len(m.objectChecks) != checks || sketch.attempted {
				t.Fatalf("issue %q, proposals %d, reviews %d, error %v", patch.issue, len(m.requests()), len(m.objectChecks), err)
			}
			if patch.next != nil && (patch.next.Objects[3].Cell != "b2" || patch.next.Objects[1].Cell != "b2") {
				t.Fatal("failed to retain the stationary member at the shared destination")
			}
		})
	}
}
