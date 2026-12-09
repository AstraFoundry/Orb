package goal

import (
	"math"
	"slices"
	"strings"
	"time"

	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
)

// Pace is how far a goal's branches have got and, while one runs, how long
// the open ones may still take: the progress strip on the goal's task tree.
//
// It follows DeepSeek Harness Timeline (deepseek-ai/deepseek-harness,
// packages/experimental/timeline/src/client/TaskTree.tsx and Progress.tsx at
// da0d984): a bar split into done, active, pending and blocked work, and a
// remaining time of elapsed × (1 − progress) ÷ progress shown only while work
// runs. Orb's branches carry no weights or subtasks, so each counts once, and
// a running branch counts as half done so the goal has a pace before its
// first branch finishes; until one has, the estimate is rough. Timeline has
// no per-task estimate; a running branch here gets one from how long its
// finished siblings took.
type Pace struct {
	// Done, Running, Waiting and Failed count the branches by where they
	// stand. Waiting holds queued branches and those waiting on the user or
	// on others; cancelled branches are left out.
	Done, Running, Waiting, Failed int
	// Left is the goal's remaining time.
	Left Estimate
	// Branches holds each running branch's remaining time, when it has one.
	Branches map[domain.GoalTaskID]Estimate
}

// Total counts the branches the strip draws.
func (p Pace) Total() int { return p.Done + p.Running + p.Waiting + p.Failed }

// Estimate is a remaining time and what it rests on. Left is zero when there
// is nothing to go on.
type Estimate struct {
	Left time.Duration
	// Rough says it assumes running branches are halfway: no branch has
	// finished yet, or this one already ran longer than those that did.
	Rough bool
	from  copy.Key
}

// PaceOf measures a goal's branches at now.
func PaceOf(g runtime.GoalSummary, now time.Time) Pace {
	p := Pace{}
	var samples []time.Duration
	var first time.Time
	for _, t := range g.Tasks {
		switch t.Status {
		case domain.GoalTaskCancelled:
			continue
		case domain.GoalTaskDone:
			p.Done++
			if !t.CreatedAt.IsZero() {
				if d := t.UpdatedAt.Sub(started(g, t)); d > 0 {
					samples = append(samples, d)
				}
			}
		case domain.GoalTaskRunning:
			p.Running++
		case domain.GoalTaskFailed:
			p.Failed++
		default:
			p.Waiting++
		}
		if !t.CreatedAt.IsZero() && (first.IsZero() || t.CreatedAt.Before(first)) {
			first = t.CreatedAt
		}
	}
	if p.Running == 0 || first.IsZero() {
		return p
	}
	typical := median(samples)
	var slowest Estimate
	for _, t := range g.Tasks {
		if t.Status != domain.GoalTaskRunning || t.CreatedAt.IsZero() {
			continue
		}
		elapsed := now.Sub(started(g, t))
		var e Estimate
		switch {
		case typical > elapsed:
			e = Estimate{Left: typical - elapsed, from: copy.GoalLeftSiblings}
		case elapsed >= time.Minute:
			e = Estimate{Left: elapsed, Rough: true, from: copy.GoalLeftHalfway}
		default:
			continue
		}
		if p.Branches == nil {
			p.Branches = map[domain.GoalTaskID]Estimate{}
		}
		p.Branches[t.ID] = e
		if minutes(e) > minutes(slowest) {
			slowest = e
		}
	}
	elapsed := now.Sub(first)
	if elapsed < time.Minute {
		return p
	}
	share := (float64(p.Done) + float64(p.Running)/2) / float64(p.Total())
	p.Left = Estimate{Left: time.Duration(float64(elapsed) * (1 - share) / share), from: copy.GoalLeftPace}
	if p.Done == 0 {
		p.Left.Rough, p.Left.from = true, copy.GoalLeftHalfway
	}
	// The goal is not done before its slowest running branch.
	if minutes(slowest) > minutes(p.Left) {
		p.Left = slowest
	}
	return p
}

// started is when a branch could begin: when Orb added it, or when the last
// branch it waits for finished, whichever is later.
func started(g runtime.GoalSummary, t domain.GoalTask) time.Time {
	at := t.CreatedAt
	for _, id := range t.DependsOn {
		if dep, ok := g.Task(id); ok && dep.Status == domain.GoalTaskDone && dep.UpdatedAt.After(at) {
			at = dep.UpdatedAt
		}
	}
	return at
}

func median(list []time.Duration) time.Duration {
	if len(list) == 0 {
		return 0
	}
	sorted := slices.Sorted(slices.Values(list))
	n := len(sorted)
	if n%2 == 1 {
		return sorted[n/2]
	}
	return (sorted[n/2-1] + sorted[n/2]) / 2
}

// minutes is the estimate rounded as it is shown, so it never claims more
// precision than it has: to the minute under ten, to five under an hour,
// then to the half hour; a rough one to five, fifteen, then the hour.
func minutes(e Estimate) int {
	if e.Left <= 0 {
		return 0
	}
	m := max(1, int(math.Round(e.Left.Minutes())))
	step := 1
	switch {
	case e.Rough && m >= 60:
		step = 60
	case e.Rough && m >= 15:
		step = 15
	case e.Rough:
		step = 5
	case m >= 60:
		step = 30
	case m >= 10:
		step = 5
	}
	return max(step, (m+step/2)/step*step)
}

// LeftText words an estimate in the catalog's language, marked as an
// estimate; "" when there is none.
func LeftText(cat copy.Catalog, e Estimate) string {
	m := minutes(e)
	if m == 0 {
		return ""
	}
	var span string
	switch h, r := m/60, m%60; {
	case h == 0:
		span = cat.Format(copy.TimeMinutes, m)
	case r == 0:
		span = cat.Format(copy.TimeHours, h)
	default:
		span = strings.Join([]string{cat.Format(copy.TimeHours, h), cat.Format(copy.TimeMinutes, r)}, " ")
	}
	if e.Rough {
		return cat.Format(copy.GoalLeftRough, span)
	}
	return cat.Format(copy.GoalLeft, span)
}

// LeftHint says what an estimate rests on, for its tooltip.
func LeftHint(cat copy.Catalog, e Estimate) string {
	if minutes(e) == 0 {
		return ""
	}
	return cat.Text(e.from)
}
