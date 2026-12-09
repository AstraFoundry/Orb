package goal

import (
	"testing"
	"time"

	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
)

func TestPaceCountsBranchesAndEstimatesFromFinishedSiblings(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	ago := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	g := runtime.GoalSummary{Tasks: []domain.GoalTask{
		{ID: "a", Status: domain.GoalTaskDone, CreatedAt: ago(40), UpdatedAt: ago(28)},
		{ID: "b", Status: domain.GoalTaskDone, CreatedAt: ago(40), UpdatedAt: ago(30)},
		{ID: "c", Status: domain.GoalTaskDone, CreatedAt: ago(40), UpdatedAt: ago(26)},
		{ID: "d", Status: domain.GoalTaskRunning, CreatedAt: ago(5), UpdatedAt: ago(1)},
		{ID: "e", Status: domain.GoalTaskQueued, DependsOn: []domain.GoalTaskID{"d"}, CreatedAt: ago(5), UpdatedAt: ago(5)},
		{ID: "f", Status: domain.GoalTaskCancelled, CreatedAt: ago(50), UpdatedAt: ago(45)},
	}}
	p := PaceOf(g, now)
	if p.Done != 3 || p.Running != 1 || p.Waiting != 1 || p.Failed != 0 || p.Total() != 5 {
		t.Fatalf("counts %+v", p)
	}
	en, zh := copy.For("en"), copy.For("zh-Hans")
	// The finished branches took 10, 12 and 14 minutes; d has run 5.
	if got := LeftText(en, p.Branches["d"]); got != "≈7m left" {
		t.Errorf("branch %q", got)
	}
	if got := LeftHint(en, p.Branches["d"]); got != en.Text(copy.GoalLeftSiblings) {
		t.Errorf("branch hint %q", got)
	}
	// 40 minutes in, 3.5 of 5 branches: 40 × 1.5 ÷ 3.5 ≈ 17, shown to five.
	if got := LeftText(en, p.Left); got != "≈15m left" {
		t.Errorf("goal %q", got)
	}
	if got := LeftText(zh, p.Left); got != "预计还需 15 分钟" {
		t.Errorf("goal zh %q", got)
	}
	if got := LeftHint(en, p.Left); got != en.Text(copy.GoalLeftPace) {
		t.Errorf("goal hint %q", got)
	}
}

func TestPaceIsRoughBeforeABranchFinishes(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	ago := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	g := runtime.GoalSummary{Tasks: []domain.GoalTask{
		{ID: "x", Status: domain.GoalTaskRunning, CreatedAt: ago(20), UpdatedAt: ago(1)},
		{ID: "y", Status: domain.GoalTaskQueued, DependsOn: []domain.GoalTaskID{"x"}, CreatedAt: ago(20), UpdatedAt: ago(20)},
	}}
	en, zh := copy.For("en"), copy.For("zh-Hans")
	p := PaceOf(g, now)
	if !p.Left.Rough || LeftText(en, p.Left) != "Roughly 1h left" || LeftText(zh, p.Left) != "粗估还需 1 小时" {
		t.Errorf("goal %+v %q", p.Left, LeftText(en, p.Left))
	}
	if got := LeftText(en, p.Branches["x"]); got != "Roughly 15m left" {
		t.Errorf("branch %q", got)
	}
	if got := LeftHint(en, p.Left); got != en.Text(copy.GoalLeftHalfway) {
		t.Errorf("hint %q", got)
	}

	// Nothing to go on yet: a branch dispatched seconds ago.
	fresh := runtime.GoalSummary{Tasks: []domain.GoalTask{{ID: "z", Status: domain.GoalTaskRunning, CreatedAt: now.Add(-20 * time.Second)}}}
	if p := PaceOf(fresh, now); LeftText(en, p.Left) != "" || len(p.Branches) != 0 || p.Running != 1 {
		t.Errorf("fresh %+v", p)
	}
}

func TestPaceShowsNoEstimateWhileNothingRuns(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	g := runtime.GoalSummary{Tasks: []domain.GoalTask{
		{ID: "a", Status: domain.GoalTaskDone, CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-50 * time.Minute)},
		{ID: "b", Status: domain.GoalTaskNeedsYou, CreatedAt: now.Add(-50 * time.Minute)},
		{ID: "c", Status: domain.GoalTaskFailed, CreatedAt: now.Add(-50 * time.Minute)},
		{ID: "d", Status: domain.GoalTaskWaitingExternal, CreatedAt: now.Add(-50 * time.Minute)},
	}}
	p := PaceOf(g, now)
	if p.Done != 1 || p.Waiting != 2 || p.Failed != 1 || p.Left.Left != 0 || p.Branches != nil {
		t.Errorf("pace %+v", p)
	}
}

func TestGoalWaitsForItsSlowestRunningBranch(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	ago := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	// The first branch took a minute; the one after it has run two.
	g := runtime.GoalSummary{Tasks: []domain.GoalTask{
		{ID: "tokens", Status: domain.GoalTaskDone, CreatedAt: ago(3), UpdatedAt: ago(2)},
		{ID: "switch", Status: domain.GoalTaskRunning, DependsOn: []domain.GoalTaskID{"tokens"}, CreatedAt: ago(2), UpdatedAt: ago(0)},
		{ID: "shots", Status: domain.GoalTaskQueued, DependsOn: []domain.GoalTaskID{"switch"}, CreatedAt: ago(2), UpdatedAt: ago(2)},
	}}
	en := copy.For("en")
	p := PaceOf(g, now)
	branch := LeftText(en, p.Branches["switch"])
	if branch != "Roughly 5m left" || LeftText(en, p.Left) != branch {
		t.Errorf("branch %q, goal %q", branch, LeftText(en, p.Left))
	}
}

func TestLeftTextRoundsLongEstimates(t *testing.T) {
	en, zh := copy.For("en"), copy.For("zh-Hans")
	cases := []struct {
		e    Estimate
		cat  copy.Catalog
		want string
	}{
		{Estimate{Left: 20 * time.Second}, en, "≈1m left"},
		{Estimate{Left: 95 * time.Minute}, en, "≈1h 30m left"},
		{Estimate{Left: 95 * time.Minute}, zh, "预计还需 1 小时 30 分钟"},
		{Estimate{Left: 100 * time.Minute, Rough: true}, en, "Roughly 2h left"},
		{Estimate{}, en, ""},
	}
	for _, tc := range cases {
		if got := LeftText(tc.cat, tc.e); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.e.Left, got, tc.want)
		}
	}
}
