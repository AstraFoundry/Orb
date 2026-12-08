package agent

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"orb.local/core/domain"
	"orb.local/core/goal"
	"orb.local/core/llm"
)

// gateItem is one dispatch_agent call inside a goal-gated batch.
type gateItem struct {
	call     llm.ToolCall
	job      assignment
	report   dispatchReport
	result   dispatchResult
	blockers []domain.GoalTaskID
	settled  bool
}

// dispatchGated admits every call, submits only starts, and runs a waiting
// branch in a later wave of this same batch once the branches it depends on
// have been recorded. Replay, attach, and wait never submit.
func (r *run) dispatchGated(ctx context.Context, calls []llm.ToolCall) ([]llm.Message, error) {
	items := make([]*gateItem, len(calls))
	ids := make(map[string]bool, len(calls))
	for i, call := range calls {
		if call.ID == "" || ids[call.ID] {
			return nil, errors.New("the Main Agent returned invalid tool call IDs")
		}
		ids[call.ID] = true
		job, problem := r.parse(ctx, call)
		item := &gateItem{call: call, job: job}
		if problem != "" {
			item.report.Error = problem
			item.settled = true
		}
		items[i] = item
	}

	var hard error
	for range maxBatch {
		starters, progress, err := r.admitWave(ctx, items)
		if err != nil {
			hard = err
		}
		if len(starters) > 0 {
			// The branch is in the book. Let the next run plan against it
			// while this wave's agents are still working.
			r.releaseDispatched(ctx, calls)
			r.runWave(ctx, starters)
			for _, item := range starters {
				r.record(r.reportKey(item.job), item.job, item.result)
				item.report = item.result.report
				item.settled = true
			}
			progress = true
		}
		if hard != nil || ctx.Err() != nil || !progress {
			break
		}
	}
	for _, item := range items {
		if item.settled {
			continue
		}
		item.settled = true
		r.remember(item.job, item.report)
	}
	if hard != nil {
		return nil, hard
	}
	// Recorded above, before this return, so cancellation cannot leave a branch running.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	messages := make([]llm.Message, len(items))
	for i, item := range items {
		data, _ := json.Marshal(item.report)
		messages[i] = llm.Message{Role: "tool", ToolCallID: item.call.ID, Content: string(data)}
	}
	return messages, nil
}

// admitWave classifies calls that do not yet have a report.
// A wait whose blockers are all being started in this batch stays unsettled
// so the next wave can admit it again.
func (r *run) admitWave(ctx context.Context, items []*gateItem) ([]*gateItem, bool, error) {
	var starters []*gateItem
	var waiting []*gateItem
	progress := false
	var hard error
	for _, item := range items {
		if item.settled {
			continue
		}
		// Same branch in this run reuses its report. An explicit rerun is a new
		// attempt and has to be admitted again.
		if item.job.TaskID != "" && !item.job.Rerun {
			if report, ok := r.reports[r.reportKey(item.job)]; ok {
				item.report = report
				item.settled = true
				progress = true
				continue
			}
		}
		adm, problem, err := r.admitJob(ctx, item.job)
		if err != nil {
			hard = err
			break
		}
		if problem != "" {
			item.report.Error = problem
			item.settled = true
			progress = true
			continue
		}
		item.job.TaskID = string(adm.Task.ID)
		item.job.Attempt = adm.Task.Attempt
		if item.job.BranchTitle == "" {
			item.job.BranchTitle = adm.Task.Title
		}
		item.blockers = adm.Blockers
		switch adm.Verdict {
		case goal.VerdictStart:
			starters = append(starters, item)
		case goal.VerdictReplay, goal.VerdictAttach:
			item.report = reportFromAdmission(item.job, adm)
			item.settled = true
			r.remember(item.job, item.report)
			progress = true
		case goal.VerdictWait:
			item.report = reportFromAdmission(item.job, adm)
			waiting = append(waiting, item)
		default:
			item.report.Error = "That goal request is invalid."
			item.settled = true
			progress = true
		}
	}

	starting := map[domain.GoalTaskID]bool{}
	for _, item := range starters {
		starting[domain.GoalTaskID(item.job.TaskID)] = true
	}
	deferred := map[domain.GoalTaskID]bool{}
	for {
		moved := false
		for _, item := range waiting {
			id := domain.GoalTaskID(item.job.TaskID)
			if item.settled || deferred[id] || len(item.blockers) == 0 {
				continue
			}
			ready := true
			for _, blocker := range item.blockers {
				if !starting[blocker] && !deferred[blocker] {
					ready = false
					break
				}
			}
			if ready {
				deferred[id] = true
				moved = true
			}
		}
		if !moved {
			break
		}
	}
	for _, item := range waiting {
		if deferred[domain.GoalTaskID(item.job.TaskID)] {
			continue
		}
		item.settled = true
		r.remember(item.job, item.report)
		progress = true
	}
	return starters, progress, hard
}

func (r *run) runWave(ctx context.Context, starters []*gateItem) {
	byAgent := map[string][]*gateItem{}
	var order []string
	for _, item := range starters {
		if _, ok := byAgent[item.job.Agent]; !ok {
			order = append(order, item.job.Agent)
		}
		byAgent[item.job.Agent] = append(byAgent[item.job.Agent], item)
	}
	var workers sync.WaitGroup
	for _, agentID := range order {
		jobs := byAgent[agentID]
		workers.Go(func() {
			for _, item := range jobs {
				item.result = r.submit(ctx, item.job)
			}
		})
	}
	workers.Wait()
}

func (r *run) reportKey(job assignment) assignment {
	if r.goals == nil || job.GoalID == "" || job.TaskID == "" {
		return job
	}
	return assignment{GoalID: job.GoalID, TaskID: job.TaskID}
}

func (r *run) remember(job assignment, report dispatchReport) {
	if r.reports == nil {
		return
	}
	r.reports[r.reportKey(job)] = report
}

func reportFromAdmission(job assignment, adm goal.Admission) dispatchReport {
	report := dispatchReport{
		Agent: job.Agent, SessionID: string(adm.Task.SessionID), GoalID: job.GoalID,
		TaskID: string(adm.Task.ID), Status: string(adm.Task.Status), Reason: adm.Reason,
	}
	switch adm.Verdict {
	case goal.VerdictReplay:
		report.Result = limit(adm.Task.Outcome, 12000)
		if len(adm.Task.Artifacts) > 0 {
			report.Artifacts = append([]string(nil), adm.Task.Artifacts...)
		}
		report.Replayed = true
	case goal.VerdictWait:
		report.WaitingOn = idStrings(adm.Blockers)
	}
	return report
}
