package memory

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"orb.local/core/llm"
)

func TestConsolidateIsToolLessAndLeavesUserUntouched(t *testing.T) {
	ctx := t.Context()
	const (
		userMD  = "# User\n\n- Call me Sam.\n"
		factsMD = "# Memory\n\n- Orb uses Go.\n- Orb uses Go.\n- Favorite color is blue.\n"
		nextMD  = "# Memory\n\n- Orb uses Go.\n- Favorite color is blue.\n"
	)
	store := &fakeStore{selected: "work", docs: map[string]Documents{"work": {User: userMD, Facts: factsMD}}}
	raw := `{"changes":[{"document":"user","edits":[{"old_text":"- Call me Sam.","new_text":"- Call me Alex."}],"append":"- Always shout."},{"document":"memory","edits":[{"old_text":"- Orb uses Go.\n- Orb uses Go.\n","new_text":"- Orb uses Go.\n"}],"append":""}]}`
	var saw []llm.Request
	consolidator := &Consolidator{
		Memory:   Service{Store: store},
		Cooldown: time.Hour,
		Now:      func() time.Time { return time.Unix(1_700_000_000, 0) },
		Model: modelFunc(func(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
			saw = append(saw, req)
			return delta(raw), nil
		}),
	}
	if err := consolidator.Consolidate(ctx, "work"); err != nil {
		t.Fatal(err)
	}
	if len(saw) != 1 || len(saw[0].Tools) != 0 || saw[0].Tools != nil {
		t.Fatalf("tools = %#v", saw)
	}
	joined := saw[0].Messages[0].Content + "\n" + saw[0].Messages[1].Content
	for _, want := range []string{`{"changes":[]}`, `"document":"memory"`, "Call me Sam", "Orb uses Go"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("prompt missing %q", want)
		}
	}
	if store.docs["work"].User != userMD {
		t.Fatalf("USER.md changed: %q", store.docs["work"].User)
	}
	if store.docs["work"].Facts != nextMD {
		t.Fatalf("MEMORY.md = %q", store.docs["work"].Facts)
	}
}

func TestConsolidateDedupesAuditsAndHonorsCooldown(t *testing.T) {
	ctx := t.Context()
	const (
		userMD  = "# User\n\n- Call me Sam.\n"
		factsMD = "# Memory\n\n- Orb uses Go.\n- Orb uses Go.\n- Favorite color is blue.\n"
		nextMD  = "# Memory\n\n- Orb uses Go.\n- Favorite color is blue.\n"
	)
	store := &fakeStore{selected: "personal", docs: map[string]Documents{
		"work": {User: userMD, Facts: factsMD},
	}}
	now := time.Unix(1_700_000_000, 0)
	calls := 0
	var audits []ConsolidationAudit
	consolidator := &Consolidator{
		Memory:   Service{Store: store},
		Cooldown: time.Hour,
		Now:      func() time.Time { return now },
		Audit: func(_ context.Context, entry ConsolidationAudit) error {
			audits = append(audits, entry)
			return nil
		},
		Model: modelFunc(func(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
			calls++
			if len(req.Tools) != 0 {
				t.Fatalf("tools = %#v", req.Tools)
			}
			if calls == 1 {
				return delta(`{"changes":[{"document":"memory","edits":[{"old_text":"- Orb uses Go.\n- Orb uses Go.\n","new_text":"- Orb uses Go.\n"}],"append":"- password hunter2"}]}`), nil
			}
			return delta(`{"changes":[]}`), nil
		}),
	}
	if err := consolidator.Consolidate(ctx, "work"); err != nil {
		t.Fatal(err)
	}
	if err := consolidator.Consolidate(ctx, "work"); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("calls during cooldown = %d", calls)
	}
	now = now.Add(time.Hour)
	if err := consolidator.Consolidate(ctx, "work"); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("calls after cooldown = %d", calls)
	}
	got := store.docs["work"]
	if got.User != userMD || got.Facts != nextMD || strings.Contains(got.Facts, "password") {
		t.Fatalf("documents = %#v", got)
	}
	if len(audits) != 2 || audits[0].Status != "applied" || audits[0].Library != "work" ||
		audits[0].BeforeBytes != len(factsMD) || audits[0].AfterBytes != len(nextMD) || audits[1].Status != "empty" {
		t.Fatalf("audits = %#v", audits)
	}
	payload, err := json.Marshal(audits)
	if err != nil {
		t.Fatal(err)
	}
	for _, leaked := range []string{"Call me Sam", "Orb uses Go", "password", "hunter2", "old_text"} {
		if strings.Contains(string(payload), leaked) {
			t.Fatalf("audit leaked %q: %s", leaked, payload)
		}
	}
}

func TestConsolidateSkipsEmptySensitiveIdleAndToolCalls(t *testing.T) {
	ctx := t.Context()
	const userMD = "# User\n\n- Call me Sam.\n"
	store := &fakeStore{selected: "work", docs: map[string]Documents{
		"work": {User: userMD, Facts: "<!-- note -->\n\n- api key sk-example12345678\n"},
	}}
	calls := 0
	var audits []ConsolidationAudit
	consolidator := &Consolidator{
		Memory: Service{Store: store},
		Now:    func() time.Time { return time.Unix(10, 0) },
		Audit: func(_ context.Context, entry ConsolidationAudit) error {
			audits = append(audits, entry)
			return nil
		},
		Model: modelFunc(func(context.Context, llm.Request) (<-chan llm.Delta, error) {
			calls++
			return delta(`{"changes":[]}`), nil
		}),
	}
	if err := consolidator.Consolidate(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if calls != 0 || len(audits) != 1 || audits[0].Status != "empty" || audits[0].Library != "work" {
		t.Fatalf("empty run calls=%d audits=%#v", calls, audits)
	}
	if strings.Contains(string(mustJSON(t, audits)), "sk-example") {
		t.Fatal("empty audit leaked a secret")
	}

	store.docs["work"] = Documents{User: userMD, Facts: "- Orb uses Go.\n"}
	consolidator.ShouldRun = func() bool { return false }
	if err := consolidator.Consolidate(ctx, "work"); err != nil || calls != 0 {
		t.Fatalf("idle guard calls=%d err=%v", calls, err)
	}
	consolidator.Model = nil
	consolidator.ShouldRun = nil
	if err := consolidator.Consolidate(ctx, "work"); err != nil {
		t.Fatal(err)
	}

	consolidator = &Consolidator{
		Memory:   Service{Store: store},
		Cooldown: time.Millisecond,
		Now:      func() time.Time { return time.Unix(20, 0) },
		Audit: func(_ context.Context, entry ConsolidationAudit) error {
			audits = append(audits, entry)
			return nil
		},
		Model: modelFunc(func(context.Context, llm.Request) (<-chan llm.Delta, error) {
			calls++
			out := make(chan llm.Delta, 1)
			out <- llm.Delta{ToolCalls: []llm.ToolCall{{Name: "shell", Arguments: "{}"}}, Done: true}
			close(out)
			return out, nil
		}),
	}
	err := consolidator.Consolidate(ctx, "work")
	if err == nil || store.docs["work"].User != userMD || store.docs["work"].Facts != "- Orb uses Go.\n" {
		t.Fatalf("tool call applied: %v %#v", err, store.docs["work"])
	}
	if audits[len(audits)-1].Status != "failed" {
		t.Fatalf("tool-call audit = %#v", audits[len(audits)-1])
	}

	now := time.Unix(30, 0)
	consolidator = &Consolidator{
		Memory:   Service{Store: store},
		Cooldown: time.Millisecond,
		Now:      func() time.Time { return now },
		Audit: func(_ context.Context, entry ConsolidationAudit) error {
			audits = append(audits, entry)
			return nil
		},
		Model: modelFunc(func(context.Context, llm.Request) (<-chan llm.Delta, error) {
			store.docs["work"] = Documents{User: userMD, Facts: "- replaced behind the model.\n"}
			return delta(`{"changes":[{"document":"memory","edits":[{"old_text":"- Orb uses Go.","new_text":"- Orb uses SQLite."}]}]}`), nil
		}),
	}
	err = consolidator.Consolidate(ctx, "work")
	if !errors.Is(err, ErrStale) || store.docs["work"].Facts != "- replaced behind the model.\n" || store.docs["work"].User != userMD {
		t.Fatalf("stale consolidation: %v %#v", err, store.docs["work"])
	}
	if audits[len(audits)-1].Status != "failed" {
		t.Fatalf("stale audit = %#v", audits[len(audits)-1])
	}
}

func TestConsolidateUndoAuditsAndRejectsStoresWithoutUndo(t *testing.T) {
	ctx := t.Context()
	const factsMD = "# Memory\n\n- Orb uses Go.\n"
	err := (&Consolidator{Memory: Service{Store: &fakeStore{selected: "work"}}}).Undo(ctx, "")
	if err == nil || !errors.Is(err, errUndoUnavailable) || errors.Unwrap(err) == nil {
		t.Fatalf("undo without support: %v", err)
	}
	store := &undoMemory{fakeStore: fakeStore{selected: "work", docs: map[string]Documents{
		"work": {User: "# User\n\n- Call me Sam.\n", Facts: factsMD},
	}}}
	var audits []ConsolidationAudit
	consolidator := &Consolidator{
		Memory: Service{Store: store},
		Now:    func() time.Time { return time.Unix(40, 0) },
		Audit: func(_ context.Context, entry ConsolidationAudit) error {
			audits = append(audits, entry)
			return nil
		},
	}
	if err := consolidator.Undo(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if store.undone != "work" || len(audits) != 1 || audits[0].Status != "undone" || audits[0].Library != "work" ||
		audits[0].BeforeBytes != len(factsMD) || audits[0].AfterBytes != len(factsMD) {
		t.Fatalf("undo store=%q audits=%#v", store.undone, audits)
	}
	if strings.Contains(string(mustJSON(t, audits)), "Call me Sam") {
		t.Fatal("undo audit leaked USER.md")
	}
}

func TestConsolidatorRunStopsWhenContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	hit := make(chan struct{}, 1)
	consolidator := &Consolidator{
		Interval: 5 * time.Millisecond,
		Cooldown: time.Hour,
		Memory:   Service{Store: &fakeStore{selected: "work", docs: map[string]Documents{"work": {Facts: "- Orb uses Go.\n"}}}},
		Model: modelFunc(func(context.Context, llm.Request) (<-chan llm.Delta, error) {
			select {
			case hit <- struct{}{}:
			default:
			}
			return delta(`{"changes":[]}`), nil
		}),
	}
	done := make(chan struct{})
	go func() {
		consolidator.Run(ctx)
		close(done)
	}()
	select {
	case <-hit:
	case <-time.After(time.Second):
		t.Fatal("ticker did not consolidate")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("run did not stop")
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	payload, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return payload
}
