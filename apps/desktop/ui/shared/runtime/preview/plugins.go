package preview

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/orbstyle"
)

// Plugins in the preview (ADR 031): Orb's own parts as built-in plugins,
// plugins the user added, plugins Orb wrote for itself, one waiting in the
// Feed, one that does not load and one turned off, with the views, tools,
// themes and history they bring.

type pluginWorld struct {
	zh     bool
	views  map[domain.PluginID][]domain.PluginView
	tools  map[domain.PluginID][]domain.PluginTool
	themes map[domain.PluginID][]domain.Theme
	focus  focusTimer
	seq    int
}

// focusTimer is the focus-timer plugin's own state, as its tool server
// would keep it.
type focusTimer struct {
	until  time.Time
	left   time.Duration // while paused
	paused bool
	done   int
	label  string
	length string
	speak  bool
}

func (w *pluginWorld) pick(en, cn string) string {
	if w.zh {
		return cn
	}
	return en
}

func raw(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func act(kind domain.ViewActionKind, tool string, args any) *domain.ViewAction {
	a := &domain.ViewAction{Kind: kind, Tool: tool}
	if args != nil {
		a.Args = raw(args)
	}
	return a
}

func builtIns(w *pluginWorld, now time.Time) []domain.Plugin {
	p := w.pick
	gen := func(at time.Time) []domain.PluginGeneration {
		return []domain.PluginGeneration{{N: 1, Version: "1.0.0", At: at, By: domain.PluginBuiltIn, Live: true}}
	}
	at := now.Add(-21 * 24 * time.Hour)
	knobs := func(schema, values any) *domain.PluginSettings {
		return &domain.PluginSettings{Schema: raw(schema), Values: raw(values)}
	}
	return []domain.Plugin{
		{ID: "orb.voice", Name: p("Voice", "语音"), Description: p("Hearing, turn-taking and how Orb speaks", "听、轮流说话，以及 Orb 怎么说话"),
			Icon: "audio-lines", Source: domain.PluginBuiltIn, Status: domain.PluginOn, Generation: 1, Generations: gen(at), UpdatedAt: at,
			Contributes: []domain.PluginContribution{{Kind: domain.ContributePrompt, ID: "persona", Name: p("Persona", "人设"), Target: "voice.persona"}},
			Settings: knobs(map[string]any{"type": "object", "properties": map[string]any{
				"reply_length": map[string]any{"title": p("Spoken replies", "口头回答"), "enum": []string{"short", "normal", "long"},
					"enumTitles": []string{p("Short", "简短"), p("Normal", "适中"), p("Long", "详细")}, "default": "normal"},
				"end_of_turn_ms": map[string]any{"title": p("Pause before Orb answers", "Orb 回答前的停顿"), "type": "integer",
					"minimum": 300, "maximum": 1500, "default": 700, "unit": "ms"},
				"backchannel": map[string]any{"title": p("Small acknowledgements", "简短回应"), "type": "boolean", "default": true},
			}}, map[string]any{"reply_length": "short", "end_of_turn_ms": 700, "backchannel": true}),
			Patched: []domain.PluginPatch{{Key: "reply_length", Value: raw("short"), By: "brief-replies"}}},
		{ID: "orb.agent", Name: p("Agent", "智能体"), Description: p("Plans goals and hands branches to coding agents", "规划目标，把分支交给编程智能体"),
			Icon: "bot", Source: domain.PluginBuiltIn, Status: domain.PluginOn, Generation: 1, Generations: gen(at), UpdatedAt: at,
			Settings: knobs(map[string]any{"type": "object", "properties": map[string]any{
				"max_branches": map[string]any{"title": p("Branches at once", "同时进行的分支"), "type": "integer", "minimum": 1, "maximum": 8, "default": 3},
				"review":       map[string]any{"title": p("Review finished branches", "审查完成的分支"), "type": "boolean", "default": true},
			}}, map[string]any{"max_branches": 3, "review": true})},
		{ID: "orb.memory", Name: p("Memory", "记忆"), Description: p("What Orb remembers about you and your work", "Orb 记得的关于你和你工作的事"),
			Icon: "brain", Source: domain.PluginBuiltIn, Status: domain.PluginOn, Optional: true, Generation: 1, Generations: gen(at), UpdatedAt: at},
		{ID: "orb.surface", Name: p("Goals and posts", "目标和动态"), Description: p("How Orb writes goals and Feed posts", "Orb 怎么写目标和动态"),
			Icon: "layout-dashboard", Source: domain.PluginBuiltIn, Status: domain.PluginOn, Generation: 1, Generations: gen(at), UpdatedAt: at},
		{ID: "orb.lookout", Name: p("Lookout", "留意"), Description: p("Schedules, watches and when Orb speaks up", "定时、关注，以及 Orb 何时主动开口"),
			Icon: "radar", Source: domain.PluginBuiltIn, Status: domain.PluginOn, Optional: true, Generation: 1, Generations: gen(at), UpdatedAt: at},
		{ID: "orb.inherit", Name: p("Inherit", "继承"), Description: p("Reuses the setup of agents already on this Mac", "沿用这台 Mac 上其他智能体的配置"),
			Icon: "download", Source: domain.PluginBuiltIn, Status: domain.PluginOn, Optional: true, Generation: 1, Generations: gen(at), UpdatedAt: at},
		{ID: "orb.appearance", Name: p("Appearance", "外观"), Description: p("The Orb's look and the window's theme", "Orb 的样子和窗口主题"),
			Icon: "palette", Source: domain.PluginBuiltIn, Status: domain.PluginOn, Generation: 1, Generations: gen(at), UpdatedAt: at},
		{ID: "orb.approval", Name: p("Approvals", "审批"), Description: p("What Orb may do without asking", "Orb 不问你就能做什么"),
			Icon: "shield-check", Source: domain.PluginBuiltIn, Status: domain.PluginOn, Protected: true, Generation: 1, Generations: gen(at), UpdatedAt: at},
		{ID: "orb.plugins", Name: p("Plugins", "插件"), Description: p("Loads, checks and swaps plugins", "加载、检查和切换插件"),
			Icon: "puzzle", Source: domain.PluginBuiltIn, Status: domain.PluginOn, Protected: true, Generation: 1, Generations: gen(at), UpdatedAt: at},
		{ID: "orb.evals", Name: p("Evaluations", "评测"), Description: p("Judges every change Orb makes to itself", "评判 Orb 对自己的每次改动"),
			Icon: "gauge", Source: domain.PluginBuiltIn, Status: domain.PluginOn, Protected: true, Generation: 1, Generations: gen(at), UpdatedAt: at},
	}
}

// seedPlugins fills the plugins of a set-up Mac.
func (o *Orb) seedPlugins(zh bool, now time.Time) {
	w := &pluginWorld{zh: zh, views: map[domain.PluginID][]domain.PluginView{}, tools: map[domain.PluginID][]domain.PluginTool{},
		themes: map[domain.PluginID][]domain.Theme{}, seq: 10}
	o.pl = w
	p := w.pick
	w.focus = focusTimer{until: now.Add(18*time.Minute + 24*time.Second), done: 2, label: p("Plugin spec", "插件规范"), length: "25", speak: true}
	plugins := builtIns(w, now)
	day := 24 * time.Hour
	plugins = append(plugins,
		domain.Plugin{ID: "focus-timer", Name: p("Focus timer", "专注计时"), Description: p("Focus sessions with a card on Home and a page of your week", "专注时段：首页卡片和一周的统计页"),
			Version: "1.2.0", Icon: "timer", Source: domain.PluginUser, Status: domain.PluginOn, Optional: true, Generation: 2,
			Path: "~/Library/Application Support/Orb/plugins/focus-timer", UpdatedAt: now.Add(-3 * day),
			Contributes: []domain.PluginContribution{
				{Kind: domain.ContributeCard, ID: "card", Name: p("Focus", "专注")},
				{Kind: domain.ContributePage, ID: "week", Name: p("Focus", "专注")},
				{Kind: domain.ContributeTool, ID: "start_focus", Name: p("Start a focus session", "开始专注")},
				{Kind: domain.ContributeTheme, ID: "deep-focus", Name: p("Deep focus", "深度专注")},
				{Kind: domain.ContributeIntent, ID: "focus", Name: p("“Focus for 25 minutes”", "“专注 25 分钟”")},
			},
			Permissions: []domain.PluginPermission{{Kind: domain.PermitWindow, Granted: true}, {Kind: domain.PermitSpeak, Granted: true}},
			Settings: &domain.PluginSettings{Schema: raw(map[string]any{"type": "object", "properties": map[string]any{
				"length":    map[string]any{"title": p("Session length", "时长"), "enum": []string{"15", "25", "50"}, "enumTitles": []string{"15 min", "25 min", "50 min"}, "default": "25"},
				"speak_end": map[string]any{"title": p("Say when a session ends", "结束时说一声"), "type": "boolean", "default": true},
			}}), Values: raw(map[string]any{"length": "25", "speak_end": true})},
			Generations: []domain.PluginGeneration{
				{N: 2, Version: "1.2.0", At: now.Add(-3 * day), By: domain.PluginUser, Note: p("Weekly page", "一周统计页"), Live: true},
				{N: 1, Version: "1.0.0", At: now.Add(-9 * day), By: domain.PluginUser},
			}},
		domain.Plugin{ID: "shell-guard", Name: p("Shell guard", "命令守卫"), Description: p("Stops agents from running rm -rf, force-push and curl | sh", "阻止智能体运行 rm -rf、强制推送和 curl | sh"),
			Version: "0.3.1", Icon: "shield", Source: domain.PluginUser, Status: domain.PluginOn, Optional: true, Generation: 1,
			Path: "~/Library/Application Support/Orb/plugins/shell-guard", UpdatedAt: now.Add(-6 * day),
			Contributes: []domain.PluginContribution{{Kind: domain.ContributeHook, ID: "before-tool", Name: p("Before an agent runs a command", "智能体运行命令前"), Target: "tool.before"}},
			Permissions: []domain.PluginPermission{{Kind: domain.PermitExec, Granted: true}},
			Generations: []domain.PluginGeneration{{N: 1, Version: "0.3.1", At: now.Add(-6 * day), By: domain.PluginUser, Live: true}}},
		domain.Plugin{ID: "brief-replies", Name: p("Brief replies", "简短回答"), Description: p("Keeps spoken answers to a sentence or two; details go to the Feed", "口头回答一两句话，细节放进动态"),
			Version: "0.3.0", Icon: "message-circle", Source: domain.PluginOrb, Status: domain.PluginOn, Optional: true, Generation: 3,
			Path: "~/Library/Application Support/Orb/plugins/brief-replies", UpdatedAt: now.Add(-2 * time.Hour),
			Contributes: []domain.PluginContribution{
				{Kind: domain.ContributePrompt, ID: "brief", Name: p("Answer briefly", "简短回答"), Target: "voice.instructions"},
				{Kind: domain.ContributePatch, ID: "reply-length", Name: p("Spoken replies: short", "口头回答：简短"), Target: "orb.voice"},
				{Kind: domain.ContributeEval, ID: "short-answers", Name: p("12 short questions", "12 个简短问题")},
			},
			Permissions: []domain.PluginPermission{{Kind: domain.PermitHarness, Granted: true}},
			Generations: []domain.PluginGeneration{
				{N: 3, Version: "0.3.0", At: now.Add(-2 * time.Hour), By: domain.PluginOrb, Note: p("Keeps numbers and names in the short answer", "简短回答里保留数字和名字"),
					Score: &domain.EvalScore{Passed: 12, Total: 12, Baseline: 9, Summary: p("Replies 30% shorter; no task missed", "回答短了 30%，没有漏掉任务")}, Live: true},
				{N: 2, Version: "0.2.0", At: now.Add(-1 * day), By: domain.PluginOrb, Note: p("One sentence at most", "最多一句话"),
					Score: &domain.EvalScore{Passed: 10, Total: 12, Baseline: 9, Summary: p("Shorter, but dropped the numbers you asked for", "更短了，但丢了你要的数字")}},
				{N: 1, Version: "0.1.0", At: now.Add(-4 * day), By: domain.PluginOrb, Note: p("First version", "第一版"),
					Score: &domain.EvalScore{Passed: 9, Total: 12, Baseline: 7}},
			}},
		domain.Plugin{ID: "daily-digest", Name: p("Morning digest", "早间摘要"), Description: p("What changed overnight, on Home before you ask", "夜里发生了什么，在你问之前就放在首页"),
			Version: "0.1.0", Icon: "sun", Source: domain.PluginOrb, Status: domain.PluginOn, Optional: true, Generation: 1,
			Path: "~/Library/Application Support/Orb/plugins/daily-digest", UpdatedAt: now.Add(-1 * day),
			Contributes: []domain.PluginContribution{
				{Kind: domain.ContributeTrigger, ID: "morning", Name: p("Weekdays at 8:30", "工作日 8:30")},
				{Kind: domain.ContributeCard, ID: "today", Name: p("Overnight", "夜里")},
			},
			Permissions: []domain.PluginPermission{{Kind: domain.PermitWindow, Granted: true}, {Kind: domain.PermitRead, Scope: "~/code", Granted: true}},
			Generations: []domain.PluginGeneration{{N: 1, Version: "0.1.0", At: now.Add(-1 * day), By: domain.PluginOrb, Note: p("First version", "第一版"),
				Score: &domain.EvalScore{Passed: 6, Total: 6, Baseline: -1}, Live: true}}},
		domain.Plugin{ID: "pr-radar", Name: p("PR radar", "PR 雷达"), Description: p("Pull requests waiting on your review, on Home", "等你审查的 PR，放在首页"),
			Version: "0.1.0", Icon: "git-pull-request", Source: domain.PluginOrb, Status: domain.PluginProposed, Optional: true,
			Path: "~/Library/Application Support/Orb/plugins/.drafts/pr-radar", UpdatedAt: now.Add(-25 * time.Minute),
			Contributes: []domain.PluginContribution{
				{Kind: domain.ContributeConnector, ID: "github", Name: "GitHub"},
				{Kind: domain.ContributeCard, ID: "reviews", Name: p("Reviews", "审查")},
			},
			Permissions: []domain.PluginPermission{{Kind: domain.PermitNetwork, Scope: "api.github.com"}, {Kind: domain.PermitSecrets, Scope: "GitHub token"}, {Kind: domain.PermitWindow}},
			Generations: []domain.PluginGeneration{{N: 1, Version: "0.1.0", At: now.Add(-25 * time.Minute), By: domain.PluginOrb, Note: p("First version", "第一版"),
				Score: &domain.EvalScore{Passed: 5, Total: 5, Baseline: -1}}}},
		domain.Plugin{ID: "weather", Name: p("Weather", "天气"), Description: p("Today's weather on Home", "首页显示今天的天气"),
			Version: "2.0.1", Icon: "cloud-sun", Source: domain.PluginUser, Status: domain.PluginOff, Optional: true, Generation: 1,
			Path: "~/Library/Application Support/Orb/plugins/weather", UpdatedAt: now.Add(-14 * day),
			Contributes: []domain.PluginContribution{{Kind: domain.ContributeCard, ID: "today", Name: p("Weather", "天气")}},
			Permissions: []domain.PluginPermission{{Kind: domain.PermitNetwork, Scope: "api.open-meteo.com", Granted: true}, {Kind: domain.PermitWindow, Granted: true}},
			Generations: []domain.PluginGeneration{{N: 1, Version: "2.0.1", At: now.Add(-14 * day), By: domain.PluginUser, Live: true}}},
		// Orb is writing this one: a draft is never loaded, has no switch,
		// and shows what it would add once it parses.
		domain.Plugin{ID: "meeting-prep", Name: p("Meeting prep", "会前准备"), Description: p("Notes on who you are meeting, ten minutes before", "开会前十分钟，整理好和谁见、聊什么"),
			Version: "0.1.0", Icon: "calendar-clock", Source: domain.PluginOrb, Status: domain.PluginDraft, Optional: true,
			Path: "~/Library/Application Support/Orb/plugins/.drafts/meeting-prep", UpdatedAt: now.Add(-3 * time.Minute),
			Contributes: []domain.PluginContribution{
				{Kind: domain.ContributeTrigger, ID: "before-meeting", Name: p("Ten minutes before a meeting", "会前十分钟")},
				{Kind: domain.ContributeCard, ID: "next", Name: p("Next meeting", "下一个会")},
			}},
		domain.Plugin{ID: "standup-notes", Name: p("Standup notes", "站会笔记"), Version: "0.0.1", Icon: "notebook-pen", Source: domain.PluginUser,
			Status: domain.PluginInvalid, Optional: true, Path: "~/code/standup-notes", UpdatedAt: now.Add(-40 * time.Minute),
			Problems: []domain.PluginProblem{
				{File: "orb-plugin.json", Line: 14, Message: p("“widgets” is not a contribution point", "“widgets” 不是贡献点"), Hint: p("Use “cards” for a card on Home", "首页卡片用 “cards”")},
				{File: "views/today.json", Line: 3, Message: p("A stat needs a label", "stat 需要 label"), Hint: p("Add \"label\": \"Done\"", "加上 \"label\": \"完成\"")},
			}},
	)
	o.st.Plugins = plugins
	o.st.Settings.SelfImprove = domain.SelfImproveAsk

	w.views["focus-timer"] = []domain.PluginView{
		{Plugin: "focus-timer", ID: "card", Slot: domain.SlotHomeBoard, Title: p("Focus", "专注"), Icon: "timer", Order: 10, UpdatedAt: now},
		{Plugin: "focus-timer", ID: "week", Slot: domain.SlotPage, Title: p("Focus", "专注"), Icon: "timer", Sidebar: true, UpdatedAt: now, Tree: w.focusWeek()},
	}
	w.views["daily-digest"] = []domain.PluginView{
		{Plugin: "daily-digest", ID: "today", Slot: domain.SlotHomeBoard, Title: p("Overnight", "夜里"), Icon: "sun", Order: 20, UpdatedAt: now.Add(-6 * time.Hour), Tree: w.digest()},
	}
	w.views["brief-replies"] = []domain.PluginView{
		{Plugin: "brief-replies", ID: "health", Slot: domain.SlotPluginDetail, Title: p("Since this version", "这个版本以来"), UpdatedAt: now, Tree: w.briefHealth()},
	}
	w.views["weather"] = []domain.PluginView{
		{Plugin: "weather", ID: "today", Slot: domain.SlotHomeBoard, Title: p("Weather", "天气"), Icon: "cloud-sun", Order: 30, UpdatedAt: now,
			Tree: &domain.ViewNode{Type: "stat", Label: p("Shanghai", "上海"), Value: "14°", Detail: p("Light rain after 3 pm", "下午 3 点后小雨")}},
	}
	w.tools["focus-timer"] = []domain.PluginTool{{Plugin: "focus-timer",
		Tool: domain.PageTool{Name: "start_focus", Description: "Start a focus session of the given minutes, with an optional label.",
			Parameters: raw(map[string]any{"type": "object", "properties": map[string]any{"minutes": map[string]any{"type": "integer", "minimum": 5, "maximum": 120}, "label": map[string]any{"type": "string"}}}),
			Risk:       domain.PageWrite},
		Pages: []string{"*"}, Action: domain.ViewAction{Kind: domain.ActTool, Tool: "start"}}}
	deep := orbstyle.Style{Material: orbstyle.Glass, Color: "#4F7DF3", Eyes: orbstyle.Round, Mood: orbstyle.Determined, Liveliness: 35, Reactivity: 40}
	w.themes["focus-timer"] = []domain.Theme{{ID: "focus-timer/deep-focus", Plugin: "focus-timer", Name: p("Deep focus", "深度专注"), Orb: &deep}}

	o.st.Changes = []domain.Change{
		{ID: "ch-6", At: now.Add(-2 * time.Hour), By: domain.PluginOrb, Kind: domain.ChangeUpdated, Plugin: "brief-replies",
			Title: p("Brief replies now keep numbers and names", "简短回答现在保留数字和名字"), Why: p("You asked “how many?” again after 3 short answers", "有 3 次简短回答后你又问了“多少个？”"),
			Score: &domain.EvalScore{Passed: 12, Total: 12, Baseline: 9}, Undoable: true},
		{ID: "ch-5", At: now.Add(-20 * time.Hour), By: domain.PluginOrb, Kind: domain.ChangeRollback, Plugin: "brief-replies",
			Title: p("Put back the earlier Brief replies", "恢复了之前的简短回答"), Why: p("Corrections went up 35% after the change", "改动后你纠正我的次数多了 35%"), Undoable: false},
		{ID: "ch-4", At: now.Add(-1 * day), By: domain.PluginOrb, Kind: domain.ChangeInstalled, Plugin: "daily-digest",
			Title: p("Added a morning digest to Home", "在首页加了早间摘要"), Why: p("You asked what changed overnight three mornings in a row", "你连续三天早上问夜里发生了什么"),
			Score: &domain.EvalScore{Passed: 6, Total: 6, Baseline: -1}, Undoable: true},
		{ID: "ch-3", At: now.Add(-3 * day), By: domain.PluginUser, Kind: domain.ChangeUpdated, Plugin: "focus-timer", Title: p("Updated Focus timer to 1.2.0", "专注计时更新到 1.2.0"), Undoable: true},
		{ID: "ch-2", At: now.Add(-4 * day), By: domain.PluginOrb, Kind: domain.ChangeInstalled, Plugin: "brief-replies",
			Title: p("Made spoken replies shorter", "让口头回答更简短"), Why: p("You cut me off on 4 of the last 10 long answers", "最近 10 个长回答里你打断了 4 次"), Undoable: false},
		{ID: "ch-1", At: now.Add(-14 * day), By: domain.PluginUser, Kind: domain.ChangeDisabled, Plugin: "weather", Title: p("Turned off Weather", "关闭了天气"), Undoable: true},
	}
	o.st.Feed = append(o.st.Feed, domain.FeedItem{ID: "f-plugin", Kind: domain.FeedSuggestion, Plugin: "pr-radar",
		Title: p("Show reviews waiting on you on Home?", "在首页显示等你审查的 PR？"),
		Body: p("You opened GitHub to check review requests 6 times this week. **PR radar** puts them on Home. It reads GitHub with your token and passed 5 of 5 checks.",
			"这周你打开 GitHub 查看审查请求 6 次。**PR 雷达**把它们放在首页。它用你的 token 读取 GitHub，5 项检查全部通过。"),
		Source: "Orb", CreatedAt: now.Add(-25 * time.Minute),
		Actions: []domain.FeedAction{
			{ID: "on", Label: p("Turn on", "开启"), Kind: domain.FeedPluginOn, Ref: "pr-radar", Option: "1", Primary: true},
			{ID: "not-now", Label: p("Not now", "暂不"), Kind: domain.FeedReject, Ref: "pr-radar"},
		}})
	w.project(&o.st)
}

// seedBuiltIns gives a fresh Mac its built-in plugins only.
func (o *Orb) seedBuiltIns(zh bool, now time.Time) {
	w := &pluginWorld{zh: zh, views: map[domain.PluginID][]domain.PluginView{}, tools: map[domain.PluginID][]domain.PluginTool{}, themes: map[domain.PluginID][]domain.Theme{}}
	o.pl = w
	o.st.Plugins = builtIns(w, now)
	o.st.Settings.SelfImprove = domain.SelfImproveAsk
	w.project(&o.st)
}

// project puts what running plugins bring into the state, as orbd does.
func (w *pluginWorld) project(st *application.State) {
	st.Views, st.Tools, st.Themes = nil, nil, nil
	for _, p := range st.Plugins {
		if p.Status != domain.PluginOn {
			continue
		}
		for _, v := range w.views[p.ID] {
			if p.ID == "focus-timer" && v.ID == "card" {
				v.Tree = w.focusCard(time.Now())
			}
			st.Views = append(st.Views, v)
		}
		st.Tools = append(st.Tools, w.tools[p.ID]...)
		st.Themes = append(st.Themes, w.themes[p.ID]...)
	}
	if st.Settings.Theme != "" && !slices.ContainsFunc(st.Themes, func(t domain.Theme) bool { return t.ID == st.Settings.Theme }) {
		st.Settings.Theme = ""
	}
}

func (w *pluginWorld) focusCard(now time.Time) *domain.ViewNode {
	p, f := w.pick, w.focus
	head := domain.ViewNode{Type: "row", Style: "tight", Children: []domain.ViewNode{
		{Type: "text", Text: f.label, Style: "heading"},
		{Type: "spacer"},
		{Type: "badge", Text: fmt.Sprintf(p("%d of 4 today", "今天第 %d/4 个"), f.done+1)},
	}}
	if f.until.IsZero() {
		return &domain.ViewNode{Type: "stack", Children: []domain.ViewNode{
			{Type: "text", Text: fmt.Sprintf(p("%d sessions today", "今天专注了 %d 次"), f.done), Style: "heading"},
			{Type: "row", Children: []domain.ViewNode{
				{Type: "button", Text: fmt.Sprintf(p("Focus %s min", "专注 %s 分钟"), f.length), Style: "primary", Action: act(domain.ActTool, "start", nil)},
			}},
		}}
	}
	clock := domain.ViewNode{Type: "time", Style: "countdown", Until: f.until}
	total := 25 * time.Minute
	left := f.until.Sub(now)
	pause := domain.ViewNode{Type: "button", Text: p("Pause", "暂停"), Action: act(domain.ActTool, "pause", nil)}
	if f.paused {
		left = f.left
		clock = domain.ViewNode{Type: "text", Text: fmt.Sprintf("%02d:%02d", int(left.Minutes()), int(left.Seconds())%60), Style: "mono", Tone: "muted"}
		pause = domain.ViewNode{Type: "button", Text: p("Resume", "继续"), Style: "primary", Action: act(domain.ActTool, "resume", nil)}
	}
	return &domain.ViewNode{Type: "stack", Children: []domain.ViewNode{
		head,
		clock,
		{Type: "progress", Progress: max(0, min(1, 1-float64(left)/float64(total)))},
		{Type: "row", Style: "tight", Children: []domain.ViewNode{
			pause,
			{Type: "button", Text: p("Stop", "结束"), Style: "ghost", Action: &domain.ViewAction{Kind: domain.ActTool, Tool: "stop", Confirm: p("Stop this focus session?", "结束这次专注？")}},
		}},
	}}
}

func (w *pluginWorld) focusWeek() *domain.ViewNode {
	p, f := w.pick, w.focus
	days := []string{p("Mon", "周一"), p("Tue", "周二"), p("Wed", "周三"), p("Thu", "周四"), p("Fri", "周五"), p("Sat", "周六"), p("Sun", "周日")}
	mins := []int{95, 130, 60, 150, 120, 0, 0}
	data := make([]map[string]any, len(days))
	for i, d := range days {
		data[i] = map[string]any{"day": d, "focus": mins[i]}
	}
	chart := raw(map[string]any{"version": 1, "type": "bar", "x": "day", "series": []map[string]string{{"key": "focus", "label": p("Minutes", "分钟")}}, "data": data})
	return &domain.ViewNode{Type: "stack", Style: "group", Children: []domain.ViewNode{
		{Type: "row", Style: "group", Children: []domain.ViewNode{
			{Type: "stat", Label: p("Today", "今天"), Value: "2h 10m", Trend: "up", Tone: "success", Detail: p("40 min more than usual", "比平时多 40 分钟")},
			{Type: "stat", Label: p("This week", "本周"), Value: "9h 15m"},
			{Type: "stat", Label: p("Streak", "连续"), Value: p("5 days", "5 天")},
		}},
		{Type: "section", Title: p("This week", "本周"), Children: []domain.ViewNode{{Type: "chart", Chart: chart}}},
		{Type: "section", Title: p("Today", "今天"), Children: []domain.ViewNode{{Type: "list", Children: []domain.ViewNode{
			{Type: "item", Icon: "circle-check", Tone: "success", Title: p("Plugin spec", "插件规范"), Detail: p("Wrote the contribution points", "写完了贡献点"), Trailing: "25:00"},
			{Type: "item", Icon: "circle-check", Tone: "success", Title: p("Review PR #142", "审查 PR #142"), Trailing: "25:00"},
			{Type: "item", Icon: "circle-minus", Tone: "muted", Title: p("Inbox", "收件箱"), Detail: p("Stopped after 9 minutes", "9 分钟后结束"), Trailing: "09:12"},
		}}}},
		{Type: "section", Title: p("Next session", "下一次"), Children: []domain.ViewNode{
			{Type: "select", Label: p("Length", "时长"), Value: f.length, Options: []domain.ViewOption{{ID: "15", Label: p("15 minutes", "15 分钟")}, {ID: "25", Label: p("25 minutes", "25 分钟")}, {ID: "50", Label: p("50 minutes", "50 分钟")}},
				Action: act(domain.ActTool, "set_length", nil)},
			{Type: "toggle", Label: p("Say when a session ends", "结束时说一声"), On: f.speak, Action: act(domain.ActTool, "set_speak", nil)},
			{Type: "field", Label: p("What you'll work on", "要做什么"), Placeholder: p("Press Return to start", "按回车开始"), Action: act(domain.ActTool, "start", nil)},
		}},
	}}
}

func (w *pluginWorld) digest() *domain.ViewNode {
	p := w.pick
	return &domain.ViewNode{Type: "list", Children: []domain.ViewNode{
		{Type: "item", Icon: "git-merge", Title: p("3 pull requests merged", "合并了 3 个 PR"), Detail: "orb #151, #153 · arion #88", Action: &domain.ViewAction{Kind: domain.ActOpen, Path: "/goals"}},
		{Type: "item", Icon: "circle-check", Tone: "success", Title: p("CI green on main", "main 上 CI 全绿"), Trailing: "06:12"},
		{Type: "item", Icon: "package", Title: p("MyGo 0.9.2 released", "MyGo 发布 0.9.2"), Detail: p("IME fix you were waiting for", "你在等的输入法修复")},
	}}
}

func (w *pluginWorld) briefHealth() *domain.ViewNode {
	p := w.pick
	return &domain.ViewNode{Type: "row", Style: "group", Children: []domain.ViewNode{
		{Type: "stat", Label: p("Average reply", "平均回答"), Value: p("84 chars", "84 字"), Trend: "down", Tone: "success", Detail: p("was 121", "之前 121")},
		{Type: "stat", Label: p("Interruptions", "被打断"), Value: "6%", Trend: "down", Tone: "success", Detail: p("was 18%", "之前 18%")},
		{Type: "stat", Label: p("Corrections", "被纠正"), Value: "4%", Trend: "flat", Detail: p("unchanged", "没有变化")},
	}}
}

var errBuiltIn = errors.New("built-in plugins can be turned off, not removed")

func (o *Orb) change(st *application.State, c domain.Change) {
	o.pl.seq++
	c.ID = domain.ChangeID(fmt.Sprintf("ch-%d", o.pl.seq))
	c.At = time.Now()
	if c.By == "" {
		c.By = domain.PluginUser
	}
	st.Changes = append([]domain.Change{c}, st.Changes...)
}

func findPlugin(st *application.State, id domain.PluginID) *domain.Plugin {
	for i := range st.Plugins {
		if st.Plugins[i].ID == id {
			return &st.Plugins[i]
		}
	}
	return nil
}

// InstallPlugin adds a plugin from a folder or a link; it starts off.
func (o *Orb) InstallPlugin(source string) error {
	source = strings.TrimSpace(source)
	if source == "" {
		return errors.New("say where the plugin is")
	}
	name := strings.TrimSuffix(source[strings.LastIndexAny(source, "/:")+1:], ".git")
	id := domain.PluginID(strings.ToLower(name))
	var err error
	o.update(func(st *application.State) {
		if findPlugin(st, id) != nil {
			err = fmt.Errorf("%s is already installed", name)
			return
		}
		st.Plugins = append(st.Plugins, domain.Plugin{ID: id, Name: name, Version: "1.0.0", Icon: "puzzle", Source: domain.PluginUser,
			Status: domain.PluginOff, Optional: true, Path: source, UpdatedAt: time.Now()})
		o.change(st, domain.Change{Kind: domain.ChangeInstalled, Plugin: id, Title: fmt.Sprintf(o.pl.pick("Added %s", "添加了 %s"), name), Undoable: true})
	})
	return err
}

// EnablePlugin turns a plugin on or off.
func (o *Orb) EnablePlugin(id domain.PluginID, on bool) error {
	var err error
	o.update(func(st *application.State) {
		p := findPlugin(st, id)
		switch {
		case p == nil:
			err = fmt.Errorf("no plugin %s", id)
			return
		case !on && !p.Optional:
			err = fmt.Errorf("Orb can't run without %s", p.Name)
			return
		case on && p.Status == domain.PluginInvalid:
			err = fmt.Errorf("%s has problems to fix first", p.Name)
			return
		}
		kind, title := domain.ChangeDisabled, o.pl.pick("Turned off %s", "关闭了 %s")
		if on {
			kind, title = domain.ChangeEnabled, o.pl.pick("Turned on %s", "开启了 %s")
			p.Status = domain.PluginOn
			if p.Generation == 0 {
				p.Generation = 1
				for i := range p.Generations {
					p.Generations[i].Live = p.Generations[i].N == 1
				}
				for i := range p.Permissions {
					p.Permissions[i].Granted = true
				}
			}
		} else {
			p.Status = domain.PluginOff
		}
		p.UpdatedAt = time.Now()
		o.change(st, domain.Change{Kind: kind, Plugin: id, Title: fmt.Sprintf(title, p.Name), Undoable: true})
		o.pl.project(st)
	})
	return err
}

// ReloadPlugin reads a plugin's folder again.
func (o *Orb) ReloadPlugin(id domain.PluginID) error {
	o.update(func(st *application.State) {
		if p := findPlugin(st, id); p != nil {
			p.UpdatedAt = time.Now()
		}
		o.pl.project(st)
	})
	return nil
}

// RollbackPlugin puts an earlier generation back.
func (o *Orb) RollbackPlugin(id domain.PluginID, generation int) error {
	var err error
	o.update(func(st *application.State) {
		p := findPlugin(st, id)
		if p == nil || !slices.ContainsFunc(p.Generations, func(g domain.PluginGeneration) bool { return g.N == generation }) {
			err = fmt.Errorf("no version %d of %s", generation, id)
			return
		}
		p.Generation = generation
		for i := range p.Generations {
			p.Generations[i].Live = p.Generations[i].N == generation
			if p.Generations[i].Live {
				p.Version = p.Generations[i].Version
			}
		}
		p.Status, p.UpdatedAt = domain.PluginOn, time.Now()
		o.change(st, domain.Change{Kind: domain.ChangeRollback, Plugin: id,
			Title: fmt.Sprintf(o.pl.pick("Put back %s %s", "恢复了 %s %s"), p.Name, p.Version), Undoable: true})
		o.pl.project(st)
	})
	return err
}

// RemovePlugin removes a plugin the user or Orb added.
func (o *Orb) RemovePlugin(id domain.PluginID) error {
	var err error
	o.update(func(st *application.State) {
		for i, p := range st.Plugins {
			if p.ID != id {
				continue
			}
			if p.Source == domain.PluginBuiltIn {
				err = errBuiltIn
				return
			}
			st.Plugins = append(st.Plugins[:i], st.Plugins[i+1:]...)
			o.change(st, domain.Change{Kind: domain.ChangeRemoved, Plugin: id, Title: fmt.Sprintf(o.pl.pick("Removed %s", "移除了 %s"), p.Name)})
			o.pl.project(st)
			return
		}
	})
	return err
}

// ConfigurePlugin saves a plugin's settings.
func (o *Orb) ConfigurePlugin(id domain.PluginID, values json.RawMessage) error {
	var err error
	o.update(func(st *application.State) {
		p := findPlugin(st, id)
		if p == nil || p.Settings == nil {
			err = fmt.Errorf("%s has no settings", id)
			return
		}
		p.Settings.Values = values
		o.change(st, domain.Change{Kind: domain.ChangeTuned, Plugin: id, Title: fmt.Sprintf(o.pl.pick("Changed settings of %s", "修改了 %s 的设置"), p.Name), Undoable: true})
	})
	return err
}

// RunViewAction carries out what a control in a plugin view asks.
// CallViewAction runs the action as RunViewAction does; the scripted
// tools answer with nothing.
func (o *Orb) CallViewAction(id domain.PluginID, view string, a domain.ViewAction) (json.RawMessage, error) {
	return nil, o.RunViewAction(id, view, a)
}

func (o *Orb) RunViewAction(id domain.PluginID, view string, a domain.ViewAction) error {
	switch a.Kind {
	case domain.ActSay:
		o.Say(a.Text)
		return nil
	case domain.ActRefresh:
		return o.ReloadPlugin(id)
	case domain.ActOpen:
		return errors.New("the window opens pages itself")
	}
	if id != "focus-timer" {
		return nil
	}
	var args struct {
		Value   json.RawMessage `json:"value"`
		Minutes int             `json:"minutes"`
		Label   string          `json:"label"`
	}
	_ = json.Unmarshal(a.Args, &args)
	o.update(func(st *application.State) {
		f := &o.pl.focus
		now := time.Now()
		switch a.Tool {
		case "start":
			mins := args.Minutes
			if mins == 0 {
				fmt.Sscan(f.length, &mins)
			}
			var label string
			if json.Unmarshal(args.Value, &label) == nil && label != "" {
				f.label = label
			} else if args.Label != "" {
				f.label = args.Label
			}
			f.until, f.paused = now.Add(time.Duration(mins)*time.Minute), false
		case "pause":
			f.left, f.paused = f.until.Sub(now), true
		case "resume":
			f.until, f.paused = now.Add(f.left), false
		case "stop":
			f.until, f.paused = time.Time{}, false
			f.done++
		case "set_length":
			_ = json.Unmarshal(args.Value, &f.length)
		case "set_speak":
			_ = json.Unmarshal(args.Value, &f.speak)
		}
		views := o.pl.views["focus-timer"]
		for i := range views {
			if views[i].ID == "week" {
				views[i].Tree = o.pl.focusWeek()
			}
		}
		o.pl.project(st)
	})
	return nil
}

// UndoChange undoes a change by making the opposite one; the history keeps
// both.
func (o *Orb) UndoChange(id domain.ChangeID) error {
	var c domain.Change
	o.mu.Lock()
	for _, x := range o.st.Changes {
		if x.ID == id {
			c = x
		}
	}
	o.mu.Unlock()
	if c.ID == "" || !c.Undoable || c.Undone != "" {
		return errors.New("that change can't be undone")
	}
	var err error
	switch c.Kind {
	case domain.ChangeEnabled, domain.ChangeInstalled:
		err = o.EnablePlugin(c.Plugin, false)
	case domain.ChangeDisabled:
		err = o.EnablePlugin(c.Plugin, true)
	case domain.ChangeUpdated, domain.ChangeRollback:
		prev := 0
		o.mu.Lock()
		if p := findPlugin(&o.st, c.Plugin); p != nil {
			for _, g := range p.Generations {
				if g.N != p.Generation && g.N > prev && (c.Kind == domain.ChangeRollback || g.N < p.Generation) {
					prev = g.N
				}
			}
		}
		o.mu.Unlock()
		err = o.RollbackPlugin(c.Plugin, prev)
	case domain.ChangeAppearance:
		err = o.UpdateSettings(func(s *application.Settings) { s.Theme = "" })
	}
	if err != nil {
		return err
	}
	o.update(func(st *application.State) {
		for i := range st.Changes {
			if st.Changes[i].ID == id {
				st.Changes[i].Undone = st.Changes[0].ID
			}
		}
	})
	return nil
}

// answerPlugin settles a plugin's proposal as the Feed's answer does: on
// turns it on and grants what it asked; not now turns it off (spec §8).
func (o *Orb) answerPlugin(id domain.PluginID, on bool) {
	if on {
		_ = o.EnablePlugin(id, true)
	} else {
		o.update(func(st *application.State) {
			if p := findPlugin(st, id); p != nil && p.Status == domain.PluginProposed {
				p.Status = domain.PluginOff
			}
		})
	}
	o.mu.Lock()
	var item domain.FeedID
	for _, f := range o.st.Feed {
		if f.Plugin == id {
			item = f.ID
		}
	}
	o.mu.Unlock()
	if item != "" {
		o.Dismiss(item)
	}
}
