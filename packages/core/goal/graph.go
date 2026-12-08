package goal

import (
	"fmt"

	"orb.local/core/domain"
)

// ValidateGraph checks the dependency graph of a goal's branches after one
// branch is added or replaced: every dependency must name another existing
// branch, once, and the graph must not contain a cycle.
//
// Ported from DeepSeek Harness Team's task graph validator
// (github.com/deepseek-ai/deepseek-harness, packages/team/agent-team/src/
// task-graph.ts at da0d984, MIT). Orb keeps its behavior: the candidate
// replaces its stored snapshot, self, repeated, missing and transitive cycles
// are rejected, and cancelled branches stay in the graph because a cancelled
// branch is still a named prerequisite (DeepSeek drops only deleted tasks,
// which Orb does not have).
func ValidateGraph(current []domain.GoalTask, candidate domain.GoalTask) error {
	tasks := make(map[domain.GoalTaskID]domain.GoalTask, len(current)+1)
	order := make([]domain.GoalTaskID, 0, len(current)+1)
	for _, task := range current {
		if _, seen := tasks[task.ID]; !seen {
			order = append(order, task.ID)
		}
		tasks[task.ID] = task
	}
	if _, seen := tasks[candidate.ID]; !seen {
		order = append(order, candidate.ID)
	}
	tasks[candidate.ID] = candidate

	for _, id := range order {
		task := tasks[id]
		seen := make(map[domain.GoalTaskID]bool, len(task.DependsOn))
		for _, dep := range task.DependsOn {
			if dep == task.ID {
				return fmt.Errorf("%w: branch %s cannot depend on itself", ErrInvalid, task.ID)
			}
			if seen[dep] {
				return fmt.Errorf("%w: branch %s repeats dependency %s", ErrInvalid, task.ID, dep)
			}
			if _, ok := tasks[dep]; !ok || dep == "" {
				return fmt.Errorf("%w: dependency %s was not found", ErrInvalid, dep)
			}
			seen[dep] = true
		}
	}

	visiting := map[domain.GoalTaskID]bool{}
	visited := map[domain.GoalTaskID]bool{}
	var visit func(domain.GoalTaskID) error
	visit = func(id domain.GoalTaskID) error {
		if visiting[id] {
			return fmt.Errorf("%w: dependency cycle includes branch %s", ErrInvalid, id)
		}
		if visited[id] {
			return nil
		}
		task, ok := tasks[id]
		if !ok {
			return nil
		}
		visiting[id] = true
		for _, dep := range task.DependsOn {
			if err := visit(dep); err != nil {
				return err
			}
		}
		delete(visiting, id)
		visited[id] = true
		return nil
	}
	for _, id := range order {
		if err := visit(id); err != nil {
			return err
		}
	}
	return nil
}

// Blockers returns the dependencies of task that have not finished, in the
// order task names them. A branch is ready to start when this is empty
// (DeepSeek Harness's taskReady: every blocker completed).
func Blockers(tasks []domain.GoalTask, task domain.GoalTask) []domain.GoalTaskID {
	var out []domain.GoalTaskID
	for _, dep := range task.DependsOn {
		done := false
		for _, other := range tasks {
			if other.ID == dep {
				done = other.Status == domain.GoalTaskDone
				break
			}
		}
		if !done {
			out = append(out, dep)
		}
	}
	return out
}
