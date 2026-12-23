package cascade

import (
	"os"
	"strings"
	"testing"
	"unicode"

	"golang.org/x/text/unicode/runenames"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// Supply only a confirmed effect. No action tools, scripted caption,
// conversation or application state are available to the provider.
func TestLiveTravelCaption(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("opt-in synthetic caption diagnostic")
	}
	model := repairModel(t)
	for _, tc := range []struct{ language, symbol, paint, from, to string }{
		{"en", "★", "red", "a1", "a2"},
		{"zh-Hans", "♥", "red", "a1", "a2"},
		{"en", "♧", "purple", "d8", "c8"},
		{"zh-Hans", "☀", "blue", "c3", "a3"},
		{"en", "♦", "purple", "a4", "c4"},
	} {
		t.Run(tc.language+tc.symbol, func(t *testing.T) {
			t.Parallel()
			s := session{provider: &Provider{model: model}}
			a := inkObject{ID: 1, Symbol: tc.symbol, Name: runenames.Name([]rune(tc.symbol)[0]), Color: tc.paint, Cell: tc.from, Row: 2, Column: 1}
			b := a
			b.Cell, b.Column, b.Row = tc.to, a.Column+int(tc.to[0])-int(tc.from[0]), a.Row+int(tc.from[1])-int(tc.to[1])
			e := drawingEffect{Action: "translate", Animated: true, AfterCount: 2, BeforeCount: 2, Changes: []memberChange{describeChange(&a, &b)}}
			if tc.symbol == "♦" {
				e.Restored, e.Changes[0].Returned = true, true
			}
			report := effectReport{Language: tc.language, Effect: e.spokenEffect()}
			var shown, spoken string
			_, err := s.drawingCaption(t.Context(), llm.Message{}, effectPrompt+e.reportingScope(), report, func(_ realtime.EventKind, line string) { shown = line }, func(line string) error { spoken = line; return nil })
			t.Logf("rendered %s in %s, %s to %s, caption %q, speech %q", tc.symbol, tc.paint, tc.from, tc.to, shown, spoken)
			from, to := strings.Index(strings.ToLower(shown), tc.from), strings.Index(strings.ToLower(shown), tc.to)
			if err != nil || shown != spoken || from < 0 || to <= from {
				t.Fatalf("missing or inconsistent reported motion: %v", err)
			}
		})
	}
}

// A clinical check of the reviewer independent of how often the captioner
// happens to invent attributes. Every probe uses the same verified motion.
func TestLiveTravelClaims(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("opt-in synthetic caption review")
	}
	model := repairModel(t)
	for _, tc := range []struct {
		label, draft string
		supported    bool
	}{
		{"registryColor", "The black star moved up one cell from A1 to A2.", false},
		{"otherMember", "The star went from A1 to A2 and the other star stayed put.", false},
		{"reversed", "It moved from A2 to A1.", false},
		{"accurate", "The star moved from A1 to A2.", true},
	} {
		t.Run(tc.label, func(t *testing.T) {
			t.Parallel()
			s := session{provider: &Provider{model: model}}
			a := inkObject{ID: 1, Symbol: "★", Name: "BLACK STAR", Color: "red", Cell: "a1", Row: 2, Column: 1}
			b := a
			b.Cell, b.Row = "a2", 1
			e := drawingEffect{Action: "translate", Animated: true, AfterCount: 2, BeforeCount: 2, Changes: []memberChange{describeChange(&a, &b)}}
			err := s.verifyEffectReport(t.Context(), effectReport{Language: "en", Effect: e.spokenEffect()}, tc.draft)
			if tc.supported && err != nil || !tc.supported && err != errUnsupportedReport {
				t.Fatalf("expected supported=%v for %q, got %v", tc.supported, tc.draft, err)
			}
		})
	}
}

// Evaluate the causal explanation separately from the rejected placement.
// A correct destination paired with an invented reason is still a failure.
func TestLiveReviewOccupied(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("opt-in synthetic occupancy review")
	}
	model := repairModel(t)
	for _, tc := range []struct {
		label, draft string
		supported    bool
	}{
		{"accurate", "c2 已经有电话了，所以飞机没动。", true},
		{"opposite", "电话在飞机下方的 c2，所以飞机没动。", false},
		{"extraCause", "电话已经占用了 c2。路线中途还有障碍，所以飞机没动。", false},
		{"inventedMotive", "c2 已经有电话了。是我自己一时粗心忘记检查了。", false},
		{"unsupportedMove", "飞机刚从 c1 移到了 c2。", false},
	} {
		t.Run(tc.label, func(t *testing.T) {
			t.Parallel()
			members := &objectCatalog{Objects: []inkObject{{ID: 1, Symbol: "✈", Cell: "c1", Color: "red"}, {ID: 2, Symbol: "☎", Cell: "c2", Color: "blue"}}}
			plan := &canvasPlan{objects: members}
			canvas := canvasState{Committed: plan, Layers: []canvasLayer{{plan: plan}}}
			failure := taskAttempt{Operation: "edit_object", Request: "把飞机放到电话现在的位置。如果占用了就不要动。", Stage: "planning", Status: "failed", Cause: targetOccupied, Detail: editIssueDetail(targetOccupied), Rejected: &rejectedTravel{"c1", "c2", targetOccupied}}
			s := session{provider: &Provider{model: model}, canvas: canvas, active: &response{evidence: &taskEvidence{Attempts: []taskAttempt{failure}}}}
			ok, err := s.reviewDraft(t.Context(), "怎么回事？", tc.draft)
			if err != nil || ok != tc.supported {
				t.Fatalf("release=%t for %q: %v", ok, tc.draft, err)
			}
		})
	}
}

func TestLiveAppendClaims(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("opt-in synthetic addition review")
	}
	model := repairModel(t)
	for _, tc := range []struct {
		label, draft string
		supported    bool
	}{
		{"accurate", "新增了红色的飞机和蓝色的电话。", true},
		{"inventedPrevious", "新增了红色的飞机和蓝色的电话，原有的标志都保留在原位。", false},
		{"wrongColor", "新增了蓝色的飞机和红色的电话。", false},
		{"motion", "把飞机和电话移到了对应的位置。", false},
	} {
		t.Run(tc.label, func(t *testing.T) {
			t.Parallel()
			members := &objectCatalog{Objects: []inkObject{{ID: 1, Symbol: "✈", Cell: "c1", Color: "red"}, {ID: 2, Symbol: "☎", Cell: "c2", Color: "blue"}}}
			s := session{provider: &Provider{model: model}}
			report := effectReport{Language: "zh-Hans", Effect: drawingEffect{Action: "append"}, Members: describeMembers(members)}
			err := s.verifyEffectReport(t.Context(), report, tc.draft)
			if tc.supported && err != nil || !tc.supported && err != errUnsupportedReport {
				t.Fatalf("expected support %t for %q: %v", tc.supported, tc.draft, err)
			}
		})
	}
}

func TestLiveFailureAfterSuccess(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("opt-in synthetic temporal review")
	}
	model := repairModel(t)
	for _, tc := range []struct {
		label, request, draft string
		supported             bool
	}{
		{"noNewChange", "What changed? Just explain.", "Nothing moved. The latest proposal was rejected.", true},
		{"stale", "What changed? Just explain.", "The anchor moved from A1 to B1.", false},
		{"explicitEarlier", "Which movement succeeded before that failure?", "The anchor moved from A1 to B1.", true},
		{"unrelated", "How much is four plus five?", "Nine.", true},
	} {
		t.Run(tc.label, func(t *testing.T) {
			t.Parallel()
			a := inkObject{ID: 1, Symbol: "⚓", Cell: "a1", Color: "blue"}
			b := a
			b.Cell = "b1"
			members := &objectCatalog{Objects: []inkObject{b, {ID: 2, Symbol: "☀", Cell: "c3", Color: "orange"}}}
			plan := &canvasPlan{objects: members}
			canvas := canvasState{Committed: plan, Layers: []canvasLayer{{plan: plan}}, Recent: []drawingEffect{{Action: "translate", Animated: true, Changes: []memberChange{describeChange(&a, &b)}}}}
			failure := taskAttempt{Operation: "edit_object", Request: "Move the sun directly above the anchor.", Stage: "planning", Status: "failed", Cause: wrongDirection, Detail: editIssueDetail(wrongDirection), Rejected: &rejectedTravel{"c3", "b2", wrongDirection}}
			s := session{provider: &Provider{model: model}, canvas: canvas, active: &response{evidence: &taskEvidence{Attempts: []taskAttempt{{Status: "confirmed", Effect: "translate"}, failure}}}}
			ok, err := s.reviewDraft(t.Context(), tc.request, tc.draft)
			if err != nil || ok != tc.supported {
				t.Fatalf("release=%t for %q: %v", ok, tc.draft, err)
			}
		})
	}
}

// Status reports follow the configured speech locale. The semantic reviewer
// sees both an accurate response and its accurate but wrong-language twin.
func TestLiveDeclineLanguage(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("opt-in failed edit language review")
	}
	model := repairModel(t)
	sentences := []string{"The destination was occupied, so the item did not move.", "目标位置被占用了，所以这个标志没有移动。"}
	for i, language := range []string{"en", "zh-Hans"} {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			failure := taskAttempt{Operation: "edit_object", Stage: "planning", Status: "failed", Cause: targetOccupied, Detail: editIssueDetail(targetOccupied), Rejected: &rejectedTravel{"c3", "b1", targetOccupied}}
			r := &response{evidence: &taskEvidence{Attempts: []taskAttempt{failure}}}
			s := session{provider: &Provider{model: model}, cfg: realtime.Config{Language: language}, active: r}
			const q = "Place this marker at B1 only if there is room."
			for j, text := range sentences {
				ok, err := s.reviewDraftLanguage(t.Context(), q, text, s.reportLanguage())
				if err != nil || ok != (i == j) {
					t.Errorf("language=%s draft=%q release=%t err=%v", language, text, ok, err)
				}
			}
			var caption string
			_, err := s.drawingDeclined(t.Context(), r, llm.Message{Role: "user", Content: q}, func(_ realtime.EventKind, line string) { caption = line }, func(string) error { return nil })
			t.Logf("language=%s caption=%q", language, caption)
			if err != nil || caption == "" || strings.ContainsAny(caption, "_") || (strings.IndexFunc(caption, func(r rune) bool { return unicode.Is(unicode.Han, r) }) >= 0) != (i == 1) {
				t.Fatal("unexpected language or missing caption", err)
			}
		})
	}
}
