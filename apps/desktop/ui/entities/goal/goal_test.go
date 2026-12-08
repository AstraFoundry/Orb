package goal

import (
	"testing"

	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
)

func TestLineSaysWhyAQueuedBranchWaits(t *testing.T) {
	g := runtime.GoalSummary{Tasks: []domain.GoalTask{
		{ID: "a", Title: "Research", Status: domain.GoalTaskRunning, Activity: "Reading"},
		{ID: "b", Title: "Spike", Status: domain.GoalTaskFailed, Outcome: "Timed out"},
		{ID: "c", Title: "Implement", Status: domain.GoalTaskQueued, DependsOn: []domain.GoalTaskID{"a"}},
		{ID: "d", Title: "Ship", Status: domain.GoalTaskQueued, DependsOn: []domain.GoalTaskID{"a", "b"}},
		{ID: "e", Title: "Verify", Status: domain.GoalTaskDone, Outcome: "All green", Attempt: 2},
	}}
	en := copy.For("en")
	zh := copy.For("zh-Hans")
	rows := map[domain.GoalTaskID]runtime.TaskRow{}
	for _, row := range g.TaskRows() {
		rows[row.Task.ID] = row
	}
	cases := []struct {
		id   domain.GoalTaskID
		cat  copy.Catalog
		want string
	}{
		{"a", en, "Reading"},
		{"b", en, "Timed out"},
		{"c", en, "Starts after “Research”"},
		{"c", zh, "等「Research」完成后开始"},
		{"d", en, "Held: “Spike” did not finish"},
		{"e", en, "All green"},
	}
	for _, tc := range cases {
		if got := Line(tc.cat, rows[tc.id]); got != tc.want {
			t.Errorf("%s: line %q, want %q", tc.id, got, tc.want)
		}
	}
	if got := Attempt(en, rows["e"].Task); got != "Try 2" {
		t.Errorf("attempt %q", got)
	}
	if got := Attempt(zh, rows["a"].Task); got != "" {
		t.Errorf("first try named %q", got)
	}
}
