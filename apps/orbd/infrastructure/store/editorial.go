package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"orb.local/core/editorial"
)

func profile(db boardReader) (editorial.Profile, error) {
	p := editorial.Defaults()
	var blob []byte
	err := db.QueryRow("SELECT profile FROM reader_profile WHERE id=1").Scan(&blob)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	if err != nil {
		return p, fmt.Errorf("load reader: %w", err)
	}
	if err := json.Unmarshal(blob, &p); err != nil {
		return p, fmt.Errorf("decode reader: %w", err)
	}
	if !p.Valid() {
		return p, editorial.ErrInvalid
	}
	return p, nil
}
func (s *Store) Profile() (editorial.Profile, error) { return profile(s.db) }
func (s *Store) SetProfile(next editorial.Profile, reset bool) (editorial.Profile, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return next, err
	}
	defer tx.Rollback()
	current, err := profile(tx)
	if err != nil {
		return next, err
	}
	action := next.Action
	next, err = current.Edit(next, reset)
	if err != nil {
		return current, err
	}
	if reset || action == "forget" {
		if _, err = tx.Exec("DELETE FROM reader_runs"); err != nil {
			return current, err
		}
		if _, err = tx.Exec("DELETE FROM research_checks WHERE source!='alert'"); err != nil {
			return current, err
		}
	}
	if reset {
		if _, err = tx.Exec("DELETE FROM reader_commands"); err != nil {
			return current, err
		}
		if _, err = tx.Exec("UPDATE stories SET feedback=json_set(json_remove(feedback,'$.votedAt'),'$.vote',0,'$.reason','','$.revision',coalesce(json_extract(feedback,'$.revision'),0)+1)"); err != nil {
			return next, err
		}
		if _, err = tx.Exec("DELETE FROM research_checks"); err != nil {
			return next, err
		}
	}
	for _, src := range current.Sources {
		if !next.Allows(src) {
			if _, err = tx.Exec("DELETE FROM reader_runs WHERE source=?", src); err != nil {
				return current, err
			}
			if _, err = tx.Exec("DELETE FROM research_checks WHERE source=?", src); err != nil {
				return current, err
			}
		}
	}
	if action == "refresh" && !reset {
		if _, err = tx.Exec("UPDATE research_checks SET checked=0 WHERE source!='alert'"); err != nil {
			return current, err
		}
	}
	blob, err := json.Marshal(next)
	if err != nil {
		return next, err
	}
	if _, err = tx.Exec("INSERT OR REPLACE INTO reader_profile VALUES(1,?)", blob); err != nil {
		return next, fmt.Errorf("save reader: %w", err)
	}
	return next, tx.Commit()
}

func (s *Store) PublishStory(story editorial.Story, fingerprint string) error {
	return s.PublishEdition(story, fingerprint, nil)
}
func (s *Store) PublishEdition(story editorial.Story, fingerprint string, snap *editorial.Snapshot) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	p, err := profile(tx)
	if err != nil {
		return err
	}
	if snap != nil && !snap.Current(p, time.Now()) {
		return editorial.ErrUnavailable
	}
	if p.Paused || !p.Visible(story) {
		return editorial.ErrUnavailable
	}
	small := story.Preview.Small
	story.Preview.Small = ""
	blob, err := json.Marshal(story)
	if err != nil {
		return err
	}
	if small == "" || story.Preview.Digest == "" || fingerprint == "" {
		return editorial.ErrInvalid
	}
	res, err := tx.Exec("INSERT INTO stories(id,subject,source,fingerprint,story,preview,feedback) VALUES(?,?,?,?,?,?,?) ON CONFLICT DO NOTHING", story.ID, story.Subject, story.Source, fingerprint, blob, small, []byte("{}"))
	if err != nil {
		return fmt.Errorf("publish story: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return editorial.ErrConflict
	}
	if _, err = tx.Exec("INSERT INTO surface_outbox(kind,target,revision) VALUES('story',?,1)", story.ID); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) Stories() ([]editorial.Story, error) {
	return stories(s.db)
}
func stories(db interface {
	Query(string, ...any) (*sql.Rows, error)
}) ([]editorial.Story, error) {
	rows, err := db.Query("SELECT story,feedback,comments,participated FROM stories WHERE hidden=0")
	if err != nil {
		return nil, fmt.Errorf("list stories: %w", err)
	}
	defer rows.Close()
	var out []editorial.Story
	for rows.Next() {
		var b, f []byte
		var st editorial.Story
		if err := rows.Scan(&b, &f, &st.Comments, &st.Participated); err != nil {
			return nil, err
		}
		count, participated := st.Comments, st.Participated
		if err := json.Unmarshal(b, &st); err != nil {
			return nil, err
		}
		st.Comments, st.Participated = count, participated
		if err := json.Unmarshal(f, &st.Feedback); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}
func (s *Store) Story(id string) (editorial.Story, error) {
	var st editorial.Story
	var b, f []byte
	var small string
	var comments int
	var participated bool
	if err := s.db.QueryRow("SELECT story,preview,feedback,comments,participated FROM stories WHERE id=? AND hidden=0", id).Scan(&b, &small, &f, &comments, &participated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return st, editorial.ErrUnavailable
		}
		return st, err
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return st, err
	}
	st.Preview.Small, st.Comments, st.Participated = small, comments, participated
	if err := json.Unmarshal(f, &st.Feedback); err != nil {
		return st, err
	}
	p, err := s.Profile()
	if err != nil {
		return st, err
	}
	if !p.Visible(st) {
		return editorial.Story{}, editorial.ErrUnavailable
	}
	return st, nil
}
func (s *Store) StoryState(id string, hidden bool) error {
	_, err := s.db.Exec("UPDATE stories SET hidden=? WHERE id=?", hidden, id)
	return err
}
func (s *Store) StoryDiscussion(id string, count uint64, human bool) error {
	_, err := s.db.Exec(`UPDATE stories SET comments=max(comments,?),participated=participated OR ?,
 feedback=CASE WHEN ? THEN json_set(feedback,'$.readThrough',max(?,coalesce(json_extract(feedback,'$.readThrough'),0))) ELSE feedback END WHERE id=?`, count, human, human, count, id)
	return err
}
func (s *Store) RepairSmall(id, small, digest string) error {
	_, err := s.db.Exec("UPDATE stories SET preview=?,story=json_set(story,'$.preview.smallDigest',?) WHERE id=?", small, digest, id)
	return err
}
func (s *Store) Vote(id string, v editorial.Vote) (editorial.Feedback, error) {
	st, err := s.Story(id)
	if err != nil {
		return editorial.Feedback{}, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return st.Feedback, err
	}
	defer tx.Rollback()
	req, err := json.Marshal(v)
	if err != nil {
		return st.Feedback, err
	}
	hash := editorial.Key(id + string(req))
	var previous string
	var blob []byte
	err = tx.QueryRow("SELECT fingerprint,response FROM reader_commands WHERE id=?", v.RequestID).Scan(&previous, &blob)
	if err == nil {
		if hash != previous {
			return st.Feedback, editorial.ErrConflict
		}
		var response editorial.Feedback
		err = json.Unmarshal(blob, &response)
		return response, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return st.Feedback, err
	}
	// Read again in the transaction so a concurrent receipt cannot be lost.
	var raw []byte
	if err := tx.QueryRow("SELECT feedback FROM stories WHERE id=? AND hidden=0", id).Scan(&raw); err != nil {
		return editorial.Feedback{}, err
	}
	var current editorial.Feedback
	if err := json.Unmarshal(raw, &current); err != nil {
		return current, err
	}
	next, err := current.Apply(v)
	if err != nil {
		return st.Feedback, err
	}
	blob, err = json.Marshal(next)
	if err != nil {
		return st.Feedback, err
	}
	res, err := tx.Exec("UPDATE stories SET feedback=? WHERE id=? AND COALESCE(json_extract(feedback,'$.revision'),0)=?", blob, id, v.Base)
	if err != nil {
		return st.Feedback, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return st.Feedback, err
	} else if n == 0 {
		return st.Feedback, editorial.ErrConflict
	}
	if _, err = tx.Exec("INSERT INTO reader_commands VALUES(?,?,?)", v.RequestID, hash, blob); err != nil {
		return st.Feedback, err
	}
	return next, tx.Commit()
}
func (s *Store) MarkRead(ids []string, through map[string]uint64) error {
	if len(ids)+len(through) > 128 {
		return editorial.ErrInvalid
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, id := range ids {
		if _, err = tx.Exec("UPDATE stories SET feedback=json_set(feedback,'$.seenAt',?) WHERE id=? AND json_extract(feedback,'$.seenAt') IS NULL", now, id); err != nil {
			return err
		}
	}
	for id, n := range through {
		if _, err = tx.Exec("UPDATE stories SET feedback=json_set(feedback,'$.readThrough',?) WHERE id=? AND ?>COALESCE(json_extract(feedback,'$.readThrough'),0) AND ?<=comments", n, id, n, n); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *Store) LastCheck(src string) (string, time.Time, error) {
	var key string
	var at int64
	err := s.db.QueryRow("SELECT fingerprint,checked FROM research_checks WHERE source=?", src).Scan(&key, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, nil
	}
	return key, time.Unix(at, 0), err
}
func (s *Store) RecordCheck(src, key string, at time.Time) error {
	_, err := s.db.Exec("INSERT OR REPLACE INTO research_checks VALUES(?,?,?)", src, key, at.Unix())
	return err
}

// UnreadDiscussions counts once per visible, participated story regardless
// of the reader's current mode, search query or loaded cursor.
func (s *Store) UnreadDiscussions() (int, error) {
	p, err := s.Profile()
	if err != nil {
		return 0, err
	}
	rows, err := s.db.Query(`SELECT source,json_extract(story,'$.topic') FROM stories
 WHERE hidden=0 AND participated=1 AND comments>COALESCE(json_extract(feedback,'$.readThrough'),0)`)
	if err != nil {
		return 0, fmt.Errorf("read discussion counts: %w", err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var st editorial.Story
		if err := rows.Scan(&st.Source, &st.Topic); err != nil {
			return 0, fmt.Errorf("read discussion source: %w", err)
		}
		if p.Visible(st) {
			n++
		}
	}
	return n, rows.Err()
}

func (s *Store) ReaderSnapshot() (editorial.Snapshot, error) {
	var snap editorial.Snapshot
	tx, err := s.db.Begin()
	if err != nil {
		return snap, err
	}
	defer tx.Rollback()
	snap.At = time.Now()
	snap.Profile, err = profile(tx)
	if err != nil {
		return snap, err
	}
	snap.Plan, err = editorial.Compile(snap.Profile.Instructions, snap.At)
	if err != nil {
		return snap, err
	}
	snap.Stories, err = stories(tx)
	return snap, err
}

func (s *Store) Published(src, key string) (bool, error) {
	var found bool
	err := s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM stories WHERE source=? AND fingerprint=?)", src, key).Scan(&found)
	return found, err
}

// FinishCheck never lets a stale run overwrite a newer refresh or a reset.
func (s *Store) FinishCheck(snap editorial.Snapshot, src, key, outcome string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	p, err := profile(tx)
	if err != nil {
		return err
	}
	now := time.Now()
	if !snap.Current(p, now) || !p.Allows(src) {
		return nil
	}
	if outcome != "failed" {
		if _, err = tx.Exec("INSERT OR REPLACE INTO research_checks VALUES(?,?,?)", src, key, now.Unix()); err != nil {
			return err
		}
	}
	if _, err = tx.Exec("INSERT OR REPLACE INTO reader_runs VALUES(?,?,?,?)", src, p.Revision, now.UnixMilli(), outcome); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Edition(p editorial.Profile) (editorial.Edition, error) {
	var status editorial.Edition
	if p.Paused {
		return status, nil
	}
	for _, src := range p.Sources {
		if !p.Allows(src) {
			continue
		}
		var checked, at int64
		var outcome string
		err := s.db.QueryRow("SELECT r.checked,r.outcome,coalesce(c.checked,0) FROM reader_runs r LEFT JOIN research_checks c ON c.source=r.source WHERE r.source=?", src).Scan(&checked, &outcome, &at)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return status, err
		}
		if checked > 0 && time.UnixMilli(checked).After(status.Checked) {
			status.Checked = time.UnixMilli(checked).UTC()
			status.Outcome = outcome
		}
		next := time.Unix(at, 0).Add(time.Duration(p.IntervalMinutes) * time.Minute).UTC()
		if status.Next.IsZero() || next.Before(status.Next) {
			status.Next = next
		}
	}
	return status, nil
}
