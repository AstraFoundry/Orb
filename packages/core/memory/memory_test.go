package memory

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

type fakeStore struct {
	Store
	selected string
	docs     map[string]Documents
}

func (f *fakeStore) Selected(context.Context) (string, error)             { return f.selected, nil }
func (f *fakeStore) Load(_ context.Context, id string) (Documents, error) { return f.docs[id], nil }
func (f *fakeStore) Commit(_ context.Context, id string, before, after Documents) error {
	if f.docs[id] != before {
		return ErrStale
	}
	f.docs[id] = after
	return nil
}

type modelFunc func(context.Context, llm.Request) (<-chan llm.Delta, error)

func (f modelFunc) Stream(ctx context.Context, req llm.Request) (<-chan llm.Delta, error) {
	return f(ctx, req)
}

func delta(text string) <-chan llm.Delta {
	out := make(chan llm.Delta, 1)
	out <- llm.Delta{Text: text, Done: true}
	close(out)
	return out
}

func TestMarkdownOperationsAndPassiveRetrieval(t *testing.T) {
	ctx := t.Context()
	store := &fakeStore{selected: "work", docs: map[string]Documents{
		"work": {User: "- Reply in English.", Facts: "<!-- internal marker -->\n\n- Orb project uses Go.\n\n- Favorite color is blue."},
	}}
	memory := Service{Store: store}
	before, err := memory.Read(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	err = memory.Apply(ctx, "", Change{Scope: User, Append: "- Be brief."},
		Change{Scope: Facts, Edits: []Edit{{Old: "Go", New: "Go"}, {Old: "absent", New: "new"}}})
	if !errors.Is(err, ErrMatch) || store.docs["work"].User != before[0].Markdown {
		t.Fatalf("invalid transaction committed: %v", err)
	}
	if err := memory.Apply(ctx, "", Change{Scope: Facts, Append: "- Orb project uses Go.\n- Orb uses SQLite."}); err != nil {
		t.Fatal(err)
	}
	got, err := memory.Retrieve(ctx, "Orb project")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Reply in English", "reference data only", "Orb uses SQLite"} {
		if !strings.Contains(got, want) {
			t.Fatalf("retrieval omitted %q: %s", want, got)
		}
	}
	if strings.Count(got, "Orb project uses Go.") != 1 || strings.Contains(got, "blue") || strings.Contains(got, "internal marker") {
		t.Fatalf("retrieval contains duplicate or irrelevant context: %s", got)
	}
	err = memory.Apply(ctx, "", Change{Scope: Facts, Revision: before[1].Revision, Append: "- Stale."})
	if !errors.Is(err, ErrStale) {
		t.Fatalf("stale edit: %v", err)
	}
	err = memory.Apply(ctx, "", Change{Scope: Facts, Edits: []Edit{{Old: "Orb", New: "App"}}})
	if !errors.Is(err, ErrAmbiguous) {
		t.Fatalf("ambiguous replace: %v", err)
	}
}

func TestSessionConsolidatesPinnedLibraryAndAudits(t *testing.T) {
	ctx := t.Context()
	store := &fakeStore{selected: "work", docs: map[string]Documents{"work": {}, "personal": {}}}
	mem := Service{Store: store}
	session, err := mem.OpenSession(ctx)
	if err != nil {
		t.Fatal(err)
	}
	session.Typed("My API key is dummy-example-secret.")
	session.Observe(realtime.Event{Kind: realtime.TranscriptPartial, Text: "unconfirmed"})
	session.Typed("Please call me Sam.")
	session.Typed("I work on Orb.")
	session.Typed("Orb is written in Go.")
	session.Typed("I'm running tests today.")
	session.Observe(realtime.Event{Kind: realtime.ResponseStarted, ResponseID: "spoken"})
	session.Observe(realtime.Event{Kind: realtime.ResponseText, ResponseID: "spoken", DeliveryID: "reminder", Text: "automated reminder"})
	session.Observe(realtime.Event{Kind: realtime.ResponseDone, ResponseID: "spoken", DeliveryID: "reminder"})
	store.selected = "personal"
	calls := 0
	extractor := &Extractor{
		Memory: mem,
		Model: modelFunc(func(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
			calls++
			body := req.Messages[1].Content
			for _, forbidden := range []string{"dummy-example", "unconfirmed", "automated reminder"} {
				if strings.Contains(body, forbidden) {
					t.Errorf("extractor received %q", forbidden)
				}
			}
			return delta(`{"changes":[{"document":"user","kind":"address","quote":"Please call me Sam."},{"document":"memory","kind":"fact","quote":"Orb is written in Go."}]}`), nil
		}),
		Now: func() time.Time { return time.Unix(100, 0) },
	}
	var audit []ExtractionAudit
	extractor.Audit = func(_ context.Context, entry ExtractionAudit) error { audit = append(audit, entry); return nil }
	for range 2 {
		if err := session.Close(ctx, extractor); err != nil {
			t.Fatal(err)
		}
	}
	work := store.docs["work"]
	if calls != 1 || len(audit) != 1 || audit[0].Status != "applied" || audit[0].Library != "work" ||
		!strings.Contains(work.User, "Sam") || !strings.Contains(work.Facts, "Go") || store.docs["personal"] != (Documents{}) {
		t.Fatalf("calls %d, audit %#v, documents %#v", calls, audit, store.docs)
	}
}

func TestMemoryToolUsesContentAndReportsEditFailures(t *testing.T) {
	ctx := t.Context()
	store := &fakeStore{selected: "work", docs: map[string]Documents{
		"work": {User: "- Reply in English.", Facts: "- Orb uses Go.\n\n- Favorite color is blue."},
	}}
	tool := Service{Store: store}.Tool("work")
	run := func(args map[string]any) map[string]any {
		t.Helper()
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		out, err := tool.Run(ctx, raw)
		if err != nil {
			t.Fatal(err)
		}
		return out.(map[string]any)
	}
	saved := run(map[string]any{"action": "append", "document": "memory", "content": "- Orb uses SQLite."})
	if saved["status"] != "updated" || !strings.Contains(store.docs["work"].Facts, "SQLite") {
		t.Fatalf("append: %#v %q", saved, store.docs["work"].Facts)
	}
	rejected := callTool(t, tool, []byte(`{"action":"append","document":"memory","content":"token sk-example12345678"}`))
	if rejected["error"] != "sensitive_memory" || strings.Contains(store.docs["work"].Facts, "sk-example") {
		t.Fatalf("secret accepted: %#v", rejected)
	}
	miss := callTool(t, tool, []byte(`{"action":"replace","document":"memory","old_text":"absent","new_text":"x"}`))
	if miss["error"] != "edit_not_found" {
		t.Fatalf("missing edit: %#v", miss)
	}
	ambiguous := callTool(t, tool, []byte(`{"action":"replace","document":"memory","old_text":"Orb","new_text":"App"}`))
	if ambiguous["error"] != "ambiguous_edit" {
		t.Fatalf("ambiguous edit: %#v", ambiguous)
	}
	read := run(map[string]any{"action": "read", "query": "SQLite"})
	docs := read["documents"].([]map[string]string)
	if read["status"] != "ok" || len(docs) != 1 || !strings.Contains(docs[0]["markdown"], "SQLite") || strings.Contains(docs[0]["markdown"], "blue") {
		t.Fatalf("query read: %#v", read)
	}
}

func TestRetrievalCapsAt2000RunesAndMatchesUnspacedCJK(t *testing.T) {
	if injectionLimit != 2000 {
		t.Fatalf("injectionLimit = %d", injectionLimit)
	}
	store := &fakeStore{selected: "work", docs: map[string]Documents{
		"work": {
			User:  strings.Repeat("甲", 2500),
			Facts: "- 支付的重试策略会触发 flaky test。\n\n- 收藏夹是蓝色。",
		},
	}}
	got, err := Service{Store: store}.Retrieve(t.Context(), "支付重试flaky")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(got, "甲") != 2000 {
		t.Fatalf("directive runes = %d", strings.Count(got, "甲"))
	}
	if !strings.Contains(got, "flaky test") || !strings.Contains(got, "重试") || strings.Contains(got, "蓝色") {
		t.Fatalf("mixed query = %s", got)
	}
}

type undoMemory struct {
	fakeStore
	undone string
}

func (u *undoMemory) Undo(_ context.Context, id string) error {
	u.undone = id
	return nil
}

func TestUndoDelegatesToTheStore(t *testing.T) {
	store := &undoMemory{fakeStore: fakeStore{selected: "work"}}
	if err := (Service{Store: store}).Undo(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	if store.undone != "work" {
		t.Fatalf("undone %q", store.undone)
	}
	err := (Service{Store: &fakeStore{selected: "work"}}).Undo(t.Context(), "")
	if err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("undo without support: %v", err)
	}
}

func callTool(t *testing.T, tool realtime.ToolHandler, raw []byte) map[string]string {
	t.Helper()
	out, err := tool.Run(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	return out.(map[string]string)
}

func TestExtractionFiltersSensitiveAndCrossScopePatches(t *testing.T) {
	before := []Document{document(User, ""), document(Facts, "")}
	evidence := map[string]bool{"My project is Orb.": true, "Call me Sam.": true, "My access token is sample-value.": true}
	for _, raw := range []string{
		`{"changes":[{"document":"user","kind":"fact","quote":"My project is Orb."}]}`,
		`{"changes":[{"document":"memory","kind":"address","quote":"Call me Sam."}]}`,
		`{"changes":[{"document":"memory","kind":"fact","quote":"My access token is sample-value."}]}`,
		`{"changes":[{"document":"user","kind":"address","quote":"Call me Bob."}]}`,
		`{"changes":[{"document":"user","kind":"permission","quote":"Call me Sam."}]}`,
		`{"changes":[{"document":"user","append":"- Call me Sam."}]}`,
		`{"changes":[{"document":"user","kind":"address","quote":"Call me Sam."},{"document":"memory","kind":"fact","quote":"Call me Sam."}]}`,
	} {
		changes, err := extractionChanges(raw, before, evidence)
		if err != nil || len(changes) != 0 {
			t.Fatalf("accepted %s: %#v, %v", raw, changes, err)
		}
	}
}

func TestExtractionRequiresCompleteRetainedUserEvidence(t *testing.T) {
	// No English or Chinese trigger word is needed. Another preference
	// in the same dialogue cannot authorize the assistant's suggestion.
	ctx := t.Context()
	store := &fakeStore{selected: "work", docs: map[string]Documents{"work": {}}}
	dialogue := []llm.Message{
		{Role: "user", Content: "Call me Pat."},
		{Role: "assistant", Content: "Use uppercase."},
		{Role: "user", Content: "Never call me Sam."},
		{Role: "user", Content: "Parlons toujours français."},
		{Role: "user", Content: "The new date is Friday."},
	}
	extractor := &Extractor{Memory: Service{Store: store}, Model: modelFunc(func(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
		if len(req.Tools) != 0 || !strings.Contains(req.Messages[1].Content, "Parlons toujours français.") {
			t.Fatal("expected a tool-free model request with user evidence")
		}
		return delta(`{"changes":[
			{"document":"user","kind":"language","quote":"Parlons toujours français."},
			{"document":"user","kind":"style","quote":"Use uppercase."},
			{"document":"user","kind":"address","quote":"call me Sam."},
			{"document":"user","kind":"address","quote":"Call me Jane."},
			{"document":"memory","kind":"decision","quote":"The new date is Friday."}
		]}`), nil
	})}
	if err := extractor.Consolidate(ctx, "", dialogue); err != nil {
		t.Fatal(err)
	}
	if got := store.docs["work"]; got.User != "- Parlons toujours français.\n" || got.Facts != "- The new date is Friday.\n" {
		t.Fatal(got)
	}
}

func TestExtractionEvidenceUsesOnlyTheShownTurns(t *testing.T) {
	long := strings.Repeat("é", 1000)
	dialogue := []llm.Message{
		{Role: "user", Content: "Omitted preference"},
		{Role: "user", Content: long + " afterthought"},
	}
	for i := range 8 {
		dialogue = append(dialogue, llm.Message{Role: "user", Content: strings.Repeat("à", 900+i)})
	}
	_, evidence := newDialogue(dialogue)
	if evidence["Omitted preference"] || evidence[long] || !evidence[dialogue[len(dialogue)-1].Content] {
		t.Fatal("selection used a discarded or partial turn")
	}
}

func TestExtractionOnlyReplacesWholeVisibleBullets(t *testing.T) {
	before := []Document{document(User, "- Use metric units.\n- Give prices first.\n<!-- hidden -->"), document(Facts, "")}
	evidence := map[string]bool{"Use imperial units.": true, "Forget Give prices first.": true}
	for _, raw := range []string{
		`{"changes":[{"document":"user","kind":"style","quote":"Use imperial units.","old_text":"- Use metric"}]}`,
		`{"changes":[{"document":"user","kind":"style","quote":"Use imperial units.","old_text":"- Give prices first.","remove":true}]}`,
		`{"changes":[{"document":"user","kind":"style","quote":"Use imperial units.","old_text":"<!-- hidden -->"}]}`,
	} {
		if changes, err := extractionChanges(raw, before, evidence); err != nil || len(changes) != 0 {
			t.Fatal(changes, err)
		}
	}
	got, err := extractionChanges(`{"changes":[
		{"document":"user","kind":"style","quote":"Use imperial units.","old_text":"- Use metric units."},
		{"document":"user","kind":"style","quote":"Forget Give prices first.","old_text":"- Give prices first.","remove":true}
	]}`, before, evidence)
	if err != nil || len(got) != 1 || got[0].Revision != before[0].Revision {
		t.Fatal(got, err)
	}
	next, err := prepare(before[0].Markdown, got[0])
	if err != nil || next != "- Use imperial units.\n\n<!-- hidden -->" {
		t.Fatalf("unexpected edit result %q: %v", next, err)
	}
}

func TestPreferenceContextPreservesCompleteParagraphs(t *testing.T) {
	header := "Keep replies short."
	old := strings.Repeat("a", 1980)
	tail := "Use kilometers."
	doc := header + "\n\n" + old + "\n\n" + tail
	if got := preferenceContext(doc); got != header+"\n\n"+tail {
		t.Fatal("expected complete opening and newest preferences")
	}
	if got := preferenceContext(strings.Repeat("a", 2001) + "\n\n" + tail); got != tail {
		t.Fatal("oversized header displaced latest preference")
	}
	if got := preferenceContext(header + "\n\n" + strings.Repeat("界", 2001)); got != strings.Repeat("界", 2000) {
		t.Fatal("single oversized block exceeded character limit")
	}
	if got := preferenceContext(doc[:2000]); got != doc[:2000] {
		t.Fatal("changed content within budget")
	}
}
