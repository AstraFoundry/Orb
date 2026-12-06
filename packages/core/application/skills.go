package application

import (
	"fmt"
	"strings"
	"sync"

	"orb.local/core/domain"
)

func (a *App) Learn(target string) error {
	target = strings.TrimSpace(target)
	if target == "" {
		return fmt.Errorf("say what to learn")
	}
	if a.deps.Skills == nil {
		return fmt.Errorf("skills are not available")
	}
	now := a.now()
	sk := domain.Skill{
		ID: domain.SkillID(a.mint("skill")), Name: target, Target: target,
		Kind: skillKind(target), Status: domain.SkillLearning, CreatedAt: now,
	}
	a.putSkill(sk)
	go a.runLearn(sk.ID, target)
	return nil
}

func (a *App) runLearn(id domain.SkillID, target string) {
	sk, err := a.deps.Skills.Learn(a.ctx(), target)
	if a.skillGone(id) {
		return
	}
	if err != nil {
		cur, ok := a.findSkill(string(id))
		if !ok {
			cur = domain.Skill{ID: id, Name: target, Target: target}
		}
		cur.Status = domain.SkillFailed
		cur.Problem = oneLine(err)
		a.putSkill(cur)
		a.postLearned(target, cur.Problem, "Orb", id)
		return
	}
	if sk.ID == "" {
		sk.ID = id
	}
	if sk.Name == "" {
		sk.Name = target
	}
	if sk.Target == "" {
		sk.Target = target
	}
	if sk.Status == "" || sk.Status == domain.SkillLearning {
		sk.Status = domain.SkillReady
	}
	if sk.CreatedAt.IsZero() {
		sk.CreatedAt = a.now()
	}
	a.putSkill(sk)
	body := sk.Description
	if body == "" {
		body = "Ready to use."
	}
	a.postLearned(sk.Name, body, "Orb", sk.ID)
}

func skillKind(target string) domain.SkillKind {
	low := strings.ToLower(target)
	switch {
	case strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://"):
		return domain.SkillWeb
	case strings.HasSuffix(low, ".app"):
		return domain.SkillApp
	default:
		return domain.SkillCLI
	}
}

func (a *App) DeleteSkill(id domain.SkillID) error {
	if _, ok := a.findSkill(string(id)); !ok {
		return fmt.Errorf("that skill is gone")
	}
	a.hub.update(func(st *State) {
		out := st.Skills[:0]
		for _, sk := range st.Skills {
			if sk.ID != id {
				out = append(out, sk)
			}
		}
		st.Skills = out
	})
	if a.deps.Store != nil {
		if err := a.deps.Store.DeleteSkill(id); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) Forget(id domain.FactID) error {
	var found bool
	a.hub.update(func(st *State) {
		out := st.Facts[:0]
		for _, f := range st.Facts {
			if f.ID == id {
				found = true
				continue
			}
			out = append(out, f)
		}
		st.Facts = out
	})
	if !found {
		return fmt.Errorf("that fact is gone")
	}
	if a.deps.Store != nil {
		if err := a.deps.Store.DeleteFact(id); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) ProbeAgents() {
	if a.deps.Agents == nil {
		return
	}
	known := a.deps.Agents.Known()
	a.hub.update(func(st *State) {
		prefs := map[domain.AgentID]bool{}
		for _, ag := range st.Agents {
			prefs[ag.ID] = ag.Enabled
		}
		next := cloneAgents(known)
		for i := range next {
			next[i].Availability = domain.AgentProbing
			if on, ok := prefs[next[i].ID]; ok {
				next[i].Enabled = on
			}
		}
		st.Agents = next
	})
	ctx := a.ctx()
	var wg sync.WaitGroup
	for _, ag := range known {
		wg.Add(1)
		go func(ag domain.Agent) {
			defer wg.Done()
			probed := a.deps.Agents.Probe(ctx, ag)
			probed.Enabled = a.prefersEnabled(probed)
			a.hub.update(func(st *State) {
				for i := range st.Agents {
					if st.Agents[i].ID != probed.ID {
						continue
					}
					// A toggle while this row was still probing is reapplied
					// from the store after every probe returns.
					st.Agents[i] = probed
					return
				}
				st.Agents = append(st.Agents, probed)
			})
		}(ag)
	}
	go func() {
		wg.Wait()
		a.reapplyPrefs()
	}()
}

func (a *App) prefersEnabled(ag domain.Agent) bool {
	if a.deps.Store != nil {
		prefs, err := a.deps.Store.AgentPrefs()
		if err == nil {
			if on, ok := prefs[ag.ID]; ok {
				return on
			}
		}
	}
	return ag.Availability == domain.AgentReady
}

func (a *App) reapplyPrefs() {
	if a.deps.Store == nil {
		return
	}
	prefs, err := a.deps.Store.AgentPrefs()
	if err != nil {
		return
	}
	a.hub.update(func(st *State) {
		for i := range st.Agents {
			if on, ok := prefs[st.Agents[i].ID]; ok {
				st.Agents[i].Enabled = on
				continue
			}
			if st.Agents[i].Availability == domain.AgentReady {
				st.Agents[i].Enabled = true
			}
		}
	})
}

func (a *App) EnableAgent(id domain.AgentID, on bool) error {
	found := false
	a.hub.update(func(st *State) {
		for i := range st.Agents {
			if st.Agents[i].ID == id {
				st.Agents[i].Enabled = on
				found = true
			}
		}
	})
	if !found {
		return fmt.Errorf("that agent is not in the catalog")
	}
	if a.deps.Store == nil {
		return nil
	}
	if err := a.deps.Store.SaveAgentPref(id, on); err != nil {
		return err
	}
	return nil
}

func (a *App) ScanBorrowables() {
	if a.deps.Borrowing == nil {
		return
	}
	go func() {
		items, err := a.deps.Borrowing.Scan(a.ctx())
		if err != nil {
			a.warn("borrow scan", "err", err)
			return
		}
		a.hub.update(func(st *State) { st.Borrowables = append([]domain.Borrowable(nil), items...) })
	}()
}

func (a *App) Borrow(ids []string) error {
	if a.deps.Borrowing == nil {
		return fmt.Errorf("borrowing is not available")
	}
	want := map[string]bool{}
	for _, id := range ids {
		if strings.TrimSpace(id) != "" {
			want[id] = true
		}
	}
	if len(want) == 0 {
		return fmt.Errorf("nothing to borrow")
	}
	var items []domain.Borrowable
	for _, b := range a.Snapshot().Borrowables {
		if want[b.ID] {
			items = append(items, b)
			delete(want, b.ID)
		}
	}
	if len(want) > 0 {
		return fmt.Errorf("that item is not in the scan")
	}
	if err := a.deps.Borrowing.Borrow(a.ctx(), items); err != nil {
		return err
	}
	names := make([]string, 0, len(items))
	a.hub.update(func(st *State) {
		for i := range st.Borrowables {
			for _, it := range items {
				if st.Borrowables[i].ID == it.ID {
					st.Borrowables[i].Borrowed = true
				}
			}
		}
	})
	for _, it := range items {
		names = append(names, it.Name)
	}
	a.postLearned("Borrowed", strings.Join(names, ", "), "Orb", "")
	return nil
}

func (a *App) putSkill(sk domain.Skill) {
	a.hub.update(func(st *State) {
		for i := range st.Skills {
			if st.Skills[i].ID == sk.ID {
				st.Skills[i] = sk
				return
			}
		}
		st.Skills = append(st.Skills, sk)
	})
	if a.deps.Store != nil {
		if err := a.deps.Store.SaveSkill(sk); err != nil {
			a.warn("save skill", "err", err, "skill", sk.ID)
		}
	}
}

func (a *App) findSkill(key string) (domain.Skill, bool) {
	key = strings.TrimSpace(key)
	low := strings.ToLower(key)
	for _, sk := range a.Snapshot().Skills {
		if string(sk.ID) == key || strings.ToLower(sk.Name) == low {
			return sk, true
		}
	}
	return domain.Skill{}, false
}

func (a *App) skillGone(id domain.SkillID) bool {
	_, ok := a.findSkill(string(id))
	return !ok
}

func (a *App) touchSkill(id domain.SkillID) {
	sk, ok := a.findSkill(string(id))
	if !ok {
		return
	}
	sk.UsedAt = a.now()
	a.putSkill(sk)
}
