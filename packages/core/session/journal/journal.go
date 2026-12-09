// Package journal projects a gateway session into the timeline the Goals
// page reads.
//
// Durability follows Qwen Live Harness's SessionJournal
// (server/src/session/session-journal.mjs): one journal per session, a
// monotonic sequence, and retention that keeps the newest records so a
// restart reloads the same session. That journal appends every raw event.
// This one stores the projection instead. In-place agent text and tool rows
// follow application.mergeEntry, because EvText is already the accumulated
// message and the UI updates one entry per turn.
package journal

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"orb.local/core/domain"
	"orb.local/core/gateway"
)

const (
	// maxEntries is the newest timeline rows kept for one session.
	maxEntries = 400
	// maxText matches agent.limit(..., 12000) for accumulated message text.
	maxText = 12000
	// flushEvery is the fastest a streaming session bumps UpdatedAt.
	// Four snapshots a second is the ceiling; a turn's final state skips the wait.
	flushEvery = 250 * time.Millisecond
)

// Store persists the projected session and its timeline. Save replaces one
// session atomically. Load returns every stored session.
type Store interface {
	LoadBranchJournals(context.Context) ([]domain.Session, map[domain.SessionID][]domain.Entry, error)
	SaveBranchJournal(context.Context, domain.Session, []domain.Entry) error
}

// Clock is the time source. Tests supply one whose After waits for Advance.
type Clock interface {
	Now() time.Time
	After(time.Duration) <-chan time.Time
}

// Config opens a book. A nil Store keeps the journal in memory.
type Config struct {
	Store   Store
	Log     *slog.Logger
	Clock   Clock
	OnFlush func()
}

// Book is the branch-session journal. Timeline and Sessions are safe to
// call while events arrive.
type Book struct {
	store   Store
	log     *slog.Logger
	clock   Clock
	onFlush func()

	mu       sync.Mutex
	closed   bool
	done     chan struct{}
	sessions map[domain.SessionID]*record
	order    []domain.SessionID
	pending  map[string][]queued
}

type queued struct {
	agent string
	work  gateway.Work
}

type record struct {
	session   domain.Session
	entries   []domain.Entry
	nextSeq   int
	dirty     bool
	nextFlush time.Time
	waiting   bool
	waitGen   int
}

type snapshot struct {
	session domain.Session
	entries []domain.Entry
}

// Open loads a book from store. A nil store starts empty.
func Open(ctx context.Context, cfg Config) (*Book, error) {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	clock := cfg.Clock
	if clock == nil {
		clock = wallClock{}
	}
	b := &Book{
		store: cfg.Store, log: log, clock: clock, onFlush: cfg.OnFlush,
		done: make(chan struct{}), sessions: map[domain.SessionID]*record{}, pending: map[string][]queued{},
	}
	if cfg.Store == nil {
		return b, nil
	}
	sessions, entries, err := cfg.Store.LoadBranchJournals(ctx)
	if err != nil {
		return nil, err
	}
	for _, sess := range sessions {
		if sess.ID == "" {
			continue
		}
		rows := entries[sess.ID]
		rec := &record{session: cloneSession(sess), entries: cloneEntries(rows)}
		for _, row := range rec.entries {
			if row.Seq > rec.nextSeq {
				rec.nextSeq = row.Seq
			}
		}
		b.sessions[sess.ID] = rec
		b.order = append(b.order, sess.ID)
	}
	return b, nil
}

// SetOnFlush registers the snapshot signal. The engine sets it once the
// composition root exists. Nil disables the signal; saves still run.
func (b *Book) SetOnFlush(fn func()) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.onFlush = fn
	b.mu.Unlock()
}

// Bind subscribes to the gateway. The registry already subscribes to each
// port once and forwards the events, so one subscription here sees every port.
func (b *Book) Bind(g gateway.Gateway) (unsubscribe func()) {
	if b == nil || g == nil {
		return func() {}
	}
	return g.Subscribe(b.Apply)
}

// Note records an instruction Orb submitted or steered. The row is written
// before the port runs, so it is the first entry of the turn. A submit that
// has not chosen a session yet waits for the first event that names one.
func (b *Book) Note(agent string, work gateway.Work) {
	if b == nil {
		return
	}
	work.Instruction = strings.TrimSpace(work.Instruction)
	if work.Instruction == "" {
		return
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	if work.SessionID == "" {
		if work.TaskID != "" {
			b.pending[work.TaskID] = append(b.pending[work.TaskID], queued{agent: agent, work: work})
		}
		b.mu.Unlock()
		return
	}
	id := domain.SessionID(work.SessionID)
	b.noteLocked(id, agent, work, b.now())
	b.mu.Unlock()
	b.signal(id, true)
}

// Apply folds one gateway event into the session. Streaming text, thoughts,
// tool updates, and plans coalesce; a turn's final state is published at once.
func (b *Book) Apply(ev gateway.Event) {
	if b == nil || ev.SessionID == "" {
		return
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	id := domain.SessionID(ev.SessionID)
	changed, immediate := b.applyLocked(ev)
	b.mu.Unlock()
	if changed {
		b.signal(id, immediate)
	}
}

// Timeline returns the session's entries, oldest first. Nil when the book
// has nothing for id.
func (b *Book) Timeline(id domain.SessionID) []domain.Entry {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	rec := b.sessions[id]
	if rec == nil || len(rec.entries) == 0 {
		return nil
	}
	return cloneEntries(rec.entries)
}

// Sessions returns the projected rows. UpdatedAt moves only when a snapshot
// is published, so a burst of text chunks does not look like a new timeline.
func (b *Book) Sessions() []domain.Session {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]domain.Session, 0, len(b.order))
	for _, id := range b.order {
		rec := b.sessions[id]
		if rec == nil {
			continue
		}
		out = append(out, cloneSession(rec.session))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out
}

// Close stops timers and writes any session still waiting out its window.
func (b *Book) Close() {
	if b == nil {
		return
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	close(b.done)
	now := b.now()
	var snaps []snapshot
	for _, id := range b.order {
		rec := b.sessions[id]
		if rec == nil || !rec.dirty {
			continue
		}
		rec.waiting = false
		rec.waitGen++
		snaps = append(snaps, rec.publish(now))
	}
	b.mu.Unlock()
	for _, snap := range snaps {
		b.persist(snap)
	}
}

func (b *Book) applyLocked(ev gateway.Event) (changed, immediate bool) {
	attached := b.attachPending(ev)
	at := ev.At
	if at.IsZero() {
		at = b.now()
	}
	id := domain.SessionID(ev.SessionID)
	rec := b.ensure(id, ev.Agent, at)
	switch ev.Kind {
	case gateway.EvText:
		return b.agentText(rec, ev, at) || attached, attached
	case gateway.EvThought:
		return b.thought(rec, ev, at) || attached, attached
	case gateway.EvTool:
		return b.tool(rec, ev, at) || attached, attached
	case gateway.EvPlan:
		return b.plan(rec, ev, at) || attached, attached
	case gateway.EvSession:
		return rec.dirty || attached, true
	case gateway.EvDelegated, gateway.EvFinalizing:
		return rec.markWorking() || attached, true
	case gateway.EvPermission, gateway.EvInput:
		return b.ask(rec, ev, at) || attached, true
	case gateway.EvPermissionResolved, gateway.EvInputResolved:
		return b.resolve(rec, ev, at) || attached, true
	case gateway.EvTurnEnded:
		return b.endTurn(rec, ev, at), true
	case gateway.EvFailed:
		return b.fail(rec, ev, at), true
	case gateway.EvRenamed:
		title := clip(strings.TrimSpace(ev.Text), 80)
		if title == "" || title == rec.session.Title {
			return attached, attached
		}
		rec.session.Title = title
		rec.dirty = true
		return true, true
	default:
		return attached, attached
	}
}

func (b *Book) attachPending(ev gateway.Event) bool {
	if ev.TaskID == "" {
		return false
	}
	queued := b.pending[ev.TaskID]
	if len(queued) == 0 {
		return false
	}
	delete(b.pending, ev.TaskID)
	at := ev.At
	if at.IsZero() {
		at = b.now()
	}
	for _, item := range queued {
		agent := item.agent
		if agent == "" {
			agent = ev.Agent
		}
		b.noteLocked(domain.SessionID(ev.SessionID), agent, item.work, at)
	}
	return true
}

func (b *Book) noteLocked(id domain.SessionID, agent string, work gateway.Work, at time.Time) {
	rec := b.ensure(id, agent, at)
	fresh := len(rec.entries) == 0
	rec.add(domain.Entry{
		At: at, Kind: domain.EntryUser, Text: limit(work.Instruction, maxText), By: "orb",
	})
	if rec.session.Title == "" {
		rec.session.Title = titleFrom(work.Instruction)
	}
	if agent != "" {
		rec.session.AgentID = domain.AgentID(agent)
	}
	if fresh {
		rec.session.Status = domain.SessionStarting
		return
	}
	if rec.session.Status != domain.SessionWaiting {
		rec.session.Status = domain.SessionWorking
		rec.session.Problem = ""
		rec.session.Pending = nil
		rec.session.Activity = ""
	}
}

func (b *Book) agentText(rec *record, ev gateway.Event, at time.Time) bool {
	text := limit(ev.Text, maxText)
	if strings.TrimSpace(text) == "" {
		return false
	}
	if idx := agentEntry(rec.entries); idx >= 0 {
		if rec.entries[idx].Text == text {
			return false
		}
		rec.entries[idx].Text = text
		rec.entries[idx].At = at
		rec.dirty = true
		rec.markWorking()
		return true
	}
	rec.add(domain.Entry{At: at, Kind: domain.EntryAgent, Text: text})
	rec.markWorking()
	return true
}

func (b *Book) thought(rec *record, ev gateway.Event, at time.Time) bool {
	text := limit(strings.TrimSpace(ev.Text), maxText)
	if n := len(rec.entries); n > 0 && rec.entries[n-1].Kind == domain.EntryThought {
		if text == "" || rec.entries[n-1].Text == text {
			return rec.noteThought()
		}
		rec.entries[n-1].Text = text
		rec.entries[n-1].At = at
	} else {
		rec.add(domain.Entry{At: at, Kind: domain.EntryThought, Text: text})
	}
	rec.noteThought()
	return true
}

func (rec *record) noteThought() bool {
	if rec.session.Status == domain.SessionWaiting {
		return false
	}
	changed := rec.markWorking()
	if rec.session.Activity != "" {
		rec.session.Activity = ""
		rec.dirty = true
		changed = true
	}
	return changed
}

func (b *Book) tool(rec *record, ev gateway.Event, at time.Time) bool {
	next := domain.ToolCall{
		ID: ev.ToolID, Title: clip(ev.ToolTitle, 160), Kind: strings.TrimSpace(ev.ToolKind),
		Status: toolStatus(ev.ToolState, ""), Diffs: mapDiffs(ev.Diffs),
	}
	if idx := findTool(rec.entries, next.ID, next.Title); idx >= 0 {
		prev := rec.entries[idx].Tool
		if next.Title == "" && prev != nil {
			next.Title = prev.Title
		}
		if next.Kind == "" && prev != nil {
			next.Kind = prev.Kind
		}
		if strings.TrimSpace(ev.ToolState) == "" && prev != nil {
			next.Status = prev.Status
		} else {
			prevStatus := domain.ToolStatus("")
			if prev != nil {
				prevStatus = prev.Status
			}
			next.Status = toolStatus(ev.ToolState, prevStatus)
		}
		if len(next.Diffs) == 0 && prev != nil {
			next.Diffs = append([]domain.FileDiff(nil), prev.Diffs...)
		}
		if prev != nil && sameTool(*prev, next) {
			return false
		}
		rec.entries[idx].Tool = cloneTool(&next)
		rec.entries[idx].At = at
		rec.dirty = true
	} else {
		rec.add(domain.Entry{At: at, Kind: domain.EntryTool, Tool: cloneTool(&next)})
	}
	if rec.session.Status != domain.SessionWaiting {
		rec.markWorking()
	}
	rec.refreshActivity()
	return true
}

func (b *Book) plan(rec *record, ev gateway.Event, at time.Time) bool {
	_ = at
	steps := make([]domain.PlanStep, 0, len(ev.Plan))
	for _, step := range ev.Plan {
		text := clip(step.Text, 160)
		if text == "" {
			continue
		}
		steps = append(steps, domain.PlanStep{Text: text, Status: planStatus(step.Status)})
	}
	if samePlan(rec.session.Plan, steps) {
		return false
	}
	rec.session.Plan = steps
	rec.dirty = true
	if rec.session.Status != domain.SessionWaiting {
		rec.markWorking()
	}
	rec.refreshActivity()
	return true
}

func (b *Book) ask(rec *record, ev gateway.Event, at time.Time) bool {
	req := permissionOf(ev, at)
	if req.ID == "" {
		return false
	}
	if idx := findPermission(rec.entries, req.ID); idx >= 0 {
		rec.entries[idx].Permission = clonePermission(&req)
		rec.entries[idx].At = at
	} else {
		rec.add(domain.Entry{At: at, Kind: domain.EntryPermission, Permission: clonePermission(&req)})
	}
	rec.session.Status = domain.SessionWaiting
	rec.session.Pending = clonePermission(&req)
	rec.session.Activity = clip(req.Title, 160)
	rec.dirty = true
	return true
}

func (b *Book) resolve(rec *record, ev gateway.Event, at time.Time) bool {
	if ev.RequestID == "" {
		return false
	}
	changed := false
	if idx := findPermission(rec.entries, ev.RequestID); idx >= 0 {
		answer := answerName(rec.entries[idx], ev.Text)
		if rec.entries[idx].Answer != answer {
			rec.entries[idx].Answer = answer
			rec.entries[idx].At = at
			rec.dirty = true
			changed = true
		}
	}
	if rec.session.Pending != nil && rec.session.Pending.ID == ev.RequestID {
		rec.session.Pending = nil
		rec.dirty = true
		changed = true
	}
	if rec.session.Status == domain.SessionWaiting && rec.session.Pending == nil {
		rec.session.Status = domain.SessionWorking
		rec.refreshActivity()
		rec.dirty = true
		changed = true
	}
	return changed
}

func (b *Book) endTurn(rec *record, ev gateway.Event, at time.Time) bool {
	text := gateway.StopText(ev.Text)
	rec.add(domain.Entry{At: at, Kind: domain.EntryStatus, Text: text})
	rec.session.Status = domain.SessionIdle
	rec.session.StopReason = text
	rec.session.Activity = ""
	rec.session.Pending = nil
	rec.dirty = true
	return true
}

func (b *Book) fail(rec *record, ev gateway.Event, at time.Time) bool {
	text := gateway.FailureText(ev.Err)
	if strings.TrimSpace(ev.Err) == "" && strings.TrimSpace(ev.Text) != "" {
		text = gateway.FailureText(ev.Text)
	}
	rec.add(domain.Entry{At: at, Kind: domain.EntryStatus, Text: text})
	rec.session.Status = domain.SessionFailed
	rec.session.Problem = text
	rec.session.Activity = ""
	rec.session.Pending = nil
	rec.dirty = true
	return true
}

func (b *Book) ensure(id domain.SessionID, agent string, at time.Time) *record {
	rec := b.sessions[id]
	if rec != nil {
		if rec.session.AgentID == "" && agent != "" {
			rec.session.AgentID = domain.AgentID(agent)
			rec.dirty = true
		}
		return rec
	}
	rec = &record{session: domain.Session{
		ID: id, AgentID: domain.AgentID(agent), Status: domain.SessionStarting, CreatedAt: at,
	}, dirty: true}
	b.sessions[id] = rec
	b.order = append(b.order, id)
	return rec
}

func (b *Book) signal(id domain.SessionID, immediate bool) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	rec := b.sessions[id]
	if rec == nil {
		b.mu.Unlock()
		return
	}
	now := b.now()
	if immediate || !now.Before(rec.nextFlush) {
		rec.waiting = false
		rec.waitGen++
		rec.nextFlush = now.Add(flushEvery)
		snap := rec.publish(now)
		b.mu.Unlock()
		b.persist(snap)
		b.ping()
		return
	}
	if rec.waiting {
		b.mu.Unlock()
		return
	}
	rec.waiting = true
	gen := rec.waitGen
	delay := rec.nextFlush.Sub(now)
	b.mu.Unlock()
	go b.flushLater(id, gen, delay)
}

func (b *Book) flushLater(id domain.SessionID, gen int, delay time.Duration) {
	select {
	case <-b.clock.After(delay):
	case <-b.done:
		return
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	rec := b.sessions[id]
	if rec == nil || !rec.waiting || rec.waitGen != gen {
		b.mu.Unlock()
		return
	}
	rec.waiting = false
	now := b.now()
	rec.nextFlush = now.Add(flushEvery)
	snap := rec.publish(now)
	b.mu.Unlock()
	b.persist(snap)
	b.ping()
}

func (b *Book) persist(snap snapshot) {
	if b.store == nil {
		return
	}
	if err := b.store.SaveBranchJournal(context.Background(), snap.session, snap.entries); err != nil {
		b.log.Warn("save branch journal", "session", snap.session.ID, "err", err)
	}
}

func (b *Book) ping() {
	b.mu.Lock()
	fn := b.onFlush
	b.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (b *Book) now() time.Time {
	if b.clock == nil {
		return time.Now()
	}
	return b.clock.Now()
}

func (rec *record) add(e domain.Entry) {
	rec.nextSeq++
	e.Seq = rec.nextSeq
	rec.entries = append(rec.entries, e)
	if len(rec.entries) > maxEntries {
		rec.entries = append([]domain.Entry(nil), rec.entries[len(rec.entries)-maxEntries:]...)
	}
	rec.dirty = true
}

func (rec *record) publish(now time.Time) snapshot {
	if !now.After(rec.session.UpdatedAt) {
		now = rec.session.UpdatedAt.Add(time.Nanosecond)
	}
	rec.session.UpdatedAt = now
	rec.dirty = false
	return snapshot{session: cloneSession(rec.session), entries: cloneEntries(rec.entries)}
}

func (rec *record) markWorking() bool {
	if rec.session.Status == domain.SessionWaiting || rec.session.Status == domain.SessionFailed {
		return false
	}
	if rec.session.Status == domain.SessionWorking {
		return false
	}
	rec.session.Status = domain.SessionWorking
	rec.dirty = true
	return true
}

// refreshActivity matches task.planActivity and the waiting branch of
// surface.sessionFromTask: a permission title, else the tool in flight, else
// the plan step in progress. Idle and failed sessions have no activity.
func (rec *record) refreshActivity() {
	switch rec.session.Status {
	case domain.SessionWaiting:
		if rec.session.Pending != nil {
			rec.session.Activity = clip(rec.session.Pending.Title, 160)
		}
		return
	case domain.SessionFailed, domain.SessionIdle, domain.SessionClosed:
		rec.session.Activity = ""
		return
	}
	for i := len(rec.entries) - 1; i >= 0; i-- {
		e := rec.entries[i]
		if e.Kind != domain.EntryTool || e.Tool == nil {
			continue
		}
		switch e.Tool.Status {
		case domain.ToolPending, domain.ToolInProgress:
			if title := strings.TrimSpace(e.Tool.Title); title != "" {
				rec.session.Activity = title
				return
			}
		}
	}
	var last string
	for _, step := range rec.session.Plan {
		text := strings.TrimSpace(step.Text)
		if text == "" {
			continue
		}
		last = text
		if step.Status == domain.PlanPending || step.Status == domain.PlanInProgress || step.Status == "" {
			rec.session.Activity = text
			return
		}
	}
	rec.session.Activity = last
}

func agentEntry(entries []domain.Entry) int {
	for i := len(entries) - 1; i >= 0; i-- {
		switch entries[i].Kind {
		case domain.EntryAgent:
			return i
		case domain.EntryUser, domain.EntryStatus:
			return -1
		}
	}
	return -1
}

func findTool(entries []domain.Entry, id, title string) int {
	if id != "" {
		for i := range entries {
			if entries[i].Kind == domain.EntryTool && entries[i].Tool != nil && entries[i].Tool.ID == id {
				return i
			}
		}
		return -1
	}
	for i := len(entries) - 1; i >= 0; i-- {
		tool := entries[i].Tool
		if entries[i].Kind == domain.EntryTool && tool != nil && tool.ID == "" && tool.Title == title {
			return i
		}
	}
	return -1
}

func findPermission(entries []domain.Entry, id string) int {
	for i := len(entries) - 1; i >= 0; i-- {
		perm := entries[i].Permission
		if entries[i].Kind == domain.EntryPermission && perm != nil && perm.ID == id {
			return i
		}
	}
	return -1
}

func permissionOf(ev gateway.Event, at time.Time) domain.PermissionRequest {
	title := strings.TrimSpace(ev.ToolTitle)
	detail := strings.TrimSpace(ev.Text)
	if ev.Kind == gateway.EvInput {
		title = detail
		detail = ""
	}
	if title == "" {
		title = detail
		detail = ""
	}
	req := domain.PermissionRequest{
		ID: ev.RequestID, Title: clip(title, 160), Kind: strings.TrimSpace(ev.ToolKind),
		Detail: clip(detail, 500), At: at,
	}
	for _, option := range ev.Options {
		req.Options = append(req.Options, domain.PermissionOption{
			ID: option.ID, Name: option.Name, Kind: domain.PermissionOptionKind(option.Kind),
		})
	}
	return req
}

func answerName(entry domain.Entry, token string) string {
	token = strings.TrimSpace(token)
	if token == "" || entry.Permission == nil {
		return token
	}
	for _, option := range entry.Permission.Options {
		if option.ID == token || option.Name == token {
			if option.Name != "" {
				return option.Name
			}
			return token
		}
	}
	return token
}

func toolStatus(state string, prev domain.ToolStatus) domain.ToolStatus {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "pending":
		return domain.ToolPending
	case "in_progress":
		return domain.ToolInProgress
	case "completed":
		return domain.ToolCompleted
	case "failed":
		return domain.ToolFailed
	default:
		if prev != "" {
			return prev
		}
		return domain.ToolPending
	}
}

func planStatus(state string) domain.PlanStepStatus {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "in_progress", "running":
		return domain.PlanInProgress
	case "completed":
		return domain.PlanCompleted
	default:
		return domain.PlanPending
	}
}

func mapDiffs(in []gateway.FileDiff) []domain.FileDiff {
	if len(in) == 0 {
		return nil
	}
	out := make([]domain.FileDiff, 0, len(in))
	for _, diff := range in {
		if diff.Path == "" && diff.OldText == "" && diff.NewText == "" {
			continue
		}
		out = append(out, domain.FileDiff{Path: diff.Path, OldText: diff.OldText, NewText: diff.NewText})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func sameTool(a, b domain.ToolCall) bool {
	return a.ID == b.ID && a.Title == b.Title && a.Kind == b.Kind && a.Status == b.Status && sameDiffs(a.Diffs, b.Diffs)
}

func sameDiffs(a, b []domain.FileDiff) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func samePlan(a, b []domain.PlanStep) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func titleFrom(instruction string) string {
	instruction = strings.TrimSpace(instruction)
	if i := strings.IndexAny(instruction, "\r\n"); i >= 0 {
		instruction = strings.TrimSpace(instruction[:i])
	}
	return clip(instruction, 80)
}

func limit(text string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(text) <= maxRunes {
		return text
	}
	runes := []rune(text)
	return string(runes[:maxRunes]) + "…"
}

func clip(text string, maxRunes int) string {
	text = strings.TrimSpace(text)
	if maxRunes <= 0 || utf8.RuneCountInString(text) <= maxRunes {
		return text
	}
	return string([]rune(text)[:maxRunes])
}

// Overlay writes journal rows onto a snapshot. An archived session stays
// closed. A title the runtime already has is kept; the journal fills an
// empty one. Status, plan, activity, and the open permission come from the
// journal, which watched the gateway events.
func Overlay(base, extra []domain.Session) []domain.Session {
	if len(extra) == 0 {
		return base
	}
	byID := make(map[domain.SessionID]domain.Session, len(extra))
	for _, row := range extra {
		if row.ID != "" {
			byID[row.ID] = row
		}
	}
	if len(byID) == 0 {
		return base
	}
	out := make([]domain.Session, 0, len(base)+len(byID))
	seen := make(map[domain.SessionID]bool, len(base)+len(byID))
	for _, session := range base {
		if session.ID == "" || seen[session.ID] {
			continue
		}
		seen[session.ID] = true
		if row, ok := byID[session.ID]; ok && session.Status != domain.SessionClosed {
			session = overlayOne(session, row)
		}
		out = append(out, session)
	}
	for _, row := range extra {
		if row.ID == "" || seen[row.ID] {
			continue
		}
		seen[row.ID] = true
		out = append(out, cloneSession(row))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out
}

func overlayOne(base, row domain.Session) domain.Session {
	if base.AgentID == "" {
		base.AgentID = row.AgentID
	}
	if base.Title == "" {
		base.Title = row.Title
	}
	base.Status = row.Status
	base.Problem = row.Problem
	base.Activity = row.Activity
	base.StopReason = row.StopReason
	base.Plan = clonePlan(row.Plan)
	base.Pending = clonePermission(row.Pending)
	if row.UpdatedAt.After(base.UpdatedAt) {
		base.UpdatedAt = row.UpdatedAt
	}
	if base.CreatedAt.IsZero() {
		base.CreatedAt = row.CreatedAt
	}
	return base
}

func cloneSession(in domain.Session) domain.Session {
	in.Plan = clonePlan(in.Plan)
	in.Pending = clonePermission(in.Pending)
	return in
}

func clonePlan(in []domain.PlanStep) []domain.PlanStep {
	if in == nil {
		return nil
	}
	return append([]domain.PlanStep(nil), in...)
}

func clonePermission(in *domain.PermissionRequest) *domain.PermissionRequest {
	if in == nil {
		return nil
	}
	cp := *in
	if in.Options != nil {
		cp.Options = append([]domain.PermissionOption(nil), in.Options...)
	}
	return &cp
}

func cloneEntries(in []domain.Entry) []domain.Entry {
	if len(in) == 0 {
		return nil
	}
	out := make([]domain.Entry, len(in))
	for i := range in {
		out[i] = cloneEntry(in[i])
	}
	return out
}

func cloneEntry(e domain.Entry) domain.Entry {
	e.Plan = clonePlan(e.Plan)
	e.Permission = clonePermission(e.Permission)
	e.Tool = cloneTool(e.Tool)
	return e
}

func cloneTool(t *domain.ToolCall) *domain.ToolCall {
	if t == nil {
		return nil
	}
	cp := *t
	if t.Locations != nil {
		cp.Locations = append([]string(nil), t.Locations...)
	}
	if t.Diffs != nil {
		cp.Diffs = append([]domain.FileDiff(nil), t.Diffs...)
	}
	return &cp
}

type wallClock struct{}

func (wallClock) Now() time.Time                         { return time.Now() }
func (wallClock) After(d time.Duration) <-chan time.Time { return time.After(d) }
