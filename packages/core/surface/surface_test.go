package surface

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"orb.local/core/domain"
)

func parseDoc(t *testing.T, source string) Document {
	t.Helper()
	doc, err := Parse([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestLiteXMLRoundTrip(t *testing.T) {
	doc := parseDoc(t, `<post rank="quiet" topic="checks">
		<headline id="title">Checks passed</headline>
		<section title="Details"><p>Before <b>bold <i>and italic</i></b> after.<br/> More.</p></section>
		<ask id="next-step" recommend="review"><option value="review">Review</option><option value="wait">Wait</option></ask>
	</post>`)
	if issues := Validate(doc, ValidateOptions{}); len(issues) != 0 {
		t.Fatalf("validate: %+v", issues)
	}
	if got := doc.Blocks[1].Children[0].PlainText(); got != "Before bold and italic after. More." {
		t.Fatalf("mixed text = %q", got)
	}
	canonical, err := Serialize(doc)
	if err != nil {
		t.Fatal(err)
	}
	reparsed := parseDoc(t, string(canonical))
	again, err := Serialize(reparsed)
	if err != nil || string(again) != string(canonical) || reparsed.Blocks[0].ID != "title" ||
		reparsed.Blocks[1].ID != doc.Blocks[1].ID {
		t.Fatalf("unstable round trip %s: %v", again, err)
	}
}

func TestRejectInvalidLiteXML(t *testing.T) {
	for name, source := range map[string]string{
		"unclosed":       `<goal><headline>Example</goal>`,
		"namespaced":     `<goal xmlns="urn:namespace"><headline>Example</headline></goal>`,
		"duplicated":     `<goal><headline id="same">Example</headline><p id="same">Other</p></goal>`,
		"duplicate attr": `<goal status="active" status="completed"><headline>Example</headline></goal>`,
		"directive":      `<!DOCTYPE goal><goal><headline>Example</headline></goal>`,
		"multiple":       `<goal></goal><post></post>`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(source)); !errors.Is(err, ErrInvalid) {
				t.Fatalf("expected invalid XML, got %v", err)
			}
		})
	}
	for name, block := range map[string]string{
		"tag":            `<script>invalid</script>`,
		"attribute":      `<p onclick="bad">Example</p>`,
		"invalid ask id": `<ask id="AskWrong"><option value="a">Option</option></ask>`,
		"missing ask id": `<ask><option value="a">Option</option></ask>`,
		"recommend":      `<ask id="choice" recommend="b"><option value="a">Option</option></ask>`,
		"option values":  `<ask id="choice"><option value="a">First</option><option value="a">Second</option></ask>`,
		"dangerous link": `<p><a href="javascript:alert(1)">Example</a></p>`,
		"traversal":      `<dynamic src="assets/../hidden.html"/>`,
		"bad mermaid": `<mermaid>flowchart LR
	A[Broken --&gt; B</mermaid>`,
	} {
		t.Run(name, func(t *testing.T) {
			doc := parseDoc(t, "<goal><headline>Example</headline>\n"+block+"</goal>")
			if issues := Validate(doc, ValidateOptions{}); len(issues) == 0 || issues[0].Line == 0 {
				t.Fatalf("missing line-level issue: %+v", issues)
			}
		})
	}
}

func TestValidateChart(t *testing.T) {
	const valid = `{"version":1,"type":"bar","x":"suite","series":[{"key":"ms","label":"Time"}],"data":[{"suite":"create","ms":180}]}`
	for _, test := range []struct {
		name, spec string
		valid      bool
	}{
		{"valid", valid, true},
		{"version", strings.Replace(valid, "1", "2", 1), false},
		{"malformed", valid[:len(valid)-1], false},
		{"series data", strings.Replace(valid, "180", "\"180\"", 1), false},
		{"type", strings.Replace(valid, "bar", "other", 1), false},
		{"missing x cell", strings.Replace(valid, "\"suite\":\"create\",", "", 1), false},
		{"null measure", strings.Replace(valid, "180", "null", 1), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			doc := parseDoc(t, "<post><headline>Checks</headline><chart>"+test.spec+"</chart></post>")
			if issues := Validate(doc, ValidateOptions{}); (len(issues) == 0) != test.valid {
				t.Fatalf("validate: %+v", issues)
			}
		})
	}
}

func TestValidateProvenanceAndDynamicAssets(t *testing.T) {
	doc := parseDoc(t, `<post goal="goal-a"><headline>Example</headline>
	  <p><evidence session="fake" seq="14-29" files="a.go,b.go"/></p>
	  <dynamic src="assets/widget.html"/><img src="assets/missing.png"/>
	</post>`)
	issues := Validate(doc, ValidateOptions{
		EvidenceExists: func(ref domain.EvidenceRef) bool {
			if ref.GoalID != "goal-a" || ref.SessionID != "fake" || ref.EntryStart != 14 || ref.EntryEnd != 29 ||
				!slices.Equal(ref.FilePaths, []string{"a.go", "b.go"}) {
				t.Fatalf("unexpected reference: %+v", ref)
			}
			return false
		},
		AssetExists: func(name string) bool { return name == "assets/widget.html" },
		ReadAsset:   func(string) ([]byte, error) { return []byte(`<script src="remote.js"></script>`), nil },
	})
	if len(issues) != 3 {
		t.Fatalf("expected evidence, unsafe HTML and missing asset issues: %+v", issues)
	}

	valid := `<!doctype html><style>p{color:green}</style><p>Rendered</p><script>document.body.dataset.ready = true</script>`
	if err := ValidateDynamicAsset([]byte(valid)); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{
		`<SCRIPT async SRC = "other.js"></SCRIPT>`,
		`<script title="> details" src="other.js"></script>`,
		`<script>fetch('https://example.test')</script>`,
		`<script>fetch('//example.test')</script>`,
		`<a href="http&#58;//example.test">Open</a>`,
		`<a href="//example.test">Open</a>`,
		`<script>document ["cookie"]</script>`,
		`<script>window.localStorage</script>`,
		`<script>window.sessionStorage</script>`,
	} {
		if err := ValidateDynamicAsset([]byte(source)); !errors.Is(err, ErrInvalid) {
			t.Errorf("unsafe example passed: %s (%v)", source, err)
		}
	}
}

func TestPatchPreservesHumanEdits(t *testing.T) {
	doc := parseDoc(t, `<goal><headline id="title">Original</headline><section id="section"><p id="status">Before</p></section></goal>`)
	title, _ := doc.Block("title")
	status, _ := doc.Block("status")
	section, _ := doc.Block("section")
	human, err := PatchBlock(doc, BlockPatch{ID: title.ID, Revision: title.Revision(), XML: "<headline>Human title</headline>"})
	if err != nil {
		t.Fatal(err)
	}
	merged, err := PatchBlock(human, BlockPatch{ID: status.ID, Revision: status.Revision(), XML: "<p>Agent status</p>"})
	if err != nil || merged.Blocks[0].Text != "Human title" || merged.Blocks[1].Children[0].Text != "Agent status" ||
		merged.Blocks[1].Children[0].ID != status.ID || doc.Blocks[0].Text != "Original" {
		t.Fatalf("bad merge: %+v (%v)", merged, err)
	}
	for _, attempt := range []BlockPatch{
		{ID: title.ID, Revision: title.Revision(), XML: "<headline>Overwrite</headline>"},
		{ID: section.ID, Revision: section.Revision(), XML: "<section><p>Overwrite</p></section>"},
		{ID: status.ID, XML: "<p>Blind write</p>"},
	} {
		if _, err := PatchBlock(merged, attempt); !errors.Is(err, ErrConflict) {
			t.Fatalf("expected a stale patch conflict, got %v", err)
		}
	}
	if _, err := ApplyPatches(doc, []BlockPatch{
		{ID: section.ID, Revision: section.Revision(), XML: "<section><p>Parent</p></section>"},
		{ID: status.ID, Revision: status.Revision(), XML: "<p>Child</p>"},
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected overlapping patch conflict, got %v", err)
	}
}

func TestCommentDepthAndSnapshots(t *testing.T) {
	var state CommentState
	executor, err := state.AddComment(domain.FeedComment{Role: domain.CommentExecutor, Text: "Reported"}, AddCommentOptions{})
	if err != nil || executor.Depth != 1 {
		t.Fatalf("executor=%+v err=%v", executor, err)
	}
	snapshot := state.ReadComments(0).Snapshot
	review := domain.FeedComment{Role: domain.CommentReviewer, ParentID: executor.ID, Text: "Reviewed"}
	if _, err := state.AddComment(review, AddCommentOptions{}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected automatic reply rejection, got %v", err)
	}
	reply, err := state.AddComment(domain.FeedComment{Role: domain.CommentHuman, ParentID: executor.ID, Text: "Please review"}, AddCommentOptions{})
	if err != nil || reply.ParentID != executor.ID {
		t.Fatalf("human reply=%+v err=%v", reply, err)
	}
	if approved, err := state.AddComment(review, AddCommentOptions{UserTriggered: true}); err != nil || approved.Depth != 1 {
		t.Fatalf("explicit reply=%+v err=%v", approved, err)
	}
	unread := state.ReadComments(snapshot)
	if len(unread.Threads) != 1 || len(unread.Threads[0].Comments) != 3 || len(state.ReadComments(unread.Snapshot).Threads) != 0 {
		t.Fatalf("unread snapshot = %+v", unread)
	}
}

func TestAnswerStateMachine(t *testing.T) {
	doc := parseDoc(t, `<goal><headline>Checks</headline><ask id="next"><option value="review">Review</option></ask></goal>`)
	answers := make(Answers)
	now := time.Now()
	if _, err := answers.Save(doc, "next", "unknown", AnswerDraft, now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown option: %v", err)
	}
	if _, err := answers.Save(doc, "next", "review", AnswerDraft, now); err != nil {
		t.Fatal(err)
	}
	if _, err := answers.Settle("next", "Done", now); !errors.Is(err, ErrConflict) {
		t.Fatalf("settled draft: %v", err)
	}
	if _, err := answers.Save(doc, "next", "review", AnswerSubmitted, now); err != nil {
		t.Fatal(err)
	}
	answer, err := answers.Settle("next", "Reviewed the checks.", now)
	if err != nil || answer.Status != AnswerSettled {
		t.Fatalf("settlement = %+v, %v", answer, err)
	}
	again, err := answers.RecordSettled("next", "", "Again", now)
	if err != nil || again.Value != "review" || again.Status != AnswerSettled {
		t.Fatalf("repeat settlement = %+v, %v", again, err)
	}
}

func TestRecordSettledWithoutSubmission(t *testing.T) {
	answers := make(Answers)
	now := time.Now()
	if _, err := answers.RecordSettled("decision", "", "", now); err == nil {
		t.Fatal("settled without a note")
	}
	dismissed, err := answers.RecordSettled("decision", "", "Dismissed.", now)
	if err != nil || dismissed.Status != AnswerSettled || dismissed.Value != "" {
		t.Fatalf("dismiss = %+v, %v", dismissed, err)
	}
	chosen, err := answers.RecordSettled("decision", "allow", "Done.", now)
	if err != nil || chosen.Value != "allow" || chosen.Note != "Done." {
		t.Fatalf("filled value = %+v, %v", chosen, err)
	}
	kept, err := answers.RecordSettled("decision", "deny", "Later.", now)
	if err != nil || kept.Value != "allow" {
		t.Fatalf("overwrote a settled choice: %+v, %v", kept, err)
	}
}

func TestPromptBudgets(t *testing.T) {
	routing := Layer0RoutingPrompt()
	if len(strings.Fields(routing)) > 90 || len(routing) > 400 || strings.ContainsAny(routing, "<>") {
		t.Fatalf("invalid routing prompt budget or syntax: %q", routing)
	}
	if size := len(Layer2MCPInstructions()); size > 2048 || size == 0 {
		t.Fatalf("MCP instructions length = %d", size)
	}
	for _, kind := range []Kind{Goal, Post} {
		_, source, ok := strings.Cut(Layer1WritingSpec(kind), "Minimal example:\n")
		if !ok {
			t.Fatalf("missing example for %s", kind)
		}
		if issues := Validate(parseDoc(t, source), ValidateOptions{}); len(issues) != 0 {
			t.Fatalf("invalid example for %s: %+v", kind, issues)
		}
	}
}

type widgetCatalog struct {
	title  string
	schema json.RawMessage
	ok     bool
}

func (c widgetCatalog) Widget(plugin, name string) (string, json.RawMessage, bool) {
	if !c.ok || plugin != "focus-timer" || name != "burndown" {
		return "", nil, false
	}
	return c.title, c.schema, true
}

func TestWidgetBlock(t *testing.T) {
	const chart = `{"version":1,"type":"bar","x":"suite","series":[{"key":"ms","label":"Time"}],"data":[{"suite":"create","ms":180}]}`
	if err := ValidateChart(chart); err != nil {
		t.Fatal(err)
	}
	source := `<post><headline>Focus</headline><widget plugin="focus-timer" name="burndown">{"days":[1,2]}</widget></post>`
	doc := parseDoc(t, source)
	schema := json.RawMessage(`{"type":"object","properties":{"days":{"type":"array","items":{"type":"integer"}}}}`)
	if issues := Validate(doc, ValidateOptions{Widgets: widgetCatalog{title: "Burndown", schema: schema, ok: true}}); len(issues) != 0 {
		t.Fatalf("%+v", issues)
	}
	again, err := Serialize(doc)
	if err != nil || !strings.Contains(string(again), `plugin="focus-timer"`) || !strings.Contains(string(again), `name="burndown"`) {
		t.Fatalf("%s %v", again, err)
	}
	if issues := Validate(doc, ValidateOptions{}); len(issues) != 1 || issues[0].Message != "Turn on the plugin that provides this widget." {
		t.Fatalf("%+v", issues)
	}
	if issues := Validate(doc, ValidateOptions{Widgets: widgetCatalog{}}); len(issues) != 1 || !strings.Contains(issues[0].Message, "widget name it declares") {
		t.Fatalf("%+v", issues)
	}
	bad := parseDoc(t, `<post><headline>Focus</headline><widget plugin="focus-timer" name="burndown">{"days":["no"]}</widget></post>`)
	if issues := Validate(bad, ValidateOptions{Widgets: widgetCatalog{title: "Burndown", schema: schema, ok: true}}); len(issues) == 0 {
		t.Fatal("bad props passed")
	}
	missing := parseDoc(t, `<post><headline>Focus</headline><widget>{}</widget></post>`)
	if issues := Validate(missing, ValidateOptions{Widgets: widgetCatalog{ok: true}}); len(issues) == 0 || !strings.Contains(issues[0].Message, "plugin") {
		t.Fatalf("%+v", issues)
	}
	nested := parseDoc(t, `<post><headline>Focus</headline><widget plugin="focus-timer" name="burndown"><p>no</p></widget></post>`)
	if issues := Validate(nested, ValidateOptions{Widgets: widgetCatalog{title: "Burndown", schema: schema, ok: true}}); len(issues) == 0 {
		t.Fatal("nested widget passed")
	}
	inside := parseDoc(t, `<post><headline>Focus <widget plugin="focus-timer" name="burndown">{}</widget></headline></post>`)
	if issues := Validate(inside, ValidateOptions{}); len(issues) == 0 || !strings.Contains(issues[0].Message, "headline") {
		t.Fatalf("%+v", issues)
	}
	if got := WritingSpecWithWidgets("Spec.", nil); got != "Spec." {
		t.Fatal(got)
	}
	got := WritingSpecWithWidgets("Spec.", []WidgetLine{{Plugin: "focus-timer", Name: "burndown", Title: "Burndown"}})
	if !strings.Contains(got, "Burndown (focus-timer/burndown)") {
		t.Fatal(got)
	}
}
