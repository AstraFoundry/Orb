package task

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"time"
)

type claim struct {
	token   string
	expires time.Time
}

// ClaimOptions selects one owner's pending receipts. Set IncludeOlder to
// recover undelivered results from earlier conversations for the same owner.
type ClaimOptions struct {
	Owner, ConversationID string
	Claimant              string
	IncludeOlder          bool
	TaskIDs               []ID
}

// ClaimedNotification binds a result to one lease attempt. Stale playback
// callbacks cannot confirm a result after another claimant takes the lease.
type ClaimedNotification struct {
	Task  Task
	Token string
}

func (m *Runtime) ClaimNotifications(opts ClaimOptions) []ClaimedNotification {
	if opts.Claimant == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.cfg.Now()
	if m.closed {
		return nil
	}
	for id, lease := range m.claims {
		if !now.Before(lease.expires) {
			delete(m.claims, id)
		}
	}
	wanted := make(map[ID]bool, len(opts.TaskIDs))
	for _, id := range opts.TaskIDs {
		wanted[id] = true
	}
	var result []ClaimedNotification
	for _, id := range m.order {
		t := m.tasks[id]
		if !notifiable(t.Task) || t.Heard || t.Owner != opts.Owner ||
			(!opts.IncludeOlder && t.ConversationID != opts.ConversationID) ||
			(len(wanted) != 0 && !wanted[id]) || m.claims[id].token != "" {
			continue
		}
		token := rand.Text()
		m.claims[id] = claim{token: token, expires: now.Add(m.cfg.ClaimTTL)}
		result = append(result, ClaimedNotification{Task: cloneTask(t.Task), Token: token})
	}
	return result
}

func (m *Runtime) RenewNotification(id ID, token string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	lease, ok := m.claims[id]
	now := m.cfg.Now()
	if !ok || lease.token != token || !now.Before(lease.expires) {
		return false
	}
	lease.expires = now.Add(m.cfg.ClaimTTL)
	m.claims[id] = lease
	return true
}

func (m *Runtime) ReleaseNotification(id ID, token string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if lease, ok := m.claims[id]; ok && lease.token == token {
		delete(m.claims, id)
	}
}

// AcknowledgeNotification checkpoints a matching host playback receipt.
func (m *Runtime) AcknowledgeNotification(id ID, token string) error {
	return m.confirm(id, token, true)
}

// MarkHeard is the Manager contract for runtimes that correlate playback
// receipts themselves. Lease users call AcknowledgeNotification instead.
func (m *Runtime) MarkHeard(id ID) {
	if err := m.confirm(id, "", true); err != nil {
		slog.Error("Task playback receipt could not be saved", "task_id", id)
	}
}

// MarkNotified checkpoints delivery independently of hearing. A notification
// remains eligible for a playback receipt after it has been presented.
func (m *Runtime) MarkNotified(id ID, token string) error {
	return m.confirm(id, token, false)
}

func (m *Runtime) confirm(id ID, token string, heard bool) error {
	m.mu.Lock()
	t := m.tasks[id]
	if t == nil || !notifiable(t.Task) {
		m.mu.Unlock()
		return ErrNotFound
	}
	if lease, leased := m.claims[id]; (leased || token != "") &&
		(lease.token != token || !m.cfg.Now().Before(lease.expires)) {
		m.mu.Unlock()
		return errors.New("notification claim expired")
	}
	next := cloneTask(t.Task)
	next.Notified = true
	next.Heard = next.Heard || heard
	next.UpdatedAt = m.cfg.Now()
	if err := m.save(context.WithoutCancel(m.ctx), next); err != nil {
		m.mu.Unlock()
		return err
	}
	t.Task = next
	delete(m.dirty, id)
	if next.Heard {
		delete(m.claims, id)
	}
	m.mu.Unlock()
	m.emit(Event{Task: next, Kind: "notification"})
	return nil
}

func notifiable(t Task) bool { return t.State == Completed || t.State == Failed }
