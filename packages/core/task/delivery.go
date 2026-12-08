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
	m.expireClaims(now)
	wanted := make(map[ID]bool, len(opts.TaskIDs))
	for _, id := range opts.TaskIDs {
		wanted[id] = true
	}
	var result []ClaimedNotification
	for _, id := range m.order {
		t := m.tasks[id]
		if !notifiable(t.Task) || t.Owner != opts.Owner || (len(wanted) != 0 && !wanted[id]) {
			continue
		}
		if t.multiAudience() {
			idx := audienceIndex(t, opts.ConversationID)
			if idx < 0 {
				continue
			}
			lease := t.audiences[idx].lease
			if t.audiences[idx].heard || (lease.token != "" && now.Before(lease.expires)) {
				continue
			}
			token := rand.Text()
			t.audiences[idx].lease = claim{token: token, expires: now.Add(m.cfg.ClaimTTL)}
			result = append(result, ClaimedNotification{Task: t.view(), Token: token})
			continue
		}
		if t.Heard || (!opts.IncludeOlder && t.ConversationID != opts.ConversationID) || m.claims[id].token != "" {
			continue
		}
		token := rand.Text()
		m.claims[id] = claim{token: token, expires: now.Add(m.cfg.ClaimTTL)}
		result = append(result, ClaimedNotification{Task: t.view(), Token: token})
	}
	return result
}

func audienceIndex(t *runtimeTask, conversationID string) int {
	for i := range t.audiences {
		if t.audiences[i].id == conversationID {
			return i
		}
	}
	return -1
}

func (m *Runtime) expireClaims(now time.Time) {
	for id, lease := range m.claims {
		if !now.Before(lease.expires) {
			delete(m.claims, id)
		}
	}
	for _, t := range m.tasks {
		for i := range t.audiences {
			lease := t.audiences[i].lease
			if lease.token != "" && !now.Before(lease.expires) {
				t.audiences[i].lease = claim{}
			}
		}
	}
}

func (m *Runtime) RenewNotification(id ID, token string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.cfg.Now()
	if t := m.tasks[id]; t != nil {
		for i := range t.audiences {
			lease := t.audiences[i].lease
			if lease.token == token && token != "" && now.Before(lease.expires) {
				lease.expires = now.Add(m.cfg.ClaimTTL)
				t.audiences[i].lease = lease
				return true
			}
		}
	}
	lease, ok := m.claims[id]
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
	if t := m.tasks[id]; t != nil {
		for i := range t.audiences {
			if t.audiences[i].lease.token == token && token != "" {
				t.audiences[i].lease = claim{}
				return
			}
		}
	}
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
	now := m.cfg.Now()
	if t.multiAudience() && token != "" {
		idx := -1
		for i := range t.audiences {
			lease := t.audiences[i].lease
			if lease.token == token && now.Before(lease.expires) {
				idx = i
				break
			}
		}
		if idx < 0 {
			m.mu.Unlock()
			return errors.New("notification claim expired")
		}
		t.audiences[idx].notified = true
		if heard {
			t.audiences[idx].heard = true
			t.audiences[idx].lease = claim{}
		}
		allHeard := true
		for _, aud := range t.audiences {
			if !aud.heard {
				allHeard = false
				break
			}
		}
		// One conversation's playback must not mark the receipt heard while
		// another joined conversation still has to speak it.
		if !heard || !allHeard {
			m.mu.Unlock()
			return nil
		}
		return m.persistReceipt(t, true, true)
	}
	if token == "" && t.multiAudience() && heard {
		for i := range t.audiences {
			t.audiences[i].notified = true
			t.audiences[i].heard = true
			t.audiences[i].lease = claim{}
		}
	}
	if lease, leased := m.claims[id]; (leased || token != "") &&
		(lease.token != token || !now.Before(lease.expires)) {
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

// persistReceipt stores notification flags. The caller holds m.mu.
func (m *Runtime) persistReceipt(t *runtimeTask, notified, heard bool) error {
	next := cloneTask(t.Task)
	next.Notified = notified || next.Notified
	next.Heard = heard || next.Heard
	next.UpdatedAt = m.cfg.Now()
	if err := m.save(context.WithoutCancel(m.ctx), next); err != nil {
		m.mu.Unlock()
		return err
	}
	t.Task = next
	delete(m.dirty, t.ID)
	if next.Heard {
		delete(m.claims, t.ID)
	}
	m.mu.Unlock()
	m.emit(Event{Task: next, Kind: "notification"})
	return nil
}

func notifiable(t Task) bool { return t.State == Completed || t.State == Failed }
