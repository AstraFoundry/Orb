// Package store persists runtime and Phase 1 state in <data>/orb.db.
// SQLite runs in WAL mode. Nested values are JSON.
package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"orb.local/core/orbstyle"
	"os"
	"path/filepath"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/orbd/infrastructure/datapath"

	_ "modernc.org/sqlite"
)

// Store is the on-disk record of Orb's state.
type Store struct {
	db   *sql.DB
	path string
}

// Open opens (and migrates) orb.db in dir. An empty dir uses datapath.Dir,
// which honors ORB_DATA_DIR.
func Open(dir string) (*Store, error) {
	if dir == "" {
		var err error
		dir, err = datapath.Dir()
		if err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	path := filepath.Join(dir, "orb.db")
	db, err := sql.Open("sqlite", sqliteDSN(path))
	if err != nil {
		return nil, fmt.Errorf("store: open: %w", err)
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: open: %w", err)
	}
	if err := migrate(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	restrict(path)
	return &Store{db: db, path: path}, nil
}

// Close releases the database.
func (s *Store) Close() error {
	return s.db.Close()
}

func sqliteDSN(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	q := url.Values{}
	q.Set("_journal_mode", "WAL")
	q.Set("_busy_timeout", "5000")
	q.Set("_foreign_keys", "on")
	q.Set("_synchronous", "NORMAL")
	// Legacy imports must take the write lock before checking for existing rows.
	q.Set("_txlock", "immediate")
	return u.String() + "?" + q.Encode()
}

func restrict(path string) {
	for _, ext := range []string{"", "-wal", "-shm"} {
		_ = os.Chmod(path+ext, 0o600)
	}
}

func (s *Store) LoadSettings() (application.Settings, bool, error) {
	var out application.Settings
	var orbStyle, suggestions string
	err := s.db.QueryRow(`SELECT language, proactivity, approval, workspace, brain, brain_model, brain_base_url, voice, hold_to_talk, quiet_from, quiet_until,
		realtime, realtime_model, brain_profile, visual, memory_library, asr_source, asr_model, tts_source, tts_model, orb_style, suggestions FROM settings WHERE id = 1`).Scan(
		&out.Language, &out.Proactivity, &out.Approval, &out.Workspace, &out.Brain, &out.BrainModel, &out.BrainBaseURL, &out.Voice, &out.HoldToTalk, &out.QuietFrom, &out.QuietUntil,
		&out.Realtime, &out.RealtimeModel, &out.BrainProfile, &out.Visual, &out.MemoryLibrary, &out.ASRSource, &out.ASRModel, &out.TTSSource, &out.TTSModel, &orbStyle, &suggestions,
	)
	if err == sql.ErrNoRows {
		return application.Settings{}, false, nil
	}
	if err != nil {
		return application.Settings{}, false, fmt.Errorf("store: settings: %w", err)
	}
	if orbStyle != "" {
		// A profile that no longer checks falls back to the default look.
		var style orbstyle.Style
		if json.Unmarshal([]byte(orbStyle), &style) == nil && style.Check() == nil {
			out.Orb = style
		}
	}
	if suggestions != "" {
		// Malformed suggestion JSON falls back to the built-in defaults.
		var list []string
		if json.Unmarshal([]byte(suggestions), &list) == nil {
			out.Suggestions = application.NormalizeSuggestions(list)
		}
	}
	return out, true, nil
}

func (s *Store) SaveSettings(in application.Settings) error {
	orbStyle := ""
	if in.Orb != (orbstyle.Style{}) {
		data, err := json.Marshal(in.Orb)
		if err != nil {
			return fmt.Errorf("store: settings: %w", err)
		}
		orbStyle = string(data)
	}
	suggestions := ""
	if list := application.NormalizeSuggestions(in.Suggestions); len(list) > 0 {
		data, err := json.Marshal(list)
		if err != nil {
			return fmt.Errorf("store: settings: %w", err)
		}
		suggestions = string(data)
	}
	_, err := s.db.Exec(`INSERT INTO settings(id, language, proactivity, approval, workspace, brain, brain_model, brain_base_url, voice, hold_to_talk, quiet_from, quiet_until,
		realtime, realtime_model, brain_profile, visual, memory_library, asr_source, asr_model, tts_source, tts_model, orb_style, suggestions)
		VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			language = excluded.language,
			proactivity = excluded.proactivity,
			approval = excluded.approval,
			workspace = excluded.workspace,
			brain = excluded.brain,
			brain_model = excluded.brain_model,
			brain_base_url = excluded.brain_base_url,
			voice = excluded.voice,
			hold_to_talk = excluded.hold_to_talk,
			quiet_from = excluded.quiet_from,
			quiet_until = excluded.quiet_until,
			realtime = excluded.realtime,
			realtime_model = excluded.realtime_model,
			brain_profile = excluded.brain_profile,
			visual = excluded.visual,
			memory_library = excluded.memory_library,
			asr_source = excluded.asr_source,
			asr_model = excluded.asr_model,
			tts_source = excluded.tts_source,
			tts_model = excluded.tts_model,
			orb_style = excluded.orb_style,
			suggestions = excluded.suggestions`,
		string(in.Language), string(in.Proactivity), string(in.Approval), in.Workspace, string(in.Brain), in.BrainModel, in.BrainBaseURL, in.Voice, in.HoldToTalk, in.QuietFrom, in.QuietUntil,
		in.Realtime, in.RealtimeModel, in.BrainProfile, in.Visual, in.MemoryLibrary, in.ASRSource, in.ASRModel, in.TTSSource, in.TTSModel, orbStyle, suggestions,
	)
	if err != nil {
		return fmt.Errorf("store: settings: %w", err)
	}
	return nil
}

func (s *Store) Onboarded() bool {
	var v string
	err := s.db.QueryRow(`SELECT value FROM meta WHERE key = 'onboarded'`).Scan(&v)
	return err == nil && v == "1"
}

func (s *Store) SetOnboarded() error {
	_, err := s.db.Exec(`INSERT INTO meta(key, value) VALUES ('onboarded', '1')
		ON CONFLICT(key) DO UPDATE SET value = '1'`)
	if err != nil {
		return fmt.Errorf("store: onboarded: %w", err)
	}
	return nil
}

func (s *Store) Sessions() ([]domain.Session, error) {
	rows, err := s.db.Query(`SELECT id, agent_id, remote_id, title, cwd, status, problem, summary, activity, stop_reason, pending_json, plan_json, unread, created_at, updated_at
		FROM sessions ORDER BY updated_at DESC, rowid DESC`)
	if err != nil {
		return nil, fmt.Errorf("store: sessions: %w", err)
	}
	defer rows.Close()
	var out []domain.Session
	for rows.Next() {
		sess, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	return out, rows.Err()
}

// Legacy exposes the Phase 1 store contract. Gateway sessions have their own
// SaveSession signature and table.
func (s *Store) Legacy() application.Store { return legacyStore{s} }

type legacyStore struct{ *Store }

func (s legacyStore) SaveSession(sess domain.Session) error {
	if sess.ID == "" {
		return fmt.Errorf("store: session id is empty")
	}
	pending, err := encodeJSON(sess.Pending)
	if err != nil {
		return err
	}
	plan, err := encodeJSON(sess.Plan)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO sessions(id, agent_id, remote_id, title, cwd, status, problem, summary, activity, stop_reason, pending_json, plan_json, unread, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			agent_id = excluded.agent_id,
			remote_id = excluded.remote_id,
			title = excluded.title,
			cwd = excluded.cwd,
			status = excluded.status,
			problem = excluded.problem,
			summary = excluded.summary,
			activity = excluded.activity,
			stop_reason = excluded.stop_reason,
			pending_json = excluded.pending_json,
			plan_json = excluded.plan_json,
			unread = excluded.unread,
			created_at = excluded.created_at,
			updated_at = excluded.updated_at`,
		string(sess.ID), string(sess.AgentID), sess.RemoteID, sess.Title, sess.Cwd, string(sess.Status), sess.Problem, sess.Summary, sess.Activity, sess.StopReason, pending, plan, sess.Unread, formatTime(sess.CreatedAt), formatTime(sess.UpdatedAt),
	)
	if err != nil {
		return fmt.Errorf("store: session: %w", err)
	}
	return nil
}

func (s *Store) Timeline(id domain.SessionID) ([]domain.Entry, error) {
	rows, err := s.db.Query(`SELECT seq, at, kind, text, tool_json, plan_json, permission_json, answer, by
		FROM entries WHERE session_id = ? ORDER BY seq ASC`, string(id))
	if err != nil {
		return nil, fmt.Errorf("store: timeline: %w", err)
	}
	defer rows.Close()
	var out []domain.Entry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) AppendEntry(id domain.SessionID, e domain.Entry) error {
	if id == "" {
		return fmt.Errorf("store: session id is empty")
	}
	tool, err := encodeJSON(e.Tool)
	if err != nil {
		return err
	}
	plan, err := encodeJSON(e.Plan)
	if err != nil {
		return err
	}
	perm, err := encodeJSON(e.Permission)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO entries(session_id, seq, at, kind, text, tool_json, plan_json, permission_json, answer, by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(session_id, seq) DO UPDATE SET
			at = excluded.at,
			kind = excluded.kind,
			text = excluded.text,
			tool_json = excluded.tool_json,
			plan_json = excluded.plan_json,
			permission_json = excluded.permission_json,
			answer = excluded.answer,
			by = excluded.by`,
		string(id), e.Seq, formatTime(e.At), string(e.Kind), e.Text, tool, plan, perm, e.Answer, e.By,
	)
	if err != nil {
		return fmt.Errorf("store: entry: %w", err)
	}
	return nil
}

func (s *Store) Conversation(limit int) ([]domain.Turn, error) {
	q := `SELECT id, speaker, text, spoken, done, interrupted, typed, actions_json, at FROM turns ORDER BY at ASC, rowid ASC`
	var args []any
	if limit > 0 {
		q = `SELECT id, speaker, text, spoken, done, interrupted, typed, actions_json, at FROM (
			SELECT id, speaker, text, spoken, done, interrupted, typed, actions_json, at, rowid AS rid
			FROM turns ORDER BY at DESC, rowid DESC LIMIT ?
		) ORDER BY at ASC, rid ASC`
		args = append(args, limit)
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: conversation: %w", err)
	}
	defer rows.Close()
	var out []domain.Turn
	for rows.Next() {
		turn, err := scanTurn(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, turn)
	}
	return out, rows.Err()
}

func (s *Store) SaveTurn(turn domain.Turn) error {
	if turn.ID == "" {
		return fmt.Errorf("store: turn id is empty")
	}
	actions, err := encodeJSON(turn.Actions)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO turns(id, speaker, text, spoken, done, interrupted, typed, actions_json, at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			speaker = excluded.speaker,
			text = excluded.text,
			spoken = excluded.spoken,
			done = excluded.done,
			interrupted = excluded.interrupted,
			typed = excluded.typed,
			actions_json = excluded.actions_json,
			at = excluded.at`,
		string(turn.ID), string(turn.Speaker), turn.Text, turn.Spoken, bint(turn.Done), bint(turn.Interrupted), bint(turn.Typed), actions, formatTime(turn.At),
	)
	if err != nil {
		return fmt.Errorf("store: turn: %w", err)
	}
	return nil
}

func (s *Store) Feed() ([]domain.FeedItem, error) {
	rows, err := s.db.Query(`SELECT id, kind, title, body, source, session_id, trigger_id, skill_id, actions_json, spoken, urgent, created_at, resolved_at
		FROM feed_items WHERE resolved_at = '' ORDER BY created_at DESC, rowid DESC`)
	if err != nil {
		return nil, fmt.Errorf("store: feed: %w", err)
	}
	defer rows.Close()
	var out []domain.FeedItem
	for rows.Next() {
		item, err := scanFeed(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) SaveFeedItem(item domain.FeedItem) error {
	if item.ID == "" {
		return fmt.Errorf("store: feed id is empty")
	}
	actions, err := encodeJSON(item.Actions)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO feed_items(id, kind, title, body, source, session_id, trigger_id, skill_id, actions_json, spoken, urgent, created_at, resolved_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			kind = excluded.kind,
			title = excluded.title,
			body = excluded.body,
			source = excluded.source,
			session_id = excluded.session_id,
			trigger_id = excluded.trigger_id,
			skill_id = excluded.skill_id,
			actions_json = excluded.actions_json,
			spoken = excluded.spoken,
			urgent = excluded.urgent,
			created_at = excluded.created_at,
			resolved_at = excluded.resolved_at`,
		string(item.ID), string(item.Kind), item.Title, item.Body, item.Source, string(item.SessionID), string(item.TriggerID), string(item.SkillID), actions, bint(item.Spoken), bint(item.Urgent), formatTime(item.CreatedAt), formatTime(item.ResolvedAt),
	)
	if err != nil {
		return fmt.Errorf("store: feed: %w", err)
	}
	return nil
}

func (s *Store) Triggers() ([]domain.Trigger, error) {
	rows, err := s.db.Query(`SELECT id, name, kind, spec, instruction, by_orb, enabled, last_fired, next_fire, last_outcome, created_at
		FROM triggers ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("store: triggers: %w", err)
	}
	defer rows.Close()
	var out []domain.Trigger
	for rows.Next() {
		tr, err := scanTrigger(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, tr)
	}
	return out, rows.Err()
}

func (s *Store) SaveTrigger(tr domain.Trigger) error {
	if tr.ID == "" {
		return fmt.Errorf("store: trigger id is empty")
	}
	_, err := s.db.Exec(`INSERT INTO triggers(id, name, kind, spec, instruction, by_orb, enabled, last_fired, next_fire, last_outcome, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name,
			kind = excluded.kind,
			spec = excluded.spec,
			instruction = excluded.instruction,
			by_orb = excluded.by_orb,
			enabled = excluded.enabled,
			last_fired = excluded.last_fired,
			next_fire = excluded.next_fire,
			last_outcome = excluded.last_outcome,
			created_at = excluded.created_at`,
		string(tr.ID), tr.Name, string(tr.Kind), tr.Spec, tr.Instruction, bint(tr.ByOrb), bint(tr.Enabled), formatTime(tr.LastFired), formatTime(tr.NextFire), tr.LastOutcome, formatTime(tr.CreatedAt),
	)
	if err != nil {
		return fmt.Errorf("store: trigger: %w", err)
	}
	return nil
}

func (s *Store) DeleteTrigger(id domain.TriggerID) error {
	if _, err := s.db.Exec(`DELETE FROM triggers WHERE id = ?`, string(id)); err != nil {
		return fmt.Errorf("store: trigger: %w", err)
	}
	return nil
}

func (s *Store) Skills() ([]domain.Skill, error) {
	rows, err := s.db.Query(`SELECT id, name, kind, description, target, commands_json, origin, status, problem, path, used_at, created_at
		FROM skills ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("store: skills: %w", err)
	}
	defer rows.Close()
	var out []domain.Skill
	for rows.Next() {
		sk, err := scanSkill(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sk)
	}
	return out, rows.Err()
}

func (s *Store) SaveSkill(sk domain.Skill) error {
	if sk.ID == "" {
		return fmt.Errorf("store: skill id is empty")
	}
	commands, err := encodeJSON(sk.Commands)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO skills(id, name, kind, description, target, commands_json, origin, status, problem, path, used_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name,
			kind = excluded.kind,
			description = excluded.description,
			target = excluded.target,
			commands_json = excluded.commands_json,
			origin = excluded.origin,
			status = excluded.status,
			problem = excluded.problem,
			path = excluded.path,
			used_at = excluded.used_at,
			created_at = excluded.created_at`,
		string(sk.ID), sk.Name, string(sk.Kind), sk.Description, sk.Target, commands, sk.Origin, string(sk.Status), sk.Problem, sk.Path, formatTime(sk.UsedAt), formatTime(sk.CreatedAt),
	)
	if err != nil {
		return fmt.Errorf("store: skill: %w", err)
	}
	return nil
}

func (s *Store) DeleteSkill(id domain.SkillID) error {
	if _, err := s.db.Exec(`DELETE FROM skills WHERE id = ?`, string(id)); err != nil {
		return fmt.Errorf("store: skill: %w", err)
	}
	return nil
}

func (s *Store) Facts() ([]domain.Fact, error) {
	rows, err := s.db.Query(`SELECT id, text, source, at FROM facts ORDER BY at ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("store: facts: %w", err)
	}
	defer rows.Close()
	var out []domain.Fact
	for rows.Next() {
		var f domain.Fact
		var at string
		if err := rows.Scan(&f.ID, &f.Text, &f.Source, &at); err != nil {
			return nil, fmt.Errorf("store: fact: %w", err)
		}
		f.At, err = parseTime(at)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) SaveFact(f domain.Fact) error {
	if f.ID == "" {
		return fmt.Errorf("store: fact id is empty")
	}
	_, err := s.db.Exec(`INSERT INTO facts(id, text, source, at) VALUES (?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET text = excluded.text, source = excluded.source, at = excluded.at`,
		string(f.ID), f.Text, f.Source, formatTime(f.At),
	)
	if err != nil {
		return fmt.Errorf("store: fact: %w", err)
	}
	return nil
}

func (s *Store) DeleteFact(id domain.FactID) error {
	if _, err := s.db.Exec(`DELETE FROM facts WHERE id = ?`, string(id)); err != nil {
		return fmt.Errorf("store: fact: %w", err)
	}
	return nil
}

func (s *Store) AgentPrefs() (map[domain.AgentID]bool, error) {
	rows, err := s.db.Query(`SELECT agent_id, enabled FROM agent_prefs ORDER BY agent_id`)
	if err != nil {
		return nil, fmt.Errorf("store: agents: %w", err)
	}
	defer rows.Close()
	out := map[domain.AgentID]bool{}
	for rows.Next() {
		var id string
		var enabled int
		if err := rows.Scan(&id, &enabled); err != nil {
			return nil, fmt.Errorf("store: agents: %w", err)
		}
		out[domain.AgentID(id)] = enabled != 0
	}
	return out, rows.Err()
}

func (s *Store) SaveAgentPref(id domain.AgentID, enabled bool) error {
	if id == "" {
		return fmt.Errorf("store: agent id is empty")
	}
	_, err := s.db.Exec(`INSERT INTO agent_prefs(agent_id, enabled) VALUES (?, ?)
		ON CONFLICT(agent_id) DO UPDATE SET enabled = excluded.enabled`, string(id), bint(enabled))
	if err != nil {
		return fmt.Errorf("store: agents: %w", err)
	}
	return nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanSession(rows scanner) (domain.Session, error) {
	var sess domain.Session
	var status, pending, plan, created, updated string
	if err := rows.Scan(&sess.ID, &sess.AgentID, &sess.RemoteID, &sess.Title, &sess.Cwd, &status, &sess.Problem, &sess.Summary, &sess.Activity, &sess.StopReason, &pending, &plan, &sess.Unread, &created, &updated); err != nil {
		return domain.Session{}, fmt.Errorf("store: session: %w", err)
	}
	sess.Status = domain.SessionStatus(status)
	if err := decodeJSON(pending, &sess.Pending); err != nil {
		return domain.Session{}, err
	}
	if err := decodeJSON(plan, &sess.Plan); err != nil {
		return domain.Session{}, err
	}
	var err error
	if sess.CreatedAt, err = parseTime(created); err != nil {
		return domain.Session{}, err
	}
	if sess.UpdatedAt, err = parseTime(updated); err != nil {
		return domain.Session{}, err
	}
	return sess, nil
}

func scanEntry(rows scanner) (domain.Entry, error) {
	var e domain.Entry
	var at, kind, tool, plan, perm string
	if err := rows.Scan(&e.Seq, &at, &kind, &e.Text, &tool, &plan, &perm, &e.Answer, &e.By); err != nil {
		return domain.Entry{}, fmt.Errorf("store: entry: %w", err)
	}
	e.Kind = domain.EntryKind(kind)
	var err error
	if e.At, err = parseTime(at); err != nil {
		return domain.Entry{}, err
	}
	if err := decodeJSON(tool, &e.Tool); err != nil {
		return domain.Entry{}, err
	}
	if err := decodeJSON(plan, &e.Plan); err != nil {
		return domain.Entry{}, err
	}
	if err := decodeJSON(perm, &e.Permission); err != nil {
		return domain.Entry{}, err
	}
	return e, nil
}

func scanTurn(rows scanner) (domain.Turn, error) {
	var turn domain.Turn
	var speaker, actions, at string
	var done, interrupted, typed int
	if err := rows.Scan(&turn.ID, &speaker, &turn.Text, &turn.Spoken, &done, &interrupted, &typed, &actions, &at); err != nil {
		return domain.Turn{}, fmt.Errorf("store: turn: %w", err)
	}
	turn.Speaker = domain.Speaker(speaker)
	turn.Done = done != 0
	turn.Interrupted = interrupted != 0
	turn.Typed = typed != 0
	if err := decodeJSON(actions, &turn.Actions); err != nil {
		return domain.Turn{}, err
	}
	var err error
	if turn.At, err = parseTime(at); err != nil {
		return domain.Turn{}, err
	}
	return turn, nil
}

func scanFeed(rows scanner) (domain.FeedItem, error) {
	var item domain.FeedItem
	var kind, actions, created, resolved string
	var spoken, urgent int
	if err := rows.Scan(&item.ID, &kind, &item.Title, &item.Body, &item.Source, &item.SessionID, &item.TriggerID, &item.SkillID, &actions, &spoken, &urgent, &created, &resolved); err != nil {
		return domain.FeedItem{}, fmt.Errorf("store: feed: %w", err)
	}
	item.Kind = domain.FeedKind(kind)
	item.Spoken = spoken != 0
	item.Urgent = urgent != 0
	if err := decodeJSON(actions, &item.Actions); err != nil {
		return domain.FeedItem{}, err
	}
	var err error
	if item.CreatedAt, err = parseTime(created); err != nil {
		return domain.FeedItem{}, err
	}
	if item.ResolvedAt, err = parseTime(resolved); err != nil {
		return domain.FeedItem{}, err
	}
	return item, nil
}

func scanTrigger(rows scanner) (domain.Trigger, error) {
	var tr domain.Trigger
	var kind, last, next, created string
	var byOrb, enabled int
	if err := rows.Scan(&tr.ID, &tr.Name, &kind, &tr.Spec, &tr.Instruction, &byOrb, &enabled, &last, &next, &tr.LastOutcome, &created); err != nil {
		return domain.Trigger{}, fmt.Errorf("store: trigger: %w", err)
	}
	tr.Kind = domain.TriggerKind(kind)
	tr.ByOrb = byOrb != 0
	tr.Enabled = enabled != 0
	var err error
	if tr.LastFired, err = parseTime(last); err != nil {
		return domain.Trigger{}, err
	}
	if tr.NextFire, err = parseTime(next); err != nil {
		return domain.Trigger{}, err
	}
	if tr.CreatedAt, err = parseTime(created); err != nil {
		return domain.Trigger{}, err
	}
	return tr, nil
}

func scanSkill(rows scanner) (domain.Skill, error) {
	var sk domain.Skill
	var kind, commands, status, used, created string
	if err := rows.Scan(&sk.ID, &sk.Name, &kind, &sk.Description, &sk.Target, &commands, &sk.Origin, &status, &sk.Problem, &sk.Path, &used, &created); err != nil {
		return domain.Skill{}, fmt.Errorf("store: skill: %w", err)
	}
	sk.Kind = domain.SkillKind(kind)
	sk.Status = domain.SkillStatus(status)
	if err := decodeJSON(commands, &sk.Commands); err != nil {
		return domain.Skill{}, err
	}
	var err error
	if sk.UsedAt, err = parseTime(used); err != nil {
		return domain.Skill{}, err
	}
	if sk.CreatedAt, err = parseTime(created); err != nil {
		return domain.Skill{}, err
	}
	return sk, nil
}

func encodeJSON(v any) (string, error) {
	if v == nil {
		return "", nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("store: json: %w", err)
	}
	if string(b) == "null" {
		return "", nil
	}
	return string(b), nil
}

func decodeJSON(s string, dest any) error {
	if s == "" || s == "null" {
		return nil
	}
	if err := json.Unmarshal([]byte(s), dest); err != nil {
		return fmt.Errorf("store: json: %w", err)
	}
	return nil
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: time: %w", err)
	}
	return t, nil
}

func bint(v bool) int {
	if v {
		return 1
	}
	return 0
}
