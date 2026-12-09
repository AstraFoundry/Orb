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
)

// TestQTAJournalPendingWorkPublishes attaches a queued instruction on the
// turn-ending event and requires that flush to run. Book persistence is the
// Store interface: production store.Open writes orb.db inside the directory
// it is given, and a nil store keeps the book in memory. This store writes
// only under the temp directory passed to the test.
func TestQTAJournalPendingWorkPublishes(t *testing.T) {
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
			sandbox := t.TempDir()
			data := filepath.Join(sandbox, "data")
			outside := filepath.Join(sandbox, "outside")
			if err := os.MkdirAll(data, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(outside, 0o700); err != nil {
				t.Fatal(err)
			}
			store := newDirStore(data)
			var flushes int
			book, err := Open(context.Background(), Config{Store: store, OnFlush: func() { flushes++ }})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(book.Close)

			port := &fakePort{id: "codex"}
			catalog, err := gateway.NewRegistry(port)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = catalog.Close() })
			stop := book.Bind(catalog)
			t.Cleanup(stop)

			const (
				sessionID   = "sess-qta"
				taskID      = "task-qta"
				instruction = "Record the queued instruction"
			)
			book.Note("codex", gateway.Work{TaskID: taskID, Instruction: instruction})
			if flushes != 0 || store.saves() != 0 {
				t.Fatalf("queued note flushed %d times and saved %d", flushes, store.saves())
			}
			if book.Timeline(sessionID) != nil {
				t.Fatal("instruction stored before the session event")
			}

			ev := tc.event
			ev.SessionID = sessionID
			ev.TaskID = taskID
			ev.Agent = "codex"
			port.publish(ev)

			if flushes != 1 {
				t.Fatalf("flush ran %d times", flushes)
			}
			if store.saves() != 1 {
				t.Fatalf("store saves = %d", store.saves())
			}
			assertUserInstruction(t, book.Timeline(sessionID), instruction, tc.status)
			rows := book.Sessions()
			if len(rows) != 1 || rows[0].Status != tc.session {
				t.Fatalf("session %+v", rows)
			}

			again, err := Open(context.Background(), Config{Store: store})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(again.Close)
			assertUserInstruction(t, again.Timeline(sessionID), instruction, tc.status)

			before := book.Timeline(sessionID)
			saves := store.saves()
			book.Close()
			book.Apply(gateway.Event{Kind: gateway.EvText, SessionID: sessionID, TaskID: "later", Text: "after close"})
			book.Apply(gateway.Event{Kind: gateway.EvTurnEnded, SessionID: sessionID, TaskID: taskID, Text: "end_turn"})
			if got := texts(book.Timeline(sessionID)); strings.Join(got, "\n") != strings.Join(texts(before), "\n") {
				t.Fatalf("closed book mutated\nbefore %v\nafter %v", texts(before), got)
			}
			if store.saves() != saves {
				t.Fatalf("closed book saved again: %d -> %d", saves, store.saves())
			}
			if again.Timeline(sessionID)[0].Text != instruction {
				t.Fatal("closed book wrote through the store")
			}
			assertJournalDirContained(t, sandbox, data, outside)
		})
	}
}

func assertUserInstruction(t *testing.T, entries []domain.Entry, instruction, status string) {
	t.Helper()
	if len(entries) < 2 {
		t.Fatalf("timeline %+v", entries)
	}
	if entries[0].Kind != domain.EntryUser || entries[0].By != "orb" || entries[0].Text != instruction {
		t.Fatalf("user entry %+v", entries[0])
	}
	last := entries[len(entries)-1]
	if last.Kind != domain.EntryStatus || last.Text != status {
		t.Fatalf("status entry %+v", last)
	}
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
	if err != nil {
		t.Fatal(err)
	}
	if len(leaked) != 0 {
		t.Fatalf("files outside the journal dir: %v", leaked)
	}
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
		if !filepath.IsLocal(rel) {
			t.Errorf("path %s is outside %s", path, data)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// dirStore is the journal Store rooted at one temp directory. Book has no
// path of its own; SaveBranchJournal is the only write.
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
