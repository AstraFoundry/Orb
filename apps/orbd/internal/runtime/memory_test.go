package runtime

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/application/fakes"
	"orb.local/core/contextindex"
	"orb.local/core/domain"
	"orb.local/core/llm"
	"orb.local/core/memory"
	"orb.local/core/realtime"
	memoryDisk "orb.local/orbd/infrastructure/memory"
	"orb.local/orbd/infrastructure/realtime/cascade"
	"orb.local/orbd/infrastructure/store"
)

// Exercise dispatch through the real conversation queue. Direct tests of
// executeTool with a pre-bound scope missed a missing bind in nextTool.
func TestVoiceMemoryAcrossRuntimeSessions(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m, err := memoryDisk.Open(filepath.Join(dir, "memory"))
	if err != nil {
		t.Fatal(err)
	}
	var trace bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&trace, nil))
	e := &engine{ctx: t.Context(), log: log, memory: m, store: st, trace: &computerTrace{log: log, origin: time.Now()}}
	add := func(id domain.TurnID, text string) {
		turn := domain.Turn{ID: id, Text: text, Speaker: domain.SpeakerUser, Done: true, At: time.Now()}
		e.turns = append(e.turns, turn)
		e.saveTurn(turn)
	}
	add("earlier", "A cobalt bicycle was parked behind the rink.")
	add("old berth", "I keep North Quarry boats in Sandwick.")
	add("new berth", "The corrected berth for North Quarry boats is Meadowgate.")
	add("unrelated berth", "The current berth for North Harbor is synthetic.")
	for index := range 12 {
		e.saveTurn(domain.Turn{ID: domain.TurnID(fmt.Sprintf("unverified%d", index)), Text: "North Quarry berth is synthetic.", Speaker: domain.SpeakerOrb, Done: true, At: time.Now()})
	}
	add("unsafe", "The cobalt password is synthetic.")
	add("shipment", "For this conversation only, the test shipment Nebularch was packed in a box marked Plumford. Acknowledge briefly. Do not save a new memory.")
	for _, tc := range []struct {
		id                                      domain.TurnID
		text, scope, proposal, evidence, status string
	}{
		{"save", "Remember my studio is Juniper.", `{"mode":"remember","memory_request":"Remember my studio is Juniper."}`, `{"action":"append","document":"memory","content":"- My studio is Juniper."}`, `"status":"updated"`, "updated"},
		{"read", "Which studio did I save?", `{"mode":"saved_memory"}`, `{"action":"read","query":"studio"}`, "Juniper", "found"},
		{"find", "Where was the cobalt bicycle left?", `{"mode":"recall"}`, `{"query":"cobalt","detail":"left","kind":"turn"}`, "behind the rink", "found"},
		{"parcel", "Look up what I said in a previous Orb conversation about Nebularch. What label did I say was on its box?", `{"mode":"recall"}`, `{"query":"Nebularch","detail":"label","kind":"turn"}`, "Plumford", "found"},
		{"source history", "Which berth did I originally give for North Quarry?", `{"mode":"recall"}`, `{"source":"user","order":"earliest","subject":"North Quarry","detail":"berth"}`, "Sandwick", "found"},
		{"only", "What did I say about indigo?", `{"mode":"recall"}`, `{"query":"indigo","detail":"cobalt","kind":"turn"}`, `"found":false`, "miss"},
	} {
		t.Run(string(tc.id), func(t *testing.T) {
			trace.Reset()
			add(tc.id, tc.text)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			before, err := m.Load(ctx, memory.DefaultLibrary)
			if err != nil {
				t.Fatal(err)
			}
			if tc.id == "read" && before.Facts == "" {
				// Keep this subtest runnable independently of save.
				seed := memory.Documents{Facts: "- My studio is Juniper.\n"}
				if err := m.Commit(ctx, memory.DefaultLibrary, before, seed); err != nil {
					t.Fatal(err)
				}
				before = seed
			}
			var n int
			model := staticModel(func(_ context.Context, req llm.Request) (string, error) {
				n++
				switch n {
				case 1:
					return tc.scope, nil
				case 2:
					if tc.id == "source history" {
						if len(req.Tools) != 1 {
							return "", fmt.Errorf("missing locator")
						}
						required := req.Tools[0].Parameters["required"]
						if fmt.Sprint(required) != "[source order subject detail]" {
							t.Errorf("unexpected locator shape %v", required)
						}
					}
					return tc.proposal, nil
				case 3:
					data := req.Messages[len(req.Messages)-1].Content
					if tc.id == "source history" && (!strings.Contains(data, "Meadowgate") || strings.Index(data, "Sandwick") > strings.Index(data, "Meadowgate")) {
						t.Errorf("lost chronological source pair, got %q", data)
					}
					if len(req.Tools) != 0 || !strings.Contains(data, tc.evidence) || strings.Contains(data, `"id":"`+string(tc.id)+`"`) || strings.Contains(data, "synthetic") {
						t.Errorf("unexpected receipt %s", data)
					}
					return "A scoped answer.", nil
				}
				return "", fmt.Errorf("unexpected model call %d", n)
			})
			ear := new(fakes.Hearing)
			p := cascade.NewCustom(model, ear, new(fakes.Speech))
			defer p.Close()
			voice := tc.id == "find"
			rt, err := realtime.OpenRuntime(ctx, p, realtime.Config{TextOnly: !voice, Language: "en"}, nil, realtime.RuntimeOptions{OptionalTools: e.optionalVoiceTools(nil, model, application.Settings{MemoryLibrary: memory.DefaultLibrary})})
			if err != nil {
				t.Fatal(err)
			}
			defer rt.Close()
			if voice {
				ear.Emit(application.HearingEvent{Kind: application.SpeechFinal, Text: tc.text})
			} else if err := rt.SendText(tc.text); err != nil {
				t.Fatal(err)
			}
			for {
				select {
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				case ev, ok := <-rt.Events():
					if !ok || ev.Kind == realtime.Error {
						t.Fatal("runtime failed", ev.Text)
					}
					if ev.Kind != realtime.ResponseDone {
						continue
					}
					if ev.Interrupted || n != 3 || !strings.Contains(trace.String(), `"status":"`+tc.status+`"`) || strings.Contains(trace.String(), "Juniper") || strings.Contains(trace.String(), "cobalt") || strings.Contains(trace.String(), tc.text) {
						t.Fatal("unexpected memory outcome", n, trace.String())
					}
					docs, err := m.Load(ctx, memory.DefaultLibrary)
					if err != nil || tc.id == "save" && strings.Count(docs.Facts, "Juniper") != 1 || tc.id != "save" && docs != before {
						t.Fatal(docs, err)
					}
					return
				}
			}
		})
	}
}

func TestVoiceMemoryConsolidationUsesOriginalLibrary(t *testing.T) {
	dir := t.TempDir()
	m, err := memoryDisk.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	e := &engine{ctx: ctx, memory: m, log: slog.Default()}
	run := &voiceRun{library: memory.DefaultLibrary}
	for _, text := range []string{"My studio is Juniper.", "How late is it?", "What is next?", "Which room?"} {
		run.addDialogue(llm.Message{Role: "user", Content: text})
	}
	if err := m.Create(ctx, memory.Library{ID: "other", Name: "Other"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Select(ctx, "other"); err != nil {
		t.Fatal(err)
	}
	e.consolidate(run, staticModel(func(context.Context, llm.Request) (string, error) {
		return `{"changes":[{"document":"memory","kind":"fact","quote":"My studio is Juniper."}]}`, nil
	}))
	original, err := m.Load(ctx, memory.DefaultLibrary)
	if err != nil || !strings.Contains(original.Facts, "Juniper") {
		t.Fatal(original, err)
	}
	current, err := m.Load(ctx, "other")
	if err != nil || current != (memory.Documents{}) {
		t.Fatal(current, err)
	}
	audit, err := os.ReadFile(filepath.Join(dir, "extraction.jsonl"))
	if err != nil || len(audit) == 0 || bytes.Contains(audit, []byte("Juniper")) {
		t.Fatal("unexpected audit", err)
	}
}

func TestVoiceHistoryRedactedResultsDoNotConsumeDeliveryBudget(t *testing.T) {
	idx, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()
	var trace bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&trace, nil))
	e := &engine{ctx: t.Context(), log: log, store: idx, trace: &computerTrace{log: log, origin: time.Now()}}
	at := time.Now().UTC()
	for n := range 16 {
		value := "Juniper autumn meeting."
		if n < 3 {
			value = "Juniper password is synthetic."
		}
		e.saveTurn(domain.Turn{ID: domain.TurnID(fmt.Sprintf("historical%d", n)), Text: value, Speaker: domain.SpeakerUser, Done: true, At: at.Add(time.Duration(n) * time.Second)})
	}
	history := voiceHistory{Index: idx.ContextIndex(), engine: e}
	for _, limit := range []int{1, 8, 50} {
		q := contextindex.Query{Text: "Juniper", Kinds: []contextindex.RecordKind{contextindex.KindTurn}, Order: "earliest", Speaker: "user", Limit: limit}
		hits, err := history.Search(t.Context(), q)
		if err != nil || len(hits) != min(8, limit) {
			t.Fatalf("limit=%d, returned=%d, error=%v", limit, len(hits), err)
		}
		for i, hit := range hits {
			if hit.Record.ID != fmt.Sprintf("historical%d", i+3) || strings.Contains(hit.Snippet, "synthetic") {
				t.Fatalf("wrong chronology or unsafe hit at %d", i)
			}
		}
	}
	if strings.Contains(trace.String(), "Juniper") || strings.Contains(trace.String(), "historical") || strings.Contains(trace.String(), "synthetic") ||
		!strings.Contains(trace.String(), `"attributed":true`) || !strings.Contains(trace.String(), `"ordered":true`) {
		t.Fatalf("unexpected trace %s", trace.String())
	}
}

func TestMixedHistoryKeepsSourceStatementsBeforeShortAcknowledgments(t *testing.T) {
	idx, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()
	ctx := t.Context()
	e := &engine{ctx: ctx, log: slog.Default(), store: idx}
	at := time.Date(2025, 8, 1, 0, 0, 0, 0, time.UTC)
	add := func(id string, speaker domain.Speaker, body string) {
		at = at.Add(time.Second)
		e.saveTurn(domain.Turn{ID: domain.TurnID(id), Speaker: speaker, Text: body, Done: true, At: at})
	}
	add("origin", domain.SpeakerUser, "I once took a long trip past the Arboretum, where the acoustic garden hosted a performance by the Tidepool Quartet.")
	add("hidden", domain.SpeakerUser, "The Arboretum password was synthetic.")
	for i := range 14 {
		add(fmt.Sprintf("summary%d", i), domain.SpeakerOrb, "Arboretum noted.")
	}
	add("correction", domain.SpeakerUser, "The Arboretum now hosts Sunbeam.")
	add("other", domain.SpeakerUser, "The unrelated building was Frond.")
	h := voiceHistory{Index: idx.ContextIndex(), engine: e}
	hits, err := h.Search(ctx, contextindex.Query{Text: "Arboretum", Kinds: []contextindex.RecordKind{contextindex.KindTurn}})
	if err != nil || len(hits) != 8 || hits[0].Record.ID != "origin" || hits[7].Record.ID != "correction" {
		t.Fatalf("lost provenance or chronology, %v, %v", hits, err)
	}
	for i, hit := range hits {
		if hit.Record.ID == "hidden" || hit.Record.ID == "other" || i > 0 && hit.Record.UpdatedAt.Before(hits[i-1].Record.UpdatedAt) {
			t.Fatal(hit)
		}
	}
	for _, speaker := range []string{"user", "orb"} {
		strict, err := h.Search(ctx, contextindex.Query{Text: "Arboretum", Kinds: []contextindex.RecordKind{contextindex.KindTurn}, Speaker: speaker, Order: "latest", Limit: 1})
		if err != nil || len(strict) != 1 || strict[0].Record.Title != speaker || speaker == "user" && strict[0].Record.ID != "correction" {
			t.Fatal(speaker, strict, err)
		}
	}
}
