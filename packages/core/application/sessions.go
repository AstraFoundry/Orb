package application

import (
	"context"
	"fmt"
	"strings"

	"orb.local/core/domain"
	"orb.local/core/task"
)

func (a *App) OpenSession(req OpenSession) (domain.SessionID, error) {
	return a.openSession(req, "you")
}

func (a *App) openSession(req OpenSession, by string) (domain.SessionID, error) {
	if a.deps.Agents == nil {
		return "", fmt.Errorf("agents are not available")
	}
	agent, ok := a.lookupAgent(req.Agent)
	if !ok {
		return "", fmt.Errorf("that agent is not available")
	}
	cwd := strings.TrimSpace(req.Cwd)
	if cwd == "" {
		cwd = a.Snapshot().Settings.Workspace
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = titleFromPrompt(req.Prompt)
	}
	now := a.now()
	id := domain.SessionID(a.mint("ses"))
	sess := domain.Session{
		ID: id, AgentID: agent.ID, Title: title, Cwd: cwd,
		Status: domain.SessionStarting, CreatedAt: now, UpdatedAt: now,
	}
	a.insertSession(sess)
	wait := make(chan struct{})
	a.regMu.Lock()
	a.bootWait[id] = wait
	a.regMu.Unlock()
	go a.bootSession(id, agent, strings.TrimSpace(req.Prompt), by, wait)
	return id, nil
}

func (a *App) bootSession(id domain.SessionID, agent domain.Agent, prompt, by string, wait chan struct{}) {
	defer func() {
		a.regMu.Lock()
		delete(a.bootWait, id)
		a.regMu.Unlock()
		close(wait)
	}()
	sess, ok := a.session(id)
	if !ok {
		return
	}
	remote, err := a.deps.Agents.Start(a.ctx(), agent, id, sess.Cwd, "")
	if err != nil {
		a.failSession(id, err)
		return
	}
	a.markLive(id, true)
	a.withSession(id, func(s *domain.Session) {
		s.RemoteID = remote
		if prompt == "" && s.Status == domain.SessionStarting {
			s.Status = domain.SessionIdle
		}
	})
	if prompt != "" {
		// deliverPrompt, not sendPrompt: sendPrompt waits for this boot to finish.
		a.deliverPrompt(id, prompt, by)
	}
}

func (a *App) Prompt(id domain.SessionID, text string) error {
	return a.promptAs(id, text, "you")
}

func (a *App) promptAs(id domain.SessionID, text, by string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("say what to send")
	}
	sess, ok := a.session(id)
	if !ok {
		return fmt.Errorf("that session is gone")
	}
	if sess.Status == domain.SessionClosed {
		return fmt.Errorf("that session is closed")
	}
	if a.deps.Agents == nil {
		return fmt.Errorf("agents are not available")
	}
	go a.sendPrompt(id, text, by)
	return nil
}

func (a *App) sendPrompt(id domain.SessionID, text, by string) {
	a.waitBoot(id)
	a.deliverPrompt(id, text, by)
}

func (a *App) deliverPrompt(id domain.SessionID, text, by string) {
	if !a.isLive(id) {
		sess, ok := a.session(id)
		if !ok {
			return
		}
		agent, ok := a.lookupAgent(sess.AgentID)
		if !ok {
			a.failSession(id, fmt.Errorf("that agent is not available"))
			return
		}
		remote, err := a.deps.Agents.Start(a.ctx(), agent, id, sess.Cwd, sess.RemoteID)
		if err != nil {
			a.failSession(id, err)
			return
		}
		a.markLive(id, true)
		a.withSession(id, func(s *domain.Session) { s.RemoteID = remote })
	}
	a.appendEntry(id, domain.Entry{
		At: a.now(), Kind: domain.EntryUser, Text: text, By: by,
	})
	a.withSession(id, func(s *domain.Session) {
		s.Status = domain.SessionWorking
		s.Problem = ""
		s.Pending = nil
		if s.Title == "" {
			s.Title = titleFromPrompt(text)
		}
	})
	if err := a.deps.Agents.Prompt(a.ctx(), id, text); err != nil {
		a.failSession(id, err)
	}
}

func (a *App) waitBoot(id domain.SessionID) {
	a.regMu.Lock()
	ch := a.bootWait[id]
	a.regMu.Unlock()
	if ch == nil {
		return
	}
	select {
	case <-ch:
	case <-a.ctx().Done():
	}
}

func (a *App) Cancel(id domain.SessionID) error {
	if _, ok := a.session(id); !ok {
		return fmt.Errorf("that session is gone")
	}
	if a.deps.Agents == nil {
		return fmt.Errorf("agents are not available")
	}
	if err := a.deps.Agents.Cancel(id); err != nil {
		return err
	}
	return nil
}

func (a *App) Close(id domain.SessionID) error {
	if _, ok := a.session(id); !ok {
		return fmt.Errorf("that session is gone")
	}
	if a.deps.Agents != nil && a.isLive(id) {
		if err := a.deps.Agents.Close(id); err != nil {
			return err
		}
	}
	a.markLive(id, false)
	a.withSession(id, func(s *domain.Session) {
		s.Status = domain.SessionClosed
		s.Pending = nil
	})
	return nil
}

func (a *App) Answer(id domain.SessionID, requestID, optionID string) error {
	sess, ok := a.session(id)
	if !ok {
		return fmt.Errorf("that session is gone")
	}
	if sess.Pending == nil || (requestID != "" && sess.Pending.ID != requestID) {
		return fmt.Errorf("that request is no longer waiting")
	}
	name := optionID
	for _, o := range sess.Pending.Options {
		if o.ID == optionID {
			name = o.Name
			break
		}
	}
	if a.deps.Agents != nil {
		if err := a.deps.Agents.Answer(id, requestID, optionID); err != nil {
			return err
		}
	}
	a.noteAnswer(id, requestID, name)
	a.withSession(id, func(s *domain.Session) {
		s.Pending = nil
		if s.Status == domain.SessionWaiting {
			s.Status = domain.SessionWorking
		}
	})
	a.resolveSessionFeed(id, domain.FeedNeedsYou)
	return nil
}

func (a *App) Timeline(id domain.SessionID) []domain.Entry {
	a.regMu.Lock()
	defer a.regMu.Unlock()
	return cloneEntries(a.timelines[id])
}

func (a *App) MarkRead(id domain.SessionID) {
	a.withSession(id, func(s *domain.Session) { s.Unread = 0 })
}

func (a *App) agentEvents(ctx context.Context) {
	if a.deps.Agents == nil {
		return
	}
	ch := a.deps.Agents.Events()
	if ch == nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			a.onAgentEvent(ev)
		}
	}
}

func (a *App) onAgentEvent(ev AgentEvent) {
	if _, ok := a.session(ev.Session); !ok {
		a.warn("agent event for unknown session", "session", ev.Session, "kind", ev.Kind)
		return
	}
	switch ev.Kind {
	case AgentEntry:
		a.onEntry(ev)
	case AgentPermission:
		a.onPermission(ev)
	case AgentTurnEnded:
		a.onTurnEnded(ev)
	case AgentFailed:
		a.onFailed(ev)
	case AgentRenamed:
		a.onRenamed(ev)
	}
}

func (a *App) onEntry(ev AgentEvent) {
	e := cloneEntry(ev.Entry)
	if e.At.IsZero() {
		e.At = a.now()
	}
	added := a.appendEntry(ev.Session, e)
	var activity string
	setActivity := e.Kind == domain.EntryTool || e.Kind == domain.EntryPlan
	if setActivity {
		activity = activityFrom(a.Timeline(ev.Session))
	}
	a.withSession(ev.Session, func(s *domain.Session) {
		if added && e.Kind != domain.EntryUser {
			s.Unread++
		}
		if e.Kind == domain.EntryPlan {
			s.Plan = clonePlan(e.Plan)
		}
		if setActivity {
			s.Activity = activity
		}
		if s.Status == domain.SessionIdle || s.Status == domain.SessionStarting {
			s.Status = domain.SessionWorking
		}
	})
}

func (a *App) onPermission(ev AgentEvent) {
	if ev.Permission == nil {
		return
	}
	req := *clonePermission(ev.Permission)
	if req.At.IsZero() {
		req.At = a.now()
	}
	a.appendEntry(ev.Session, domain.Entry{
		At: req.At, Kind: domain.EntryPermission, Permission: clonePermission(&req),
	})
	sess := a.withSession(ev.Session, func(s *domain.Session) {
		s.Status = domain.SessionWaiting
		s.Pending = clonePermission(&req)
		s.Unread++
	})
	if a.autoAllow(sess, req) {
		return
	}
	a.postNeedsYou(sess, req)
	a.fireSessionTriggers("waiting", sess.AgentID, sess)
	if a.Snapshot().Settings.Proactivity != Quiet {
		a.queueSpeech(speechItem{
			text:       permissionLine(a.Snapshot().Settings.Language, a.agentName(sess.AgentID), req.Title),
			askSession: sess.ID,
			askRequest: req.ID,
		})
	}
}

func (a *App) autoAllow(sess domain.Session, req domain.PermissionRequest) bool {
	if a.Snapshot().Settings.Approval != AllowReads || !task.ReadOnly(req.Kind, req.Title, req.Detail) {
		return false
	}
	opt, ok := optionForChoice(req.Options, "allow_once")
	if !ok {
		return false
	}
	if err := a.Answer(sess.ID, req.ID, opt.ID); err != nil {
		a.warn("auto allow", "err", err, "session", sess.ID)
		return false
	}
	return true
}

func (a *App) onTurnEnded(ev AgentEvent) {
	failed := strings.EqualFold(strings.TrimSpace(ev.StopReason), "refusal")
	a.appendEntry(ev.Session, domain.Entry{
		At: a.now(), Kind: domain.EntryStatus, Text: ev.StopReason,
	})
	sess := a.withSession(ev.Session, func(s *domain.Session) {
		s.StopReason = ev.StopReason
		s.Activity = ""
		if s.Status == domain.SessionClosed {
			return
		}
		if failed {
			s.Status = domain.SessionFailed
			if s.Problem == "" {
				s.Problem = Phrase(a.Snapshot().Settings.Language, "The agent refused.", "助手拒绝了。")
			}
			return
		}
		if s.Pending != nil {
			s.Status = domain.SessionWaiting
			return
		}
		s.Status = domain.SessionIdle
	})
	if sess.ID == "" || sess.Status == domain.SessionClosed {
		return
	}
	if failed {
		a.postFailure(sess)
		a.fireSessionTriggers("failed", sess.AgentID, sess)
		return
	}
	if sess.Status == domain.SessionWaiting {
		return
	}
	go a.finishSession(ev.Session)
}

func (a *App) onFailed(ev AgentEvent) {
	msg := Phrase(a.Snapshot().Settings.Language, "The session failed.", "这次会话失败了。")
	if ev.Err != nil && strings.TrimSpace(ev.Err.Error()) != "" {
		msg = UserText(a.Snapshot().Settings.Language, oneLine(ev.Err))
	}
	a.appendEntry(ev.Session, domain.Entry{
		At: a.now(), Kind: domain.EntryStatus, Text: msg,
	})
	sess := a.withSession(ev.Session, func(s *domain.Session) {
		s.Activity = ""
		if s.Status == domain.SessionClosed {
			return
		}
		s.Status = domain.SessionFailed
		s.Problem = msg
	})
	if sess.ID == "" || sess.Status == domain.SessionClosed {
		return
	}
	a.postFailure(sess)
	a.fireSessionTriggers("failed", sess.AgentID, sess)
	a.offerSpeech(a.agentName(sess.AgentID)+": "+msg, "")
}

func (a *App) onRenamed(ev AgentEvent) {
	title := strings.TrimSpace(ev.Entry.Text)
	if title == "" {
		return
	}
	a.withSession(ev.Session, func(s *domain.Session) {
		if strings.TrimSpace(s.Title) == "" {
			s.Title = titleFromPrompt(title)
		}
	})
}

func (a *App) finishSession(id domain.SessionID) {
	last := lastAgentText(a.Timeline(id))
	summary := a.summarizeText(a.ctx(), last)
	if summary == "" {
		summary = firstSentence(last)
	}
	if summary == "" {
		summary = "Done."
	}
	sess := a.withSession(id, func(s *domain.Session) {
		if s.Status == domain.SessionClosed || s.Status == domain.SessionFailed {
			return
		}
		s.Summary = summary
	})
	if sess.ID == "" || sess.Status == domain.SessionFailed || sess.Status == domain.SessionClosed {
		return
	}
	feedID := a.postSessionDone(sess)
	a.fireSessionTriggers("finished", sess.AgentID, sess)
	line := sessionReport(a.Snapshot().Settings.Language, a.agentName(sess.AgentID), summary)
	a.offerSpeech(line, feedID)
}

func (a *App) summarizeText(ctx context.Context, last string) string {
	last = strings.TrimSpace(last)
	if last == "" || a.deps.Brain == nil {
		return ""
	}
	ch, err := a.deps.Brain.Stream(ctx, []ChatMessage{
		{Role: "system", Content: "Summarize the outcome in at most 12 words. Reply with only the summary."},
		{Role: "user", Content: last},
	}, nil)
	if err != nil {
		return ""
	}
	var b strings.Builder
	for d := range ch {
		if d.Err != nil {
			return ""
		}
		b.WriteString(d.Text)
	}
	return clipWords(b.String(), 12)
}

func lastAgentText(tl []domain.Entry) string {
	for i := len(tl) - 1; i >= 0; i-- {
		if tl[i].Kind == domain.EntryAgent && strings.TrimSpace(tl[i].Text) != "" {
			return tl[i].Text
		}
	}
	return ""
}

func sessionReport(lang Language, agent, summary string) string {
	if lang == SimplifiedChinese {
		return agent + "：" + summary
	}
	return agent + ": " + summary
}

func permissionLine(lang Language, agent, title string) string {
	if title == "" {
		title = "a decision"
	}
	if lang == SimplifiedChinese {
		return agent + "需要你决定：" + title + "。"
	}
	return agent + " needs a decision: " + title + "."
}

func (a *App) failSession(id domain.SessionID, err error) {
	msg := UserText(a.Snapshot().Settings.Language, oneLine(err))
	if msg == "" {
		msg = Phrase(a.Snapshot().Settings.Language, "The session failed.", "这次会话失败了。")
	}
	sess := a.withSession(id, func(s *domain.Session) {
		s.Status = domain.SessionFailed
		s.Problem = msg
	})
	if sess.ID == "" {
		return
	}
	a.postFailure(sess)
	a.info("session failed", "session", id)
}

func (a *App) appendEntry(id domain.SessionID, e domain.Entry) bool {
	e = cloneEntry(e)
	if e.At.IsZero() {
		e.At = a.now()
	}
	a.regMu.Lock()
	tl := a.timelines[id]
	seq := 1
	for _, cur := range tl {
		if cur.Seq >= seq {
			seq = cur.Seq + 1
		}
	}
	var added bool
	var idx int
	tl, added, idx = mergeEntry(tl, e, seq)
	a.timelines[id] = tl
	var saved domain.Entry
	if idx >= 0 && idx < len(tl) {
		saved = cloneEntry(tl[idx])
	}
	a.regMu.Unlock()
	if a.deps.Store != nil && saved.Seq != 0 {
		if err := a.deps.Store.AppendEntry(id, saved); err != nil {
			a.warn("save entry", "err", err, "session", id)
		}
	}
	return added
}

func (a *App) noteAnswer(id domain.SessionID, requestID, name string) {
	a.regMu.Lock()
	tl := a.timelines[id]
	for i := len(tl) - 1; i >= 0; i-- {
		if tl[i].Kind == domain.EntryPermission && tl[i].Permission != nil && tl[i].Permission.ID == requestID {
			tl[i].Answer = name
			saved := cloneEntry(tl[i])
			a.timelines[id] = tl
			a.regMu.Unlock()
			if a.deps.Store != nil {
				_ = a.deps.Store.AppendEntry(id, saved)
			}
			return
		}
	}
	a.regMu.Unlock()
}

// activityFrom is the latest tool call still in flight, or the plan step
// in progress when nothing is in flight.
func activityFrom(tl []domain.Entry) string {
	for i := len(tl) - 1; i >= 0; i-- {
		e := tl[i]
		if e.Kind != domain.EntryTool || e.Tool == nil {
			continue
		}
		switch e.Tool.Status {
		case domain.ToolPending, domain.ToolInProgress:
			if t := strings.TrimSpace(e.Tool.Title); t != "" {
				return t
			}
		}
	}
	for i := len(tl) - 1; i >= 0; i-- {
		if tl[i].Kind != domain.EntryPlan {
			continue
		}
		for _, step := range tl[i].Plan {
			if step.Status == domain.PlanInProgress {
				if t := strings.TrimSpace(step.Text); t != "" {
					return t
				}
			}
		}
		return ""
	}
	return ""
}

func lastKind(tl []domain.Entry, kind domain.EntryKind) int {
	for i := len(tl) - 1; i >= 0; i-- {
		if tl[i].Kind == kind {
			return i
		}
	}
	return -1
}

// sameMessage reports whether next is the accumulated text of prev.
// A new message is a fresh string. A shorter snapshot only counts while
// that entry is still the latest row.
func sameMessage(prev, next string, adjacent bool) bool {
	if next == "" {
		return true
	}
	if next == prev || (prev != "" && strings.HasPrefix(next, prev)) {
		return true
	}
	return adjacent && strings.HasPrefix(prev, next)
}

// mergeEntry folds a streaming update into the timeline.
// added is true when a new row was appended. idx is the row that changed.
func mergeEntry(tl []domain.Entry, e domain.Entry, seq int) ([]domain.Entry, bool, int) {
	if e.Kind == domain.EntryTool && e.Tool != nil {
		for i := range tl {
			if tl[i].Kind == domain.EntryTool && tl[i].Tool != nil && tl[i].Tool.ID == e.Tool.ID {
				tl[i].Tool = cloneTool(e.Tool)
				tl[i].At = e.At
				if e.Text != "" {
					tl[i].Text = e.Text
				}
				return tl, false, i
			}
		}
	}
	if e.Kind == domain.EntryPlan && len(tl) > 0 && tl[len(tl)-1].Kind == domain.EntryPlan {
		e.Seq = tl[len(tl)-1].Seq
		tl[len(tl)-1] = e
		return tl, false, len(tl) - 1
	}
	if e.Kind == domain.EntryAgent || e.Kind == domain.EntryThought || e.Kind == domain.EntryUser {
		i := lastKind(tl, e.Kind)
		if i >= 0 && sameMessage(tl[i].Text, e.Text, i == len(tl)-1) {
			if e.Text == "" || e.Text == tl[i].Text || strings.HasPrefix(e.Text, tl[i].Text) {
				if e.Text != "" || tl[i].Text == "" {
					tl[i].Text = e.Text
				}
			}
			tl[i].At = e.At
			if e.By != "" {
				tl[i].By = e.By
			}
			return tl, false, i
		}
	}
	if e.Seq == 0 {
		e.Seq = seq
	}
	tl = append(tl, e)
	return tl, true, len(tl) - 1
}

func (a *App) insertSession(s domain.Session) {
	a.hub.update(func(st *State) {
		st.Sessions = append(st.Sessions, cloneSession(s))
		sortSessions(st.Sessions)
	})
	if a.deps.Store != nil {
		if err := a.deps.Store.SaveSession(s); err != nil {
			a.warn("save session", "err", err, "session", s.ID)
		}
	}
}

func (a *App) withSession(id domain.SessionID, fn func(*domain.Session)) domain.Session {
	var out domain.Session
	var ok bool
	now := a.now()
	a.hub.update(func(st *State) {
		for i := range st.Sessions {
			if st.Sessions[i].ID != id {
				continue
			}
			fn(&st.Sessions[i])
			st.Sessions[i].UpdatedAt = now
			out = cloneSession(st.Sessions[i])
			ok = true
			sortSessions(st.Sessions)
			return
		}
	})
	if ok && a.deps.Store != nil {
		if err := a.deps.Store.SaveSession(out); err != nil {
			a.warn("save session", "err", err, "session", id)
		}
	}
	return out
}

func (a *App) session(id domain.SessionID) (domain.Session, bool) {
	for _, s := range a.Snapshot().Sessions {
		if s.ID == id {
			return s, true
		}
	}
	return domain.Session{}, false
}

func (a *App) lookupAgent(id domain.AgentID) (domain.Agent, bool) {
	key := strings.ToLower(strings.TrimSpace(string(id)))
	for _, ag := range a.Snapshot().Agents {
		if strings.ToLower(string(ag.ID)) == key || strings.ToLower(ag.Name) == key {
			return ag, true
		}
	}
	return domain.Agent{}, false
}

func (a *App) isLive(id domain.SessionID) bool {
	a.regMu.Lock()
	defer a.regMu.Unlock()
	return a.live[id]
}

func (a *App) markLive(id domain.SessionID, on bool) {
	a.regMu.Lock()
	defer a.regMu.Unlock()
	if on {
		a.live[id] = true
		return
	}
	delete(a.live, id)
}

// spokenAsk is the permission request Orb is currently saying.
type spokenAsk struct {
	session domain.SessionID
	request string
}

func (a *App) armSpeakingAsk(session domain.SessionID, request string) {
	a.askMu.Lock()
	a.speakingAsk = &spokenAsk{session: session, request: request}
	a.askMu.Unlock()
}

func (a *App) clearSpeakingAsk(session domain.SessionID, request string) {
	a.askMu.Lock()
	if a.speakingAsk != nil && a.speakingAsk.session == session && a.speakingAsk.request == request {
		a.speakingAsk = nil
	}
	a.askMu.Unlock()
}

// rejectBargePermission answers the permission Orb is speaking with reject_once.
// A backchannel does not call it. allow_always and reject_always are never selected.
// Without a reject_once option the request stays pending.
func (a *App) rejectBargePermission() {
	a.askMu.Lock()
	ask := a.speakingAsk
	a.speakingAsk = nil
	a.askMu.Unlock()
	if ask == nil {
		return
	}
	sess, ok := a.session(ask.session)
	if !ok || sess.Pending == nil || sess.Pending.ID != ask.request {
		return
	}
	opt, ok := rejectOnceOption(sess.Pending.Options)
	if !ok {
		return
	}
	if err := a.Answer(ask.session, ask.request, opt.ID); err != nil {
		a.warn("barge-in permission", "err", err, "session", ask.session)
	}
}

func rejectOnceOption(opts []domain.PermissionOption) (domain.PermissionOption, bool) {
	for _, o := range opts {
		if o.Kind == domain.RejectOnce {
			return o, true
		}
	}
	return domain.PermissionOption{}, false
}

func optionForChoice(opts []domain.PermissionOption, choice string) (domain.PermissionOption, bool) {
	var want domain.PermissionOptionKind
	switch strings.ToLower(strings.TrimSpace(choice)) {
	case "allow_once", "allow":
		want = domain.AllowOnce
	case "allow_always", "always":
		want = domain.AllowAlways
	case "reject", "reject_once", "no":
		want = domain.RejectOnce
	default:
		return domain.PermissionOption{}, false
	}
	for _, o := range opts {
		if o.Kind == want {
			return o, true
		}
	}
	if want == domain.RejectOnce {
		for _, o := range opts {
			if o.Kind == domain.RejectAlways {
				return o, true
			}
		}
	}
	return domain.PermissionOption{}, false
}
