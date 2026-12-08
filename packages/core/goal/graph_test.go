package goal

import (
	"errors"
	"strings"
	"testing"

	"orb.local/core/domain"
)

// Ported from DeepSeek Harness Team's task-graph tests (team.spec.ts,
// "rejects ... every invalid dependency relation", MIT, da0d984): missing,
// self, repeated, a 2-node cycle, and a transitive cycle.
func TestValidateGraphRejectsInvalidDependencyRelations(t *testing.T) {
	a := domain.GoalTask{ID: "a", Title: "A"}
	b := domain.GoalTask{ID: "b", Title: "B", DependsOn: []domain.GoalTaskID{"a"}}

	missing := domain.GoalTask{ID: "c", Title: "C", DependsOn: []domain.GoalTaskID{"missing"}}
	if err := ValidateGraph([]domain.GoalTask{a}, missing); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("missing dependency: %v", err)
	}

	self := domain.GoalTask{ID: "a", Title: "A", DependsOn: []domain.GoalTaskID{"a"}}
	if err := ValidateGraph([]domain.GoalTask{a}, self); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "itself") {
		t.Fatalf("self dependency: %v", err)
	}

	repeated := domain.GoalTask{ID: "b", Title: "B", DependsOn: []domain.GoalTaskID{"a", "a"}}
	if err := ValidateGraph([]domain.GoalTask{a, b}, repeated); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "repeats") {
		t.Fatalf("repeated dependency: %v", err)
	}

	left := domain.GoalTask{ID: "a", Title: "A", DependsOn: []domain.GoalTaskID{"b"}}
	right := domain.GoalTask{ID: "b", Title: "B", DependsOn: []domain.GoalTaskID{"a"}}
	if err := ValidateGraph([]domain.GoalTask{left}, right); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("2-node cycle: %v", err)
	}

	// a depends on c, b depends on a, candidate c depends on b: a cycle through all three.
	chainA := domain.GoalTask{ID: "a", Title: "A", DependsOn: []domain.GoalTaskID{"c"}}
	chainB := domain.GoalTask{ID: "b", Title: "B", DependsOn: []domain.GoalTaskID{"a"}}
	chainC := domain.GoalTask{ID: "c", Title: "C", DependsOn: []domain.GoalTaskID{"b"}}
	if err := ValidateGraph([]domain.GoalTask{chainA, chainB}, chainC); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("transitive cycle: %v", err)
	}

	if err := ValidateGraph([]domain.GoalTask{a}, b); err != nil {
		t.Fatalf("valid edge: %v", err)
	}
	// A cancelled branch stays in the graph: depending on it is allowed, and it is not done.
	cancelled := domain.GoalTask{ID: "a", Title: "A", Status: domain.GoalTaskCancelled}
	next := domain.GoalTask{ID: "b", Title: "B", DependsOn: []domain.GoalTaskID{"a"}}
	if err := ValidateGraph([]domain.GoalTask{cancelled}, next); err != nil {
		t.Fatalf("cancelled prerequisite: %v", err)
	}
	if got := Blockers([]domain.GoalTask{cancelled, next}, next); len(got) != 1 || got[0] != "a" {
		t.Fatalf("blockers %v", got)
	}
	done := cancelled
	done.Status = domain.GoalTaskDone
	if got := Blockers([]domain.GoalTask{done, next}, next); len(got) != 0 {
		t.Fatalf("done blocker still listed: %v", got)
	}
}

func TestUpsertTaskRejectsADependencyCycle(t *testing.T) {
	now := timeDate()
	g, err := Open("g", "Ship", "Ship it.", "ship", now)
	if err != nil {
		t.Fatal(err)
	}
	g, _, err = UpsertTask(g, domain.GoalTask{ID: "a", Title: "A"}, now)
	if err != nil {
		t.Fatal(err)
	}
	g, _, err = UpsertTask(g, domain.GoalTask{ID: "b", Title: "B", DependsOn: []domain.GoalTaskID{"a"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = UpsertTask(g, domain.GoalTask{ID: "a", DependsOn: []domain.GoalTaskID{"b"}}, now)
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("cycle err %v", err)
	}
}
