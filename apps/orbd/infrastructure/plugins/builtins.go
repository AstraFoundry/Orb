package plugins

import (
	"encoding/json"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/plugin"
)

// Voice, lookout, surface, and appearance settings are the knobs orbd
// already applies. The other built-ins are listed with no schema: their
// behavior is not a number this process can change.
func builtinCatalog(lang string) []plugin.BuiltIn {
	p := func(en, zh string) string {
		return application.Phrase(application.Language(lang), en, zh)
	}
	return []plugin.BuiltIn{
		{ID: plugin.IDVoice, Name: p("Voice", "语音"), Description: p("Hearing, turn-taking, and how Orb speaks.", "听、轮流说话，以及 Orb 怎么说话。"), Settings: voiceSchema(p)},
		{ID: plugin.IDAgent, Name: p("Agent", "智能体"), Description: p("Plans goals and hands branches to coding agents.", "规划目标，把分支交给编程智能体。")},
		{ID: plugin.IDMemory, Name: p("Memory", "记忆"), Description: p("What Orb remembers about you and your work.", "Orb 记得的关于你和你工作的事。")},
		{ID: plugin.IDSurface, Name: p("Goals and posts", "目标和动态"), Description: p("How Orb writes goals and Feed posts.", "Orb 怎么写目标和动态。"), Settings: surfaceSchema(p)},
		{ID: plugin.IDLookout, Name: p("Lookout", "留意"), Description: p("The read-only patrol of goals and sessions.", "对目标和会话的只读巡查。"), Optional: true, Settings: lookoutSchema(p)},
		{ID: plugin.IDInherit, Name: p("Inherit", "继承"), Description: p("Offers other agents' setups.", "提议沿用其他智能体的配置。"), Optional: true},
		{ID: plugin.IDAppearance, Name: p("Appearance", "外观"), Description: p("Whether Orb may change its own look.", "Orb 能否改自己的样子。"), Optional: true, Settings: appearanceSchema(p)},
		{ID: plugin.IDApproval, Name: p("Approvals", "审批"), Description: p("The permission ceiling and approval policy.", "权限上限和审批策略。"), Protected: true},
		{ID: plugin.IDPlugins, Name: p("Plugins", "插件"), Description: p("Loads, checks, and swaps plugins.", "加载、检查和切换插件。"), Protected: true},
		{ID: plugin.IDEvals, Name: p("Evaluations", "评测"), Description: p("Judges every change Orb makes to itself.", "评判 Orb 对自己的每次改动。"), Protected: true},
	}
}

func voiceSchema(p func(string, string) string) json.RawMessage {
	return mustSchema(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"reply_length": map[string]any{
				"type": "string", "title": p("Spoken replies", "口头回答"),
				"enum": []string{"short", "normal"}, "x-labels": []string{p("Short", "简短"), p("Normal", "适中")},
				"default": "short",
			},
			"end_of_turn_ms": map[string]any{
				"type": "integer", "title": p("Pause before answering", "回答前的停顿"),
				"minimum": 200, "maximum": 2000, "default": 500,
			},
			"continuation_ms": map[string]any{
				"type": "integer", "title": p("Continuation pause", "未说完时的停顿"),
				"minimum": 400, "maximum": 2000, "default": 900,
			},
			"onset_ms": map[string]any{
				"type": "integer", "title": p("Speech onset", "开口判定"),
				"minimum": 40, "maximum": 400, "default": 120,
			},
			"backchannel": map[string]any{
				"type": "boolean", "title": p("Small acknowledgements", "简短回应"),
				"default": true,
			},
			"backchannel_ms": map[string]any{
				"type": "integer", "title": p("Backchannel window", "简短回应窗口"),
				"minimum": 50, "maximum": 800, "default": 200,
			},
			"stage_sentences": map[string]any{
				"type": "integer", "title": p("Stage sentences", "主舞台句数"),
				"minimum": 1, "maximum": 6, "default": 2,
			},
			"stage_runes": map[string]any{
				"type": "integer", "title": p("Stage length", "主舞台长度"),
				"minimum": 40, "maximum": 600, "default": 180,
			},
		},
	})
}

func lookoutSchema(p func(string, string) string) json.RawMessage {
	return mustSchema(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"interval_min": map[string]any{
				"type": "integer", "title": p("Patrol interval", "巡查间隔"),
				"minimum": 1, "maximum": 180, "default": 15,
			},
		},
	})
}

func surfaceSchema(p func(string, string) string) json.RawMessage {
	return mustSchema(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"enrich_timeout_s": map[string]any{
				"type": "integer", "title": p("Note enrichment", "笔记补充时限"),
				"minimum": 5, "maximum": 120, "default": 30,
			},
		},
	})
}

func appearanceSchema(p func(string, string) string) json.RawMessage {
	return mustSchema(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"self_look": map[string]any{
				"type": "boolean", "title": p("Orb may change its look", "Orb 可改自己的样子"),
				"default": true,
			},
		},
	})
}

func mustSchema(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return raw
}

// VoiceKnobs is orb.voice as the runtime applies it.
type VoiceKnobs struct {
	ReplyLength       string
	EndOfTurn         time.Duration
	Continuation      time.Duration
	Onset             time.Duration
	Backchannel       bool
	BackchannelWindow time.Duration
	StageSentences    int
	StageRunes        int
}

// ParseVoice reads effective orb.voice settings. Missing keys keep the
// values the hearing and stage code already use.
func ParseVoice(raw json.RawMessage) VoiceKnobs {
	k := VoiceKnobs{
		ReplyLength: "short", EndOfTurn: 500 * time.Millisecond, Continuation: 900 * time.Millisecond,
		Onset: 120 * time.Millisecond, Backchannel: true, BackchannelWindow: 200 * time.Millisecond,
		StageSentences: 2, StageRunes: 180,
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return k
	}
	if v, ok := obj["reply_length"]; ok {
		var s string
		if json.Unmarshal(v, &s) == nil && (s == "short" || s == "normal") {
			k.ReplyLength = s
		}
	}
	k.EndOfTurn = millis(obj["end_of_turn_ms"], k.EndOfTurn)
	k.Continuation = millis(obj["continuation_ms"], k.Continuation)
	k.Onset = millis(obj["onset_ms"], k.Onset)
	k.BackchannelWindow = millis(obj["backchannel_ms"], k.BackchannelWindow)
	if v, ok := obj["backchannel"]; ok {
		var b bool
		if json.Unmarshal(v, &b) == nil {
			k.Backchannel = b
		}
	}
	k.StageSentences = whole(obj["stage_sentences"], k.StageSentences)
	k.StageRunes = whole(obj["stage_runes"], k.StageRunes)
	return k
}

// ParseLookout reads the patrol interval. The zero duration means the
// lookout default.
func ParseLookout(raw json.RawMessage) time.Duration {
	var obj struct {
		Interval int `json:"interval_min"`
	}
	if json.Unmarshal(raw, &obj) != nil || obj.Interval <= 0 {
		return 15 * time.Minute
	}
	return time.Duration(obj.Interval) * time.Minute
}

// ParseEnrichTimeout reads the voice-note enrichment budget.
func ParseEnrichTimeout(raw json.RawMessage) time.Duration {
	var obj struct {
		Seconds int `json:"enrich_timeout_s"`
	}
	if json.Unmarshal(raw, &obj) != nil || obj.Seconds <= 0 {
		return 30 * time.Second
	}
	return time.Duration(obj.Seconds) * time.Second
}

// ParseSelfLook reports whether Orb may call set_appearance.
func ParseSelfLook(raw json.RawMessage) bool {
	var obj struct {
		Self *bool `json:"self_look"`
	}
	if json.Unmarshal(raw, &obj) != nil || obj.Self == nil {
		return true
	}
	return *obj.Self
}

func millis(raw json.RawMessage, fallback time.Duration) time.Duration {
	var n int
	if json.Unmarshal(raw, &n) != nil || n <= 0 {
		return fallback
	}
	return time.Duration(n) * time.Millisecond
}

func whole(raw json.RawMessage, fallback int) int {
	var n int
	if json.Unmarshal(raw, &n) != nil || n <= 0 {
		return fallback
	}
	return n
}

func builtinIcon(id domain.PluginID) string {
	switch id {
	case plugin.IDVoice:
		return "audio-lines"
	case plugin.IDAgent:
		return "bot"
	case plugin.IDMemory:
		return "brain"
	case plugin.IDSurface:
		return "layout-dashboard"
	case plugin.IDLookout:
		return "radar"
	case plugin.IDInherit:
		return "download"
	case plugin.IDAppearance:
		return "palette"
	case plugin.IDApproval:
		return "shield-check"
	case plugin.IDPlugins:
		return "puzzle"
	case plugin.IDEvals:
		return "gauge"
	default:
		return ""
	}
}
