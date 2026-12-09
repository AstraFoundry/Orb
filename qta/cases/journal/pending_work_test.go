package journal

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"orb.local/core/domain"
	"orb.local/core/gateway"
	bookjournal "orb.local/core/session/journal"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: An instruction is queued before the session event that ends the turn.
// Goal: The book publishes that instruction on the ending event, reloads it, and ignores events after close.
// Flow:
// 1. Open a book on a store rooted in the temp data directory.
// 2. Note a queued instruction. Expected: no flush and no save.
// 3. Publish the turn-ending event. Expected: one flush, one save, the instruction is first, and the status matches.
// 4. Reopen the book from the store. Expected: the same instruction and status.
// 5. Close the book and apply later events. Expected: the timeline and save count stay put, and nothing is written outside the data directory.
// Value: A queued instruction survives the turn, and a closed book cannot write it somewhere else.
func TestPendingWorkPublishes(t *testing.T) {
	cases := []struct {
		name    string
		event   gateway.Event
		status  string
		session domain.SessionStatus
	}{
		{
			name:    "turn ended",
			event:   gateway.Event{Kind: gateway.EvTurnEnded, Text: "end_turn"},
			status:  "end_turn",
			session: domain.SessionIdle,
		},
		{
			name:    "failed",
			event:   gateway.Event{Kind: gateway.EvFailed, Err: "The agent lost the journal."},
			status:  "The agent lost the journal.",
			session: domain.SessionFailed,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			catalog.Bind(t, "journal.pending-work-publishes")
			sandbox := t.TempDir()
			data := filepath.Join(sandbox, "data")
			outside := filepath.Join(sandbox, "outside")
			qt.NoError(t, "data dir", os.MkdirAll(data, 0o700))
			qt.NoError(t, "outside dir", os.MkdirAll(outside, 0o700))

			qt.Step(t, "Open a book on a store rooted in the temp data directory.")
			stored := newDirStore(data)
			var flushes int
			book, err := bookjournal.Open(context.Background(), bookjournal.Config{Store: stored, OnFlush: func() { flushes++ }})
			qt.NoError(t, "Open", err)
			t.Cleanup(book.Close)
			port := &fakePort{id: "codex"}
			reg, err := gateway.NewRegistry(port)
			qt.NoError(t, "registry", err)
			t.Cleanup(func() { _ = reg.Close() })
			stop := book.Bind(reg)
			t.Cleanup(stop)

			qt.Step(t, "Note a queued instruction.")
			const (
				sessionID   = "sess-qta"
				taskID      = "task-qta"
				instruction = "Record the queued instruction"
			)
			book.Note("codex", gateway.Work{TaskID: taskID, Instruction: instruction})
			qt.Equal(t, "no flush", flushes, 0)
			qt.Equal(t, "no save", stored.saves(), 0)
			qt.True(t, "no timeline yet", book.Timeline(sessionID) == nil)

			qt.Step(t, "Publish the turn-ending event.")
			ev := tc.event
			ev.SessionID = sessionID
			ev.TaskID = taskID
			ev.Agent = "codex"
			port.publish(ev)
			qt.Equal(t, "one flush", flushes, 1)
			qt.Equal(t, "one save", stored.saves(), 1)
			assertUserInstruction(t, book.Timeline(sessionID), instruction, tc.status)
			rows := book.Sessions()
			qt.True(t, "the status matches", len(rows) == 1 && rows[0].Status == tc.session)

			qt.Step(t, "Reopen the book from the store.")
			again, err := bookjournal.Open(context.Background(), bookjournal.Config{Store: stored})
			qt.NoError(t, "reopen", err)
			t.Cleanup(again.Close)
			assertUserInstruction(t, again.Timeline(sessionID), instruction, tc.status)

			qt.Step(t, "Close the book and apply later events.")
			before := book.Timeline(sessionID)
			saves := stored.saves()
			book.Close()
			book.Apply(gateway.Event{Kind: gateway.EvText, SessionID: sessionID, TaskID: "later", Text: "after close"})
			book.Apply(gateway.Event{Kind: gateway.EvTurnEnded, SessionID: sessionID, TaskID: taskID, Text: "end_turn"})
			qt.Equal(t, "the timeline stays put", strings.Join(texts(book.Timeline(sessionID)), "\n"), strings.Join(texts(before), "\n"))
			qt.Equal(t, "the save count stays put", stored.saves(), saves)
			qt.Equal(t, "the reopened instruction stays put", again.Timeline(sessionID)[0].Text, instruction)
			assertJournalDirContained(t, sandbox, data, outside)
		})
	}
}

func assertUserInstruction(t *testing.T, entries []domain.Entry, instruction, status string) {
	t.Helper()
	qt.True(t, "the instruction is first", len(entries) >= 2 &&
		entries[0].Kind == domain.EntryUser && entries[0].By == "orb" && entries[0].Text == instruction)
	if len(entries) < 2 {
		return
	}
	last := entries[len(entries)-1]
	qt.True(t, "the status matches", last.Kind == domain.EntryStatus && last.Text == status)
}

func texts(entries []domain.Entry) []string {
	out := make([]string, len(entries))
	for i, entry := range entries {
		out[i] = string(entry.Kind) + ":" + entry.Text + ":" + entry.By
	}
	return out
}

func assertJournalDirContained(t *testing.T, sandbox, data, outside string) {
	t.Helper()
	leaked, err := os.ReadDir(outside)
	qt.NoError(t, "outside dir", err)
	qt.Equal(t, "nothing is written outside the data directory", len(leaked), 0)
	err = filepath.WalkDir(sandbox, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == sandbox || path == outside {
			return nil
		}
		rel, err := filepath.Rel(data, path)
		if err != nil {
			return err
		}
		qt.True(t, "nothing is written outside the data directory", filepath.IsLocal(rel))
		return nil
	})
	qt.NoError(t, "walk sandbox", err)
}

type dirStore struct {
	dir string
	mu  sync.Mutex
	n   int
}

func newDirStore(dir string) *dirStore { return &dirStore{dir: dir} }

func (s *dirStore) saves() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.n
}

func (s *dirStore) file(id domain.SessionID) (string, error) {
	name := string(id)
	if name == "" || name != filepath.Base(name) || strings.Contains(name, "..") {
		return "", os.ErrInvalid
	}
	path := filepath.Join(s.dir, name+".json")
	rel, err := filepath.Rel(s.dir, path)
	if err != nil {
		return "", err
	}
	if !filepath.IsLocal(rel) {
		return "", os.ErrInvalid
	}
	return path, nil
}

func (s *dirStore) LoadBranchJournals(context.Context) ([]domain.Session, map[domain.SessionID][]domain.Entry, error) {
	paths, err := filepath.Glob(filepath.Join(s.dir, "*.json"))
	if err != nil {
		return nil, nil, err
	}
	var sessions []domain.Session
	entries := map[domain.SessionID][]domain.Entry{}
	for _, path := range paths {
		rel, err := filepath.Rel(s.dir, path)
		if err != nil {
			return nil, nil, err
		}
		if !filepath.IsLocal(rel) {
			return nil, nil, os.ErrInvalid
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return nil, nil, err
		}
		var file struct {
			Session domain.Session
			Entries []domain.Entry
		}
		if err := json.Unmarshal(body, &file); err != nil {
			return nil, nil, err
		}
		sessions = append(sessions, file.Session)
		entries[file.Session.ID] = file.Entries
	}
	return sessions, entries, nil
}

func (s *dirStore) SaveBranchJournal(_ context.Context, sess domain.Session, entries []domain.Entry) error {
	path, err := s.file(sess.ID)
	if err != nil {
		return err
	}
	body, err := json.Marshal(struct {
		Session domain.Session
		Entries []domain.Entry
	}{Session: sess, Entries: entries})
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		return err
	}
	s.mu.Lock()
	s.n++
	s.mu.Unlock()
	return nil
}

type fakePort struct {
	id     string
	events gateway.Events
}

func (f *fakePort) Describe() gateway.Descriptor {
	return gateway.Descriptor{ID: f.id, Availability: gateway.Ready}
}
func (f *fakePort) Start(context.Context) error { return nil }
func (f *fakePort) Health(context.Context) gateway.Descriptor {
	return f.Describe()
}
func (f *fakePort) Submit(context.Context, gateway.Work) (gateway.Outcome, error) {
	return gateway.Outcome{}, nil
}
func (f *fakePort) Update(context.Context, string, string) error { return nil }
func (f *fakePort) Cancel(context.Context, string) error         { return nil }
func (f *fakePort) RespondAuthorization(context.Context, string, string, string) error {
	return nil
}
func (f *fakePort) RespondInput(context.Context, string, string, string) error {
	return nil
}
func (f *fakePort) Sessions(context.Context) ([]gateway.SessionInfo, error) { return nil, nil }
func (f *fakePort) Subscribe(fn func(gateway.Event)) func()                 { return f.events.Subscribe(fn) }
func (f *fakePort) Close() error                                            { return nil }
func (f *fakePort) publish(event gateway.Event)                             { f.events.Publish(event) }
