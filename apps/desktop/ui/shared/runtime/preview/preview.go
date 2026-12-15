// Package preview is an in-memory Orb for previews, snapshot tests and
// running the interface without the core: realistic sessions on three
// agents, a feed, triggers and skills, and a voice that answers typed
// turns with a reply spoken clause by clause.
package preview

import (
	"context"
	"encoding/base64"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/runtime"
)

// Orb is a scripted application.Orb.
type Orb struct {
	mu        sync.Mutex
	st        application.State
	timelines map[domain.SessionID][]domain.Entry
	subs      map[int]func()
	next      int
	start     time.Time
	surfaces  *Surfaces
	pl        *pluginWorld
	// Static freezes time-driven behavior (levels, replies) for snapshots.
	Static bool
}

// New returns a preview Orb, onboarded unless fresh is set.
func New(lang application.Language, fresh bool) *Orb {
	now := time.Now()
	o := &Orb{subs: map[int]func(){}, timelines: map[domain.SessionID][]domain.Entry{}, start: now}
	zh := lang == application.SimplifiedChinese
	pick := func(en, cn string) string {
		if zh {
			return cn
		}
		return en
	}
	o.st = application.State{
		Onboarded: !fresh,
		Voice:     domain.Voice{Phase: domain.VoiceListening},
		Settings: application.Settings{
			Language: lang, Proactivity: application.Balanced, Approval: application.AllowReads,
			Workspace: "~/code", Brain: application.BrainDeepSeek, BrainModel: "deepseek-flash", Voice: "vivian",
			ASRSource: "local:qwen3-asr-1.7b", ASRModel: "qwen3-asr-1.7b",
			TTSSource: "local:qwen3-tts-0.6b", TTSModel: "qwen3-tts-0.6b",
			Realtime: "cascade", BrainProfile: "deepseek-flash", Visual: "on-demand", MemoryLibrary: "Personal",
		},
		BrainProfiles: []string{"deepseek-flash", "qwen3.6-plus", "claude-sonnet-5.5", "ollama · qwen3.5-14b"},
		Libraries:     []string{"Personal", "Work"},
		Daemon:        application.Dependency{State: application.Ready, Progress: -1},
		Health: application.Health{
			Microphone: application.Dependency{State: application.Ready, Detail: "MacBook Pro Microphone", Progress: -1},
			Hearing:    application.Dependency{State: application.Ready, Detail: "Qwen3-ASR 1.7B · on device", Progress: -1},
			Brain:      application.Dependency{State: application.Ready, Detail: "DeepSeek · deepseek-flash", Progress: -1},
			Voice:      application.Dependency{State: application.Ready, Detail: "Qwen3-TTS 0.6B · on device", Progress: -1},
			CheckedAt:  now,
		},
		Agents: []domain.Agent{
			{ID: "claude", Name: "Claude Code", Availability: domain.AgentReady, Enabled: true, Version: "2.4.1", CanLoadSession: true},
			{ID: "codex", Name: "Codex", Availability: domain.AgentReady, Enabled: true, Version: "0.161.0", CanLoadSession: true},
			{ID: "cursor", Name: "Cursor", Availability: domain.AgentReady, Enabled: true, Version: "2026.12.04", CanLoadSession: true},
			{ID: "opencode", Name: "OpenCode", Availability: domain.AgentReady, Enabled: true, Version: "2.0.32"},
			{ID: "agy", Name: "Antigravity", Availability: domain.AgentReady, Enabled: true, Version: "1.5.25"},
			{ID: "kimi", Name: "Kimi", Availability: domain.AgentNeedsAuth, Problem: pick("Sign in to Kimi first", "请先登录 Kimi")},
			{ID: "qwen", Name: "Qwen Code", Availability: domain.AgentBroken, Problem: pick("Didn't answer", "没有响应")},
		},
	}
	o.st.Voices = []domain.VoiceOption{
		{ID: "zf_001", Name: pick("Xiaobei", "小北"), Language: "zh-Hans"},
		{ID: "af_maple", Name: "Maple", Language: "en"},
		{ID: "af_sol", Name: "Sol", Language: "en"},
		{ID: "bf_vale", Name: "Vale", Language: "en"},
	}
	// A fresh Mac thinks with nothing yet; Arion's DeepSeek can be reused.
	o.st.BrainSources = []domain.BrainSource{{ID: "arion:deepseek", Provider: "deepseek", Model: "deepseek-flash", From: "arion", Models: previewModels("deepseek")}}
	// A fresh Mac has no speech model yet; a set-up one has it ready.
	o.st.SpeechModel = domain.SpeechModel{ID: "qwen3-asr-1.7b-gguf-q8", Name: "Qwen3-ASR 1.7B", SizeBytes: 2176109216, State: domain.SpeechModelMissing}
	o.st.ASRSources = previewASRSources(!fresh)
	o.st.TTSSources = previewTTSSources(!fresh)
	o.st.RealtimeSources = previewRealtimeSources()
	if fresh {
		o.surfaces = &Surfaces{orb: o, entries: map[runtime.SurfaceTarget]*entry{}, subs: map[int]func(runtime.SurfaceTarget){}}
		o.st.Voice.Phase = domain.VoiceOff
		for i := range o.st.Agents {
			o.st.Agents[i].Availability = domain.AgentUnknown
		}
		o.st.Health.Microphone = application.Dependency{State: application.NotReady, Progress: -1}
		o.st.Health.Hearing.State = application.NotReady
		o.st.Health.Voice.State = application.NotReady
		o.st.Borrowables = borrowables()
		o.seedBuiltIns(zh, now)
		return o
	}

	perm := &domain.PermissionRequest{
		ID: "perm-1", Title: pick("Run pnpm test --filter upload", "运行 pnpm test --filter upload"), Kind: "execute",
		Detail: "pnpm test --filter upload",
		Options: []domain.PermissionOption{
			{ID: "allow", Name: pick("Allow once", "允许一次"), Kind: domain.AllowOnce},
			{ID: "always", Name: pick("Always allow", "总是允许"), Kind: domain.AllowAlways},
			{ID: "reject", Name: pick("Reject", "拒绝"), Kind: domain.RejectOnce},
		},
		At: now.Add(-40 * time.Second),
	}
	o.st.Sessions = []domain.Session{
		{ID: "s-codex", AgentID: "codex", Title: pick("Fix the flaky upload test", "修复不稳定的上传测试"), Cwd: "~/code/orb",
			Status: domain.SessionWaiting, Pending: perm, Unread: 2, CreatedAt: now.Add(-6 * time.Minute), UpdatedAt: now.Add(-40 * time.Second),
			Plan: []domain.PlanStep{
				{Text: pick("Reproduce the failure", "复现失败"), Status: domain.PlanCompleted},
				{Text: pick("Find the race in the retry loop", "找到重试循环里的竞态"), Status: domain.PlanCompleted},
				{Text: pick("Run the upload tests", "运行上传测试"), Status: domain.PlanInProgress},
			}},
		{ID: "s-claude", AgentID: "claude", Title: pick("Add dark mode to settings", "给设置页加上深色模式"), Cwd: "~/code/arion",
			Status: domain.SessionWorking, Activity: "Edit ui/pages/settings/general.go", CreatedAt: now.Add(-3 * time.Minute), UpdatedAt: now.Add(-5 * time.Second),
			Plan: []domain.PlanStep{
				{Text: pick("Map the settings colors to Sunbeam tokens", "把设置页颜色换成 Sunbeam token"), Status: domain.PlanCompleted},
				{Text: pick("Add the appearance switch", "加上外观开关"), Status: domain.PlanInProgress},
				{Text: pick("Check light and dark snapshots", "检查浅色和深色截图"), Status: domain.PlanPending},
			}},
		{ID: "s-cursor", AgentID: "cursor", Title: pick("Review PR #142", "审查 PR #142"), Cwd: "~/code/telo",
			Status: domain.SessionIdle, Summary: pick("Two nits, one real bug in the cache key", "两处小问题，缓存键有一个真 bug"), Unread: 1,
			CreatedAt: now.Add(-50 * time.Minute), UpdatedAt: now.Add(-12 * time.Minute)},
		{ID: "s-opencode", AgentID: "opencode", Title: pick("Bump Go to 1.27.3", "把 Go 升级到 1.27.3"), Cwd: "~/code/kumo",
			Status: domain.SessionIdle, Summary: pick("Builds and tests pass", "构建和测试都通过了"),
			CreatedAt: now.Add(-3 * time.Hour), UpdatedAt: now.Add(-2 * time.Hour)},
	}
	o.timelines["s-codex"] = []domain.Entry{
		{Seq: 1, At: now.Add(-6 * time.Minute), Kind: domain.EntryUser, By: "orb", Text: pick("The upload test fails about one run in five on CI. Find out why and fix it.", "上传测试在 CI 上大概五次失败一次。找出原因并修好。")},
		{Seq: 2, At: now.Add(-5 * time.Minute), Kind: domain.EntryThought, Text: pick("The failure mentions a closed channel. The retry loop may close it twice.", "失败信息提到通道已关闭。重试循环可能关闭了两次。")},
		{Seq: 3, At: now.Add(-5 * time.Minute), Kind: domain.EntryTool, Tool: &domain.ToolCall{ID: "t1", Title: "Read upload/retry.go", Kind: "read", Status: domain.ToolCompleted, Locations: []string{"upload/retry.go"}}},
		{Seq: 4, At: now.Add(-4 * time.Minute), Kind: domain.EntryTool, Tool: &domain.ToolCall{ID: "t2", Title: "Edit upload/retry.go", Kind: "edit", Status: domain.ToolCompleted, Locations: []string{"upload/retry.go"},
			Diffs: []domain.FileDiff{{Path: "upload/retry.go", OldText: "\tclose(done)\n\treturn err\n", NewText: "\tonce.Do(func() { close(done) })\n\treturn err\n"}}}},
		{Seq: 5, At: now.Add(-3 * time.Minute), Kind: domain.EntryAgent, Text: pick("The retry loop closed `done` on both the timeout and the error path. I guarded it with a `sync.Once`. Now I'd like to run the upload tests to confirm.", "重试循环在超时和出错两条路径上都关闭了 `done`。我用 `sync.Once` 做了保护。现在想运行上传测试来确认。")},
		{Seq: 6, At: now.Add(-40 * time.Second), Kind: domain.EntryPermission, Permission: perm},
	}
	o.timelines["s-claude"] = []domain.Entry{
		{Seq: 1, At: now.Add(-3 * time.Minute), Kind: domain.EntryUser, By: "orb", Text: pick("Add a dark mode switch to the settings window, following Sunbeam.", "在设置窗口加一个深色模式开关，遵循 Sunbeam。")},
		{Seq: 2, At: now.Add(-2 * time.Minute), Kind: domain.EntryTool, Tool: &domain.ToolCall{ID: "c1", Title: "Search for theme.Apply", Kind: "search", Status: domain.ToolCompleted}},
		{Seq: 3, At: now.Add(-5 * time.Second), Kind: domain.EntryTool, Tool: &domain.ToolCall{ID: "c2", Title: "Edit ui/pages/settings/general.go", Kind: "edit", Status: domain.ToolInProgress, Locations: []string{"ui/pages/settings/general.go"}}},
	}
	o.timelines["s-cursor"] = []domain.Entry{
		{Seq: 1, At: now.Add(-50 * time.Minute), Kind: domain.EntryUser, By: "orb", Text: pick("Review PR #142 on telo and summarize what matters.", "审查 telo 的 PR #142，总结重点。")},
		{Seq: 2, At: now.Add(-12 * time.Minute), Kind: domain.EntryAgent, Text: pick("**One real bug**: the cache key ignores the locale, so English pages can be served to Chinese readers.\n\nTwo nits:\n- `fetchAll` swallows the error\n- a stray `console.log` in `feed.ts`", "**一个真问题**：缓存键忽略了语言，中文读者可能拿到英文页面。\n\n两处小问题：\n- `fetchAll` 吞掉了错误\n- `feed.ts` 里多了一个 `console.log`")},
		{Seq: 3, At: now.Add(-12 * time.Minute), Kind: domain.EntryStatus, Text: "end_turn"},
	}

	o.st.Feed = []domain.FeedItem{
		{ID: "f-perm", Kind: domain.FeedNeedsYou, Title: perm.Title, Body: pick("Running the upload tests confirms the fix.", "运行上传测试可以确认修复。"),
			Source: "Codex", SessionID: "s-codex", Urgent: true, CreatedAt: now.Add(-40 * time.Second),
			Actions: []domain.FeedAction{
				{ID: "allow", Label: pick("Allow", "允许"), Kind: domain.FeedApprove, Ref: "s-codex", Option: "allow", Primary: true},
				{ID: "deny", Label: pick("Deny", "拒绝"), Kind: domain.FeedReject, Ref: "s-codex", Option: "reject"},
			}},
		{ID: "f-done", Kind: domain.FeedSessionDone, Title: pick("PR #142 reviewed", "PR #142 审查完了"), Body: pick("One real bug: the cache key ignores the locale. Two nits.", "一个真问题：缓存键忽略了语言。另有两处小问题。"),
			Source: "Cursor", SessionID: "s-cursor", CreatedAt: now.Add(-12 * time.Minute),
			Actions: []domain.FeedAction{{ID: "open", Label: pick("Open", "打开"), Kind: domain.FeedOpenSession, Ref: "s-cursor", Primary: true}}},
		{ID: "f-suggest", Kind: domain.FeedSuggestion, Title: pick("Check CI every morning?", "每天早上检查 CI？"), Body: pick("You asked about CI three mornings in a row. I can look at 9:00 on weekdays and only speak up when something's red.", "你连续三天早上问 CI 的情况。我可以在工作日 9:00 看一下，只有变红时才告诉你。"),
			Source: "Orb", TriggerID: "t-ci", CreatedAt: now.Add(-35 * time.Minute),
			Actions: []domain.FeedAction{{ID: "accept", Label: pick("Set it up", "好的"), Kind: domain.FeedAccept, Ref: "t-ci", Primary: true}}},
		{ID: "f-watch", Kind: domain.FeedWatch, Title: pick("MyGo 0.9.2 released", "MyGo 发布了 0.9.2"), Body: pick("Adds `Window.SetVibrancy` on Windows and fixes text input under IME composition.", "新增 Windows 上的 `Window.SetVibrancy`，修复了输入法组字时的文本输入问题。"),
			Source: "github.com/egoist/mygo", CreatedAt: now.Add(-2 * time.Hour),
			Actions: []domain.FeedAction{{ID: "ask", Label: pick("Should we upgrade?", "要升级吗？"), Kind: domain.FeedAsk, Ref: pick("Should we upgrade Orb to MyGo 0.9.2?", "Orb 要升级到 MyGo 0.9.2 吗？")}}},
	}
	o.st.Triggers = []domain.Trigger{
		{ID: "t-ci", Name: pick("Morning CI check", "早间 CI 检查"), Kind: domain.TriggerSchedule, Spec: "0 9 * * 1-5", ByOrb: true,
			Instruction: pick("Check CI on orb and arion; tell me only if something is red.", "检查 orb 和 arion 的 CI，只有失败时才告诉我。"), NextFire: nextNine(now), CreatedAt: now.Add(-35 * time.Minute)},
		{ID: "t-done", Name: pick("Report finished tasks", "汇报完成的任务"), Kind: domain.TriggerSession, Spec: "finished", Enabled: true,
			Instruction: pick("Summarize what changed in one sentence.", "用一句话总结改了什么。"), LastFired: now.Add(-12 * time.Minute), LastOutcome: pick("Told you about PR #142", "告诉了你 PR #142 的结果"), CreatedAt: now.Add(-48 * time.Hour)},
		{ID: "t-mygo", Name: pick("MyGo releases", "MyGo 新版本"), Kind: domain.TriggerWatchURL, Spec: "https://github.com/egoist/mygo/releases", Enabled: true, ByOrb: true,
			Instruction: pick("Tell me what's new and whether Orb should upgrade.", "告诉我更新了什么，以及 Orb 是否该升级。"), LastFired: now.Add(-2 * time.Hour), LastOutcome: "0.9.2", NextFire: now.Add(3 * time.Hour), CreatedAt: now.Add(-72 * time.Hour)},
	}
	o.st.Skills = []domain.Skill{
		{ID: "k-hn", Name: "Hacker News", Kind: domain.SkillWeb, Description: pick("Top stories and comments", "热门故事和评论"), Target: "news.ycombinator.com", Status: domain.SkillReady,
			Commands: []domain.SkillCommand{{Name: "top"}, {Name: "comments", Args: []string{"id"}}}, CreatedAt: now.Add(-24 * time.Hour)},
		{ID: "k-linear", Name: "Linear", Kind: domain.SkillApp, Description: pick("Your issues and their status", "你的 issue 和状态"), Target: "/Applications/Linear.app", Status: domain.SkillLearning, CreatedAt: now.Add(-1 * time.Minute)},
		{ID: "k-gh", Name: "gh", Kind: domain.SkillCLI, Description: pick("Pull requests and CI runs", "PR 和 CI 运行"), Target: "gh", Status: domain.SkillReady,
			Commands: []domain.SkillCommand{{Name: "prs"}, {Name: "checks", Args: []string{"pr"}}}, CreatedAt: now.Add(-48 * time.Hour)},
		{ID: "k-design", Name: "frontend-design", Kind: domain.SkillBorrowed, Description: pick("Distinctive, production-grade interfaces", "有辨识度的生产级界面"), Status: domain.SkillReady, CreatedAt: now.Add(-48 * time.Hour)},
	}
	// Icons as MCP servers declare them in serverInfo.icons, already
	// resolved by orbd into data: URIs: one scalable, one per theme, and
	// one server with none (it shows a plug).
	o.st.SpeechModel.State, o.st.SpeechModel.From = domain.SpeechModelReady, "orb"
	o.st.BrainSources = []domain.BrainSource{{ID: "orb:deepseek", Provider: "deepseek", Model: "deepseek-flash", From: "orb", InUse: true, Models: previewModels("deepseek")}}
	o.st.Connectors = []domain.Connector{
		{ID: "c-context7", Name: "context7", Transport: "stdio", Summary: "npx -y @upstash/context7-mcp", Enabled: true,
			Icons: []domain.Icon{{Src: svgIcon(iconBook), MimeType: "image/svg+xml", Sizes: []string{"any"}}}},
		{ID: "c-playwright", Name: "playwright", Transport: "stdio", Summary: "npx @playwright/mcp@latest", Enabled: true},
		{ID: "c-linear", Name: "linear", Transport: "http", Summary: "https://mcp.linear.app/mcp", Enabled: true,
			Icons: []domain.Icon{
				{Src: svgIcon(iconRingsLight), MimeType: "image/svg+xml", Sizes: []string{"any"}, Theme: "light"},
				{Src: svgIcon(iconRingsDark), MimeType: "image/svg+xml", Sizes: []string{"any"}, Theme: "dark"},
			}},
	}
	o.st.Facts = []domain.Fact{
		{ID: "m1", Text: pick("Prefers pnpm and Go 1.27.", "偏好 pnpm 和 Go 1.27。"), Source: "conversation", At: now.Add(-24 * time.Hour)},
		{ID: "m2", Text: pick("Arion and Orb share the Sunbeam design system.", "Arion 和 Orb 共用 Sunbeam 设计系统。"), Source: "conversation", At: now.Add(-20 * time.Hour)},
	}
	o.st.Borrowables = borrowables()
	o.st.Borrowables[0].Borrowed = true
	o.st.Borrowables[1].Borrowed = true
	o.st.Conversation = []domain.Turn{
		{ID: "u1", Speaker: domain.SpeakerUser, Text: pick("Where are things?", "现在进展怎么样？"), Done: true, At: now.Add(-50 * time.Second)},
		{ID: "o1", Speaker: domain.SpeakerOrb, Text: pick("Dark mode is halfway in. The upload race is fixed; running its tests needs your OK, and the question is on that goal.", "深色模式做了一半。上传的竞态修好了，跑测试需要你同意，问题就在那个目标里。"),
			Done: true, At: now.Add(-48 * time.Second),
			Actions: []domain.TurnAction{{Kind: domain.ActionLookedUp, Label: pick("Checked 2 goals", "查看了 2 个目标")},
				{Kind: domain.ActionReferenced, Ref: "goal:g-dark-mode"}, {Kind: domain.ActionReferenced, Ref: "goal:g-upload-race"}}},
	}
	o.st.Conversation[1].Spoken = len(o.st.Conversation[1].Text)
	o.surfaces = newSurfaces(o, zh, now)
	o.seedPlugins(zh, now)
	return o
}

// Preview icons: plain shapes, not any vendor's mark.
const (
	iconBook       = `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><rect width="24" height="24" rx="6" fill="#0f766e"/><path d="M7 6h7a3 3 0 0 1 3 3v9H10a3 3 0 0 1-3-3z" fill="#ccfbf1"/></svg>`
	iconRingsLight = `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><circle cx="9" cy="12" r="6" fill="none" stroke="#4338ca" stroke-width="2.5"/><circle cx="15" cy="12" r="6" fill="none" stroke="#6366f1" stroke-width="2.5"/></svg>`
	iconRingsDark  = `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><circle cx="9" cy="12" r="6" fill="none" stroke="#c7d2fe" stroke-width="2.5"/><circle cx="15" cy="12" r="6" fill="none" stroke="#a5b4fc" stroke-width="2.5"/></svg>`
)

func svgIcon(svg string) string {
	return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg))
}

func borrowables() []domain.Borrowable {
	return []domain.Borrowable{
		{ID: "mcp:claude:context7", Kind: domain.BorrowMCP, Name: "context7", Origin: "claude", Path: "~/.claude.json", Summary: "npx -y @upstash/context7-mcp"},
		{ID: "mcp:cursor:playwright", Kind: domain.BorrowMCP, Name: "playwright", Origin: "cursor", Path: "~/.cursor/mcp.json", Summary: "npx @playwright/mcp@latest"},
		{ID: "mcp:codex:deepwiki", Kind: domain.BorrowMCP, Name: "deepwiki", Origin: "codex", Path: "~/.codex/config.toml", Summary: "https://mcp.deepwiki.com/mcp"},
		{ID: "skill:claude:frontend-design", Kind: domain.BorrowSkill, Name: "frontend-design", Origin: "claude", Path: "~/.claude/skills/frontend-design", Summary: "Distinctive, production-grade interfaces"},
		{ID: "skill:codex:gh-cli", Kind: domain.BorrowSkill, Name: "gh-cli", Origin: "codex", Path: "~/.codex/skills/gh-cli", Summary: "GitHub CLI reference"},
		{ID: "rule:claude:CLAUDE.md", Kind: domain.BorrowRule, Name: "CLAUDE.md", Origin: "claude", Path: "~/.claude/CLAUDE.md", Summary: "Context7 for library docs"},
	}
}

func nextNine(now time.Time) time.Time {
	t := time.Date(now.Year(), now.Month(), now.Day(), 9, 0, 0, 0, now.Location())
	if !t.After(now) {
		t = t.Add(24 * time.Hour)
	}
	return t
}

func (o *Orb) notify() {
	o.mu.Lock()
	subs := make([]func(), 0, len(o.subs))
	for _, f := range o.subs {
		subs = append(subs, f)
	}
	o.mu.Unlock()
	for _, f := range subs {
		f()
	}
}

func (o *Orb) update(fn func(st *application.State)) {
	o.mu.Lock()
	fn(&o.st)
	o.mu.Unlock()
	o.notify()
}

// Snapshot returns a copy of the state.
func (o *Orb) Snapshot() application.State {
	o.mu.Lock()
	defer o.mu.Unlock()
	st := o.st
	st.Conversation = append([]domain.Turn(nil), o.st.Conversation...)
	st.Sessions = append([]domain.Session(nil), o.st.Sessions...)
	st.Feed = append([]domain.FeedItem(nil), o.st.Feed...)
	st.Triggers = append([]domain.Trigger(nil), o.st.Triggers...)
	st.Skills = append([]domain.Skill(nil), o.st.Skills...)
	st.Connectors = append([]domain.Connector(nil), o.st.Connectors...)
	st.Agents = append([]domain.Agent(nil), o.st.Agents...)
	st.BrainSources = append([]domain.BrainSource(nil), o.st.BrainSources...)
	st.Borrowables = append([]domain.Borrowable(nil), o.st.Borrowables...)
	st.Facts = append([]domain.Fact(nil), o.st.Facts...)
	st.Plugins = slices.Clone(o.st.Plugins)
	st.Views = slices.Clone(o.st.Views)
	st.Tools = slices.Clone(o.st.Tools)
	st.Themes = slices.Clone(o.st.Themes)
	st.Changes = slices.Clone(o.st.Changes)
	return st
}

// Subscribe registers fn.
func (o *Orb) Subscribe(fn func()) func() {
	o.mu.Lock()
	id := o.next
	o.next++
	o.subs[id] = fn
	o.mu.Unlock()
	return func() {
		o.mu.Lock()
		delete(o.subs, id)
		o.mu.Unlock()
	}
}

// Levels synthesizes speech-like meters while hearing or speaking.
func (o *Orb) Levels() application.Levels {
	o.mu.Lock()
	phase := o.st.Voice.Phase
	o.mu.Unlock()
	var t float64
	if o.Static {
		t = 1.3
	} else {
		t = time.Since(o.start).Seconds()
	}
	meter := func(rate float64) application.Meter {
		var m application.Meter
		syll := math.Max(0, math.Sin(t*rate)) * (0.6 + 0.4*math.Sin(t*rate*0.37))
		m.Level = float32(0.15 + 0.55*syll)
		for i := range m.Bands {
			f := float64(i) / float64(len(m.Bands))
			m.Bands[i] = float32(syll * (0.9 - 0.7*f) * (0.7 + 0.3*math.Sin(t*5+float64(i))))
		}
		return m
	}
	switch phase {
	case domain.VoiceHearing:
		return application.Levels{Mic: meter(9)}
	case domain.VoiceSpeaking:
		return application.Levels{Speaker: meter(11)}
	case domain.VoiceListening:
		var m application.Meter
		m.Level = 0.02
		return application.Levels{Mic: m}
	}
	return application.Levels{}
}

// Listen toggles the microphone.
func (o *Orb) Listen(on bool) {
	o.update(func(st *application.State) {
		if on {
			st.Voice.Phase = domain.VoiceListening
		} else {
			st.Voice = domain.Voice{Phase: domain.VoiceOff}
		}
	})
}

// Interrupt cuts Orb off.
func (o *Orb) Interrupt() {
	o.update(func(st *application.State) {
		if n := len(st.Conversation); n > 0 && st.Conversation[n-1].Speaker == domain.SpeakerOrb && !st.Conversation[n-1].Done {
			st.Conversation[n-1].Done = true
			st.Conversation[n-1].Interrupted = true
		}
		st.Voice.Phase = domain.VoiceListening
	})
}

// Say answers typed text with a scripted reply.
func (o *Orb) Say(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	id := fmt.Sprintf("t%d", time.Now().UnixNano())
	zh := o.Snapshot().Settings.Language == application.SimplifiedChinese
	reply := "On it. I've opened a goal for this and split the work; I'll tell you when it's done."
	if zh {
		reply = "好的。我为这件事建了一个目标并拆好了任务，完成后告诉你。"
	}
	o.update(func(st *application.State) {
		st.Conversation = append(st.Conversation, domain.Turn{ID: domain.TurnID("u" + id), Speaker: domain.SpeakerUser, Text: text, Done: true, Typed: true, At: time.Now()})
		st.Voice.Phase = domain.VoiceThinking
	})
	o.surfaces.openGoal(domain.GoalID("g-"+id), shorten(text, 32), text, time.Now())
	if o.Static {
		return
	}
	go func() {
		time.Sleep(600 * time.Millisecond)
		o.update(func(st *application.State) {
			st.Conversation = append(st.Conversation, domain.Turn{ID: domain.TurnID("o" + id), Speaker: domain.SpeakerOrb, At: time.Now(),
				Actions: []domain.TurnAction{{Kind: domain.ActionOpenedSession, Label: shorten(text, 32), Ref: "s-claude", Pending: true}}})
			st.Voice.Phase = domain.VoiceSpeaking
		})
		words := strings.SplitAfter(reply, " ")
		if zh {
			words = strings.Split(reply, "")
		}
		for i := range words {
			time.Sleep(70 * time.Millisecond)
			n := i + 1
			o.update(func(st *application.State) {
				t := &st.Conversation[len(st.Conversation)-1]
				if t.Interrupted {
					return
				}
				t.Text = strings.Join(words[:n], "")
				t.Spoken = len(strings.Join(words[:max(0, n-3)], ""))
			})
		}
		time.Sleep(700 * time.Millisecond)
		o.update(func(st *application.State) {
			t := &st.Conversation[len(st.Conversation)-1]
			if !t.Interrupted {
				t.Spoken, t.Done = len(t.Text), true
			}
			t.Actions[0].Pending = false
			if st.Voice.Phase != domain.VoiceOff {
				st.Voice.Phase = domain.VoiceListening
			}
		})
	}()
}

func shorten(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// OpenSession adds a working session.
func (o *Orb) OpenSession(req application.OpenSession) (domain.SessionID, error) {
	id := domain.SessionID(fmt.Sprintf("s-%d", time.Now().UnixNano()))
	title := req.Title
	if title == "" {
		title = shorten(req.Prompt, 40)
	}
	o.update(func(st *application.State) {
		st.Sessions = append([]domain.Session{{ID: id, AgentID: req.Agent, Title: title, Cwd: req.Cwd, Status: domain.SessionWorking, CreatedAt: time.Now(), UpdatedAt: time.Now()}}, st.Sessions...)
	})
	o.mu.Lock()
	o.timelines[id] = []domain.Entry{{Seq: 1, At: time.Now(), Kind: domain.EntryUser, By: "you", Text: req.Prompt}}
	o.mu.Unlock()
	return id, nil
}

// Prompt appends a user entry.
func (o *Orb) Prompt(id domain.SessionID, text string) error {
	o.mu.Lock()
	tl := o.timelines[id]
	o.timelines[id] = append(tl, domain.Entry{Seq: len(tl) + 1, At: time.Now(), Kind: domain.EntryUser, By: "you", Text: text})
	o.mu.Unlock()
	o.setStatus(id, domain.SessionWorking)
	return nil
}

func (o *Orb) setStatus(id domain.SessionID, s domain.SessionStatus) {
	o.update(func(st *application.State) {
		for i := range st.Sessions {
			if st.Sessions[i].ID == id {
				st.Sessions[i].Status = s
				st.Sessions[i].UpdatedAt = time.Now()
				if s != domain.SessionWaiting {
					st.Sessions[i].Pending = nil
				}
			}
		}
	})
}

// Cancel stops a session's turn.
func (o *Orb) Cancel(id domain.SessionID) error { o.setStatus(id, domain.SessionIdle); return nil }

// Close closes a session.
func (o *Orb) Close(id domain.SessionID) error { o.setStatus(id, domain.SessionClosed); return nil }

// Answer resolves a permission.
func (o *Orb) Answer(id domain.SessionID, requestID, optionID string) error {
	o.mu.Lock()
	tl := o.timelines[id]
	for i := range tl {
		if tl[i].Permission != nil && tl[i].Permission.ID == requestID {
			for _, op := range tl[i].Permission.Options {
				if op.ID == optionID {
					tl[i].Answer = op.Name
				}
			}
		}
	}
	o.mu.Unlock()
	o.setStatus(id, domain.SessionWorking)
	o.update(func(st *application.State) {
		for i := range st.Feed {
			if st.Feed[i].SessionID == id && st.Feed[i].Kind == domain.FeedNeedsYou {
				st.Feed = append(st.Feed[:i], st.Feed[i+1:]...)
				break
			}
		}
	})
	return nil
}

// Timeline returns a session's entries.
func (o *Orb) Timeline(id domain.SessionID) []domain.Entry {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]domain.Entry(nil), o.timelines[id]...)
}

// MarkRead clears unread.
func (o *Orb) MarkRead(id domain.SessionID) {
	o.update(func(st *application.State) {
		for i := range st.Sessions {
			if st.Sessions[i].ID == id {
				st.Sessions[i].Unread = 0
			}
		}
	})
}

// Act carries out a feed action.
func (o *Orb) Act(item domain.FeedID, actionID string) error {
	var act domain.FeedAction
	o.mu.Lock()
	for _, f := range o.st.Feed {
		if f.ID == item {
			for _, a := range f.Actions {
				if a.ID == actionID {
					act = a
				}
			}
		}
	}
	o.mu.Unlock()
	switch act.Kind {
	case domain.FeedApprove, domain.FeedReject:
		return o.Answer(domain.SessionID(act.Ref), "perm-1", act.Option)
	case domain.FeedAccept:
		o.update(func(st *application.State) {
			for i := range st.Triggers {
				if string(st.Triggers[i].ID) == act.Ref {
					st.Triggers[i].Enabled = true
				}
			}
		})
	case domain.FeedAsk:
		o.Say(act.Ref)
	case domain.FeedPluginOn:
		if err := o.EnablePlugin(domain.PluginID(act.Ref), true); err != nil {
			return err
		}
	}
	o.Dismiss(item)
	return nil
}

// Dismiss removes a feed item.
func (o *Orb) Dismiss(item domain.FeedID) {
	o.update(func(st *application.State) {
		for i := range st.Feed {
			if st.Feed[i].ID == item {
				st.Feed = append(st.Feed[:i], st.Feed[i+1:]...)
				return
			}
		}
	})
}

// EnableTrigger turns a trigger on or off.
func (o *Orb) EnableTrigger(id domain.TriggerID, on bool) error {
	o.update(func(st *application.State) {
		for i := range st.Triggers {
			if st.Triggers[i].ID == id {
				st.Triggers[i].Enabled = on
			}
		}
	})
	return nil
}

// DeleteTrigger removes a trigger.
func (o *Orb) DeleteTrigger(id domain.TriggerID) error {
	o.update(func(st *application.State) {
		for i := range st.Triggers {
			if st.Triggers[i].ID == id {
				st.Triggers = append(st.Triggers[:i], st.Triggers[i+1:]...)
				return
			}
		}
	})
	return nil
}

// Learn adds a learning skill.
func (o *Orb) Learn(target string) error {
	name := strings.TrimPrefix(strings.TrimPrefix(target, "https://"), "http://")
	name = strings.TrimPrefix(name, "www.")
	if i := strings.IndexAny(name, "/?"); i > 0 {
		name = name[:i]
	}
	kind := domain.SkillWeb
	if strings.HasSuffix(target, ".app") {
		kind = domain.SkillApp
		name = strings.TrimSuffix(name[strings.LastIndex(name, "/")+1:], ".app")
	}
	o.update(func(st *application.State) {
		st.Skills = append([]domain.Skill{{ID: domain.SkillID("k-" + name), Name: name, Kind: kind, Target: target, Status: domain.SkillLearning, CreatedAt: time.Now()}}, st.Skills...)
	})
	return nil
}

// DeleteSkill removes a skill.
func (o *Orb) DeleteSkill(id domain.SkillID) error {
	o.update(func(st *application.State) {
		for i := range st.Skills {
			if st.Skills[i].ID == id {
				st.Skills = append(st.Skills[:i], st.Skills[i+1:]...)
				return
			}
		}
	})
	return nil
}

// ConnectBrain accepts any non-empty key (or ChatGPT OAuth) and thinks with it.
func (o *Orb) ConnectBrain(req application.BrainConnect) error {
	if strings.TrimSpace(req.Key) == "" && req.Provider != "local" && req.Provider != "chatgpt" {
		return fmt.Errorf("Enter the API key.")
	}
	model := req.Model
	if model == "" {
		model = defaultModel(req.Provider)
	}
	o.update(func(st *application.State) {
		next := []domain.BrainSource{{ID: "orb:" + req.Provider, Provider: req.Provider, Model: model, BaseURL: req.BaseURL, From: "orb", InUse: true, Models: previewModels(req.Provider)}}
		for _, b := range st.BrainSources {
			if b.ID != "orb:"+req.Provider {
				b.InUse = false
				next = append(next, b)
			}
		}
		st.BrainSources = next
		st.Health.Brain = application.Dependency{State: application.Ready, Detail: providerName(req.Provider) + " · " + model, Progress: -1}
	})
	return nil
}

// UseBrainSource thinks with a listed source.
func (o *Orb) UseBrainSource(id string) error {
	found := false
	o.update(func(st *application.State) {
		for i := range st.BrainSources {
			st.BrainSources[i].InUse = st.BrainSources[i].ID == id
			if st.BrainSources[i].InUse {
				found = true
				b := st.BrainSources[i]
				st.Health.Brain = application.Dependency{State: application.Ready, Detail: providerName(b.Provider) + " · " + b.Model, Progress: -1}
			}
		}
	})
	if !found {
		return fmt.Errorf("That model is gone.")
	}
	return nil
}

// SetBrainModel switches a source's model.
func (o *Orb) SetBrainModel(sourceID, model string) error {
	o.update(func(st *application.State) {
		for i := range st.BrainSources {
			if st.BrainSources[i].ID == sourceID {
				st.BrainSources[i].Model = model
			}
		}
	})
	return nil
}

// previewModels is what a provider lists, as Republic would return it.
func previewModels(provider string) []string {
	switch provider {
	case "openai", "chatgpt":
		return []string{"gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.2-luna"}
	case "anthropic":
		return []string{"claude-haiku-5-5", "claude-sonnet-5-5", "claude-opus-5-5"}
	case "google":
		return []string{"gemini-3.8-flash", "gemini-3.8-flash-lite", "gemini-3.8-pro"}
	}
	return []string{"deepseek-flash", "deepseek-pro"}
}

// PreviewVoice does nothing: the preview has no speaker.
func (o *Orb) PreviewVoice(string) {}

func defaultModel(provider string) string {
	switch provider {
	case "openai", "chatgpt":
		return "gpt-6.2-sol"
	case "anthropic":
		return "claude-sonnet-5-5"
	case "google":
		return "gemini-4-flash"
	case "openrouter":
		return "deepseek/deepseek-flash"
	}
	return "deepseek-flash"
}

func providerName(p string) string {
	switch p {
	case "openai":
		return "OpenAI"
	case "chatgpt":
		return "ChatGPT (OAuth)"
	case "anthropic":
		return "Anthropic"
	case "google":
		return "Google Gemini"
	case "openrouter":
		return "OpenRouter"
	case "openai-compatible":
		return "OpenAI compatible"
	}
	return "DeepSeek"
}

// InstallSpeechModel reuses Arion's model at once, as on a Mac with Arion.
func (o *Orb) InstallSpeechModel() {
	o.update(func(st *application.State) {
		st.SpeechModel.State, st.SpeechModel.From, st.SpeechModel.Problem = domain.SpeechModelReady, "arion", ""
	})
}

// ConnectSpeech accepts any non-empty key in preview mode and activates it.
func (o *Orb) ConnectSpeech(req application.SpeechConnect) error {
	if strings.TrimSpace(req.Key) == "" {
		return fmt.Errorf("Enter the API key.")
	}
	model := req.Model
	if model == "" {
		model = previewSpeechDefault(req.Kind, req.Provider)
	}
	o.update(func(st *application.State) {
		list := speechSlice(st, req.Kind)
		id := "orb:" + req.Provider
		found := false
		for i := range *list {
			(*list)[i].InUse = (*list)[i].ID == id
			if (*list)[i].ID == id {
				(*list)[i].Model = model
				(*list)[i].Region = req.Region
				found = true
			}
		}
		if !found {
			*list = append(*list, domain.SpeechSource{
				ID: id, Kind: req.Kind, Provider: req.Provider, Model: model,
				BaseURL: req.BaseURL, Region: req.Region, From: "orb", InUse: true,
				Models: previewSpeechModels(req.Kind, req.Provider),
				Voices: previewSpeechVoices(req.Provider),
				State:  domain.SpeechModelReady,
			})
		}
	})
	return nil
}

// UseSpeechSource switches the active source for kind in preview mode.
func (o *Orb) UseSpeechSource(kind domain.ModelKind, id string) error {
	found := false
	o.update(func(st *application.State) {
		list := speechSlice(st, kind)
		for i := range *list {
			(*list)[i].InUse = (*list)[i].ID == id
			if (*list)[i].InUse {
				found = true
				source := (*list)[i]
				dep := application.Dependency{State: application.Ready, Detail: providerName(source.Provider) + " · " + source.Model, Progress: -1}
				if source.State != domain.SpeechModelReady {
					dep.State = application.NotReady
				}
				switch kind {
				case domain.ModelKindASR:
					st.Health.Hearing = dep
				case domain.ModelKindTTS:
					st.Health.Voice = dep
				}
			}
		}
	})
	if !found {
		return fmt.Errorf("That source is not set up.")
	}
	return nil
}

// SelectSpeechModel switches a connected source's model in preview mode.
func (o *Orb) SelectSpeechModel(kind domain.ModelKind, sourceID, model string) error {
	o.update(func(st *application.State) {
		list := speechSlice(st, kind)
		for i := range *list {
			if (*list)[i].ID == sourceID {
				(*list)[i].Model = model
			}
		}
	})
	return nil
}

// InstallModel marks a local ASR or TTS model as ready in preview mode.
func (o *Orb) InstallModel(kind domain.ModelKind, id string) error {
	o.update(func(st *application.State) {
		list := speechSlice(st, kind)
		for i := range *list {
			if (*list)[i].ID == id {
				(*list)[i].State = domain.SpeechModelReady
				(*list)[i].Done = (*list)[i].SizeBytes
				(*list)[i].Total = (*list)[i].SizeBytes
				if (*list)[i].InUse {
					switch kind {
					case domain.ModelKindASR:
						st.Health.Hearing.State = application.Ready
					case domain.ModelKindTTS:
						st.Health.Voice.State = application.Ready
					}
				}
			}
		}
	})
	return nil
}

func speechSlice(st *application.State, kind domain.ModelKind) *[]domain.SpeechSource {
	switch kind {
	case domain.ModelKindASR:
		return &st.ASRSources
	case domain.ModelKindTTS:
		return &st.TTSSources
	default:
		return &st.RealtimeSources
	}
}

func previewASRSources(ready bool) []domain.SpeechSource {
	state := domain.SpeechModelMissing
	from := "local"
	if ready {
		state = domain.SpeechModelReady
		from = "arion"
	}
	return []domain.SpeechSource{
		{ID: "local:qwen3-asr-1.7b", Kind: domain.ModelKindASR, Provider: "local", Model: "qwen3-asr-1.7b", From: from, InUse: true, Recommended: true, State: state, SizeBytes: 2176109216},
		{ID: "local:qwen3-asr-0.6b", Kind: domain.ModelKindASR, Provider: "local", Model: "qwen3-asr-0.6b", From: "local", State: domain.SpeechModelMissing, SizeBytes: 841502336},
		{ID: "shared:deepseek", Kind: domain.ModelKindASR, Provider: "deepseek", Model: "deepseek-asr", From: "shared", Models: []string{"deepseek-asr"}, State: domain.SpeechModelReady},
	}
}

func previewTTSSources(ready bool) []domain.SpeechSource {
	state := domain.SpeechModelMissing
	if ready {
		state = domain.SpeechModelReady
	}
	qwenVoices := []domain.VoiceOption{
		{ID: "vivian", Name: "Vivian", Language: "zh-Hans"},
		{ID: "serena", Name: "Serena", Language: "zh-Hans"},
		{ID: "ryan", Name: "Ryan", Language: "en"},
	}
	return []domain.SpeechSource{
		{ID: "local:qwen3-tts-0.6b", Kind: domain.ModelKindTTS, Provider: "local", Model: "qwen3-tts-0.6b", From: "local", InUse: true, Recommended: true, State: state, SizeBytes: 1213534464, Voice: "vivian", Voices: qwenVoices},
		{ID: "local:qwen3-tts-1.7b", Kind: domain.ModelKindTTS, Provider: "local", Model: "qwen3-tts-1.7b", From: "local", State: domain.SpeechModelMissing, SizeBytes: 2287780352, Voices: qwenVoices},
		{ID: "local:kokoro", Kind: domain.ModelKindTTS, Provider: "local", Model: "kokoro-v1.1", From: "local", State: state, SizeBytes: 147000000},
		{ID: "local:macos-say", Kind: domain.ModelKindTTS, Provider: "local", Model: "macos-say", From: "local", State: domain.SpeechModelReady},
		{ID: "shared:deepseek", Kind: domain.ModelKindTTS, Provider: "deepseek", Model: "deepseek-tts", From: "shared", Models: []string{"deepseek-tts"}, Voices: previewSpeechVoices("deepseek"), State: domain.SpeechModelReady},
	}
}

func previewRealtimeSources() []domain.SpeechSource {
	return []domain.SpeechSource{
		{ID: "local:cascade", Kind: domain.ModelKindRealtime, Provider: "local", Model: "cascade", From: "local", InUse: true, Recommended: true, State: domain.SpeechModelReady},
	}
}

func previewSpeechDefault(kind domain.ModelKind, provider string) string {
	list := previewSpeechModels(kind, provider)
	if len(list) > 0 {
		return list[0]
	}
	return ""
}

func previewSpeechModels(kind domain.ModelKind, provider string) []string {
	switch kind {
	case domain.ModelKindASR:
		switch provider {
		case "deepseek":
			return []string{"deepseek-asr"}
		case "dashscope":
			return []string{"qwen3-asr-flash", "qwen3-asr-flash-realtime"}
		default:
			return []string{"gpt-transcribe", "gpt-4o-mini-transcribe"}
		}
	case domain.ModelKindTTS:
		switch provider {
		case "deepseek":
			return []string{"deepseek-tts"}
		case "dashscope":
			return []string{"qwen3-tts-flash", "qwen3-tts-flash-realtime", "qwen-tts"}
		default:
			return []string{"gpt-4o-mini-tts", "tts-1"}
		}
	default:
		switch provider {
		case "dashscope":
			return []string{"qwen-omni-turbo-realtime", "qwen3.5-omni-plus-realtime"}
		case "gemini":
			return []string{"gemini-4-live", "gemini-3.8-live"}
		default:
			return []string{"gpt-realtime-2.1", "gpt-realtime-2.1-mini"}
		}
	}
}

func previewSpeechVoices(provider string) []domain.VoiceOption {
	switch provider {
	case "deepseek":
		return []domain.VoiceOption{
			{ID: "stella", Name: "Stella", Language: "zh-Hans"},
			{ID: "tide", Name: "Tide", Language: "en"},
		}
	case "dashscope":
		return []domain.VoiceOption{
			{ID: "Cherry", Name: "Cherry", Language: "zh-Hans"},
			{ID: "Serena", Name: "Serena", Language: "zh-Hans"},
			{ID: "Ethan", Name: "Ethan", Language: "en"},
		}
	}
	return []domain.VoiceOption{
		{ID: "alloy", Name: "Alloy", Language: "en"},
		{ID: "coral", Name: "Coral", Language: "en"},
	}
}

// SetPage records the open page.
func (o *Orb) SetPage(page domain.Page) {
	o.update(func(st *application.State) { st.Page = page })
}

// RemoveConnector removes a connector.
func (o *Orb) RemoveConnector(id domain.ConnectorID) error {
	o.update(func(st *application.State) {
		for i := range st.Connectors {
			if st.Connectors[i].ID == id {
				st.Connectors = append(st.Connectors[:i], st.Connectors[i+1:]...)
				return
			}
		}
	})
	return nil
}

// Forget removes a fact.
func (o *Orb) Forget(id domain.FactID) error {
	o.update(func(st *application.State) {
		for i := range st.Facts {
			if st.Facts[i].ID == id {
				st.Facts = append(st.Facts[:i], st.Facts[i+1:]...)
				return
			}
		}
	})
	return nil
}

// ProbeAgents walks agents through probing to their final state.
func (o *Orb) ProbeAgents() {
	final := New(o.Snapshot().Settings.Language, false).Snapshot().Agents
	o.update(func(st *application.State) {
		for i := range st.Agents {
			st.Agents[i].Availability = domain.AgentProbing
		}
	})
	if o.Static {
		o.update(func(st *application.State) { st.Agents = final })
		return
	}
	go func() {
		for i := range final {
			time.Sleep(time.Duration(250+120*i) * time.Millisecond)
			o.update(func(st *application.State) { st.Agents[i] = final[i] })
		}
	}()
}

// EnableAgent toggles an agent.
func (o *Orb) EnableAgent(id domain.AgentID, on bool) error {
	o.update(func(st *application.State) {
		for i := range st.Agents {
			if st.Agents[i].ID == id {
				st.Agents[i].Enabled = on
			}
		}
	})
	return nil
}

// ScanBorrowables is a no-op: the preview already has its scan.
func (o *Orb) ScanBorrowables() {}

// Borrow marks items borrowed.
func (o *Orb) Borrow(ids []string) error {
	o.update(func(st *application.State) {
		for i := range st.Borrowables {
			for _, id := range ids {
				if st.Borrowables[i].ID == id {
					st.Borrowables[i].Borrowed = true
				}
			}
		}
	})
	return nil
}

// UpdateSettings applies a change.
func (o *Orb) UpdateSettings(change func(*application.Settings)) error {
	o.update(func(st *application.State) {
		change(&st.Settings)
		st.Settings.Suggestions = application.NormalizeSuggestions(st.Settings.Suggestions)
	})
	return nil
}

// CompleteOnboarding finishes setup.
func (o *Orb) CompleteOnboarding() {
	o.update(func(st *application.State) {
		st.Onboarded = true
	})
}

// RequestMicrophone grants the microphone.
func (o *Orb) RequestMicrophone(ctx context.Context) error {
	o.update(func(st *application.State) {
		st.Health.Microphone = application.Dependency{State: application.Ready, Detail: "MacBook Pro Microphone", Progress: -1}
	})
	return nil
}

var _ application.Orb = (*Orb)(nil)
