// Package settingsnav defines Orb's Settings directory taxonomy (4 groups,
// 10 sections), legacy route/anchor aliases, and scored multi-field search
// ported from Orca's settings-search.ts.
package settingsnav

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
)

// Group is a titled cluster of sections in the Settings sidebar.
type Group struct {
	ID       string
	TitleKey copy.Key
}

// Section is one top-level item in the Settings directory.
type Section struct {
	ID       string
	GroupID  string
	Route    string
	TitleKey copy.Key
	DescKey  copy.Key
	Icon     *ui.SVG
	Keywords []string
}

// Entry is one searchable control or subsection inside a Settings section.
type Entry struct {
	ID        string
	SectionID string
	AnchorID  string
	TitleKey  copy.Key
	DescKey   copy.Key
	Keywords  []string
}

// Directory groups and sections follow Arion's data-driven section table
// pattern while adding Muse-aligned domain grouping and cross-locale keywords.
var groups = []Group{
	{ID: "preferences", TitleKey: copy.SettingsGroupPreferences},
	{ID: "voice_ai", TitleKey: copy.SettingsGroupVoiceAI},
	{ID: "access_tools", TitleKey: copy.SettingsGroupAccessTools},
	{ID: "system", TitleKey: copy.SettingsGroupSystem},
}

var sections = []Section{
	// Preferences.
	{
		ID:       "general",
		GroupID:  "preferences",
		Route:    "/settings/general",
		TitleKey: copy.SettingsNavGeneral,
		DescKey:  copy.SettingsNavGeneralD,
		Icon:     icons.SlidersHorizontal,
		Keywords: []string{"preferences", "basic", "defaults", "setup", "偏好", "基础", "默认"},
	},
	{
		ID:       "appearance",
		GroupID:  "preferences",
		Route:    "/settings/appearance",
		TitleKey: copy.Appearance,
		DescKey:  copy.SettingsNavAppearanceD,
		Icon:     icons.Palette,
		Keywords: []string{"look", "style", "orb", "face", "visual", "外观", "样式", "形象"},
	},
	{
		ID:       "behavior",
		GroupID:  "preferences",
		Route:    "/settings/behavior",
		TitleKey: copy.SettingsNavBehavior,
		DescKey:  copy.SettingsNavBehaviorD,
		Icon:     icons.Sparkles,
		Keywords: []string{"persona", "autonomy", "habits", "assistant", "行为", "主动", "习惯"},
	},
	// Voice & AI.
	{
		ID:       "voice",
		GroupID:  "voice_ai",
		Route:    "/settings/voice",
		TitleKey: copy.SettingsNavVoice,
		DescKey:  copy.SettingsNavVoiceD,
		Icon:     icons.Mic,
		Keywords: []string{"audio", "speech", "microphone", "guard", "protection", "声音", "音频", "麦克风", "抗干扰"},
	},
	{
		ID:       "models",
		GroupID:  "voice_ai",
		Route:    "/models",
		TitleKey: copy.NavModels,
		DescKey:  copy.SettingsNavModelsD,
		Icon:     icons.CPU,
		Keywords: []string{"ai", "providers", "api key", "brain", "local", "cloud", "模型", "服务商", "密钥", "思考"},
	},
	// Permissions & Tools.
	{
		ID:       "computer",
		GroupID:  "access_tools",
		Route:    "/settings/computer",
		TitleKey: copy.ComputerTitle,
		DescKey:  copy.SettingsNavComputerD,
		Icon:     icons.Hand,
		Keywords: []string{"desktop", "automation", "screen", "control", "macos", "电脑", "桌面", "控制", "屏幕"},
	},
	{
		ID:       "permissions",
		GroupID:  "access_tools",
		Route:    "/settings/permissions",
		TitleKey: copy.SettingsNavPermissions,
		DescKey:  copy.SettingsNavPermissionsD,
		Icon:     icons.ShieldCheck,
		Keywords: []string{"security", "privacy", "approval", "safety", "access", "权限", "安全", "隐私", "审批"},
	},
	{
		ID:       "plugins",
		GroupID:  "access_tools",
		Route:    "/plugins",
		TitleKey: copy.NavPlugins,
		DescKey:  copy.SettingsNavPluginsD,
		Icon:     icons.Puzzle,
		Keywords: []string{"extensions", "tools", "integrations", "mcp", "插件", "扩展", "工具", "集成"},
	},
	{
		ID:       "agents",
		GroupID:  "access_tools",
		Route:    "/settings/agents",
		TitleKey: copy.SettingsNavAgents,
		DescKey:  copy.SettingsNavAgentsD,
		Icon:     icons.Bot,
		Keywords: []string{"hands", "coding agents", "workers", "delegate", "acp", "claude", "codex", "外部助手", "编程助手", "委派"},
	},
	// System.
	{
		ID:       "status",
		GroupID:  "system",
		Route:    "/settings/status",
		TitleKey: copy.SettingsHealth,
		DescKey:  copy.SettingsNavStatusD,
		Icon:     icons.Activity,
		Keywords: []string{"health", "diagnostics", "runtime", "daemon", "状态", "健康", "诊断", "运行"},
	},
}

var entries = []Entry{
	// General.
	{
		ID:        "general.language",
		SectionID: "general",
		AnchorID:  "language",
		TitleKey:  copy.SettingsLanguage,
		Keywords:  []string{"locale", "lang", "english", "chinese", "zh-hans", "language", "语言", "中文", "英文", "简体中文"},
	},
	{
		ID:        "general.workspace",
		SectionID: "general",
		AnchorID:  "workspace",
		TitleKey:  copy.SettingsWorkspace,
		Keywords:  []string{"directory", "folder", "path", "repo", "project", "default folder", "目录", "文件夹", "工作区", "路径"},
	},
	{
		ID:        "general.shortcuts",
		SectionID: "general",
		AnchorID:  "shortcuts",
		TitleKey:  copy.SettingsShortcuts,
		Keywords:  []string{"hotkeys", "keybindings", "keys", "keyboard", "cmd", "esc", "option", "快捷键", "键盘", "热键", "按住说话"},
	},

	// Appearance.
	{
		ID:        "appearance.color",
		SectionID: "appearance",
		AnchorID:  "color",
		TitleKey:  copy.AppearanceColor,
		DescKey:   copy.AppearanceColorD,
		Keywords:  []string{"accent", "hue", "glow", "yellow", "colour", "颜色", "色彩", "配色", "高光"},
	},
	{
		ID:        "appearance.theme",
		SectionID: "appearance",
		AnchorID:  "theme",
		TitleKey:  copy.ThemeLabel,
		Keywords:  []string{"light", "dark", "skin", "palette", "window theme", "主题", "深色", "浅色", "外观皮肤"},
	},
	{
		ID:        "appearance.material",
		SectionID: "appearance",
		AnchorID:  "material",
		TitleKey:  copy.AppearanceMaterial,
		Keywords:  []string{"ceramic", "glass", "pearl", "metal", "clay", "texture", "surface", "材质", "陶瓷", "玻璃", "珍珠", "金属", "黏土"},
	},
	{
		ID:        "appearance.eyes",
		SectionID: "appearance",
		AnchorID:  "eyes",
		TitleKey:  copy.AppearanceEyes,
		Keywords:  []string{"face", "capsule", "round", "visor", "no face", "眼睛", "表情", "面罩", "圆眼", "胶囊"},
	},
	{
		ID:        "appearance.mood",
		SectionID: "appearance",
		AnchorID:  "mood",
		TitleKey:  copy.AppearanceMood,
		DescKey:   copy.AppearanceMoodD,
		Keywords:  []string{"expression", "resting", "happy", "curious", "calm", "默认神情", "表情", "心情"},
	},
	{
		ID:        "appearance.liveliness",
		SectionID: "appearance",
		AnchorID:  "liveliness",
		TitleKey:  copy.AppearanceLively,
		DescKey:   copy.AppearanceLivelyD,
		Keywords:  []string{"animation", "blink", "motion", "lively", "calm", "natural", "灵动程度", "动画", "眨眼", "活泼"},
	},

	// Behavior.
	{
		ID:        "behavior.proactivity",
		SectionID: "behavior",
		AnchorID:  "proactivity",
		TitleKey:  copy.SettingsProactivity,
		Keywords:  []string{"proactive", "quiet", "balanced", "eager", "speaking up", "updates", "主动程度", "主动发言", "安静", "适中", "积极"},
	},
	{
		ID:        "behavior.self_improve",
		SectionID: "behavior",
		AnchorID:  "self_improve",
		TitleKey:  copy.SelfImprove,
		DescKey:   copy.SelfImproveD,
		Keywords:  []string{"self-improvement", "self improve", "autonomy", "auto", "evolve", "自我改进", "自动改进", "自主"},
	},
	{
		ID:        "behavior.suggestions",
		SectionID: "behavior",
		AnchorID:  "suggestions",
		TitleKey:  copy.SettingsSuggestions,
		Keywords:  []string{"starter", "prompts", "chips", "home suggestions", "quick prompts", "建议提问", "快捷提问", "推荐提示词"},
	},

	// Voice.
	{
		ID:        "voice.engine",
		SectionID: "voice",
		AnchorID:  "voice_engine",
		TitleKey:  copy.SettingsRealtime,
		Keywords:  []string{"cascade", "openai", "qwen", "gemini", "realtime", "speech engine", "语音引擎", "本机串联", "实时对话"},
	},
	{
		ID:        "voice.wake_phrase",
		SectionID: "voice",
		AnchorID:  "voice_protection",
		TitleKey:  copy.GuardWake,
		DescKey:   copy.GuardWakeHint,
		Keywords:  []string{"wake word", "hey orbit", "trigger phrase", "voice guard", "唤醒词", "你好小欧", "语音抗干扰"},
	},
	{
		ID:        "voice.trusted_voices",
		SectionID: "voice",
		AnchorID:  "voice_protection",
		TitleKey:  copy.GuardRestricted,
		DescKey:   copy.GuardRestrictedHint,
		Keywords:  []string{"speaker verification", "trusted", "only trusted voices", "allowlist", "声纹验证", "受信任声纹", "仅响应"},
	},
	{
		ID:        "voice.voiceprints",
		SectionID: "voice",
		AnchorID:  "voice_protection",
		TitleKey:  copy.SettingsEntryVoiceprints,
		Keywords:  []string{"record", "speaker profile", "voice id", "biometrics", "voiceprints", "声纹", "录制声纹", "说话人"},
	},

	// Models.
	{
		ID:        "models.llm",
		SectionID: "models",
		AnchorID:  "llm",
		TitleKey:  copy.SettingsEntryModelsLLM,
		Keywords:  []string{"llm", "brain", "chat", "deepseek", "dashscope", "openai", "anthropic", "gemini", "openrouter", "oauth", "chatgpt", "大模型", "语言模型", "对话模型"},
	},
	{
		ID:        "models.asr",
		SectionID: "models",
		AnchorID:  "asr",
		TitleKey:  copy.SettingsEntryModelsASR,
		Keywords:  []string{"asr", "stt", "transcription", "hearing", "qwen3-asr", "whisper", "语音识别", "听写", "转写"},
	},
	{
		ID:        "models.tts",
		SectionID: "models",
		AnchorID:  "tts",
		TitleKey:  copy.SettingsEntryModelsTTS,
		Keywords:  []string{"tts", "synthesis", "kokoro", "macos say", "output voice", "朗读", "语音合成", "音色"},
	},
	{
		ID:        "models.realtime",
		SectionID: "models",
		AnchorID:  "realtime",
		TitleKey:  copy.SettingsEntryModelsRealtime,
		Keywords:  []string{"realtime", "live", "full-duplex", "openai realtime", "qwen", "gemini", "实时语音", "全双工"},
	},

	// Computer use.
	{
		ID:        "computer.screen_recording",
		SectionID: "computer",
		AnchorID:  "computer_use",
		TitleKey:  copy.ComputerScreen,
		DescKey:   copy.ComputerScreenHint,
		Keywords:  []string{"screen capture", "macos permission", "tcc", "屏幕录制", "录屏", "系统权限"},
	},
	{
		ID:        "computer.accessibility",
		SectionID: "computer",
		AnchorID:  "computer_use",
		TitleKey:  copy.ComputerControl,
		DescKey:   copy.ComputerControlHint,
		Keywords:  []string{"ax", "control apps", "macos permission", "assistive", "辅助功能", "控制应用", "系统权限"},
	},
	{
		ID:        "computer.control",
		SectionID: "computer",
		AnchorID:  "computer_use",
		TitleKey:  copy.ControlMode,
		Keywords:  []string{"computer control", "automation", "gui", "clicks", "电脑控制", "自动操作"},
	},
	{
		ID:        "computer.auto_approve_nav",
		SectionID: "computer",
		AnchorID:  "computer_use",
		TitleKey:  copy.ControlAutomatic,
		DescKey:   copy.ControlAutomaticHint,
		Keywords:  []string{"auto approve", "navigation", "safari", "open apps", "自动授权", "自动批准", "导航"},
	},
	{
		ID:        "computer.share_frames",
		SectionID: "computer",
		AnchorID:  "computer_use",
		TitleKey:  copy.ControlStream,
		Keywords:  []string{"share active window frames", "window images", "stream", "voice model", "共享窗口", "前台窗口画面"},
	},
	{
		ID:        "computer.screen_viewing",
		SectionID: "computer",
		AnchorID:  "computer_use",
		TitleKey:  copy.SettingsVisual,
		Keywords:  []string{"visual", "vision", "on demand", "live", "always", "查看屏幕", "视觉", "屏幕观看"},
	},
	{
		ID:        "computer.action_speed",
		SectionID: "computer",
		AnchorID:  "computer_use",
		TitleKey:  copy.ControlPace,
		Keywords:  []string{"pace", "slow", "balanced", "fast", "speed", "操作速度", "速度", "节奏"},
	},
	{
		ID:        "computer.auto_scroll",
		SectionID: "computer",
		AnchorID:  "computer_use",
		TitleKey:  copy.ControlScroll,
		Keywords:  []string{"auto-scroll", "scroll", "scrolling", "without asking", "自动滚动", "滚动无需确认"},
	},

	// Permissions.
	{
		ID:        "permissions.approval",
		SectionID: "permissions",
		AnchorID:  "approval",
		TitleKey:  copy.SettingsApproval,
		DescKey:   copy.ApprovalD,
		Keywords:  []string{"always ask", "allow reads", "policy", "approval", "confirm", "助手权限", "审批", "允许读取", "每次询问"},
	},

	// Plugins.
	{
		ID:        "plugins.list",
		SectionID: "plugins",
		AnchorID:  "plugins",
		TitleKey:  copy.PluginsTabPlugins,
		Keywords:  []string{"extensions", "addons", "built-in", "custom", "install", "插件", "扩展", "内置插件"},
	},
	{
		ID:        "plugins.skills",
		SectionID: "plugins",
		AnchorID:  "skills",
		TitleKey:  copy.PluginsSkills,
		Keywords:  []string{"learn", "cli", "web", "app", "commands", "技能", "学习命令"},
	},
	{
		ID:        "plugins.connectors",
		SectionID: "plugins",
		AnchorID:  "connectors",
		TitleKey:  copy.SettingsEntryConnectorsMCP,
		Keywords:  []string{"mcp", "connectors", "tool server", "remote", "local", "github", "linear", "连接器", "工具服务"},
	},

	// Agents (Hands).
	{
		ID:        "agents.hands",
		SectionID: "agents",
		AnchorID:  "agents",
		TitleKey:  copy.SettingsEntryExternalHands,
		Keywords:  []string{"hands", "external hands", "coding agents", "claude", "codex", "acp", "rescan", "外部助手", "外部编程助手", "编程代理"},
	},

	// Status.
	{
		ID:        "status.overview",
		SectionID: "status",
		AnchorID:  "health",
		TitleKey:  copy.SettingsEntryStatusOverview,
		Keywords:  []string{"health", "runtime", "daemon", "ready", "diagnostics", "系统状态", "健康", "运行状态"},
	},
	{
		ID:        "status.microphone",
		SectionID: "status",
		AnchorID:  "health",
		TitleKey:  copy.HealthMic,
		Keywords:  []string{"mic", "input", "audio device", "status", "麦克风", "输入设备"},
	},
	{
		ID:        "status.hearing",
		SectionID: "status",
		AnchorID:  "health",
		TitleKey:  copy.HealthHearing,
		Keywords:  []string{"asr", "stt", "speech recognition", "status", "听写", "语音识别"},
	},
	{
		ID:        "status.thinking",
		SectionID: "status",
		AnchorID:  "health",
		TitleKey:  copy.HealthBrain,
		Keywords:  []string{"brain", "llm", "model status", "thinking", "思考", "模型状态"},
	},
	{
		ID:        "status.voice",
		SectionID: "status",
		AnchorID:  "health",
		TitleKey:  copy.HealthVoice,
		Keywords:  []string{"tts", "output", "speaker", "voice status", "声音", "语音输出", "播报"},
	},
}

// Groups returns the ordered Settings directory groups.
func Groups() []Group { return slices.Clone(groups) }

// Sections returns all Settings sections in display order.
func Sections() []Section { return slices.Clone(sections) }

// Entries returns all searchable Settings entries in catalog order.
func Entries() []Entry { return slices.Clone(entries) }

// FindSection returns the section with id, if present.
func FindSection(id string) (Section, bool) {
	for _, s := range sections {
		if s.ID == id {
			return s, true
		}
	}
	return Section{}, false
}

// ResolveSection maps legacy and current section/anchor aliases to a
// canonical section ID and optional in-section anchor ID.
func ResolveSection(raw string) (sectionID string, anchorID string) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "general":
		return "general", ""
	case "appearance":
		return "appearance", ""
	case "behavior":
		return "behavior", ""
	case "suggestions":
		return "behavior", "suggestions"
	case "voice":
		return "voice", ""
	case "voice_protection":
		return "voice", "voice_protection"
	case "models":
		return "models", ""
	case "computer":
		return "computer", ""
	case "computer_use":
		return "computer", "computer_use"
	case "permissions":
		return "permissions", ""
	case "approval":
		return "permissions", "approval"
	case "plugins":
		return "plugins", ""
	case "agents":
		return "agents", ""
	case "hands":
		return "agents", "agents"
	case "status":
		return "status", ""
	case "health":
		return "status", "health"
	default:
		return "general", ""
	}
}

func cleanPath(path string) string {
	p := strings.TrimSpace(path)
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
	}
	return p
}

// IsSettingsRoute reports whether path belongs to the Settings directory
// (/settings, /settings/*, /models, /models/*, /plugins, /plugins/*).
func IsSettingsRoute(path string) bool {
	p := cleanPath(path)
	for _, root := range []string{"/settings", "/models", "/plugins"} {
		if p == root || strings.HasPrefix(p, root+"/") {
			return true
		}
	}
	return false
}

// ActiveSectionForPath returns the canonical section ID matching path, or ""
// when path is outside the Settings directory.
func ActiveSectionForPath(path string) string {
	p := cleanPath(path)
	switch {
	case p == "/settings":
		return "general"
	case strings.HasPrefix(p, "/settings/"):
		seg, _, _ := strings.Cut(strings.TrimPrefix(p, "/settings/"), "/")
		secID, _ := ResolveSection(seg)
		return secID
	case p == "/models" || strings.HasPrefix(p, "/models/"):
		return "models"
	case p == "/plugins" || strings.HasPrefix(p, "/plugins/"):
		return "plugins"
	default:
		return ""
	}
}
