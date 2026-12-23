package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"orb.local/core/contextindex"
)

var _ contextindex.Index = (*Store)(nil)

// ContextIndex is the Orb-only FTS5 index stored in orb.db.
func (s *Store) ContextIndex() contextindex.Index { return s }

func (s *Store) Upsert(ctx context.Context, rec contextindex.Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(rec.ID) == "" {
		return errors.New("store: context index record id is empty")
	}
	if !rec.Kind.Valid() {
		return fmt.Errorf("store: context index kind %q", rec.Kind)
	}
	if rec.UpdatedAt.IsZero() {
		rec.UpdatedAt = time.Now().UTC()
	}
	paths := rec.Evidence.FilePaths
	if len(paths) == 0 {
		paths = rec.Files
	}
	files, err := encodeJSON(paths)
	if err != nil {
		return err
	}
	if files == "" {
		files = "[]"
	}
	indexTitle, fileText := rec.Title, strings.Join(paths, " ")
	if rec.Kind == contextindex.KindTurn {
		// Preserve attribution in context_records only. Do not let a
		// speaker or file reference affect the FTS score or CJK column.
		indexTitle, fileText = "", ""
	}
	cjk := contextindex.CJKBigrams(strings.Join([]string{indexTitle, rec.Body, fileText}, "\n"))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: context index: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM context_fts WHERE rowid = (SELECT rowid FROM context_records WHERE id = ?)`, rec.ID); err != nil {
		return fmt.Errorf("store: context index: %w", err)
	}
	var rowid int64
	err = tx.QueryRowContext(ctx, `INSERT INTO context_records(
			id, kind, title, body, files_json, goal_id, session_id, post_id, entry_start, entry_end, noise, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			kind = excluded.kind,
			title = excluded.title,
			body = excluded.body,
			files_json = excluded.files_json,
			goal_id = excluded.goal_id,
			session_id = excluded.session_id,
			post_id = excluded.post_id,
			entry_start = excluded.entry_start,
			entry_end = excluded.entry_end,
			noise = excluded.noise,
			updated_at = excluded.updated_at
		RETURNING rowid`,
		rec.ID, string(rec.Kind), rec.Title, rec.Body, files,
		rec.Evidence.GoalID, rec.Evidence.SessionID, rec.Evidence.PostID,
		rec.Evidence.EntryStart, rec.Evidence.EntryEnd, bint(rec.Noise), formatTime(rec.UpdatedAt),
	).Scan(&rowid)
	if err != nil {
		return fmt.Errorf("store: context index: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO context_fts(rowid, title, body, files, cjk) VALUES (?, ?, ?, ?, ?)`,
		rowid, indexTitle, rec.Body, fileText, cjk); err != nil {
		return fmt.Errorf("store: context index: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: context index: %w", err)
	}
	return nil
}

func (s *Store) Search(ctx context.Context, q contextindex.Query) ([]contextindex.Hit, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	match := contextindex.MatchQuery(q.Text)
	if match == "" {
		return nil, nil
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 8
	}
	if limit > 50 {
		limit = 50
	}
	if !q.ValidChronology() {
		return nil, errors.New("store: invalid conversation filter")
	}
	filters := []string{`context_fts MATCH ?`}
	args := []any{match}
	// Obelisk separates navigation metadata from source evidence. The
	// title of a turn is its speaker. Matching that column can otherwise
	// return every reply even when none mentions the requested subject.
	// Constrain existing indexes before ranking and limiting, including
	// mixed searches where titles still matter for other record kinds.
	bodyMatch := "{body cjk} : (" + match + ")"
	if len(q.Kinds) == 1 && q.Kinds[0] == contextindex.KindTurn {
		args[0] = bodyMatch
	} else if len(q.Kinds) == 0 || slices.Contains(q.Kinds, contextindex.KindTurn) {
		filters = append(filters, `(r.kind <> ? OR r.rowid IN (SELECT rowid FROM context_fts WHERE context_fts MATCH ?))`)
		args = append(args, string(contextindex.KindTurn), bodyMatch)
	}
	if q.Speaker != "" {
		filters = append(filters, `r.title = ?`)
		args = append(args, q.Speaker)
	}
	// As in Obelisk, apply structural constraints before selecting
	// excerpts. Strip the UTC suffix so whole seconds sort before their
	// fractional timestamps, including sub-millisecond turns.
	order := "r.noise ASC, bm25(context_fts) ASC, r.updated_at DESC"
	switch q.Order {
	case "earliest":
		order = "rtrim(r.updated_at, 'Z') ASC, r.rowid ASC"
	case "latest":
		order = "rtrim(r.updated_at, 'Z') DESC, r.rowid DESC"
	}
	if q.GoalID != "" {
		filters = append(filters, `r.goal_id = ?`)
		args = append(args, q.GoalID)
	}
	if q.SessionID != "" {
		filters = append(filters, `r.session_id = ?`)
		args = append(args, q.SessionID)
	}
	if len(q.Kinds) > 0 {
		marks := make([]string, len(q.Kinds))
		for i, kind := range q.Kinds {
			if !kind.Valid() {
				return nil, fmt.Errorf("store: context index kind %q", kind)
			}
			marks[i] = "?"
			args = append(args, string(kind))
		}
		filters = append(filters, `r.kind IN (`+strings.Join(marks, ",")+`)`)
	}
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, `SELECT r.id, r.kind, r.title, r.body, r.files_json, r.goal_id, r.session_id, r.post_id,
			r.entry_start, r.entry_end, r.noise, r.updated_at, bm25(context_fts)
		FROM context_fts
		JOIN context_records r ON r.rowid = context_fts.rowid
		WHERE `+strings.Join(filters, " AND ")+`
		ORDER BY `+order+`
		LIMIT ?`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: context index: %w", err)
	}
	defer rows.Close()
	var hits []contextindex.Hit
	for rows.Next() {
		hit, err := scanHit(rows, q.Text)
		if err != nil {
			return nil, err
		}
		hits = append(hits, hit)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: context index: %w", err)
	}
	return hits, nil
}

func scanHit(rows scanner, query string) (contextindex.Hit, error) {
	var (
		id, kind, title, body, filesJSON, goalID, sessionID, postID, updated string
		entryStart, entryEnd, noise                                          int
		rank                                                                 float64
	)
	if err := rows.Scan(&id, &kind, &title, &body, &filesJSON, &goalID, &sessionID, &postID, &entryStart, &entryEnd, &noise, &updated, &rank); err != nil {
		return contextindex.Hit{}, fmt.Errorf("store: context index: %w", err)
	}
	var files []string
	if err := decodeJSON(filesJSON, &files); err != nil {
		return contextindex.Hit{}, err
	}
	at, err := parseTime(updated)
	if err != nil {
		return contextindex.Hit{}, err
	}
	source := strings.TrimSpace(title + "\n" + body + "\n" + strings.Join(files, " "))
	if contextindex.RecordKind(kind) == contextindex.KindTurn {
		source = body
	}
	rec := contextindex.Record{
		ID: id, Kind: contextindex.RecordKind(kind), Title: title, Body: body, Files: files,
		Evidence: contextindex.EvidenceRef{
			GoalID: goalID, SessionID: sessionID, PostID: postID,
			EntryStart: entryStart, EntryEnd: entryEnd, FilePaths: files,
		},
		Noise: noise != 0, UpdatedAt: at,
	}
	return contextindex.Hit{Record: rec, Snippet: contextindex.Excerpt(source, query, 80), Score: -rank}, nil
}

func (s *Store) ReadEvidence(ctx context.Context, ref contextindex.EvidenceRef) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if ref.EntryEnd < ref.EntryStart {
		return "", fmt.Errorf("store: context index entry range %d-%d", ref.EntryStart, ref.EntryEnd)
	}
	var (
		text string
		err  error
	)
	switch {
	case ref.SessionID != "" && (ref.EntryStart != 0 || ref.EntryEnd != 0):
		text, err = s.readEntrySpan(ctx, ref.SessionID, ref.EntryStart, ref.EntryEnd)
		if err != nil || strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text), err
		}
		text, err = s.readRecords(ctx, `r.session_id = ? AND r.entry_end >= ? AND r.entry_start <= ? AND (r.entry_start <> 0 OR r.entry_end <> 0)`, ref.SessionID, ref.EntryStart, ref.EntryEnd)
	case ref.PostID != "":
		text, err = s.readRecords(ctx, `r.post_id = ?`, ref.PostID)
	case ref.GoalID != "":
		text, err = s.readRecords(ctx, `r.goal_id = ?`, ref.GoalID)
	case ref.SessionID != "":
		text, err = s.readRecords(ctx, `r.session_id = ?`, ref.SessionID)
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(text), nil
}

func (s *Store) readEntrySpan(ctx context.Context, sessionID string, start, end int) (string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT seq, kind, text FROM entries
		WHERE session_id = ? AND seq BETWEEN ? AND ? ORDER BY seq`, sessionID, start, end)
	if err != nil {
		return "", fmt.Errorf("store: context index: %w", err)
	}
	defer rows.Close()
	var b strings.Builder
	for rows.Next() {
		var seq int
		var kind, text string
		if err := rows.Scan(&seq, &kind, &text); err != nil {
			return "", fmt.Errorf("store: context index: %w", err)
		}
		fmt.Fprintf(&b, "[%d] %s: %s\n", seq, kind, text)
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("store: context index: %w", err)
	}
	return b.String(), nil
}

func (s *Store) readRecords(ctx context.Context, where string, args ...any) (string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.id, r.kind, r.title, r.body, COALESCE(t.speaker, ''), COALESCE(t.text, '')
		FROM context_records r
		LEFT JOIN turns t ON r.kind = 'turn' AND t.id = r.id
		WHERE `+where+` ORDER BY r.updated_at, r.id`, args...)
	if err != nil {
		return "", fmt.Errorf("store: context index: %w", err)
	}
	defer rows.Close()
	var b strings.Builder
	for rows.Next() {
		var id, kind, title, body, speaker, spoken string
		if err := rows.Scan(&id, &kind, &title, &body, &speaker, &spoken); err != nil {
			return "", fmt.Errorf("store: context index: %w", err)
		}
		if kind == string(contextindex.KindTurn) && spoken != "" {
			fmt.Fprintf(&b, "[turn %s] %s: %s\n", id, speaker, spoken)
			continue
		}
		if title != "" {
			fmt.Fprintf(&b, "[%s] %s\n%s\n", kind, title, body)
			continue
		}
		fmt.Fprintf(&b, "[%s] %s\n", kind, body)
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("store: context index: %w", err)
	}
	return b.String(), nil
}
