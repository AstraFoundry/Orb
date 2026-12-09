package runtime

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"orb.local/core/domain"
	"orb.local/core/proactive"
	contract "orb.local/core/surface"
	proactiveDisk "orb.local/orbd/infrastructure/proactive"
	"orb.local/orbd/infrastructure/store"
	"orb.local/orbd/infrastructure/surface"
)

type journalTimeline map[domain.SessionID][]domain.Entry

func (j journalTimeline) Timeline(id domain.SessionID) []domain.Entry { return j[id] }

func TestLookoutReadsBranchJournal(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	surfaces, err := surface.NewStore(filepath.Join(dir, "surfaces"), surface.StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := surfaces.CreateDocument(surface.Target{Kind: contract.Goal, ID: "goal-upload"}, []byte(
		`<goal id="goal-upload" status="needs-you"><headline>Fix the upload race</headline></goal>`,
	)); err != nil {
		t.Fatal(err)
	}
	if err := surfaces.SetGoalSessions("goal-upload", surface.GoalSessions{SessionIDs: []domain.SessionID{"branch-1"}}); err != nil {
		t.Fatal(err)
	}
	branches := journalTimeline{"branch-1": {{Seq: 4, Kind: domain.EntryPermission, At: time.Now().UTC()}}}

	run := func(reader interface {
		Timeline(domain.SessionID) ([]domain.Entry, error)
	}) []proactive.LookoutIdea {
		var ideas []proactive.LookoutIdea
		lookout, err := proactive.NewLookout(proactive.LookoutConfig{
			Source: proactiveDisk.DaemonLookoutSource{Tasks: staticTasks(nil), TimelineReader: reader, Surfaces: surfaces},
			Emit: func(_ context.Context, idea proactive.LookoutIdea) error {
				ideas = append(ideas, idea)
				return nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := lookout.RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		return ideas
	}

	if ideas := run(st); len(ideas) != 0 {
		t.Fatalf("app timeline alone holds no branch entries, ideas = %+v", ideas)
	}
	ideas := run(lookoutTimeline{app: st, branches: branches})
	if len(ideas) != 1 || ideas[0].GoalID != "goal-upload" || len(ideas[0].Evidence) != 1 || ideas[0].Evidence[0].EntryEnd != 4 {
		t.Fatalf("ideas = %+v", ideas)
	}
}
