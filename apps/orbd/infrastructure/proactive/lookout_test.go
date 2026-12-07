package proactive

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"orb.local/core/domain"
	core "orb.local/core/proactive"
	contract "orb.local/core/surface"
	"orb.local/core/task"
	"orb.local/orbd/infrastructure/store"
	"orb.local/orbd/infrastructure/surface"
)

type lookoutTaskList []task.Task

func (tasks lookoutTaskList) List() []task.Task { return tasks }

type lookoutSchedulerSnapshot core.State

func (s lookoutSchedulerSnapshot) Snapshot() core.State { return core.State(s) }

type lookoutTimelineFunc func(domain.SessionID) ([]domain.Entry, error)

func (f lookoutTimelineFunc) Timeline(id domain.SessionID) ([]domain.Entry, error) { return f(id) }

func TestDaemonLookoutSourceUsesPersistedEvidence(t *testing.T) {
	dir := t.TempDir()
	timeline, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = timeline.Close() })
	surfaces, err := surface.NewStore(filepath.Join(dir, "surfaces"), surface.StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	createGoal := func(id domain.GoalID, status domain.GoalStatus, session domain.SessionID, triggers ...domain.TriggerID) {
		t.Helper()
		xml := fmt.Sprintf(`<goal status="%s"><headline>Release checks</headline></goal>`, status)
		if _, err := surfaces.CreateDocument(surface.Target{Kind: contract.Goal, ID: string(id)}, []byte(xml)); err != nil {
			t.Fatal(err)
		}
		if err := surfaces.SetGoalSessions(id, surface.GoalSessions{SessionIDs: []domain.SessionID{session}, TriggerIDs: triggers}); err != nil {
			t.Fatal(err)
		}
	}
	createGoal("release", domain.GoalActive, "build", "ci", "disabled")
	createGoal("review", domain.GoalWaitingExternal, "review")
	createGoal("empty", domain.GoalNeedsYou, "missing", "unverified")
	createGoal("done", domain.GoalCompleted, "done")
	createGoal("archived", domain.GoalArchived, "archived")
	createGoal("muted", domain.GoalNeedsYou, "muted", "muted-trigger")
	// Exercise a stored mute marker. The surface API does not expose Goal muting.
	mutedPath := filepath.Join(dir, "surfaces", "goals", "muted", "goal.xml")
	if err := os.WriteFile(mutedPath, []byte(`<goal status="needs-you" muted="true"><headline>Release checks</headline></goal>`), 0o600); err != nil {
		t.Fatal(err)
	}
	book := surface.NewGoalBook(surfaces, nil)
	opened, err := book.Open(t.Context(), "local", "Branch blocked", "A branch is waiting on you.", "need a decision")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := book.UpsertTask(t.Context(), "local", domain.GoalTask{
		ID: "branch-wait", GoalID: opened.ID, Title: "Decide the release", Status: domain.GoalTaskNeedsYou,
		SessionID: "branch-sess", Activity: "Which release?",
	}); err != nil {
		t.Fatal(err)
	}
	for _, session := range []domain.SessionID{"build", "review", "done", "archived", "muted", "standalone", "branch-sess"} {
		if err := timeline.Legacy().SaveSession(domain.Session{ID: session, Status: domain.SessionFailed}); err != nil {
			t.Fatal(err)
		}
		for _, seq := range []int{2, 9} {
			if err := timeline.AppendEntry(session, domain.Entry{Seq: seq, Kind: domain.EntryStatus, Text: "Checks failed"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, record := range []task.Task{
		{ID: "failed", State: task.Failed, Objective: "Run release checks", Error: "Checks failed.", Sessions: []string{"missing", "build"}},
		{ID: "blocked", State: task.Delegated, Input: &task.InputRequest{Question: "Which release?"}, Sessions: []string{"standalone"}},
		{ID: "missing", State: task.Failed, Sessions: []string{"missing"}},
		{ID: "unlinked", State: task.Failed},
		{ID: "old-completed", State: task.Failed, Sessions: []string{"done"}},
		{ID: "old-archived", State: task.Failed, Sessions: []string{"archived"}},
		{ID: "muted", State: task.Failed, Sessions: []string{"muted"}},
		{ID: "running", State: task.Running, Sessions: []string{"build"}},
	} {
		if err := timeline.SaveTask(t.Context(), record); err != nil {
			t.Fatal(err)
		}
	}
	tasks, err := timeline.LoadTasks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	trigger := func(id domain.TriggerID, enabled bool) core.Rule {
		return core.Rule{Trigger: domain.Trigger{ID: id, Name: "CI watch", Enabled: enabled, LastOutcome: "CI checks failed."}}
	}
	source := DaemonLookoutSource{
		Surfaces: surfaces, Tasks: lookoutTaskList(tasks), TimelineReader: timeline,
		ProactiveReader: lookoutSchedulerSnapshot{Rules: map[domain.TriggerID]core.Rule{
			"ci": trigger("ci", true), "disabled": trigger("disabled", false), "unverified": trigger("unverified", true),
			"muted-trigger": trigger("muted-trigger", true),
		}},
	}
	got, err := source.Inspect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]domain.EvidenceRef{
		"lookout:goal:review":               {GoalID: "review", SessionID: "review", EntryStart: 9, EntryEnd: 9},
		"lookout:goal:" + string(opened.ID): {GoalID: opened.ID, SessionID: "branch-sess", EntryStart: 9, EntryEnd: 9},
		"lookout:task:failed":               {GoalID: "release", SessionID: "build", EntryStart: 9, EntryEnd: 9},
		"lookout:task:blocked":              {SessionID: "standalone", EntryStart: 9, EntryEnd: 9},
		"lookout:trigger:ci":                {GoalID: "release", SessionID: "build", EntryStart: 9, EntryEnd: 9},
	}
	for _, observation := range got {
		ref, exists := want[observation.TopicKey]
		if !exists {
			t.Errorf("unexpected observation: %+v", observation)
			continue
		}
		delete(want, observation.TopicKey)
		if observation.GoalID != ref.GoalID || strings.TrimSpace(observation.Why) == "" || len(observation.Evidence) != 1 {
			t.Errorf("incomplete observation: %+v", observation)
			continue
		}
		evidence := observation.Evidence[0]
		if evidence.GoalID != ref.GoalID || evidence.SessionID != ref.SessionID || evidence.EntryStart != ref.EntryStart || evidence.EntryEnd != ref.EntryEnd {
			t.Errorf("evidence for %s = %+v, want %+v", observation.TopicKey, evidence, ref)
		}
	}
	if len(want) != 0 {
		t.Errorf("missing observations: %v", want)
	}
}

func TestDaemonLookoutSourceWrapsTimelineErrors(t *testing.T) {
	unavailable := errors.New("timeline unavailable")
	source := DaemonLookoutSource{
		Tasks: lookoutTaskList{{ID: "failed", State: task.Failed, Sessions: []string{"build"}}},
		TimelineReader: lookoutTimelineFunc(func(domain.SessionID) ([]domain.Entry, error) {
			return nil, unavailable
		}),
	}
	if got, err := source.Inspect(t.Context()); len(got) != 0 || !errors.Is(err, unavailable) {
		t.Fatalf("Inspect returned %+v, %v", got, err)
	}
}
