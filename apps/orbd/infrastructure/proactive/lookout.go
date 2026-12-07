package proactive

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"orb.local/core/domain"
	"orb.local/core/proactive"
	contract "orb.local/core/surface"
	"orb.local/core/task"
	"orb.local/orbd/infrastructure/surface"
)

// DaemonLookoutSource reads Goal surfaces, task receipts, and trigger snapshots.
// Session evidence comes from the persisted timeline.
type DaemonLookoutSource struct {
	Tasks          interface{ List() []task.Task }
	TimelineReader interface {
		Timeline(domain.SessionID) ([]domain.Entry, error)
	}
	ProactiveReader interface{ Snapshot() proactive.State }
	Surfaces        *surface.Store
}

var _ proactive.LookoutSource = DaemonLookoutSource{}

type lookoutCandidate struct {
	observation proactive.LookoutObservation
	sessions    []domain.SessionID
}

type lookoutGoals struct {
	bySession map[domain.SessionID]surface.Detail
	byTrigger map[domain.TriggerID]surface.Detail
}

func (s DaemonLookoutSource) Inspect(ctx context.Context) ([]proactive.LookoutObservation, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.TimelineReader == nil {
		return nil, nil
	}
	goals, candidates, err := s.inspectGoals(ctx)
	if err != nil {
		return nil, err
	}
	if s.Tasks != nil {
		for _, record := range s.Tasks.List() {
			if candidate, ok := lookoutTask(record); ok {
				candidates = append(candidates, candidate)
			}
		}
	}
	if s.ProactiveReader != nil {
		candidates = append(candidates, lookoutTriggers(s.ProactiveReader.Snapshot(), goals.byTrigger)...)
	}
	return s.verifyEvidence(ctx, candidates, goals.bySession)
}

func (s DaemonLookoutSource) inspectGoals(ctx context.Context) (lookoutGoals, []lookoutCandidate, error) {
	goals := lookoutGoals{
		bySession: make(map[domain.SessionID]surface.Detail),
		byTrigger: make(map[domain.TriggerID]surface.Detail),
	}
	if s.Surfaces == nil {
		return goals, nil, nil
	}
	summaries, err := s.Surfaces.List(contract.Goal)
	if err != nil {
		return lookoutGoals{}, nil, fmt.Errorf("list lookout goals: %w", err)
	}
	var candidates []lookoutCandidate
	for _, summary := range summaries {
		if err := ctx.Err(); err != nil {
			return lookoutGoals{}, nil, err
		}
		goal, err := s.Surfaces.Detail(summary.Target)
		if err != nil {
			return lookoutGoals{}, nil, fmt.Errorf("read lookout goal %s: %w", summary.ID, err)
		}
		if goal.Sessions == nil {
			continue
		}
		indexLookoutGoal(goals.bySession, goal.Sessions.SessionIDs, goal)
		indexLookoutGoal(goals.byTrigger, goal.Sessions.TriggerIDs, goal)
		if candidate, ok := lookoutStalledGoal(goal); ok {
			candidates = append(candidates, candidate)
		}
	}
	return goals, candidates, nil
}

func indexLookoutGoal[K comparable](index map[K]surface.Detail, keys []K, goal surface.Detail) {
	for _, key := range keys {
		// A shared link must respect any Goal that suppresses patrol.
		if _, exists := index[key]; !exists || !lookoutGoalVisible(goal) {
			index[key] = goal
		}
	}
}

func lookoutGoalVisible(goal surface.Detail) bool {
	if strings.EqualFold(strings.TrimSpace(goal.Document.Attrs["muted"]), "true") {
		return false
	}
	status := lookoutGoalStatus(goal)
	return status != domain.GoalCompleted && status != domain.GoalArchived
}

// lookoutGoalStatus prefers branch tasks. A goal with no task file keeps the
// status written on its document.
func lookoutGoalStatus(goal surface.Detail) domain.GoalStatus {
	if goal.Status == domain.GoalArchived || strings.EqualFold(strings.TrimSpace(goal.Document.Attrs["muted"]), "true") {
		return goal.Status
	}
	if goal.Tasks != nil {
		return domain.GoalStatusOf(goal.Tasks.Tasks)
	}
	return goal.Status
}

func lookoutStalledGoal(goal surface.Detail) (lookoutCandidate, bool) {
	if !lookoutGoalVisible(goal) {
		return lookoutCandidate{}, false
	}
	status := lookoutGoalStatus(goal)
	var why string
	switch status {
	case domain.GoalNeedsYou:
		why = "The goal is waiting for your input."
	case domain.GoalWaitingExternal:
		why = "The goal is waiting on an external dependency."
	default:
		return lookoutCandidate{}, false
	}
	summary := lookoutText(branchActivity(goal, status), lookoutText(goal.Document.Attrs["status-detail"], why))
	return lookoutCandidate{
		observation: proactive.LookoutObservation{
			TopicKey: "lookout:goal:" + goal.ID, GoalID: domain.GoalID(goal.ID),
			Title: goal.Headline, Summary: summary, Why: why,
			Fingerprint: fmt.Sprintf("%q:%q:%q", status, goal.Headline, summary),
		},
		sessions: branchSessions(goal),
	}, true
}

func branchSessions(goal surface.Detail) []domain.SessionID {
	if goal.Tasks != nil {
		var ids []domain.SessionID
		seen := map[domain.SessionID]bool{}
		for _, branch := range goal.Tasks.Tasks {
			if branch.SessionID == "" || seen[branch.SessionID] {
				continue
			}
			seen[branch.SessionID] = true
			ids = append(ids, branch.SessionID)
		}
		if len(ids) != 0 {
			return ids
		}
	}
	if goal.Sessions == nil {
		return nil
	}
	return goal.Sessions.SessionIDs
}

func branchActivity(goal surface.Detail, status domain.GoalStatus) string {
	if goal.Tasks == nil {
		return ""
	}
	for _, branch := range goal.Tasks.Tasks {
		switch status {
		case domain.GoalNeedsYou:
			if branch.Status == domain.GoalTaskNeedsYou || branch.Status == domain.GoalTaskFailed {
				return lookoutText(branch.Activity, branch.Outcome)
			}
		case domain.GoalWaitingExternal:
			if branch.Status == domain.GoalTaskWaitingExternal {
				return branch.Activity
			}
		}
	}
	return ""
}

func lookoutTask(record task.Task) (lookoutCandidate, bool) {
	if record.ID == "" || len(record.Sessions) == 0 {
		return lookoutCandidate{}, false
	}
	var detail, why, change string
	switch {
	case record.State == task.Failed:
		detail, why = record.Error, "This task ended in failure and may need follow-up."
	case record.State.Terminal() || record.State == task.Cancelling:
		return lookoutCandidate{}, false
	case record.Permission != nil:
		detail, change = record.Permission.Title, record.Permission.ID
		why = "This task is waiting for permission."
	case record.Input != nil:
		detail, change = record.Input.Question, record.Input.ID
		why = "This task is waiting for an answer."
	default:
		return lookoutCandidate{}, false
	}
	sessions := make([]domain.SessionID, 0, len(record.Sessions))
	for _, id := range record.Sessions {
		sessions = append(sessions, domain.SessionID(id))
	}
	title := lookoutText(record.Objective, "Review task progress")
	summary := lookoutText(detail, why)
	return lookoutCandidate{
		observation: proactive.LookoutObservation{
			TopicKey: "lookout:task:" + string(record.ID), Title: title, Summary: summary, Why: why,
			Fingerprint: fmt.Sprintf("%q:%q:%q:%q", why, change, title, summary),
		},
		sessions: sessions,
	}, true
}

func lookoutTriggers(snapshot proactive.State, goals map[domain.TriggerID]surface.Detail) []lookoutCandidate {
	latest := make(map[domain.TriggerID]domain.FeedItem)
	for _, item := range snapshot.Feed {
		if previous, exists := latest[item.TriggerID]; item.TriggerID != "" && (!exists || !item.CreatedAt.Before(previous.CreatedAt)) {
			latest[item.TriggerID] = item
		}
	}
	var candidates []lookoutCandidate
	for _, id := range slices.Sorted(maps.Keys(snapshot.Rules)) {
		rule, notice := snapshot.Rules[id], latest[id]
		goal := goals[id]
		if id == "" || !rule.Trigger.Enabled || !notice.ResolvedAt.IsZero() || !lookoutGoalVisible(goal) {
			continue
		}
		summary := lookoutText(notice.Body, rule.Trigger.LastOutcome)
		if summary == "" {
			continue
		}
		var sessions []domain.SessionID
		if notice.SessionID != "" {
			sessions = []domain.SessionID{notice.SessionID}
		}
		if goal.Sessions != nil {
			sessions = append(sessions, goal.Sessions.SessionIDs...)
		}
		title := lookoutText(rule.Trigger.Name, "Review trigger activity")
		candidates = append(candidates, lookoutCandidate{
			observation: proactive.LookoutObservation{
				TopicKey: "lookout:trigger:" + string(id), GoalID: domain.GoalID(goal.ID), Title: title, Summary: summary,
				Why:         "An enabled trigger reported an outcome that may need review.",
				Fingerprint: fmt.Sprintf("%q:%q:%q", rule.Fingerprint, title, summary),
			},
			sessions: sessions,
		})
	}
	return candidates
}

func (s DaemonLookoutSource) verifyEvidence(ctx context.Context, candidates []lookoutCandidate, goals map[domain.SessionID]surface.Detail) ([]proactive.LookoutObservation, error) {
	var observations []proactive.LookoutObservation
	latest := make(map[domain.SessionID]int)
	for _, candidate := range candidates {
		observation := candidate.observation
		for _, id := range candidate.sessions {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			goal := goals[id]
			if id == "" || strings.TrimSpace(string(id)) != string(id) || !lookoutGoalVisible(goal) ||
				(goal.ID != "" && observation.GoalID != "" && observation.GoalID != domain.GoalID(goal.ID)) {
				continue
			}
			seq, ok := latest[id]
			if !ok {
				var err error
				seq, err = s.latestEntry(id)
				if err != nil {
					return nil, err
				}
				latest[id] = seq
			}
			if seq < 0 {
				continue
			}
			if observation.GoalID == "" {
				observation.GoalID = domain.GoalID(goal.ID)
			}
			observation.Evidence = []domain.EvidenceRef{{GoalID: observation.GoalID, SessionID: id, EntryStart: seq, EntryEnd: seq}}
			observations = append(observations, observation)
			break
		}
	}
	return observations, nil
}

func (s DaemonLookoutSource) latestEntry(id domain.SessionID) (int, error) {
	entries, err := s.TimelineReader.Timeline(id)
	if err != nil {
		return -1, fmt.Errorf("read lookout timeline for session %s: %w", id, err)
	}
	seq := -1
	for _, entry := range entries {
		seq = max(seq, entry.Seq)
	}
	return seq, nil
}

func lookoutText(preferred, fallback string) string {
	if text := strings.TrimSpace(preferred); text != "" {
		return text
	}
	return strings.TrimSpace(fallback)
}
