package goals

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/runtime"
)

func goalStore(lang application.Language, id domain.GoalID, title string, tasks []domain.GoalTask, updatedAt time.Time) *runtime.Store {
	target := runtime.GoalTarget(id)
	sum := runtime.SurfaceSummary{
		SurfaceTarget: target,
		Headline:      title,
		Status:        domain.GoalActive,
		UpdatedAt:     updatedAt,
	}
	return &runtime.Store{
		State: application.State{
			Settings: application.Settings{Language: lang},
			Agents: []domain.Agent{
				{ID: "cursor", Name: "Cursor", Availability: domain.AgentReady, Enabled: true},
				{ID: "codex", Name: "Codex", Availability: domain.AgentReady, Enabled: true},
			},
		},
		Surface: runtime.SurfaceSnapshot{
			Goals: []runtime.SurfaceSummary{sum},
			Details: map[runtime.SurfaceTarget]runtime.SurfaceDetail{
				target: {
					SurfaceSummary: sum,
					Tasks:          &runtime.GoalTasksState{Tasks: tasks},
				},
			},
		},
	}
}

func TestToolsGoalContextCarriesAgentAndPace(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

	t.Run("rough estimate in Chinese matches card copy", func(t *testing.T) {
		tasks := []domain.GoalTask{
			{
				ID:        "t-cursor",
				GoalID:    "g-rough",
				Title:     "实现页面摘要修复",
				Status:    domain.GoalTaskRunning,
				Activity:  "正在修改 feed/tools.go",
				AgentID:   "cursor",
				CreatedAt: now.Add(-3 * time.Minute),
				UpdatedAt: now.Add(-10 * time.Second),
			},
			{
				ID:        "t-queued",
				GoalID:    "g-rough",
				Title:     "补充回归测试",
				Status:    domain.GoalTaskQueued,
				DependsOn: []domain.GoalTaskID{"t-cursor"},
				CreatedAt: now.Add(-3 * time.Minute),
				UpdatedAt: now.Add(-3 * time.Minute),
			},
		}
		store := goalStore(application.SimplifiedChinese, "g-rough", "修复倒计时不可见", tasks, now)
		st := &State{Selected: runtime.GoalTarget("g-rough")}
		decl := toolsAt(store, st, Props{Section: Goals}, now)

		ctx := decl.Context.(map[string]any)
		goals := ctx["goals"].([]map[string]any)
		if len(goals) != 1 || goals[0]["left"] != "粗估还需 10 分钟" {
			t.Fatalf("goals summary = %+v", goals)
		}

		open := ctx["open"].(map[string]any)
		if open["left"] != "粗估还需 10 分钟" {
			t.Fatalf("open goal left = %v, want 粗估还需 10 分钟", open["left"])
		}
		branches := open["branches"].([]map[string]any)
		if len(branches) != 2 {
			t.Fatalf("branches = %+v", branches)
		}
		if branches[0]["agent"] != "Cursor" || branches[0]["left"] != "粗估还需 5 分钟" {
			t.Fatalf("running branch = %+v, want agent=Cursor left=粗估还需 5 分钟", branches[0])
		}
		if _, ok := branches[1]["agent"]; ok {
			t.Errorf("unassigned branch should omit agent: %+v", branches[1])
		}
		if _, ok := branches[1]["left"]; ok {
			t.Errorf("queued branch should omit left: %+v", branches[1])
		}
	})

	t.Run("sibling estimate in English and unknown agent fallback", func(t *testing.T) {
		tasks := []domain.GoalTask{
			{
				ID:        "t-done",
				GoalID:    "g-sib",
				Title:     "Audit endpoints",
				Status:    domain.GoalTaskDone,
				Outcome:   "Checked all handlers.",
				AgentID:   "codex",
				CreatedAt: now.Add(-25 * time.Minute),
				UpdatedAt: now.Add(-5 * time.Minute), // 20m duration
			},
			{
				ID:        "t-run",
				GoalID:    "g-sib",
				Title:     "Patch auth middleware",
				Status:    domain.GoalTaskRunning,
				AgentID:   "cursor",
				CreatedAt: now.Add(-5 * time.Minute), // 5m elapsed -> 15m left from 20m sibling
				UpdatedAt: now.Add(-1 * time.Minute),
			},
			{
				ID:        "t-custom",
				GoalID:    "g-sib",
				Title:     "Verify migration",
				Status:    domain.GoalTaskFailed,
				AgentID:   "custom-cli",
				CreatedAt: now.Add(-4 * time.Minute),
				UpdatedAt: now.Add(-2 * time.Minute),
			},
		}
		store := goalStore(application.English, "g-sib", "Harden auth", tasks, now)
		decl := toolsAt(store, &State{Selected: runtime.GoalTarget("g-sib")}, Props{Section: Goals}, now)

		open := decl.Context.(map[string]any)["open"].(map[string]any)
		branches := open["branches"].([]map[string]any)
		if branches[0]["agent"] != "Codex" {
			t.Errorf("done branch agent = %v, want Codex", branches[0]["agent"])
		}
		if _, ok := branches[0]["left"]; ok {
			t.Errorf("done branch should omit left: %+v", branches[0])
		}
		if branches[1]["agent"] != "Cursor" || branches[1]["left"] != "≈15m left" {
			t.Fatalf("running branch = %+v, want agent=Cursor left=≈15m left", branches[1])
		}
		if branches[2]["agent"] != "custom-cli" {
			t.Errorf("unknown agent should fall back to id, got %v", branches[2]["agent"])
		}
		if _, ok := branches[2]["left"]; ok {
			t.Errorf("failed branch should omit left: %+v", branches[2])
		}
	})

	t.Run("omits left when data is insufficient or nothing is running", func(t *testing.T) {
		// Running for only 20s (< 1m) with no finished siblings -> PaceOf returns empty Estimate.
		tasks := []domain.GoalTask{
			{
				ID:        "t-fresh",
				GoalID:    "g-fresh",
				Title:     "Boot sandbox",
				Status:    domain.GoalTaskRunning,
				AgentID:   "cursor",
				CreatedAt: now.Add(-20 * time.Second),
				UpdatedAt: now.Add(-5 * time.Second),
			},
			{
				ID:        "t-zero",
				GoalID:    "g-fresh",
				Title:     "Unstamped branch",
				Status:    domain.GoalTaskRunning,
				UpdatedAt: now,
			},
		}
		store := goalStore(application.SimplifiedChinese, "g-fresh", "刚启动的目标", tasks, now)
		decl := toolsAt(store, &State{Selected: runtime.GoalTarget("g-fresh")}, Props{Section: Goals}, now)

		raw, err := json.Marshal(decl.Context)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), `"left"`) {
			t.Fatalf("context must omit left when PaceOf has no estimate: %s", raw)
		}
		for _, noisy := range []string{"未知", "0 分钟", "0m"} {
			if strings.Contains(string(raw), noisy) {
				t.Fatalf("context contains noisy placeholder %q: %s", noisy, raw)
			}
		}

		// Settled goal (only done/failed tasks) also omits left everywhere.
		settledTasks := []domain.GoalTask{
			{
				ID:        "t-1",
				GoalID:    "g-done",
				Title:     "Ship fix",
				Status:    domain.GoalTaskDone,
				AgentID:   "cursor",
				CreatedAt: now.Add(-10 * time.Minute),
				UpdatedAt: now.Add(-2 * time.Minute),
			},
		}
		settledStore := goalStore(application.SimplifiedChinese, "g-done", "已完成目标", settledTasks, now)
		settledDecl := toolsAt(settledStore, &State{Selected: runtime.GoalTarget("g-done")}, Props{Section: Goals}, now)
		settledRaw, err := json.Marshal(settledDecl.Context)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(settledRaw), `"left"`) {
			t.Fatalf("settled goal context must omit left: %s", settledRaw)
		}
	})
}

func TestToolsGoalMatchesShellPace(t *testing.T) {
	store := previewStore(t)
	now := time.Now()
	cat := store.Copy()

	for _, id := range []domain.GoalID{"g-dark-mode", "g-upload-race"} {
		g, ok := store.Goal(id)
		if !ok {
			t.Fatalf("missing preview goal %s", id)
		}
		shell := shellGoal(cat, g, nil, now)
		decl := toolsAt(store, &State{Selected: runtime.GoalTarget(id)}, Props{Section: Goals}, now)
		open := decl.Context.(map[string]any)["open"].(map[string]any)

		gotGoalLeft, _ := open["left"].(string)
		wantGoalLeft := ""
		if shell.Pace != nil {
			wantGoalLeft = shell.Pace.Left
		}
		if gotGoalLeft != wantGoalLeft {
			t.Errorf("goal %s open.left = %q, shell = %q", id, gotGoalLeft, wantGoalLeft)
		}

		branches := open["branches"].([]map[string]any)
		if len(branches) != len(shell.Tasks) {
			t.Fatalf("goal %s branches = %d, shell tasks = %d", id, len(branches), len(shell.Tasks))
		}
		for i, task := range shell.Tasks {
			gotLeft, hasLeft := branches[i]["left"].(string)
			if gotLeft != task.Left || hasLeft != (task.Left != "") {
				t.Errorf("goal %s branch %s left = (%q, %v), shell = %q", id, task.ID, gotLeft, hasLeft, task.Left)
			}
		}
	}
}
