package application

import (
	"fmt"
	"strings"

	"orb.local/core/domain"
)

func (a *App) Act(id domain.FeedID, actionID string) error {
	item, ok := a.feedItem(id)
	if !ok {
		return fmt.Errorf("that item is gone")
	}
	var action domain.FeedAction
	found := false
	for _, act := range item.Actions {
		if act.ID == actionID {
			action = act
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("that action is gone")
	}
	switch action.Kind {
	case domain.FeedOpenSession, domain.FeedOpenURL:
		return nil
	case domain.FeedApprove, domain.FeedReject:
		req := ""
		if sess, ok := a.session(item.SessionID); ok && sess.Pending != nil {
			req = sess.Pending.ID
		}
		option := action.Option
		if option == "" {
			option = action.Ref
		}
		if err := a.Answer(item.SessionID, req, option); err != nil {
			return err
		}
		a.resolveFeed(id)
	case domain.FeedAccept:
		if item.TriggerID != "" {
			if err := a.EnableTrigger(item.TriggerID, true); err != nil {
				return err
			}
		} else if strings.TrimSpace(action.Ref) != "" {
			a.Say(action.Ref)
		}
		a.resolveFeed(id)
	case domain.FeedAsk:
		if strings.TrimSpace(action.Ref) != "" {
			a.Say(action.Ref)
		}
		a.resolveFeed(id)
	default:
		return fmt.Errorf("that action is not supported")
	}
	return nil
}

func (a *App) Dismiss(id domain.FeedID) {
	a.resolveFeed(id)
}

func (a *App) postNeedsYou(sess domain.Session, req domain.PermissionRequest) {
	title := req.Title
	if title == "" {
		title = "Needs you"
	}
	item := domain.FeedItem{
		ID: domain.FeedID(a.mint("feed")), Kind: domain.FeedNeedsYou,
		Title: title, Body: req.Detail, Source: a.agentName(sess.AgentID),
		SessionID: sess.ID, Actions: permissionActions(req),
		Urgent: true, CreatedAt: a.now(),
	}
	a.putFeed(item, true)
}

func permissionActions(req domain.PermissionRequest) []domain.FeedAction {
	var out []domain.FeedAction
	for _, o := range req.Options {
		kind := domain.FeedReject
		if o.Kind == domain.AllowOnce || o.Kind == domain.AllowAlways {
			kind = domain.FeedApprove
		}
		out = append(out, domain.FeedAction{
			ID: o.ID, Label: o.Name, Kind: kind, Option: o.ID,
			Primary: o.Kind == domain.AllowOnce,
		})
	}
	return out
}

func (a *App) postSessionDone(sess domain.Session) domain.FeedID {
	title := sess.Title
	if title == "" {
		title = "Session finished"
	}
	item := domain.FeedItem{
		ID: domain.FeedID(a.mint("feed")), Kind: domain.FeedSessionDone,
		Title: title, Body: sess.Summary, Source: a.agentName(sess.AgentID),
		SessionID: sess.ID, CreatedAt: a.now(),
		Actions: []domain.FeedAction{{
			ID: "open", Label: "Open", Kind: domain.FeedOpenSession,
			Ref: string(sess.ID), Primary: true,
		}},
	}
	a.putFeed(item, true)
	return item.ID
}

func (a *App) postFailure(sess domain.Session) {
	title := sess.Title
	if title == "" {
		title = "Something failed"
	}
	body := sess.Problem
	if body == "" {
		body = "The session failed."
	}
	item := domain.FeedItem{
		ID: domain.FeedID(a.mint("feed")), Kind: domain.FeedNeedsYou,
		Title: title, Body: body, Source: a.agentName(sess.AgentID),
		SessionID: sess.ID, Urgent: true, CreatedAt: a.now(),
		Actions: []domain.FeedAction{{
			ID: "open", Label: "Open", Kind: domain.FeedOpenSession,
			Ref: string(sess.ID), Primary: true,
		}},
	}
	a.putFeed(item, true)
}

func (a *App) postSuggestion(tr domain.Trigger) {
	item := domain.FeedItem{
		ID: domain.FeedID(a.mint("feed")), Kind: domain.FeedSuggestion,
		Title: tr.Name, Body: tr.Instruction, Source: "Orb",
		TriggerID: tr.ID, CreatedAt: a.now(),
		Actions: []domain.FeedAction{{
			ID: "arm", Label: "Arm", Kind: domain.FeedAccept, Primary: true,
		}},
	}
	a.putFeed(item, true)
}

func (a *App) postLearned(title, body, source string, skill domain.SkillID) {
	item := domain.FeedItem{
		ID: domain.FeedID(a.mint("feed")), Kind: domain.FeedLearned,
		Title: title, Body: body, Source: source, SkillID: skill, CreatedAt: a.now(),
	}
	a.putFeed(item, true)
}

func (a *App) postTriggerCard(tr domain.Trigger, outcome, excerpt string) domain.FeedID {
	kind := domain.FeedBrief
	if tr.Kind == domain.TriggerWatchURL || tr.Kind == domain.TriggerWatchPath {
		kind = domain.FeedWatch
	}
	body := strings.TrimSpace(outcome)
	if excerpt != "" {
		if body != "" {
			body += "\n\n"
		}
		body += clipRunes(excerpt, 240)
	}
	item := domain.FeedItem{
		ID: domain.FeedID(a.mint("feed")), Kind: kind,
		Title: tr.Name, Body: body, Source: tr.Name,
		TriggerID: tr.ID, CreatedAt: a.now(),
	}
	a.putFeed(item, false)
	return item.ID
}

// putFeed inserts an item. When dedupe is set, an unresolved item of the same
// kind and session is updated instead of stacked. New rows notify.
func (a *App) putFeed(item domain.FeedItem, dedupe bool) {
	if item.ID == "" {
		item.ID = domain.FeedID(a.mint("feed"))
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = a.now()
	}
	var created bool
	var stored domain.FeedItem
	a.hub.update(func(st *State) {
		if dedupe && item.SessionID != "" {
			for i := range st.Feed {
				cur := st.Feed[i]
				if cur.Kind != item.Kind || cur.SessionID != item.SessionID || !cur.ResolvedAt.IsZero() {
					continue
				}
				item.ID = cur.ID
				item.CreatedAt = cur.CreatedAt
				item.Spoken = cur.Spoken
				rest := append([]domain.FeedItem{}, st.Feed[:i]...)
				rest = append(rest, st.Feed[i+1:]...)
				st.Feed = append([]domain.FeedItem{item}, rest...)
				stored = item
				created = false
				return
			}
		}
		st.Feed = append([]domain.FeedItem{item}, st.Feed...)
		stored = item
		created = true
	})
	if a.deps.Store != nil && stored.ID != "" {
		if err := a.deps.Store.SaveFeedItem(stored); err != nil {
			a.warn("save feed", "err", err, "item", stored.ID)
		}
	}
	if created {
		a.notify(stored)
	}
}

func (a *App) notify(item domain.FeedItem) {
	if a.deps.Notifier == nil || item.ID == "" {
		return
	}
	if err := a.deps.Notifier.Notify(item); err != nil {
		a.warn("notify", "err", err, "item", item.ID)
	}
}

func (a *App) feedItem(id domain.FeedID) (domain.FeedItem, bool) {
	for _, item := range a.Snapshot().Feed {
		if item.ID == id {
			return item, true
		}
	}
	return domain.FeedItem{}, false
}

func (a *App) resolveFeed(id domain.FeedID) {
	var stored domain.FeedItem
	var ok bool
	now := a.now()
	a.hub.update(func(st *State) {
		for i := range st.Feed {
			if st.Feed[i].ID != id {
				continue
			}
			st.Feed[i].ResolvedAt = now
			stored = st.Feed[i]
			rest := append([]domain.FeedItem{}, st.Feed[:i]...)
			st.Feed = append(rest, st.Feed[i+1:]...)
			ok = true
			return
		}
	})
	if ok && a.deps.Store != nil {
		if err := a.deps.Store.SaveFeedItem(stored); err != nil {
			a.warn("save feed", "err", err, "item", id)
		}
	}
}

func (a *App) resolveSessionFeed(id domain.SessionID, kind domain.FeedKind) {
	st := a.Snapshot()
	for _, item := range st.Feed {
		if item.SessionID == id && item.Kind == kind {
			a.resolveFeed(item.ID)
		}
	}
}

func (a *App) markFeedSpoken(id domain.FeedID) {
	if id == "" {
		return
	}
	var stored domain.FeedItem
	var ok bool
	a.hub.update(func(st *State) {
		for i := range st.Feed {
			if st.Feed[i].ID != id {
				continue
			}
			st.Feed[i].Spoken = true
			stored = st.Feed[i]
			ok = true
			return
		}
	})
	if ok && a.deps.Store != nil {
		_ = a.deps.Store.SaveFeedItem(stored)
	}
}
