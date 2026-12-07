package application

import (
	"slices"
	"sort"

	"orb.local/core/domain"
	"orb.local/core/gateway"
	"orb.local/core/llm"
	"orb.local/core/task"
)

// ProjectRuntime adds the replacement runtime's state to the desktop
// snapshot. The settings and other migratable collections retain their
// existing facade so this boundary does not leak into the window code.
func ProjectRuntime(base State, voice domain.Voice, receipts []task.Task, profiles []llm.Profile, libraries []string, bindings ...[]gateway.SessionBinding) State {
	base.Voice = voice
	base.Tasks = slices.Clone(receipts)
	sort.SliceStable(base.Tasks, func(i, j int) bool {
		return base.Tasks[i].CreatedAt.After(base.Tasks[j].CreatedAt)
	})
	base.BrainProfiles = make([]string, 0, len(profiles))
	for _, profile := range profiles {
		base.BrainProfiles = append(base.BrainProfiles, profile.ID)
	}
	base.Libraries = slices.Clone(libraries)
	if len(bindings) != 0 {
		base.Sessions = projectRuntimeSessions(base.Sessions, base.Tasks, bindings)
	}
	return base
}

func projectRuntimeSessions(legacy []domain.Session, receipts []task.Task, groups [][]gateway.SessionBinding) []domain.Session {
	projects := make(map[domain.SessionID]gateway.SessionBinding)
	var projectIDs []domain.SessionID
	for _, bindings := range groups {
		for _, binding := range bindings {
			if binding.ID == "" || binding.Role != gateway.Project {
				continue
			}
			id := domain.SessionID(binding.ID)
			previous, exists := projects[id]
			if !exists {
				projectIDs = append(projectIDs, id)
			}
			if !exists || binding.UpdatedAt.After(previous.UpdatedAt) {
				projects[id] = binding
			}
		}
	}
	if len(projects) == 0 {
		return legacy
	}

	latest := make(map[domain.SessionID]task.Task, len(projects))
	for _, receipt := range receipts {
		for _, session := range receipt.Sessions {
			id := domain.SessionID(session)
			binding, exists := projects[id]
			if !exists || binding.Owner != receipt.Owner {
				continue
			}
			// Receipts are newest by creation time. A delivery receipt for an
			// older task may change after a newer turn has started.
			previous, assigned := latest[id]
			if !assigned || (receipt.CreatedAt.Equal(previous.CreatedAt) && receipt.UpdatedAt.After(previous.UpdatedAt)) {
				latest[id] = receipt
			}
		}
	}

	sessions := make([]domain.Session, 0, len(legacy)+len(projects))
	seen := make(map[domain.SessionID]bool, len(legacy)+len(projects))
	for _, session := range legacy {
		if seen[session.ID] {
			continue
		}
		seen[session.ID] = true
		if binding, ok := projects[session.ID]; ok {
			session = projectRuntimeSession(session, binding, latest)
		}
		sessions = append(sessions, session)
	}
	for _, id := range projectIDs {
		if !seen[id] {
			sessions = append(sessions, projectRuntimeSession(domain.Session{ID: id, Status: domain.SessionIdle}, projects[id], latest))
		}
	}
	sort.SliceStable(sessions, func(i, j int) bool {
		return sessions[i].UpdatedAt.After(sessions[j].UpdatedAt)
	})
	return sessions
}

func projectRuntimeSession(session domain.Session, binding gateway.SessionBinding, latest map[domain.SessionID]task.Task) domain.Session {
	session.AgentID = domain.AgentID(binding.AgentID)
	session.RemoteID = binding.RemoteID
	session.WorktreePath = binding.WorktreePath
	session.WorktreeBranch = binding.WorktreeBranch
	if binding.Cwd != "" {
		session.Cwd = binding.Cwd
	}
	if binding.Title != "" {
		session.Title = binding.Title
	}
	if binding.UpdatedAt.After(session.UpdatedAt) {
		session.UpdatedAt = binding.UpdatedAt
	}
	if binding.Archived {
		session.Status, session.Activity, session.Pending = domain.SessionClosed, "", nil
	}
	receipt, exists := latest[session.ID]
	if !exists {
		if session.CreatedAt.IsZero() {
			session.CreatedAt = binding.UpdatedAt
		}
		return session
	}
	if session.Title == "" {
		session.Title = titleFromPrompt(receipt.Objective)
	}
	if session.CreatedAt.IsZero() {
		session.CreatedAt = receipt.CreatedAt
		if session.CreatedAt.IsZero() {
			session.CreatedAt = binding.UpdatedAt
		}
	}
	if receipt.UpdatedAt.After(session.UpdatedAt) {
		session.UpdatedAt = receipt.UpdatedAt
	}
	if binding.Archived {
		if receipt.State == task.Completed {
			session.Summary = firstSentence(receipt.Result)
		}
		return session
	}
	session.Status, session.Problem, session.Activity, session.Pending = domain.SessionWorking, "", receipt.Activity, nil
	switch {
	case receipt.State == task.Failed:
		session.Status, session.Problem, session.Activity = domain.SessionFailed, receipt.Error, ""
	case receipt.State.Terminal():
		session.Status, session.Summary, session.Activity = domain.SessionIdle, firstSentence(receipt.Result), ""
	case receipt.Permission != nil:
		permission := receipt.Permission
		session.Status, session.Activity = domain.SessionWaiting, permission.Title
		session.Pending = &domain.PermissionRequest{ID: permission.ID, Title: permission.Title, Detail: permission.Detail, At: permission.At}
	case receipt.Input != nil:
		input := receipt.Input
		session.Status, session.Activity = domain.SessionWaiting, input.Question
		session.Pending = &domain.PermissionRequest{ID: input.ID, Title: input.Question, At: input.At}
	}
	return session
}
