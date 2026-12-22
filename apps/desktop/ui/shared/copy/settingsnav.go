package copy

// Settings navigation directory, search chrome, shortcuts reference,
// cross-links, and search entry labels.
const (
	// Chrome and search.
	SettingsNavBack           Key = "settingsnav.back"
	SettingsSearchPlaceholder Key = "settingsnav.search.placeholder"
	SettingsSearchClear       Key = "settingsnav.search.clear"
	SettingsSearchEmpty       Key = "settingsnav.search.empty"
	SettingsSearchResults     Key = "settingsnav.search.results"

	// Directory groups.
	SettingsGroupPreferences Key = "settingsnav.group.preferences"
	SettingsGroupVoiceAI     Key = "settingsnav.group.voiceAi"
	SettingsGroupAccessTools Key = "settingsnav.group.accessTools"
	SettingsGroupSystem      Key = "settingsnav.group.system"

	// Section titles (reusing existing keys where exact matches exist:
	// Appearance, NavModels, ComputerTitle, NavPlugins, SettingsHealth).
	SettingsNavGeneral     Key = "settingsnav.section.general"
	SettingsNavBehavior    Key = "settingsnav.section.behavior"
	SettingsNavVoice       Key = "settingsnav.section.voice"
	SettingsNavPermissions Key = "settingsnav.section.permissions"
	SettingsNavAgents      Key = "settingsnav.section.agents"

	// Concise one-line section subtitles.
	SettingsNavGeneralD     Key = "settingsnav.section.general.d"
	SettingsNavAppearanceD  Key = "settingsnav.section.appearance.d"
	SettingsNavBehaviorD    Key = "settingsnav.section.behavior.d"
	SettingsNavVoiceD       Key = "settingsnav.section.voice.d"
	SettingsNavModelsD      Key = "settingsnav.section.models.d"
	SettingsNavComputerD    Key = "settingsnav.section.computer.d"
	SettingsNavPermissionsD Key = "settingsnav.section.permissions.d"
	SettingsNavPluginsD     Key = "settingsnav.section.plugins.d"
	SettingsNavAgentsD      Key = "settingsnav.section.agents.d"
	SettingsNavStatusD      Key = "settingsnav.section.status.d"

	// Keyboard shortcuts reference in General.
	SettingsShortcuts     Key = "settingsnav.shortcuts.title"
	ShortcutSettings      Key = "settingsnav.shortcut.settings"
	ShortcutSearch        Key = "settingsnav.shortcut.search"
	ShortcutBack          Key = "settingsnav.shortcut.back"
	ShortcutSwitchSection Key = "settingsnav.shortcut.switchSection"
	ShortcutNewPrompt     Key = "settingsnav.shortcut.newPrompt"
	ShortcutVoiceHold     Key = "settingsnav.shortcut.voiceHold"
	ShortcutStopClose     Key = "settingsnav.shortcut.stopClose"

	// Cross-link labels between sections.
	SettingsLinkModels      Key = "settingsnav.link.models"
	SettingsLinkPlugins     Key = "settingsnav.link.plugins"
	SettingsLinkVoiceGuard  Key = "settingsnav.link.voiceGuard"
	SettingsLinkComputer    Key = "settingsnav.link.computer"
	SettingsLinkPermissions Key = "settingsnav.link.permissions"
	SettingsLinkStatus      Key = "settingsnav.link.status"

	// Search entry labels for controls without an exact existing copy key.
	SettingsEntryVoiceprints    Key = "settingsnav.entry.voiceprints"
	SettingsEntryModelsLLM      Key = "settingsnav.entry.models.llm"
	SettingsEntryModelsASR      Key = "settingsnav.entry.models.asr"
	SettingsEntryModelsTTS      Key = "settingsnav.entry.models.tts"
	SettingsEntryModelsRealtime Key = "settingsnav.entry.models.realtime"
	SettingsEntryConnectorsMCP  Key = "settingsnav.entry.connectors.mcp"
	SettingsEntryExternalHands  Key = "settingsnav.entry.externalHands"
	SettingsEntryStatusOverview Key = "settingsnav.entry.status.overview"
)

func init() {
	for k, pair := range map[Key][2]string{
		SettingsNavBack:           {"Back", "返回"},
		SettingsSearchPlaceholder: {"Search settings…", "搜索设置…"},
		SettingsSearchClear:       {"Clear search", "清除搜索"},
		SettingsSearchEmpty:       {`No settings match "%s"`, `没有找到与“%s”匹配的设置`},
		SettingsSearchResults:     {"Search results", "搜索结果"},

		SettingsGroupPreferences: {"Preferences", "偏好"},
		SettingsGroupVoiceAI:     {"Voice & AI", "语音与模型"},
		SettingsGroupAccessTools: {"Permissions & Tools", "权限与工具"},
		SettingsGroupSystem:      {"System", "系统"},

		SettingsNavGeneral:     {"General", "通用"},
		SettingsNavBehavior:    {"Behavior", "行为"},
		SettingsNavVoice:       {"Voice", "语音"},
		SettingsNavPermissions: {"Permissions", "权限"},
		SettingsNavAgents:      {"Hands", "外部助手"},

		SettingsNavGeneralD:     {"Language, default folder, and keyboard shortcuts.", "语言、默认文件夹和快捷键。"},
		SettingsNavAppearanceD:  {"Orb’s look, mood, and window theme.", "Orb 的外观、神情和窗口主题。"},
		SettingsNavBehaviorD:    {"Speaking up, self-improvement, and starter prompts.", "主动发言、自我改进和建议提问。"},
		SettingsNavVoiceD:       {"Voice engine, wake phrase, and trusted voiceprints.", "语音引擎、唤醒词和受信任的声纹。"},
		SettingsNavModelsD:      {"Providers and local models for thinking, listening, and speech.", "思考、识别和语音所用的服务商与本地模型。"},
		SettingsNavComputerD:    {"Screen viewing, computer control, and macOS access.", "屏幕查看、电脑控制和 macOS 系统授权。"},
		SettingsNavPermissionsD: {"Approval rules for agents and automation.", "助手与自动化操作的审批规则。"},
		SettingsNavPluginsD:     {"Installed plugins, skills, and connectors.", "已安装的插件、技能和连接器。"},
		SettingsNavAgentsD:      {"External coding agents Orb can delegate work to.", "Orb 可委派任务的外部编程助手。"},
		SettingsNavStatusD:      {"Health of microphone, hearing, thinking, and voice.", "麦克风、听写、思考和声音的运行状态。"},

		SettingsShortcuts:     {"Keyboard shortcuts", "快捷键"},
		ShortcutSettings:      {"Settings", "设置"},
		ShortcutSearch:        {"Search settings", "搜索设置"},
		ShortcutBack:          {"Back", "返回"},
		ShortcutSwitchSection: {"Switch page", "切换页面"},
		ShortcutNewPrompt:     {"New prompt", "新对话"},
		ShortcutVoiceHold:     {"Voice hold", "按住说话"},
		ShortcutStopClose:     {"Stop or close", "停止或关闭"},

		SettingsLinkModels:      {"Configure models", "配置模型"},
		SettingsLinkPlugins:     {"Manage plugins & connectors", "管理插件与连接器"},
		SettingsLinkVoiceGuard:  {"Manage voice protection", "管理语音抗干扰"},
		SettingsLinkComputer:    {"Open computer use", "打开电脑使用"},
		SettingsLinkPermissions: {"Manage permissions", "管理权限"},
		SettingsLinkStatus:      {"View status", "查看状态"},

		SettingsEntryVoiceprints:    {"Voiceprints", "声纹"},
		SettingsEntryModelsLLM:      {"Language model (LLM)", "大语言模型 (LLM)"},
		SettingsEntryModelsASR:      {"Speech recognition (ASR)", "语音识别 (ASR)"},
		SettingsEntryModelsTTS:      {"Speech synthesis (TTS)", "语音合成 (TTS)"},
		SettingsEntryModelsRealtime: {"Realtime voice model", "实时语音模型"},
		SettingsEntryConnectorsMCP:  {"Connectors (MCP)", "连接器 (MCP)"},
		SettingsEntryExternalHands:  {"External coding agents", "外部编程助手"},
		SettingsEntryStatusOverview: {"System status", "系统状态"},
	} {
		en[k], zh[k] = pair[0], pair[1]
	}
}
