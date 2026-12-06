package application

import (
	"context"
	"fmt"
	"strings"
	"time"

	"orb.local/core/domain"
)

func (a *App) EnableTrigger(id domain.TriggerID, on bool) error {
	tr, ok := a.trigger(id)
	if !ok {
		return fmt.Errorf("that trigger is gone")
	}
	tr.Enabled = on
	if tr.Kind == domain.TriggerSchedule && on {
		if next, err := nextCron(tr.Spec, a.now()); err == nil {
			tr.NextFire = next
		}
	}
	a.putTrigger(tr)
	a.kickTriggers()
	return nil
}

func (a *App) DeleteTrigger(id domain.TriggerID) error {
	if _, ok := a.trigger(id); !ok {
		return fmt.Errorf("that trigger is gone")
	}
	a.hub.update(func(st *State) {
		out := st.Triggers[:0]
		for _, tr := range st.Triggers {
			if tr.ID != id {
				out = append(out, tr)
			}
		}
		st.Triggers = out
	})
	a.fpMu.Lock()
	delete(a.fingerprints, id)
	a.fpMu.Unlock()
	if a.deps.Store != nil {
		if err := a.deps.Store.DeleteTrigger(id); err != nil {
			return err
		}
	}
	a.kickTriggers()
	return nil
}

func (a *App) toolCreateTrigger(args map[string]any) (string, domain.TurnAction) {
	name := strArg(args, "name")
	kind := domain.TriggerKind(strArg(args, "kind"))
	spec := strArg(args, "spec")
	instruction := strArg(args, "instruction")
	if name == "" || instruction == "" {
		return "A trigger needs a name and an instruction.", domain.TurnAction{Kind: domain.ActionCreatedTrigger, Failed: true, Label: name}
	}
	if err := validateTrigger(kind, spec); err != nil {
		return oneLine(err), domain.TurnAction{Kind: domain.ActionCreatedTrigger, Failed: true, Label: name}
	}
	now := a.now()
	tr := domain.Trigger{
		ID: domain.TriggerID(a.mint("trg")), Name: name, Kind: kind, Spec: spec,
		Instruction: instruction, ByOrb: true, Enabled: false, CreatedAt: now,
	}
	if kind == domain.TriggerSchedule {
		if next, err := nextCron(spec, now); err == nil {
			tr.NextFire = next
		}
	}
	a.putTrigger(tr)
	a.postSuggestion(tr)
	a.kickTriggers()
	return "Created " + name + ", switched off until you arm it.", domain.TurnAction{
		Kind: domain.ActionCreatedTrigger, Ref: string(tr.ID), Label: name + " (off)",
	}
}

func validateTrigger(kind domain.TriggerKind, spec string) error {
	switch kind {
	case domain.TriggerSchedule:
		if _, err := parseCron(spec); err != nil {
			return fmt.Errorf("that schedule needs five cron fields")
		}
		return nil
	case domain.TriggerSession:
		if _, _, err := parseSessionSpec(spec); err != nil {
			return err
		}
		return nil
	case domain.TriggerWatchURL, domain.TriggerWatchPath:
		if strings.TrimSpace(spec) == "" {
			return fmt.Errorf("that trigger needs a target")
		}
		return nil
	default:
		return fmt.Errorf("unknown trigger kind")
	}
}

func parseSessionSpec(spec string) (string, domain.AgentID, error) {
	spec = strings.TrimSpace(strings.ToLower(spec))
	if spec == "" {
		return "", "", fmt.Errorf("a session trigger looks like finished or finished codex")
	}
	parts := strings.FieldsFunc(spec, func(r rune) bool {
		return r == ' ' || r == ':' || r == '@' || r == '/'
	})
	if len(parts) == 0 || len(parts) > 2 {
		return "", "", fmt.Errorf("a session trigger looks like finished or finished codex")
	}
	switch parts[0] {
	case "finished", "waiting", "failed":
	default:
		return "", "", fmt.Errorf("session triggers fire on finished, waiting, or failed")
	}
	var agent domain.AgentID
	if len(parts) == 2 {
		agent = domain.AgentID(parts[1])
	}
	return parts[0], agent, nil
}

func (a *App) putTrigger(tr domain.Trigger) {
	a.hub.update(func(st *State) {
		for i := range st.Triggers {
			if st.Triggers[i].ID == tr.ID {
				st.Triggers[i] = tr
				return
			}
		}
		st.Triggers = append(st.Triggers, tr)
	})
	if a.deps.Store != nil {
		if err := a.deps.Store.SaveTrigger(tr); err != nil {
			a.warn("save trigger", "err", err, "trigger", tr.ID)
		}
	}
}

func (a *App) trigger(id domain.TriggerID) (domain.Trigger, bool) {
	for _, tr := range a.Snapshot().Triggers {
		if tr.ID == id {
			return tr, true
		}
	}
	return domain.Trigger{}, false
}

func (a *App) kickTriggers() {
	select {
	case a.triggerKick <- struct{}{}:
	default:
	}
}

func (a *App) triggerLoop(ctx context.Context) {
	for {
		wait := a.nextWake()
		timer := a.clock.After(wait)
		select {
		case <-ctx.Done():
			return
		case <-a.triggerKick:
		case <-timer:
			a.tickTriggers(ctx)
		}
	}
}

func (a *App) nextWake() time.Duration {
	wait := a.watchEvery
	now := a.now()
	a.fpMu.Lock()
	last := a.lastWatch
	a.fpMu.Unlock()
	if !last.IsZero() {
		elapsed := now.Sub(last)
		if elapsed >= a.watchEvery {
			wait = 0
		} else {
			wait = a.watchEvery - elapsed
		}
	}
	for _, tr := range a.Snapshot().Triggers {
		if !tr.Enabled || tr.Kind != domain.TriggerSchedule || tr.NextFire.IsZero() {
			continue
		}
		d := tr.NextFire.Sub(now)
		if d < 0 {
			d = 0
		}
		if d < wait {
			wait = d
		}
	}
	if wait < 0 {
		wait = 0
	}
	return wait
}

func (a *App) tickTriggers(ctx context.Context) {
	now := a.now()
	for _, tr := range a.Snapshot().Triggers {
		if !tr.Enabled || tr.Kind != domain.TriggerSchedule || tr.NextFire.IsZero() {
			continue
		}
		if tr.NextFire.After(now) {
			continue
		}
		a.fireSchedule(tr, now)
	}
	a.pollWatches(ctx, now)
}

func (a *App) fireSchedule(tr domain.Trigger, now time.Time) {
	next, err := nextCron(tr.Spec, now)
	tr.LastFired = now
	if err != nil {
		tr.NextFire = now.Add(time.Hour)
	} else {
		tr.NextFire = next
	}
	a.putTrigger(tr)
	a.enqueueTrigger(tr, "")
}

func (a *App) pollWatches(ctx context.Context, now time.Time) {
	a.fpMu.Lock()
	due := a.lastWatch.IsZero() || now.Sub(a.lastWatch) >= a.watchEvery
	if due {
		a.lastWatch = now
	}
	a.fpMu.Unlock()
	if !due || a.deps.Watcher == nil {
		return
	}
	for _, tr := range a.Snapshot().Triggers {
		if !tr.Enabled || (tr.Kind != domain.TriggerWatchURL && tr.Kind != domain.TriggerWatchPath) {
			continue
		}
		fp, excerpt, err := a.deps.Watcher.Fingerprint(ctx, tr.Kind, tr.Spec)
		if err != nil {
			a.warn("watch", "err", err, "trigger", tr.ID)
			continue
		}
		a.fpMu.Lock()
		prev, seen := a.fingerprints[tr.ID]
		a.fingerprints[tr.ID] = fp
		a.fpMu.Unlock()
		if !seen || prev == fp {
			continue
		}
		a.enqueueTrigger(tr, excerpt)
	}
}

func (a *App) fireSessionTriggers(event string, agent domain.AgentID, sess domain.Session) {
	for _, tr := range a.Snapshot().Triggers {
		if !tr.Enabled || tr.Kind != domain.TriggerSession {
			continue
		}
		ev, want, err := parseSessionSpec(tr.Spec)
		if err != nil || ev != event {
			continue
		}
		if want != "" && !strings.EqualFold(string(want), string(agent)) {
			continue
		}
		tr.LastFired = a.now()
		a.putTrigger(tr)
		excerpt := sess.Title
		a.enqueueTrigger(tr, excerpt)
	}
}

func (a *App) enqueueTrigger(tr domain.Trigger, excerpt string) {
	ctx, cancel := context.WithCancel(a.ctx())
	a.enqueue(job{
		ctx: ctx, cancel: cancel, kind: jobTrigger,
		text: tr.Instruction, trigger: tr.ID, excerpt: excerpt,
		userTurn: domain.TurnID(a.mint("turn")),
		orbTurn:  domain.TurnID(a.mint("turn")),
	})
}

func (a *App) finishTrigger(j job, outcome string) {
	outcome = clipWords(strings.TrimSpace(outcome), 24)
	if outcome == "" {
		outcome = "Done."
	}
	tr, ok := a.trigger(j.trigger)
	if ok {
		tr.LastFired = a.now()
		tr.LastOutcome = outcome
		if tr.Kind == domain.TriggerSchedule {
			if next, err := nextCron(tr.Spec, tr.LastFired); err == nil {
				tr.NextFire = next
			}
		}
		a.putTrigger(tr)
		feedID := a.postTriggerCard(tr, outcome, j.excerpt)
		if a.worthSaying(outcome) {
			a.speakTrigger(j, outcome, feedID)
		}
		return
	}
}

func (a *App) worthSaying(text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	return a.maySpeakUnprompted()
}

func (a *App) speakTrigger(j job, text string, feed domain.FeedID) {
	if !a.isListening() {
		return
	}
	if !a.voiceIdle() {
		a.pushDeferred(speechItem{text: text, turn: j.orbTurn, feed: feed})
		return
	}
	gen := a.voiceGen.Load()
	if err := a.speakAll(j.ctx, gen, j.orbTurn, text); err != nil {
		return
	}
	a.markFeedSpoken(feed)
}
