package application

import "orb.local/core/domain"

func cloneState(in State) State {
	out := in
	out.Settings.Suggestions = append([]string(nil), in.Settings.Suggestions...)
	out.Conversation = cloneTurns(in.Conversation)
	out.Agents = cloneAgents(in.Agents)
	out.Sessions = cloneSessions(in.Sessions)
	out.Feed = cloneFeed(in.Feed)
	out.Triggers = append([]domain.Trigger(nil), in.Triggers...)
	out.Skills = cloneSkills(in.Skills)
	out.Connectors = cloneConnectors(in.Connectors)
	out.Borrowables = append([]domain.Borrowable(nil), in.Borrowables...)
	out.Facts = append([]domain.Fact(nil), in.Facts...)
	out.Page.Tools = append([]domain.PageTool(nil), in.Page.Tools...)
	out.Page.Context = append([]byte(nil), in.Page.Context...)
	out.BrainSources = cloneBrainSources(in.BrainSources)
	out.Voices = append([]domain.VoiceOption(nil), in.Voices...)
	out.ASRSources = cloneSpeechSources(in.ASRSources)
	out.TTSSources = cloneSpeechSources(in.TTSSources)
	out.RealtimeSources = cloneSpeechSources(in.RealtimeSources)
	return out
}

func cloneTurns(in []domain.Turn) []domain.Turn {
	if in == nil {
		return nil
	}
	out := make([]domain.Turn, len(in))
	for i := range in {
		out[i] = cloneTurn(in[i])
	}
	return out
}

func cloneTurn(t domain.Turn) domain.Turn {
	t.Actions = append([]domain.TurnAction(nil), t.Actions...)
	return t
}

func cloneAgents(in []domain.Agent) []domain.Agent {
	if in == nil {
		return nil
	}
	out := make([]domain.Agent, len(in))
	for i := range in {
		out[i] = in[i]
		out[i].Command = append([]string(nil), in[i].Command...)
		out[i].Modes = append([]string(nil), in[i].Modes...)
		out[i].Models = append([]string(nil), in[i].Models...)
	}
	return out
}

func cloneSessions(in []domain.Session) []domain.Session {
	if in == nil {
		return nil
	}
	out := make([]domain.Session, len(in))
	for i := range in {
		out[i] = cloneSession(in[i])
	}
	return out
}

func cloneSession(s domain.Session) domain.Session {
	s.Plan = clonePlan(s.Plan)
	s.Pending = clonePermission(s.Pending)
	return s
}

func clonePlan(in []domain.PlanStep) []domain.PlanStep {
	return append([]domain.PlanStep(nil), in...)
}

func clonePermission(p *domain.PermissionRequest) *domain.PermissionRequest {
	if p == nil {
		return nil
	}
	cp := *p
	cp.Options = append([]domain.PermissionOption(nil), p.Options...)
	return &cp
}

func cloneFeed(in []domain.FeedItem) []domain.FeedItem {
	if in == nil {
		return nil
	}
	out := make([]domain.FeedItem, len(in))
	for i := range in {
		out[i] = in[i]
		out[i].Actions = append([]domain.FeedAction(nil), in[i].Actions...)
	}
	return out
}

func cloneSkills(in []domain.Skill) []domain.Skill {
	if in == nil {
		return nil
	}
	out := make([]domain.Skill, len(in))
	for i := range in {
		out[i] = in[i]
		out[i].Commands = cloneCommands(in[i].Commands)
	}
	return out
}

func cloneCommands(in []domain.SkillCommand) []domain.SkillCommand {
	if in == nil {
		return nil
	}
	out := make([]domain.SkillCommand, len(in))
	for i := range in {
		out[i] = in[i]
		out[i].Args = append([]string(nil), in[i].Args...)
	}
	return out
}

func cloneEntries(in []domain.Entry) []domain.Entry {
	if in == nil {
		return nil
	}
	out := make([]domain.Entry, len(in))
	for i := range in {
		out[i] = cloneEntry(in[i])
	}
	return out
}

func cloneEntry(e domain.Entry) domain.Entry {
	e.Plan = clonePlan(e.Plan)
	e.Permission = clonePermission(e.Permission)
	e.Tool = cloneTool(e.Tool)
	return e
}

func cloneTool(t *domain.ToolCall) *domain.ToolCall {
	if t == nil {
		return nil
	}
	cp := *t
	cp.Locations = append([]string(nil), t.Locations...)
	if t.Diffs != nil {
		cp.Diffs = append([]domain.FileDiff(nil), t.Diffs...)
	}
	return &cp
}

func cloneConnectors(in []domain.Connector) []domain.Connector {
	if in == nil {
		return nil
	}
	out := make([]domain.Connector, len(in))
	for i, k := range in {
		k.Icons = append([]domain.Icon(nil), k.Icons...)
		for j := range k.Icons {
			k.Icons[j].Sizes = append([]string(nil), k.Icons[j].Sizes...)
		}
		out[i] = k
	}
	return out
}

func cloneBrainSources(in []domain.BrainSource) []domain.BrainSource {
	if in == nil {
		return nil
	}
	out := make([]domain.BrainSource, len(in))
	for i, s := range in {
		s.Models = append([]string(nil), s.Models...)
		out[i] = s
	}
	return out
}

func cloneSpeechSources(in []domain.SpeechSource) []domain.SpeechSource {
	if in == nil {
		return nil
	}
	out := make([]domain.SpeechSource, len(in))
	for i, s := range in {
		s.Models = append([]string(nil), s.Models...)
		s.Voices = append([]domain.VoiceOption(nil), s.Voices...)
		out[i] = s
	}
	return out
}
