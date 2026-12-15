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
	return p, json.Unmarshal(blob, &p)
}
func (s *Store) Profile() (editorial.Profile, error) { return profile(s.db) }
func (s *Store) SetProfile(next editorial.Profile, reset bool) (editorial.Profile, error) {
	if !next.Valid() {
		return next, editorial.ErrInvalid
	}
	tx, err := s.db.Begin()
	if err != nil {
		return next, err
	}
	defer tx.Rollback()
	current, err := profile(tx)
	if err != nil {
		return next, err
	}
	if current.Revision != next.Revision {
		return current, editorial.ErrConflict
	}
	if reset {
		next = editorial.Defaults()
		if _, err = tx.Exec("UPDATE stories SET feedback=json_set(feedback,'$.vote',0,'$.reason','','$.revision',coalesce(json_extract(feedback,'$.revision'),0)+1)"); err != nil {
			return next, err
		}
		if _, err = tx.Exec("DELETE FROM research_checks"); err != nil {
			return next, err
		}
	}
	next.Revision = current.Revision + 1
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
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	p, err := profile(tx)
	if err != nil {
		return err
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
	rows, err := s.db.Query("SELECT story,feedback,comments,participated FROM stories WHERE hidden=0")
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
	next, err := st.Feedback.Apply(v)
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
