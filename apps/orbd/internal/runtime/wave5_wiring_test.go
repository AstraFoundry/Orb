package runtime

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orb.local/core/domain"
	"orb.local/core/llm"
	"orb.local/core/memory"
	"orb.local/core/proactive"
	contract "orb.local/core/surface"
	"orb.local/core/task"
	memoryDisk "orb.local/orbd/infrastructure/memory"
	proactiveDisk "orb.local/orbd/infrastructure/proactive"
	"orb.local/orbd/infrastructure/store"
	"orb.local/orbd/infrastructure/surface"
)

func TestWave5LookoutToPostAndToollessConsolidateUndo(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	now := time.Now().UTC()
	if err := st.Legacy().SaveSession(domain.Session{
		ID:        "sess-patrol",
		AgentID:   "codex",
		Status:    domain.SessionFailed,
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendEntry("sess-patrol", domain.Entry{
		Seq:  1,
		Kind: domain.EntryAgent,
		Text: "Retry worker panicked on nil lease.",
		At:   now,
	}); err != nil {
		t.Fatal(err)
	}

	var surfaceStore *surface.Store
	surfaceStore, err = surface.NewStore(filepath.Join(dir, "surfaces"), surface.StoreOptions{
		EvidenceExists: evidenceChecker(ctx, st, st, nil, nil, &surfaceStore),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := surfaceStore.CreateDocument(surface.Target{Kind: contract.Goal, ID: "goal-retry"}, []byte(
		`<goal id="goal-retry" status="needs-you" status-detail="Lease nil panic needs decision"><headline>Stabilize retry lease</headline></goal>`,
	)); err != nil {
		t.Fatal(err)
	}
	if err := surfaceStore.SetGoalSessions("goal-retry", surface.GoalSessions{
		SessionIDs: []domain.SessionID{"sess-patrol"},
	}); err != nil {
		t.Fatal(err)
	}

	composer := &surface.PostComposer{
		Store: surfaceStore,
		OnIndexed: func(idxCtx context.Context, detail surface.Detail) error {
			return indexSurfaceDetail(idxCtx, st.ContextIndex(), detail)
		},
	}
	lookout, err := proactive.NewLookout(proactive.LookoutConfig{
		Source: proactiveDisk.DaemonLookoutSource{
			Tasks:          staticTasks(nil),
			TimelineReader: st,
			Surfaces:       surfaceStore,
		},
		Emit: func(emitCtx context.Context, idea proactive.LookoutIdea) error {
			_, err := composer.Compose(emitCtx, surface.ComposeEvent{
				ID:           idea.ID,
				TopicKey:     idea.TopicKey,
				GoalID:       idea.GoalID,
				Kind:         idea.Kind,
				Rank:         idea.Rank,
				Headline:     idea.Title,
				Text:         idea.Summary,
				Why:          idea.Why,
				Role:         domain.CommentWatcher,
				EvidenceRefs: idea.Evidence,
			})
			return err
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := lookout.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	posts, err := surfaceStore.List(contract.Post)
	if err != nil || len(posts) != 1 || posts[0].PostKind != domain.PostIdea || posts[0].GoalID != "goal-retry" {
		t.Fatalf("lookout posts = %+v, %v", posts, err)
	}
	detail, err := surfaceStore.Detail(posts[0].Target)
	if err != nil || len(detail.Document.EvidenceRefs()) == 0 {
		t.Fatalf("lookout detail missing evidence: %+v, %v", detail, err)
	}

	// Verify tool-less Consolidator + Undo on real Markdown store.
	memStore, err := memoryDisk.Open(filepath.Join(dir, "memory"))
	if err != nil {
		t.Fatal(err)
	}
	initial := memory.Documents{
		User:  "# User\n\n- Call me Steven.\n",
		Facts: "# Memory\n\n- Orb uses Go.\n- Orb uses Go with stdlib core.\n",
	}
	if err := memStore.Commit(ctx, memory.DefaultLibrary, memory.Documents{}, initial); err != nil {
		t.Fatal(err)
	}
	consolidator := &memory.Consolidator{
		Memory: memory.Service{Store: memStore},
		Model: staticModel(func(_ context.Context, req llm.Request) (string, error) {
			if len(req.Tools) != 0 {
				t.Fatalf("expected tool-less consolidation, got %d tools", len(req.Tools))
			}
			return `{"changes":[{"document":"user","append":"- Should be ignored"},{"document":"memory","edits":[{"old_text":"- Orb uses Go.\n- Orb uses Go with stdlib core.","new_text":"- Orb uses Go with stdlib core."}],"append":""}]}`, nil
		}),
	}
	if err := consolidator.Consolidate(ctx, memory.DefaultLibrary); err != nil {
		t.Fatal(err)
	}
	after, err := memStore.Load(ctx, memory.DefaultLibrary)
	if err != nil {
		t.Fatal(err)
	}
	if after.User != initial.User {
		t.Fatalf("USER.md mutated: %q", after.User)
	}
	if strings.Contains(after.Facts, "- Orb uses Go.\n") {
		t.Fatalf("MEMORY.md was not compacted: %q", after.Facts)
	}
	if err := consolidator.Undo(ctx, memory.DefaultLibrary); err != nil {
		t.Fatal(err)
	}
	restored, err := memStore.Load(ctx, memory.DefaultLibrary)
	if err != nil || restored != initial {
		t.Fatalf("Undo did not restore exact initial documents: %+v, %v", restored, err)
	}
}

type staticTasks []task.Task

func (t staticTasks) List() []task.Task { return t }

type staticModel func(context.Context, llm.Request) (string, error)

func (m staticModel) Stream(ctx context.Context, req llm.Request) (<-chan llm.Delta, error) {
	text, err := m(ctx, req)
	if err != nil {
		return nil, err
	}
	ch := make(chan llm.Delta, 1)
	ch <- llm.Delta{Text: text, Done: true}
	close(ch)
	return ch, nil
}
