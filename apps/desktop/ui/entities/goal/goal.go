// Package goal presents goals, the outcomes Orb's superagent works toward
// for the user, and their branch tasks: status words and marks, and one line
// on how far a goal has come. Who carries a branch out is Orb's business and
// is never shown here.
package goal

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// Status returns the word and the mark color of a goal's status.
func Status(t theme.Tokens, s domain.GoalStatus) (copy.Key, ui.Color) {
	switch s {
	case domain.GoalNeedsYou:
		return copy.GoalNeedsYou, t.Warning
	case domain.GoalWaitingExternal:
		return copy.GoalWaitingExternal, t.Info
	case domain.GoalCompleted:
		return copy.GoalCompleted, t.Success
	case domain.GoalArchived:
		return copy.GoalArchived, t.Faint
	}
	return copy.GoalActive, t.Text
}

// TaskWord is the word for a branch's status.
func TaskWord(s domain.GoalTaskStatus) copy.Key {
	switch s {
	case domain.GoalTaskQueued:
		return copy.TaskQueued
	case domain.GoalTaskNeedsYou:
		return copy.TaskNeedsYou
	case domain.GoalTaskWaitingExternal:
		return copy.TaskWaiting
	case domain.GoalTaskDone:
		return copy.TaskDone
	case domain.GoalTaskFailed:
		return copy.TaskFailed
	case domain.GoalTaskCancelled:
		return copy.TaskCancelled
	}
	return copy.TaskRunning
}

type look int

const (
	lookIdle look = iota
	lookWorking
	lookWaiting
	lookFailed
	lookExternal
	lookDone
	lookQueued
	lookCancelled
)

// Mark draws a goal's status: a turning ring while a branch runs, a warning
// dot while it waits on the user, a filled dot when done, a quiet ring
// otherwise.
func Mark(c *ui.Context, t theme.Tokens, g runtime.GoalSummary) ui.Element {
	l := lookIdle
	switch {
	case g.Waiting():
		l = lookWaiting
	case g.Attention() == 1:
		l = lookFailed
	case g.Working():
		l = lookWorking
	case g.Status == domain.GoalWaitingExternal:
		l = lookExternal
	case g.Unread() > 0 || g.Status == domain.GoalCompleted:
		l = lookDone
	}
	return draw(c, t, l, 14)
}

// TaskMark draws a branch's status in the same marks as goals.
func TaskMark(c *ui.Context, t theme.Tokens, s domain.GoalTaskStatus) ui.Element {
	l := lookIdle
	switch s {
	case domain.GoalTaskNeedsYou:
		l = lookWaiting
	case domain.GoalTaskFailed:
		l = lookFailed
	case domain.GoalTaskRunning:
		l = lookWorking
	case domain.GoalTaskQueued:
		l = lookQueued
	case domain.GoalTaskWaitingExternal:
		l = lookExternal
	case domain.GoalTaskDone:
		l = lookDone
	case domain.GoalTaskCancelled:
		l = lookCancelled
	}
	return draw(c, t, l, 14)
}

func draw(c *ui.Context, t theme.Tokens, l look, size float32) ui.Element {
	return ui.Box(c).Size(size, size).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		switch l {
		case lookWaiting:
			p.Fill(ui.Rect{X: cx - 4, Y: cy - 4, W: 8, H: 8}, t.Warning, 4)
		case lookFailed:
			p.Fill(ui.Rect{X: cx - 3.5, Y: cy - 3.5, W: 7, H: 7}, t.Danger, 3.5)
		case lookWorking:
			p.AnimationFrameRate(30)
			turn := float32(p.Now().UnixMilli()%1200) / 1200
			if c.Preferences().ReduceMotion {
				turn = 0
			}
			var ring ui.Path
			ring.Circle(cx, cy, 4.5)
			p.StrokePath(&ring, 1.5, t.Border)
			var arc ui.Path
			arc.Circle(cx, cy, 4.5)
			p.Transform(ui.Rotation(turn*360), cx, cy, func() {
				p.StrokePath(arc.Trim(0, 0.3), 1.5, t.Text)
			})
		case lookExternal:
			var ring ui.Path
			ring.Circle(cx, cy, 4)
			p.StrokePath(&ring, 1.5, t.Info)
		case lookDone:
			p.Fill(ui.Rect{X: cx - 3.5, Y: cy - 3.5, W: 7, H: 7}, t.Success, 3.5)
		case lookQueued:
			var ring ui.Path
			ring.Circle(cx, cy, 3.5)
			p.StrokePath(ring.Dash(0, 1.6, 1.6), 1.2, t.Muted)
		case lookCancelled:
			p.Fill(ui.Rect{X: cx - 3.5, Y: cy - 0.75, W: 7, H: 1.5}, t.Faint, 0.75)
		default:
			var ring ui.Path
			ring.Circle(cx, cy, 3.5)
			p.StrokePath(&ring, 1.2, t.Faint)
		}
	})
}

// Progress is how far a goal has come: "2 of 5 done"; empty before Orb has
// split it into branches.
func Progress(cat copy.Catalog, g runtime.GoalSummary) string {
	if len(g.Tasks) == 0 {
		return ""
	}
	return cat.Format(copy.GoalProgress, g.Done(), len(g.Tasks))
}

// Line is the one line under a branch: why a queued branch has not
// started, else the outcome of a settled one, else what it is doing.
func Line(cat copy.Catalog, row runtime.TaskRow) string {
	task := row.Task
	switch {
	case len(row.Stuck) > 0:
		return cat.Format(copy.GoalStuckOn, titles(cat, row.Stuck))
	case len(row.Waits) > 0:
		return cat.Format(copy.GoalWaitsFor, titles(cat, row.Waits))
	case task.Status.Settled() && task.Outcome != "":
		return task.Outcome
	}
	return task.Activity
}

// Attempt names a branch's try when Orb has run it more than once; "" for
// the first try.
func Attempt(cat copy.Catalog, task domain.GoalTask) string {
	if task.Attempt < 2 {
		return ""
	}
	return cat.Format(copy.GoalAttempt, task.Attempt)
}

// titles quotes branch titles as a list in the catalog's language.
func titles(cat copy.Catalog, list []string) string {
	quoted := make([]string, len(list))
	for i, title := range list {
		if cat.Zh() {
			quoted[i] = "「" + title + "」"
		} else {
			quoted[i] = "“" + title + "”"
		}
	}
	if cat.Zh() {
		return strings.Join(quoted, "、")
	}
	return strings.Join(quoted, ", ")
}

// Now is one line on what matters in a goal right now: the branch that
// needs the user, failed or runs, with what it is doing; "" when nothing
// does. It never repeats the goal's status or progress, which show beside
// it.
func Now(cat copy.Catalog, g runtime.GoalSummary) string {
	lead, ok := g.Lead()
	if !ok {
		if g.Working() {
			return cat.Text(copy.GoalPlanning)
		}
		return ""
	}
	if runtime.TaskAttention(lead.Status) > 2 {
		return ""
	}
	if lead.Activity != "" {
		return lead.Title + " · " + lead.Activity
	}
	return lead.Title
}

// Path is where a goal opens: its page among the goals.
func Path(g runtime.GoalSummary) string {
	return PathOf(g.ID)
}

// PathOf is where the goal id opens.
func PathOf(id domain.GoalID) string {
	return "/goals/" + string(id)
}
