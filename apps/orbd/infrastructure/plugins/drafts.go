package plugins

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"orb.local/core/domain"
	"orb.local/core/plugin"
)

var draftIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,47}$`)

// WriteOptions describe one file written into a draft.
type WriteOptions struct {
	Initiative bool
	UserAsked  bool
	Evidence   string
	Signal     string
	Why        string
	// Delta merges into a prompt file instead of replacing it.
	Delta *plugin.Delta
}

type draftState struct {
	ID         domain.PluginID      `json:"id"`
	Rounds     int                  `json:"rounds"`
	Reported   bool                 `json:"reported,omitempty"`
	Initiative bool                 `json:"initiative,omitempty"`
	UserAsked  bool                 `json:"user_asked,omitempty"`
	Evidence   string               `json:"evidence,omitempty"`
	Signal     string               `json:"signal,omitempty"`
	Why        string               `json:"why,omitempty"`
	At         time.Time            `json:"at,omitzero"`
	Generation int                  `json:"generation,omitempty"`
	Score      *domain.EvalScore    `json:"score,omitempty"`
	Bullets    []plugin.BulletCount `json:"bullets,omitempty"`
}

func (m *Manager) draftDir(id domain.PluginID) string {
	return filepath.Join(m.dir, ".drafts", string(id))
}

func (m *Manager) draftMetaPath(id domain.PluginID) string {
	return filepath.Join(m.dir, ".drafts", string(id)+".meta.json")
}

// WriteDraft writes one file into plugins/.drafts/<id>/. The draft is never
// loaded. Paths outside it, and orb.-reserved or protected ids, are refused.
func (m *Manager) WriteDraft(id domain.PluginID, rel string, body []byte, opt WriteOptions) error {
	if err := reservedDraft(id); err != nil {
		return err
	}
	clean, err := plugin.RelPath(rel)
	if err != nil || clean == "." {
		return errors.New("That path is outside the draft.")
	}
	dir := m.draftDir(id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create draft: %w", err)
	}
	dest := filepath.Join(dir, filepath.FromSlash(clean))
	if err := insideDir(dir, dest); err != nil {
		return err
	}
	if opt.Delta != nil {
		merged, err := m.mergeDraft(id, dir, clean, *opt.Delta)
		if err != nil {
			return err
		}
		body = merged
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return fmt.Errorf("create draft: %w", err)
	}
	if err := notThroughLink(dir, dest); err != nil {
		return err
	}
	if err := writeFileAtomic(dest, body); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.drafts[id]
	if d == nil {
		d = &draftState{ID: id, At: m.now(), Generation: m.nextDraftGenLocked(id)}
		m.drafts[id] = d
	}
	if opt.Evidence != "" {
		d.Evidence = opt.Evidence
	}
	if opt.Signal != "" {
		d.Signal = opt.Signal
	}
	if opt.Why != "" {
		d.Why = opt.Why
	}
	if opt.UserAsked {
		d.UserAsked = true
		d.Initiative = false
	}
	if opt.Initiative {
		d.Initiative = true
	}
	d.At = m.now()
	return m.saveDraftLocked(d)
}

func (m *Manager) mergeDraft(id domain.PluginID, dir, rel string, delta plugin.Delta) ([]byte, error) {
	prevText := m.previousPrompt(id, rel)
	current := filepath.Join(dir, filepath.FromSlash(rel))
	if data, err := os.ReadFile(current); err == nil {
		prevText = string(data)
	}
	prev := plugin.ParseBullets(prevText)
	m.mu.Lock()
	counts := append([]plugin.BulletCount(nil), m.drafts[id].counts()...)
	if live := m.liveBulletCountsLocked(id); len(counts) == 0 {
		counts = live
	}
	m.mu.Unlock()
	next, err := plugin.Merge(prev, delta, counts)
	if err != nil {
		return nil, err
	}
	return []byte(plugin.RenderBullets(next)), nil
}

func (d *draftState) counts() []plugin.BulletCount {
	if d == nil {
		return nil
	}
	return d.Bullets
}

func (m *Manager) liveBulletCountsLocked(id domain.PluginID) []plugin.BulletCount {
	st := m.state.Plugins[id]
	gen, ok := plugin.LiveGeneration(st.Generations, st.Live)
	if !ok {
		return nil
	}
	return gen.Bullets
}

func (m *Manager) nextDraftGenLocked(id domain.PluginID) int {
	return plugin.NextGeneration(m.state.Plugins[id].Generations)
}

func reservedDraft(id domain.PluginID) error {
	if plugin.IsBuiltIn(id) || strings.HasPrefix(string(id), "orb.") {
		return fmt.Errorf("%s is part of Orb.", id)
	}
	if !draftIDPattern.MatchString(string(id)) {
		return fmt.Errorf("%s is not a plugin id.", id)
	}
	return nil
}

func insideDir(dir, dest string) error {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return errors.New("That path is outside the draft.")
	}
	absDest, err := filepath.Abs(dest)
	if err != nil {
		return errors.New("That path is outside the draft.")
	}
	rel, err := filepath.Rel(absDir, absDest)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("That path is outside the draft.")
	}
	return nil
}

// notThroughLink refuses a write whose real folder is outside the draft, or
// whose file is a link: the lexical check alone would follow a symlink a
// copied folder brought in.
func notThroughLink(dir, dest string) error {
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return errors.New("That path is outside the draft.")
	}
	realParent, err := filepath.EvalSymlinks(filepath.Dir(dest))
	if err != nil {
		return errors.New("That path is outside the draft.")
	}
	if err := insideDir(realDir, filepath.Join(realParent, filepath.Base(dest))); err != nil {
		return err
	}
	if info, err := os.Lstat(dest); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return errors.New("That path is outside the draft.")
	}
	return nil
}

func writeFileAtomic(dest string, body []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".draft-*")
	if err != nil {
		return fmt.Errorf("write draft: %w", err)
	}
	name := tmp.Name()
	_, err = tmp.Write(body)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(name)
		return fmt.Errorf("write draft: %w", err)
	}
	if err := os.Rename(name, dest); err != nil {
		_ = os.Remove(name)
		return fmt.Errorf("write draft: %w", err)
	}
	return nil
}

// CheckPlugin checks a draft when one exists, otherwise the installed plugin.
// Each check of a draft counts toward the three repair rounds.
func (m *Manager) CheckPlugin(id domain.PluginID) plugin.Report {
	dir, draft := m.targetDir(id)
	env := m.env(id)
	if draft {
		env.OrbWritten = true
		env.PreviousPrompts = m.previousPrompts(id)
	}
	report := plugin.Check(os.DirFS(dir), env)
	if draft && m.noteRound(id) {
		report.Problems = append(report.Problems, domain.PluginProblem{
			Message: "This draft has used its three repair rounds.",
			Hint:    "It is reported, not proposed. Start a new draft when the evidence changes.",
		})
	}
	return report
}

// EvalPlugin runs the gate for a draft or an installed plugin.
func (m *Manager) EvalPlugin(ctx context.Context, id domain.PluginID) (domain.EvalScore, error) {
	dir, draft := m.targetDir(id)
	if draft && m.noteRound(id) {
		return domain.EvalScore{}, errors.New("This draft has used its three repair rounds.")
	}
	outcome := m.evaluateDir(ctx, id, dir, draft)
	if draft {
		m.mu.Lock()
		if d := m.drafts[id]; d != nil && outcome.Score.Total > 0 {
			d.Score = &outcome.Score
			_ = m.saveDraftLocked(d)
		}
		m.mu.Unlock()
	}
	if outcome.Err != nil {
		return outcome.Score, outcome.Err
	}
	return outcome.Score, nil
}

func (m *Manager) targetDir(id domain.PluginID) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d := m.drafts[id]; d != nil {
		return m.draftDir(id), true
	}
	return m.folderLocked(id), false
}

func (m *Manager) noteRound(id domain.PluginID) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.drafts[id]
	if d == nil {
		return false
	}
	if d.Reported {
		return true
	}
	d.Rounds++
	if d.Rounds > plugin.MaxRepairRounds {
		d.Reported = true
		d.Rounds = plugin.MaxRepairRounds
		_ = m.saveDraftLocked(d)
		return true
	}
	_ = m.saveDraftLocked(d)
	return false
}

func (m *Manager) evaluateDir(ctx context.Context, id domain.PluginID, dir string, draft bool) EvalOutcome {
	report := plugin.Check(os.DirFS(dir), m.checkEnv(id, draft))
	if len(report.Problems) > 0 {
		return EvalOutcome{Err: errors.New(report.Problems[0].Message)}
	}
	own := readCases(dir, report.Manifest)
	views := viewOK(dir, report.Manifest)
	m.mu.Lock()
	judge := m.judge
	signal := ""
	fresh := m.running[id] == nil && m.state.Plugins[id].Live == 0
	if d := m.drafts[id]; d != nil {
		signal = d.Signal
	}
	basePrompt := m.fragmentTextLocked(id)
	m.mu.Unlock()
	candPrompt := fragmentText(dir, report.Manifest)
	if candPrompt == "" {
		candPrompt = basePrompt
	}
	in := EvalInput{
		Judge: judge, Own: own, BaselinePrompt: basePrompt, CandidatePrompt: candPrompt,
		New: fresh, Signal: signal, Views: views, StageRunes: 180,
		Tools: stubTools(report.Manifest),
	}
	return Evaluate(ctx, in)
}

func (m *Manager) checkEnv(id domain.PluginID, draft bool) plugin.Env {
	env := m.env(id)
	if draft {
		env.OrbWritten = true
		env.PreviousPrompts = m.previousPrompts(id)
	}
	return env
}
