package runtime

import (
	"regexp"
	"slices"
	"strings"

	"orb.local/core/domain"
	"orb.local/core/realtime"
	contract "orb.local/core/surface"
	"orb.local/core/task"
	"orb.local/orbd/infrastructure/surface"
)

// A reply's board (ADR 027): the goals and posts Orb's reply talks about,
// recorded on the turn as ActionReferenced so Home's right rail can show
// them. Two sources are certain: the task result the reply delivers (its
// request was filed under a goal), and orb:// links in the reply's text.

// referenceDelivery records the goal of a task result a response conveys.
func (e *engine) referenceDelivery(call *voiceRun, event realtime.Event) {
	d := event.Delivery
	if call == nil || d == nil || d.TaskID == "" || event.ResponseID == "" || e.goals == nil {
		return
	}
	if d.State != realtime.DeliveryAccepted && d.State != realtime.DeliveryStarted {
		return
	}
	var id domain.GoalID
	var ok bool
	if e.store != nil {
		ids, err := e.store.GoalsForReceipt(owner, d.TaskID)
		if err == nil && len(ids) > 0 {
			id = ids[0]
			ok = true
		}
	} else {
		id, ok = goalOfTask(e.ctx, e.goals, task.ID(d.TaskID))
	}
	if !ok {
		return
	}
	ref := e.goalRef(id)
	if call.response == event.ResponseID {
		call.reply.Actions = withRefs(call.reply.Actions, []domain.TurnAction{ref})
		if call.reply.Text != "" {
			e.addTurn(call.reply)
		}
		return
	}
	if call.refs == nil {
		call.refs = map[string][]domain.TurnAction{}
	}
	call.refs[event.ResponseID] = withRefs(call.refs[event.ResponseID], []domain.TurnAction{ref})
}

var orbLink = regexp.MustCompile(`orb://(goal|post)/([A-Za-z0-9_.:-]{1,128})`)

// linkedRefs are the goals and posts the reply's text links.
func (e *engine) linkedRefs(text string) []domain.TurnAction {
	var out []domain.TurnAction
	for _, m := range orbLink.FindAllStringSubmatch(text, 8) {
		// A sentence may end right after the link.
		m[2] = strings.TrimRight(m[2], ".:")
		if m[2] == "" {
			continue
		}
		if m[1] == "goal" {
			out = append(out, e.goalRef(domain.GoalID(m[2])))
			continue
		}
		label := m[2]
		if e.surfaces != nil {
			if d, err := e.surfaces.Detail(surface.Target{Kind: contract.Post, ID: m[2]}); err == nil && d.Headline != "" {
				label = d.Headline
			}
		}
		out = append(out, domain.TurnAction{Kind: domain.ActionReferenced, Ref: "post:" + m[2], Label: label})
	}
	return out
}

func (e *engine) goalRef(id domain.GoalID) domain.TurnAction {
	label := string(id)
	if e.goals != nil {
		if g, err := e.goals.Get(e.ctx, owner, id); err == nil && g.Title != "" {
			label = g.Title
		}
	}
	return domain.TurnAction{Kind: domain.ActionReferenced, Ref: "goal:" + string(id), Label: label}
}

// withRefs adds references a turn does not hold yet.
func withRefs(actions, refs []domain.TurnAction) []domain.TurnAction {
	for _, r := range refs {
		if !slices.ContainsFunc(actions, func(a domain.TurnAction) bool { return a.Kind == r.Kind && a.Ref == r.Ref }) {
			actions = append(actions, r)
		}
	}
	return actions
}
