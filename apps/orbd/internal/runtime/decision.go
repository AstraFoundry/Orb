package runtime

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	contract "orb.local/core/surface"
	"orb.local/core/task"
	"orb.local/orbd/infrastructure/surface"
)

const goalAllowFor = 6 * time.Hour

// permissionSink answers a live permission request.
type permissionSink interface {
	RespondPermission(ctx context.Context, id task.ID, permissionID string, grant task.Grant) error
}

// decisions triages a branch permission before the user sees it, and keeps
// the one that still needs an answer as a comment on the goal (ADR 014).
type decisions struct {
	book     *surface.GoalBook
	store    *surface.Store
	tasks    permissionSink
	approval func() application.ApprovalPolicy
	language func() application.Language
	now      func() time.Time
	log      *slog.Logger

	mu        sync.Mutex
	open      map[task.ID]*pendingAsk
	settling  map[string]bool
	goalAllow map[domain.GoalID]scopedGrant
	notices   []domain.FeedItem
}

type scopedGrant struct {
	until time.Time
	scope int64
}
type pendingAsk struct {
	scope     int64
	taskID    task.ID
	permID    string
	goal      domain.GoalID
	target    surface.Target
	commentID string
	session   domain.SessionID
	notice    domain.FeedID
	ask       domain.CommentAsk
}

func newDecisions(book *surface.GoalBook, store *surface.Store, tasks permissionSink) *decisions {
	return &decisions{
		book: book, store: store, tasks: tasks,
		approval:  func() application.ApprovalPolicy { return application.AskAlways },
		language:  func() application.Language { return application.English },
		now:       time.Now,
		open:      map[task.ID]*pendingAsk{},
		settling:  map[string]bool{},
		goalAllow: map[domain.GoalID]scopedGrant{},
	}
}

// Handle triages a task event. skip is true when the event's permission was
// allowed here and the branch should not be shown as waiting. The returned
// event carries a plain question as the permission title when the user still
// has to answer.
func (d *decisions) Handle(ctx context.Context, ev task.Event) (task.Event, bool) {
	if d == nil || d.store == nil || d.tasks == nil {
		return ev, false
	}
	d.onClear(ctx, ev)
	if ev.Task.Permission != nil {
		return d.onPermission(ctx, ev)
	}
	return ev, false
}

func (d *decisions) onPermission(ctx context.Context, ev task.Event) (task.Event, bool) {
	perm := ev.Task.Permission
	session := sessionOf(ev)
	if session == "" || perm.ID == "" || ev.Task.ID == "" {
		return ev, false
	}
	goal, branch, ok := d.sessionGoal(ctx, session)
	if !ok {
		return ev, false
	}
	if !d.beginAsk(ev.Task.ID, perm.ID) {
		return withQuestion(ev, d.question(perm)), false
	}
	defer d.markSettling(perm.ID, false)
	if d.auto(goal.ID, perm) {
		err := d.tasks.RespondPermission(ctx, ev.Task.ID, perm.ID, task.GrantOnce)
		if err == nil {
			d.noteAllowed(goal, branch, domain.SessionID(session), perm)
			return ev, true
		}
		d.warn("allow permission", err)
	}
	pending, err := d.raise(goal, branch, domain.SessionID(session), ev.Task.ID, perm)
	if err != nil {
		d.warn("decision comment", err)
		return withQuestion(ev, d.question(perm)), false
	}
	d.mu.Lock()
	d.open[ev.Task.ID] = pending
	d.notices = append(d.notices, d.notice(pending, perm))
	d.mu.Unlock()
	return withQuestion(ev, d.question(perm)), false
}

func (d *decisions) onClear(ctx context.Context, ev task.Event) {
	d.mu.Lock()
	pending := d.open[ev.Task.ID]
	if pending == nil {
		d.mu.Unlock()
		return
	}
	if ev.Task.Permission != nil && ev.Task.Permission.ID == pending.permID {
		d.mu.Unlock()
		return
	}
	if d.settling[pending.permID] {
		d.mu.Unlock()
		return
	}
	grant := ev.Grant
	if ev.ResolvedPermissionID != "" && ev.ResolvedPermissionID != pending.permID {
		d.mu.Unlock()
		return
	}
	if grant == "" {
		pending.ask.Expired = true
		delete(d.open, ev.Task.ID)
		d.removeNotice(pending.notice)
		ask := pending.ask
		d.mu.Unlock()
		_ = d.store.SetCommentAsk(pending.target, pending.commentID, &ask)
		return
	}
	delete(d.open, ev.Task.ID)
	d.removeNotice(pending.notice)
	d.mu.Unlock()
	value := "allow-once"
	if grant == task.GrantAlways {
		value = "allow-always"
		d.rememberGoal(pending)
	}
	if grant == task.GrantReject {
		value = "reject"
	}
	pending.ask.Answered = value
	_ = d.store.SetCommentAsk(pending.target, pending.commentID, &pending.ask)
	d.reply(pending, voiceNote(d.lang(), grant != task.GrantReject))
	_ = ctx
}

// Answer settles a tapped option on a decision comment.
func (d *decisions) Answer(ctx context.Context, target surface.Target, askID, value string) (bool, error) {
	if d == nil {
		return false, nil
	}
	pending, ok := d.byAsk(target, askID)
	if !ok {
		return false, nil
	}
	mapped, grant, always, ok := mapChoice(value)
	if !ok {
		return true, errors.New("that choice is not one of the options")
	}
	if always && (pending.scope < 0 || pending.scope != d.scope(pending.goal)) {
		return true, contract.ErrConflict
	}
	err := d.settle(ctx, pending, grant, mapped, outcomeText(d.lang(), mapped))
	if err == nil && always {
		d.rememberGoal(pending)
	}
	return true, err
}

// Words settles a reply in the decision's thread when it clearly is the answer.
// Otherwise the reply stays steering for the superagent.
func (d *decisions) Words(ctx context.Context, target surface.Target, parentID, text string) (bool, error) {
	if d == nil || parentID == "" {
		return false, nil
	}
	pending, ok := d.byComment(target, parentID)
	if !ok {
		return false, nil
	}
	value, ok := task.PermissionWords(text)
	if !ok {
		return false, nil
	}
	mapped, grant, always, ok := mapChoice(value)
	if !ok {
		return false, nil
	}
	if always && (pending.scope < 0 || pending.scope != d.scope(pending.goal)) {
		return true, contract.ErrConflict
	}
	err := d.settle(ctx, pending, grant, mapped, outcomeText(d.lang(), mapped))
	if err == nil && always {
		d.rememberGoal(pending)
	}
	return true, err
}

// Notices are Home cards for goal decisions. They carry the branch session so
// the card opens the goal, and they are not feed posts.
func (d *decisions) Notices() []domain.FeedItem {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]domain.FeedItem(nil), d.notices...)
}

// Dismiss drops a Home card. The decision comment stays until it is answered.
func (d *decisions) Dismiss(id domain.FeedID) {
	if d == nil || id == "" {
		return
	}
	d.mu.Lock()
	d.removeNotice(id)
	d.mu.Unlock()
}

// skipFeedPost keeps a goal-branch needs-you item from becoming a Feed
// decision post. Home still shows the item, and the card opens the goal.
func (d *decisions) skipFeedPost(ctx context.Context, item domain.FeedItem) bool {
	if d == nil || item.Kind != domain.FeedNeedsYou || item.SessionID == "" {
		return false
	}
	_, _, ok := d.sessionGoal(ctx, string(item.SessionID))
	return ok
}

func (d *decisions) settle(ctx context.Context, pending *pendingAsk, grant task.Grant, value, note string) error {
	d.markSettling(pending.permID, true)
	err := d.tasks.RespondPermission(ctx, pending.taskID, pending.permID, grant)
	defer d.markSettling(pending.permID, false)
	if err != nil {
		return err
	}
	d.mu.Lock()
	if d.open[pending.taskID] == pending {
		delete(d.open, pending.taskID)
	}
	d.removeNotice(pending.notice)
	d.mu.Unlock()
	pending.ask.Answered = value
	if err := d.store.SetCommentAsk(pending.target, pending.commentID, &pending.ask); err != nil {
		return err
	}
	d.reply(pending, note)
	return nil
}

func (d *decisions) raise(goal domain.Goal, branch domain.GoalTask, session domain.SessionID, id task.ID, perm *task.Permission) (*pendingAsk, error) {
	body, _, literal, safe := describe(d.lang(), perm)
	ask := domain.CommentAsk{
		ID:      perm.ID,
		Detail:  literal,
		Options: decisionOptions(d.lang()),
	}
	if safe {
		ask.Recommended = "allow-once"
	}
	commentID := "d-" + sanitizePerm(perm.ID)
	comment := domain.FeedComment{
		ID: commentID, AgentID: branch.AgentID, Role: domain.CommentExecutor, Text: body,
		EvidenceRefs: []domain.EvidenceRef{{
			GoalID: goal.ID, SessionID: session, EntryStart: 0, EntryEnd: 0,
		}},
		Ask: &ask,
	}
	target := surface.Target{Kind: contract.Goal, ID: string(goal.ID)}
	if err := d.addComment(target, comment, contract.AddCommentOptions{CardID: string(branch.ID)}); err != nil {
		return nil, err
	}
	return &pendingAsk{
		scope: d.scope(goal.ID), taskID: id, permID: perm.ID, goal: goal.ID, target: target,
		commentID: commentID, session: session, notice: domain.FeedID("goalperm:" + perm.ID),
		ask: ask,
	}, nil
}

func (d *decisions) noteAllowed(goal domain.Goal, branch domain.GoalTask, session domain.SessionID, perm *task.Permission) {
	lang := d.lang()
	_, shown, _, readOnly := describe(lang, perm)
	text := allowedNote(lang, perm.Kind, shown, readOnly)
	target := surface.Target{Kind: contract.Goal, ID: string(goal.ID)}
	_ = d.addComment(target, domain.FeedComment{
		ID: "d-" + sanitizePerm(perm.ID) + "-allowed", AgentID: branch.AgentID, Role: domain.CommentExecutor,
		Text: text,
		EvidenceRefs: []domain.EvidenceRef{{
			GoalID: goal.ID, SessionID: session, EntryStart: 0, EntryEnd: 0,
		}},
	}, contract.AddCommentOptions{CardID: string(branch.ID)})
}

func (d *decisions) reply(pending *pendingAsk, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	_ = d.addComment(pending.target, domain.FeedComment{
		ID: pending.commentID + "-done", ParentID: pending.commentID, Role: domain.CommentExecutor, Text: text,
	}, contract.AddCommentOptions{UserTriggered: true})
}

func (d *decisions) addComment(target surface.Target, comment domain.FeedComment, opts contract.AddCommentOptions) error {
	_, err := d.store.AddComment(target, comment, opts)
	if err == nil || errors.Is(err, contract.ErrConflict) {
		return nil
	}
	if len(comment.EvidenceRefs) == 0 {
		return err
	}
	comment.EvidenceRefs = nil
	_, err = d.store.AddComment(target, comment, opts)
	if errors.Is(err, contract.ErrConflict) {
		return nil
	}
	return err
}

func (d *decisions) notice(pending *pendingAsk, perm *task.Permission) domain.FeedItem {
	question := d.question(perm)
	_, _, literal, _ := describe(d.lang(), perm)
	return domain.FeedItem{
		ID: pending.notice, Kind: domain.FeedNeedsYou, Title: question, Body: literal,
		SessionID: pending.session, Urgent: true, CreatedAt: d.clock(),
	}
}

func (d *decisions) question(perm *task.Permission) string {
	return permissionQuestion(d.lang(), perm)
}

func (d *decisions) auto(goal domain.GoalID, perm *task.Permission) bool {
	if d.goalAllowed(goal) {
		return true
	}
	if d.policy() != application.AllowReads {
		return false
	}
	return task.ReadOnly(perm.Kind, perm.Title, perm.Detail)
}

func (d *decisions) scope(id domain.GoalID) int64 {
	detail, err := d.store.Detail(surface.Target{Kind: contract.Goal, ID: string(id)})
	if err != nil {
		return -1
	}
	if detail.Board == nil {
		return 0
	}
	return detail.Board.Fields["scope"]
}

func (d *decisions) goalAllowed(id domain.GoalID) bool {
	scope := d.scope(id)
	d.mu.Lock()
	defer d.mu.Unlock()
	until, ok := d.goalAllow[id]
	if !ok {
		return false
	}
	if scope < 0 || scope != until.scope || !d.clock().Before(until.until) {
		delete(d.goalAllow, id)
		return false
	}
	return true
}

func (d *decisions) rememberGoal(p *pendingAsk) {
	d.mu.Lock()
	d.goalAllow[p.goal] = scopedGrant{d.clock().Add(goalAllowFor), p.scope}
	d.mu.Unlock()
}

func (d *decisions) beginAsk(id task.ID, permID string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	pending := d.open[id]
	if d.settling[permID] || (pending != nil && pending.permID == permID) {
		return false
	}
	d.settling[permID] = true
	return true
}

func (d *decisions) byAsk(target surface.Target, askID string) (*pendingAsk, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, pending := range d.open {
		if pending.ask.ID == askID && pending.target == target {
			return pending, true
		}
	}
	return nil, false
}

func (d *decisions) byComment(target surface.Target, commentID string) (*pendingAsk, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, pending := range d.open {
		if pending.commentID == commentID && pending.target == target {
			return pending, true
		}
	}
	return nil, false
}

func (d *decisions) markSettling(id string, on bool) {
	d.mu.Lock()
	if on {
		d.settling[id] = true
	} else {
		delete(d.settling, id)
	}
	d.mu.Unlock()
}

func (d *decisions) removeNotice(id domain.FeedID) {
	next := d.notices[:0]
	for _, item := range d.notices {
		if item.ID != id {
			next = append(next, item)
		}
	}
	d.notices = next
}

func (d *decisions) sessionGoal(ctx context.Context, session string) (domain.Goal, domain.GoalTask, bool) {
	if d.book == nil || session == "" {
		return domain.Goal{}, domain.GoalTask{}, false
	}
	goals, err := d.book.ListActive(ctx, owner)
	if err != nil {
		return domain.Goal{}, domain.GoalTask{}, false
	}
	for _, goal := range goals {
		for _, branch := range goal.Tasks {
			if string(branch.SessionID) == session {
				return goal, branch, true
			}
		}
	}
	return domain.Goal{}, domain.GoalTask{}, false
}

func (d *decisions) policy() application.ApprovalPolicy {
	if d.approval == nil {
		return application.AskAlways
	}
	return d.approval()
}

func (d *decisions) lang() application.Language {
	if d.language == nil {
		return application.English
	}
	if d.language() == application.SimplifiedChinese {
		return application.SimplifiedChinese
	}
	return application.English
}

func (d *decisions) clock() time.Time {
	if d.now == nil {
		return time.Now().UTC()
	}
	return d.now().UTC()
}

func (d *decisions) warn(msg string, err error) {
	if d.log != nil && err != nil {
		d.log.Warn(msg, "err", err)
	}
}

func sessionOf(ev task.Event) string {
	if ev.Task.Permission != nil && ev.Task.Permission.SessionID != "" {
		return ev.Task.Permission.SessionID
	}
	for _, id := range ev.Task.Sessions {
		if strings.TrimSpace(id) != "" {
			return id
		}
	}
	return ""
}

func withQuestion(ev task.Event, question string) task.Event {
	if ev.Task.Permission == nil || strings.TrimSpace(question) == "" {
		return ev
	}
	perm := *ev.Task.Permission
	perm.Title = question
	ev.Task.Permission = &perm
	return ev
}

func mapChoice(value string) (mapped string, grant task.Grant, always bool, ok bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "allow-once", "allow_once", "once":
		return "allow-once", task.GrantOnce, false, true
	case "allow-always", "allow_always", "always":
		return "allow-always", task.GrantOnce, true, true
	case "reject", "reject_once", "no":
		return "reject", task.GrantReject, false, true
	default:
		return "", "", false, false
	}
}

func sanitizePerm(id string) string {
	var b strings.Builder
	for _, r := range id {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "perm"
	}
	return b.String()
}

func describe(lang application.Language, perm *task.Permission) (body, shown, literal string, safe bool) {
	literal = strings.TrimSpace(perm.Detail)
	if literal == "" {
		literal = strings.TrimSpace(perm.Title)
	}
	kind := strings.ToLower(strings.TrimSpace(perm.Kind))
	safe = task.ReadOnly(perm.Kind, perm.Title, perm.Detail)
	zh := lang == application.SimplifiedChinese
	switch kind {
	case "read":
		shown = clipShow(literal)
		if zh {
			return "这个分支想读取 `" + shown + "`。", shown, literal, safe
		}
		return "This branch wants to read `" + shown + "`.", shown, literal, safe
	case "search":
		shown = clipShow(literal)
		if zh {
			return "这个分支想搜索 `" + shown + "`。", shown, literal, safe
		}
		return "This branch wants to search `" + shown + "`.", shown, literal, safe
	case "fetch":
		shown = clipShow(literal)
		if zh {
			return "这个分支想打开 `" + shown + "`。", shown, literal, safe
		}
		return "This branch wants to open `" + shown + "`.", shown, literal, safe
	default:
		shown, intent := task.NotableCommand(literal)
		if shown == "" {
			shown = clipShow(literal)
		}
		return runCopy(zh, shown, intent), shown, literal, safe
	}
}

func permissionQuestion(lang application.Language, perm *task.Permission) string {
	_, shown, _, _ := describe(lang, perm)
	zh := lang == application.SimplifiedChinese
	kind := strings.ToLower(strings.TrimSpace(perm.Kind))
	switch kind {
	case "read":
		if zh {
			return "想读取 " + shown
		}
		return "Wants to read " + shown
	case "search":
		if zh {
			return "想搜索 " + shown
		}
		return "Wants to search " + shown
	case "fetch":
		if zh {
			return "想打开 " + shown
		}
		return "Wants to open " + shown
	default:
		_, intent := task.NotableCommand(firstText(perm.Detail, perm.Title))
		if zh {
			switch intent {
			case "version":
				return "想运行 " + shown + " 查看版本"
			case "help":
				return "想运行 " + shown + " 查看帮助"
			default:
				return "想运行 " + shown
			}
		}
		switch intent {
		case "version":
			return "Wants to run " + shown + " to check the version"
		case "help":
			return "Wants to run " + shown + " to see the help"
		default:
			return "Wants to run " + shown
		}
	}
}

func runCopy(zh bool, shown, intent string) string {
	if zh {
		switch intent {
		case "version":
			return "这个分支想运行 `" + shown + "`，用来查看版本。"
		case "help":
			return "这个分支想运行 `" + shown + "`，用来查看帮助。"
		default:
			return "这个分支想运行 `" + shown + "`。"
		}
	}
	switch intent {
	case "version":
		return "This branch wants to run `" + shown + "` to check the version."
	case "help":
		return "This branch wants to run `" + shown + "` to see the help."
	default:
		return "This branch wants to run `" + shown + "`."
	}
}

func allowedNote(lang application.Language, kind, shown string, readOnly bool) string {
	if !readOnly {
		return application.Phrase(lang, "Allowed under this goal’s permission", "已按此目标的授权允许操作") + " `" + shown + "`"
	}
	zh := lang == application.SimplifiedChinese
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "execute", "other", "":
		if zh {
			return "已允许只读命令：`" + shown + "`"
		}
		return "Allowed the read-only command `" + shown + "`."
	default:
		if zh {
			return "已允许只读：`" + shown + "`"
		}
		return "Allowed the read `" + shown + "`."
	}
}

func decisionOptions(lang application.Language) []domain.CommentReply {
	once, always, reject := "Allow once", "Always for this goal", "Don't"
	if lang == application.SimplifiedChinese {
		once, always, reject = "允许一次", "这个目标始终允许", "别跑"
	}
	return []domain.CommentReply{
		{Value: "allow-once", Label: once, Kind: "allow-once"},
		{Value: "allow-always", Label: always, Kind: "allow-always"},
		{Value: "reject", Label: reject, Kind: "reject"},
	}
}

func outcomeText(lang application.Language, value string) string {
	zh := lang == application.SimplifiedChinese
	switch value {
	case "allow-always":
		if zh {
			return "好，这个目标里都会允许。"
		}
		return "Allowed for this goal."
	case "reject":
		if zh {
			return "好，不跑了。"
		}
		return "Won't run it."
	default:
		if zh {
			return "好，已允许一次。"
		}
		return "Allowed once."
	}
}

func voiceNote(lang application.Language, allow bool) string {
	zh := lang == application.SimplifiedChinese
	switch {
	case allow && zh:
		return "你在对话里允许了。"
	case allow:
		return "You allowed it in the conversation."
	case zh:
		return "你在对话里拒绝了。"
	default:
		return "You declined it in the conversation."
	}
}

func clipShow(s string) string {
	rs := []rune(strings.TrimSpace(s))
	if len(rs) > 80 {
		return string(rs[:80]) + "…"
	}
	return string(rs)
}

func firstText(detail, title string) string {
	if strings.TrimSpace(detail) != "" {
		return detail
	}
	return title
}
