package application

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"orb.local/core/domain"
)

const systemBase = `You are Orb, the one place you talk to, which drives the agents you already use. You mount those agents; you do not replace them.

Speak in a concise spoken voice. Reply in the user's language. One or two short sentences unless the user asks for more. Never read code or long lists aloud. When you delegate, say what you handed off and to whom. Use tools to act. Do not claim you did something you did not do.

The user may talk over you. Work you delegate keeps running until they stop it.`

func (a *App) runUserTurn(j job) {
	if j.ctx.Err() != nil {
		return
	}
	if j.userTurn == "" {
		j.userTurn = domain.TurnID(a.mint("turn"))
	}
	if j.orbTurn == "" {
		j.orbTurn = domain.TurnID(a.mint("turn"))
	}
	a.writeUserTurn(j)
	if j.ctx.Err() != nil {
		return
	}
	a.writeOrbTurn(j)
	a.runToolLoop(j)
}

func (a *App) runHidden(j job) {
	if j.orbTurn == "" {
		j.orbTurn = domain.TurnID(a.mint("turn"))
	}
	a.writeOrbTurn(j)
	a.runToolLoop(j)
}

func (a *App) runTriggerJob(j job) {
	if j.userTurn == "" {
		j.userTurn = domain.TurnID(a.mint("turn"))
	}
	if j.orbTurn == "" {
		j.orbTurn = domain.TurnID(a.mint("turn"))
	}
	// The instruction is visible so the next turn knows why Orb spoke.
	j.typed = false
	j.speak = false
	a.writeUserTurn(j)
	a.writeOrbTurn(j)
	a.runToolLoop(j)
	if j.ctx.Err() != nil {
		return
	}
	turn, ok := a.mutateTurn(j.orbTurn, func(*domain.Turn) {})
	outcome := ""
	if ok {
		outcome = strings.TrimSpace(turn.Text)
	}
	a.finishTrigger(j, outcome)
}

func (a *App) runSpeakJob(j job) {
	if strings.TrimSpace(j.text) == "" {
		return
	}
	if j.orbTurn == "" {
		j.orbTurn = domain.TurnID(a.mint("turn"))
		a.ensureTurn(domain.Turn{
			ID: j.orbTurn, Speaker: domain.SpeakerOrb, Text: j.text,
			At: a.now(),
		})
	}
	if j.ctx.Err() != nil {
		a.finishCancelled(j)
		return
	}
	if j.askSession != "" && j.askRequest != "" {
		a.armSpeakingAsk(j.askSession, j.askRequest)
		defer a.clearSpeakingAsk(j.askSession, j.askRequest)
	}
	if j.gen != 0 {
		a.notePhase(j.gen, domain.VoiceThinking)
	}
	if err := a.speakAll(j.ctx, j.gen, j.orbTurn, j.text); err != nil {
		a.finishCancelled(j)
		return
	}
	turn, ok := a.mutateTurn(j.orbTurn, func(t *domain.Turn) {
		if t.Text == "" {
			t.Text = j.text
		}
		t.Done = true
	})
	if ok {
		a.saveTurn(turn)
	}
	a.markFeedSpoken(j.feed)
	if j.gen != 0 {
		a.notePhase(j.gen, domain.VoiceListening)
	}
}

func (a *App) upsertUser(id domain.TurnID, text string, typed bool) {
	if id == "" {
		return
	}
	if _, ok := a.mutateTurn(id, func(t *domain.Turn) {
		t.Speaker = domain.SpeakerUser
		t.Text = text
		t.Typed = typed
		t.Done = true
	}); ok {
		if turn, ok := a.mutateTurn(id, func(*domain.Turn) {}); ok {
			a.saveTurn(turn)
		}
		return
	}
	t := domain.Turn{
		ID: id, Speaker: domain.SpeakerUser, Text: text, Typed: typed, Done: true, At: a.now(),
	}
	a.ensureTurn(t)
	a.saveTurn(t)
}

func (a *App) writeUserTurn(j job) {
	now := a.now()
	if _, ok := a.mutateTurn(j.userTurn, func(t *domain.Turn) {
		// A spoken transcript is owned by the voice loop, which may already
		// have replaced it with a longer final.
		if j.speak {
			return
		}
		t.Text = j.text
		t.Typed = j.typed
		t.Done = true
	}); ok {
		if !j.speak {
			if turn, ok := a.mutateTurn(j.userTurn, func(*domain.Turn) {}); ok {
				a.saveTurn(turn)
			}
		}
		return
	}
	t := domain.Turn{
		ID: j.userTurn, Speaker: domain.SpeakerUser, Text: j.text,
		Typed: j.typed, Done: true, At: now,
	}
	a.ensureTurn(t)
	a.saveTurn(t)
}

func (a *App) writeOrbTurn(j job) {
	if _, ok := a.mutateTurn(j.orbTurn, func(*domain.Turn) {}); ok {
		return
	}
	a.ensureTurn(domain.Turn{
		ID: j.orbTurn, Speaker: domain.SpeakerOrb, At: a.now(),
	})
	if j.speak && j.gen != 0 {
		a.notePhase(j.gen, domain.VoiceThinking)
	}
}

func (a *App) runToolLoop(j job) {
	if a.deps.Brain == nil {
		a.failOrb(j, fmt.Errorf("no language model"))
		return
	}
	var pipe *speakPipe
	if j.speak {
		pipe = a.openSpeak(j.ctx, j.gen, j.orbTurn)
		defer func() { _ = pipe.finish() }()
	}
	messages := a.contextMessages(j)
	var full strings.Builder
	split := clauseSplitter{}
	for round := 0; round < maxToolRounds; round++ {
		if j.ctx.Err() != nil {
			a.finishCancelled(j)
			return
		}
		ch, err := a.deps.Brain.Stream(j.ctx, messages, toolSpecs())
		if err != nil {
			if j.ctx.Err() != nil {
				a.finishCancelled(j)
				return
			}
			a.failOrb(j, err)
			return
		}
		var roundText strings.Builder
		var calls []ToolCall
		for d := range ch {
			if d.Err != nil {
				if j.ctx.Err() != nil {
					a.finishCancelled(j)
					return
				}
				a.failOrb(j, d.Err)
				return
			}
			if d.Text != "" {
				if roundText.Len() == 0 {
					if sep := segmentSep(full.String(), d.Text); sep != "" {
						full.WriteString(sep)
						if err := feedClauses(pipe, &split, sep); err != nil {
							a.finishCancelled(j)
							return
						}
					}
				}
				roundText.WriteString(d.Text)
				full.WriteString(d.Text)
				a.mutateTurn(j.orbTurn, func(t *domain.Turn) { t.Text = full.String() })
				if err := feedClauses(pipe, &split, d.Text); err != nil {
					a.finishCancelled(j)
					return
				}
			}
			if len(d.ToolCalls) > 0 {
				calls = append(calls, d.ToolCalls...)
			}
		}
		if j.ctx.Err() != nil {
			a.finishCancelled(j)
			return
		}
		if len(calls) == 0 {
			if err := flushSpeak(pipe, &split); err != nil {
				a.finishCancelled(j)
				return
			}
			break
		}
		if err := flushSpeak(pipe, &split); err != nil {
			a.finishCancelled(j)
			return
		}
		messages = append(messages, ChatMessage{
			Role: "assistant", Content: roundText.String(), ToolCalls: calls,
		})
		for _, call := range calls {
			if j.ctx.Err() != nil {
				a.finishCancelled(j)
				return
			}
			result := a.execTool(j.ctx, j.orbTurn, call)
			messages = append(messages, ChatMessage{
				Role: "tool", ToolCallID: call.ID, Content: result,
			})
		}
	}
	if pipe != nil {
		if err := pipe.finish(); err != nil {
			a.finishCancelled(j)
			return
		}
	}
	turn, ok := a.mutateTurn(j.orbTurn, func(t *domain.Turn) {
		t.Text = full.String()
		t.Done = true
		for i := range t.Actions {
			if t.Actions[i].Pending {
				t.Actions[i].Pending = false
			}
		}
	})
	if ok {
		a.saveTurn(turn)
	}
	if j.speak && j.gen != 0 {
		a.notePhase(j.gen, domain.VoiceListening)
	}
}

func (a *App) failOrb(j job, err error) {
	a.warn("brain", "err", err)
	msg := "Something went wrong on my side."
	if a.Snapshot().Settings.Language == SimplifiedChinese {
		msg = "我这边出了点问题。"
	}
	turn, ok := a.mutateTurn(j.orbTurn, func(t *domain.Turn) {
		if strings.TrimSpace(t.Text) == "" {
			t.Text = msg
		}
		t.Done = true
	})
	if ok {
		a.saveTurn(turn)
	}
	if j.speak && j.gen != 0 {
		a.notePhase(j.gen, domain.VoiceListening)
	}
}

func (a *App) contextMessages(j job) []ChatMessage {
	st := a.Snapshot()
	msgs := []ChatMessage{
		{Role: "system", Content: systemPrompt(st)},
		{Role: "system", Content: factsBlock(st.Facts)},
		{Role: "system", Content: rosterBlock(st.Sessions)},
	}
	turns := st.Conversation
	if len(turns) > contextTurnLimit {
		turns = turns[len(turns)-contextTurnLimit:]
	}
	for _, t := range turns {
		if t.ID == j.orbTurn {
			continue
		}
		content := heardText(t)
		if strings.TrimSpace(content) == "" {
			continue
		}
		role := "user"
		if t.Speaker == domain.SpeakerOrb {
			role = "assistant"
		}
		msgs = append(msgs, ChatMessage{Role: role, Content: content})
	}
	if j.kind == jobHidden || !containsUser(msgs, j.text) {
		msgs = append(msgs, ChatMessage{Role: "user", Content: j.text})
	}
	return msgs
}

func containsUser(msgs []ChatMessage, text string) bool {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" && msgs[i].Content == text {
			return true
		}
	}
	return false
}

func heardText(t domain.Turn) string {
	if t.Speaker == domain.SpeakerOrb && t.Interrupted {
		if t.Spoken >= 0 && t.Spoken <= len(t.Text) {
			return t.Text[:t.Spoken]
		}
	}
	return t.Text
}

func systemPrompt(st State) string {
	lang := "English"
	if st.Settings.Language == SimplifiedChinese {
		lang = "Simplified Chinese"
	}
	return systemBase + "\n\nThe user's language is " + lang + "."
}

func factsBlock(facts []domain.Fact) string {
	var b strings.Builder
	b.WriteString("# Memory\n")
	if len(facts) == 0 {
		b.WriteString("(none)\n")
		return b.String()
	}
	for _, f := range facts {
		b.WriteString("- ")
		b.WriteString(strings.TrimSpace(f.Text))
		b.WriteString("\n")
	}
	return b.String()
}

func rosterBlock(sessions []domain.Session) string {
	var b strings.Builder
	b.WriteString("# Sessions\nid | agent | title | status | summary\n")
	n := 0
	for _, s := range sessions {
		if s.Status == domain.SessionClosed {
			continue
		}
		fmt.Fprintf(&b, "%s | %s | %s | %s | %s\n", s.ID, s.AgentID, s.Title, s.Status, s.Summary)
		n++
	}
	if n == 0 {
		b.WriteString("(none)\n")
	}
	return b.String()
}

func toolSpecs() []ToolSpec {
	return []ToolSpec{
		{Name: "list_agents", Description: "List the coding agents Orb can drive, and whether each is ready.", Parameters: objSchema(nil, nil)},
		{Name: "list_sessions", Description: "List sessions Orb is driving, newest first.", Parameters: objSchema(nil, nil)},
		{Name: "open_session", Description: "Open a session on a mounted agent and hand it a task. Returns immediately; the agent works in the background.", Parameters: objSchema(map[string]any{
			"agent": strProp("Agent id, such as codex or claude."),
			"task":  strProp("What the agent should do."),
			"cwd":   strProp("Working directory. Optional."),
			"title": strProp("Short title. Optional."),
		}, []string{"agent", "task"})},
		{Name: "prompt_session", Description: "Send a follow-up to an existing session. Returns immediately.", Parameters: objSchema(map[string]any{
			"session": strProp("Session id."),
			"text":    strProp("The follow-up."),
		}, []string{"session", "text"})},
		{Name: "cancel_session", Description: "Stop the turn a session is running.", Parameters: objSchema(map[string]any{
			"session": strProp("Session id."),
		}, []string{"session"})},
		{Name: "answer_permission", Description: "Answer a session's open permission request.", Parameters: objSchema(map[string]any{
			"session": strProp("Session id."),
			"choice": map[string]any{
				"type": "string", "enum": []string{"allow_once", "allow_always", "reject"},
				"description": "allow_once, allow_always, or reject.",
			},
		}, []string{"session", "choice"})},
		{Name: "session_detail", Description: "Summarize the latest entries of a session.", Parameters: objSchema(map[string]any{
			"session": strProp("Session id."),
		}, []string{"session"})},
		{Name: "create_trigger", Description: "Propose a trigger. It is created disabled until the user arms it.", Parameters: objSchema(map[string]any{
			"name":        strProp("Short name."),
			"kind":        map[string]any{"type": "string", "enum": []string{"schedule", "session", "watch-url", "watch-path"}},
			"spec":        strProp("Cron (5 fields), session event (finished, waiting, failed, optional agent), URL, or path."),
			"instruction": strProp("What Orb should do when it fires, as if the user said it."),
		}, []string{"name", "kind", "spec", "instruction"})},
		{Name: "list_triggers", Description: "List triggers.", Parameters: objSchema(nil, nil)},
		{Name: "set_trigger", Description: "Enable or disable a trigger.", Parameters: objSchema(map[string]any{
			"trigger": strProp("Trigger id."),
			"enabled": map[string]any{"type": "boolean"},
		}, []string{"trigger", "enabled"})},
		{Name: "list_skills", Description: "List skills Orb can run.", Parameters: objSchema(nil, nil)},
		{Name: "run_skill", Description: "Run one command of a skill.", Parameters: objSchema(map[string]any{
			"skill":   strProp("Skill id or name."),
			"command": strProp("Command name."),
			"args":    map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
		}, []string{"skill", "command"})},
		{Name: "learn_skill", Description: "Start learning a skill from a website URL or an app path.", Parameters: objSchema(map[string]any{
			"target": strProp("URL or app path."),
		}, []string{"target"})},
		{Name: "remember", Description: "Remember one fact about the user or their work.", Parameters: objSchema(map[string]any{
			"text": strProp("The fact, one sentence."),
		}, []string{"text"})},
		{Name: "forget", Description: "Forget a fact by id or by its text.", Parameters: objSchema(map[string]any{
			"fact": strProp("Fact id or text."),
		}, []string{"fact"})},
	}
}

func objSchema(props map[string]any, required []string) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	s := map[string]any{
		"type":                 "object",
		"properties":           props,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func strProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func (a *App) execTool(ctx context.Context, turn domain.TurnID, call ToolCall) string {
	args, err := parseArgs(call.Arguments)
	label := call.Name
	if err != nil {
		a.addChip(turn, domain.TurnAction{
			Kind: domain.ActionLookedUp, Label: label, Failed: true,
		})
		return "Those arguments were not valid JSON."
	}
	idx := a.addChip(turn, domain.TurnAction{
		Kind: chipKind(call.Name), Label: label, Pending: true,
	})
	result, action := a.dispatchTool(ctx, call.Name, args)
	action.Pending = false
	if action.Kind == "" {
		action.Kind = chipKind(call.Name)
	}
	if action.Label == "" {
		action.Label = label
	}
	a.setChip(turn, idx, action)
	return result
}

func parseArgs(s string) (map[string]any, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return map[string]any{}, nil
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		return nil, err
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

func strArg(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	default:
		return strings.TrimSpace(fmt.Sprint(t))
	}
}

func boolArg(m map[string]any, key string) bool {
	switch v := m[key].(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(v, "true") || v == "1"
	default:
		return false
	}
}

func chipKind(name string) domain.ActionKind {
	switch name {
	case "open_session":
		return domain.ActionOpenedSession
	case "prompt_session":
		return domain.ActionPromptedSession
	case "cancel_session":
		return domain.ActionCancelledSession
	case "answer_permission":
		return domain.ActionAnsweredPermission
	case "create_trigger", "set_trigger":
		return domain.ActionCreatedTrigger
	case "run_skill":
		return domain.ActionRanSkill
	case "learn_skill":
		return domain.ActionLearnedSkill
	case "remember", "forget":
		return domain.ActionRemembered
	default:
		return domain.ActionLookedUp
	}
}

func (a *App) addChip(turn domain.TurnID, action domain.TurnAction) int {
	idx := -1
	a.mutateTurn(turn, func(t *domain.Turn) {
		t.Actions = append(t.Actions, action)
		idx = len(t.Actions) - 1
	})
	return idx
}

func (a *App) setChip(turn domain.TurnID, idx int, action domain.TurnAction) {
	if idx < 0 {
		return
	}
	a.mutateTurn(turn, func(t *domain.Turn) {
		if idx >= len(t.Actions) {
			return
		}
		t.Actions[idx] = action
	})
}

func (a *App) dispatchTool(ctx context.Context, name string, args map[string]any) (string, domain.TurnAction) {
	switch name {
	case "list_agents":
		return a.toolListAgents()
	case "list_sessions":
		return a.toolListSessions()
	case "open_session":
		return a.toolOpenSession(args)
	case "prompt_session":
		return a.toolPrompt(args)
	case "cancel_session":
		return a.toolCancel(args)
	case "answer_permission":
		return a.toolAnswer(args)
	case "session_detail":
		return a.toolDetail(args)
	case "create_trigger":
		return a.toolCreateTrigger(args)
	case "list_triggers":
		return a.toolListTriggers()
	case "set_trigger":
		return a.toolSetTrigger(args)
	case "list_skills":
		return a.toolListSkills()
	case "run_skill":
		return a.toolRunSkill(ctx, args)
	case "learn_skill":
		return a.toolLearn(args)
	case "remember":
		return a.toolRemember(args)
	case "forget":
		return a.toolForget(args)
	default:
		return "Unknown tool " + name + ".", domain.TurnAction{Failed: true, Label: name}
	}
}

func (a *App) toolListAgents() (string, domain.TurnAction) {
	st := a.Snapshot()
	type row struct {
		ID, Name, Availability string
		Enabled                bool
	}
	rows := make([]row, 0, len(st.Agents))
	for _, ag := range st.Agents {
		rows = append(rows, row{string(ag.ID), ag.Name, string(ag.Availability), ag.Enabled})
	}
	b, _ := json.Marshal(rows)
	return string(b), domain.TurnAction{Kind: domain.ActionLookedUp, Label: "Agents"}
}

func (a *App) toolListSessions() (string, domain.TurnAction) {
	st := a.Snapshot()
	type row struct {
		ID, Agent, Title, Status, Summary string
	}
	var rows []row
	for _, s := range st.Sessions {
		if s.Status == domain.SessionClosed {
			continue
		}
		rows = append(rows, row{string(s.ID), string(s.AgentID), s.Title, string(s.Status), s.Summary})
	}
	b, _ := json.Marshal(rows)
	return string(b), domain.TurnAction{Kind: domain.ActionLookedUp, Label: "Sessions"}
}

func (a *App) toolOpenSession(args map[string]any) (string, domain.TurnAction) {
	agent := domain.AgentID(strArg(args, "agent"))
	task := strArg(args, "task")
	id, err := a.openSession(OpenSession{
		Agent: agent, Cwd: strArg(args, "cwd"), Prompt: task, Title: strArg(args, "title"),
	}, "orb")
	if err != nil {
		return oneLine(err), domain.TurnAction{Kind: domain.ActionOpenedSession, Label: string(agent), Failed: true}
	}
	name := a.agentName(agent)
	title := strArg(args, "title")
	if title == "" {
		title = titleFromPrompt(task)
	}
	label := name + " · " + title
	return "Opened session " + string(id) + " on " + name + ". It is working in the background.", domain.TurnAction{
		Kind: domain.ActionOpenedSession, Label: label, Ref: string(id),
	}
}

func (a *App) toolPrompt(args map[string]any) (string, domain.TurnAction) {
	id := domain.SessionID(strArg(args, "session"))
	text := strArg(args, "text")
	if err := a.promptAs(id, text, "orb"); err != nil {
		return oneLine(err), domain.TurnAction{Kind: domain.ActionPromptedSession, Ref: string(id), Label: string(id), Failed: true}
	}
	return "Sent that to " + string(id) + ".", domain.TurnAction{
		Kind: domain.ActionPromptedSession, Ref: string(id), Label: a.sessionLabel(id),
	}
}

func (a *App) toolCancel(args map[string]any) (string, domain.TurnAction) {
	id := domain.SessionID(strArg(args, "session"))
	if err := a.Cancel(id); err != nil {
		return oneLine(err), domain.TurnAction{Kind: domain.ActionCancelledSession, Ref: string(id), Label: string(id), Failed: true}
	}
	return "Stopped " + string(id) + ".", domain.TurnAction{
		Kind: domain.ActionCancelledSession, Ref: string(id), Label: a.sessionLabel(id),
	}
}

func (a *App) toolAnswer(args map[string]any) (string, domain.TurnAction) {
	id := domain.SessionID(strArg(args, "session"))
	choice := strArg(args, "choice")
	sess, ok := a.session(id)
	if !ok || sess.Pending == nil {
		return "That session is not waiting on a decision.", domain.TurnAction{Kind: domain.ActionAnsweredPermission, Ref: string(id), Failed: true, Label: string(id)}
	}
	opt, ok := optionForChoice(sess.Pending.Options, choice)
	if !ok {
		return "That choice is not one of the options.", domain.TurnAction{Kind: domain.ActionAnsweredPermission, Ref: string(id), Failed: true, Label: choice}
	}
	if err := a.Answer(id, sess.Pending.ID, opt.ID); err != nil {
		return oneLine(err), domain.TurnAction{Kind: domain.ActionAnsweredPermission, Ref: string(id), Failed: true, Label: opt.Name}
	}
	return "Answered: " + opt.Name + ".", domain.TurnAction{
		Kind: domain.ActionAnsweredPermission, Ref: string(id), Label: opt.Name,
	}
}

func (a *App) toolDetail(args map[string]any) (string, domain.TurnAction) {
	id := domain.SessionID(strArg(args, "session"))
	tl := a.Timeline(id)
	if _, ok := a.session(id); !ok {
		return "That session is gone.", domain.TurnAction{Failed: true, Label: string(id), Kind: domain.ActionLookedUp}
	}
	return summarizeEntries(tl), domain.TurnAction{Kind: domain.ActionLookedUp, Ref: string(id), Label: a.sessionLabel(id)}
}

func summarizeEntries(tl []domain.Entry) string {
	if len(tl) == 0 {
		return "No entries yet."
	}
	const keep = 8
	if len(tl) > keep {
		tl = tl[len(tl)-keep:]
	}
	var b strings.Builder
	for _, e := range tl {
		switch e.Kind {
		case domain.EntryTool:
			if e.Tool != nil {
				fmt.Fprintf(&b, "tool %s (%s): %s\n", e.Tool.Title, e.Tool.Status, clipRunes(e.Tool.Output, 160))
			}
		case domain.EntryPermission:
			if e.Permission != nil {
				fmt.Fprintf(&b, "permission %s answer=%s\n", e.Permission.Title, e.Answer)
			}
		default:
			if text := clipRunes(e.Text, 200); text != "" {
				fmt.Fprintf(&b, "%s: %s\n", e.Kind, text)
			}
		}
	}
	return strings.TrimSpace(b.String())
}

func (a *App) toolListTriggers() (string, domain.TurnAction) {
	st := a.Snapshot()
	type row struct {
		ID, Name, Kind, Spec string
		Enabled              bool
	}
	rows := make([]row, 0, len(st.Triggers))
	for _, tr := range st.Triggers {
		rows = append(rows, row{string(tr.ID), tr.Name, string(tr.Kind), tr.Spec, tr.Enabled})
	}
	b, _ := json.Marshal(rows)
	return string(b), domain.TurnAction{Kind: domain.ActionLookedUp, Label: "Triggers"}
}

func (a *App) toolSetTrigger(args map[string]any) (string, domain.TurnAction) {
	id := domain.TriggerID(strArg(args, "trigger"))
	on := boolArg(args, "enabled")
	if err := a.EnableTrigger(id, on); err != nil {
		return oneLine(err), domain.TurnAction{Kind: domain.ActionCreatedTrigger, Ref: string(id), Failed: true, Label: string(id)}
	}
	state := "off"
	if on {
		state = "on"
	}
	return "Trigger " + string(id) + " is " + state + ".", domain.TurnAction{
		Kind: domain.ActionCreatedTrigger, Ref: string(id), Label: string(id) + " " + state,
	}
}

func (a *App) toolListSkills() (string, domain.TurnAction) {
	st := a.Snapshot()
	type row struct {
		ID, Name, Status string
		Commands         []string
	}
	rows := make([]row, 0, len(st.Skills))
	for _, s := range st.Skills {
		var cmds []string
		for _, c := range s.Commands {
			cmds = append(cmds, c.Name)
		}
		rows = append(rows, row{string(s.ID), s.Name, string(s.Status), cmds})
	}
	b, _ := json.Marshal(rows)
	return string(b), domain.TurnAction{Kind: domain.ActionLookedUp, Label: "Skills"}
}

func (a *App) toolRunSkill(ctx context.Context, args map[string]any) (string, domain.TurnAction) {
	skill, ok := a.findSkill(strArg(args, "skill"))
	if !ok {
		return "That skill is not here.", domain.TurnAction{Kind: domain.ActionRanSkill, Failed: true, Label: strArg(args, "skill")}
	}
	if a.deps.Skills == nil {
		return "Skills are not available.", domain.TurnAction{Kind: domain.ActionRanSkill, Failed: true, Label: skill.Name}
	}
	cmd := strArg(args, "command")
	argMap := map[string]string{}
	if raw, ok := args["args"].(map[string]any); ok {
		for k, v := range raw {
			argMap[k] = strings.TrimSpace(fmt.Sprint(v))
		}
	}
	out, err := a.deps.Skills.Run(ctx, skill, cmd, argMap)
	a.touchSkill(skill.ID)
	if err != nil {
		return oneLine(err), domain.TurnAction{Kind: domain.ActionRanSkill, Ref: string(skill.ID), Label: skill.Name, Failed: true}
	}
	return out, domain.TurnAction{Kind: domain.ActionRanSkill, Ref: string(skill.ID), Label: skill.Name + " · " + cmd}
}

func (a *App) toolLearn(args map[string]any) (string, domain.TurnAction) {
	target := strArg(args, "target")
	if err := a.Learn(target); err != nil {
		return oneLine(err), domain.TurnAction{Kind: domain.ActionLearnedSkill, Failed: true, Label: target}
	}
	return "Learning " + target + ".", domain.TurnAction{Kind: domain.ActionLearnedSkill, Label: target, Pending: true}
}

func (a *App) toolRemember(args map[string]any) (string, domain.TurnAction) {
	text := strArg(args, "text")
	if text == "" {
		return "There was nothing to remember.", domain.TurnAction{Kind: domain.ActionRemembered, Failed: true, Label: "Remember"}
	}
	fact := domain.Fact{ID: domain.FactID(a.mint("fact")), Text: text, Source: "user", At: a.now()}
	a.hub.update(func(st *State) { st.Facts = append(st.Facts, fact) })
	if a.deps.Store != nil {
		if err := a.deps.Store.SaveFact(fact); err != nil {
			return oneLine(err), domain.TurnAction{Kind: domain.ActionRemembered, Failed: true, Label: clipRunes(text, 40)}
		}
	}
	return "Remembered.", domain.TurnAction{Kind: domain.ActionRemembered, Ref: string(fact.ID), Label: clipRunes(text, 48)}
}

func (a *App) toolForget(args map[string]any) (string, domain.TurnAction) {
	key := strArg(args, "fact")
	id, ok := a.findFact(key)
	if !ok {
		return "That fact is not here.", domain.TurnAction{Kind: domain.ActionRemembered, Failed: true, Label: key}
	}
	if err := a.Forget(id); err != nil {
		return oneLine(err), domain.TurnAction{Kind: domain.ActionRemembered, Failed: true, Label: string(id)}
	}
	return "Forgot it.", domain.TurnAction{Kind: domain.ActionRemembered, Ref: string(id), Label: "Forgot"}
}

func (a *App) agentName(id domain.AgentID) string {
	st := a.Snapshot()
	for _, ag := range st.Agents {
		if ag.ID == id || strings.EqualFold(string(ag.ID), string(id)) || strings.EqualFold(ag.Name, string(id)) {
			if ag.Name != "" {
				return ag.Name
			}
		}
	}
	if id == "" {
		return "Agent"
	}
	return string(id)
}

func (a *App) sessionLabel(id domain.SessionID) string {
	s, ok := a.session(id)
	if !ok {
		return string(id)
	}
	name := a.agentName(s.AgentID)
	if s.Title == "" {
		return name
	}
	return name + " · " + s.Title
}

func (a *App) findFact(key string) (domain.FactID, bool) {
	key = strings.TrimSpace(key)
	st := a.Snapshot()
	for _, f := range st.Facts {
		if string(f.ID) == key {
			return f.ID, true
		}
	}
	low := strings.ToLower(key)
	for _, f := range st.Facts {
		if strings.ToLower(f.Text) == low || strings.Contains(strings.ToLower(f.Text), low) {
			return f.ID, true
		}
	}
	return "", false
}
