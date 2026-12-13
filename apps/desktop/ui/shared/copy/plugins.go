package copy

import "orb.local/core/domain"

// Plugins (ADR 031): the Plugins page's tabs, a plugin's own page, the
// history of changes to Orb, plugin views in the window, and the
// Self-improvement and theme settings. A contribution's kind and a
// permission's kind are keyed by value, "plugin.adds.card",
// "plugin.can.network", so the page names whatever the contract holds;
// TestPluginCopy keeps every value named.
const (
	PluginsTabPlugins Key = "plugins.tab.plugins"
	PluginsTabHistory Key = "plugins.tab.history"

	PluginsAdded        Key = "plugins.added"
	PluginsBuiltIn      Key = "plugins.builtin"
	PluginsBuiltInD     Key = "plugins.builtin.d"
	PluginsEmpty        Key = "plugins.empty"
	PluginsEmptyDetail  Key = "plugins.empty.detail"
	PluginsInstallHint  Key = "plugins.install.hint"
	PluginsInstall      Key = "plugins.install"
	PluginsMadeByOrb    Key = "plugins.madeByOrb"
	PluginsOpen         Key = "plugins.open"
	PluginsAttention    Key = "plugins.attention"
	PluginsMake         Key = "plugins.make"
	PluginsMakeAsk      Key = "plugins.make.ask"
	PluginOn            Key = "plugin.on"
	PluginOff           Key = "plugin.off"
	PluginStatusDraft   Key = "plugin.status.draft"
	PluginStatusInvalid Key = "plugin.status.invalid"
	PluginStatusAsk     Key = "plugin.status.proposed"
	PluginStatusFailed  Key = "plugin.status.failed"
	PluginTurnOn        Key = "plugin.turnOn"
	PluginTurnOff       Key = "plugin.turnOff"

	PluginBack        Key = "plugin.back"
	PluginVersion     Key = "plugin.version"
	PluginReload      Key = "plugin.reload"
	PluginRemove      Key = "plugin.remove"
	PluginRemoveAsk   Key = "plugin.remove.ask"
	PluginCancel      Key = "plugin.cancel"
	PluginAdds        Key = "plugin.adds"
	PluginCan         Key = "plugin.can"
	PluginCanNothing  Key = "plugin.can.nothing"
	PluginAllowed     Key = "plugin.allowed"
	PluginNotAllowed  Key = "plugin.notAllowed"
	PluginSettings    Key = "plugin.settings"
	PluginPatched     Key = "plugin.patched"
	PluginPatchedBy   Key = "plugin.patchedBy"
	PluginVersions    Key = "plugin.versions"
	PluginGeneration  Key = "plugin.generation"
	PluginLive        Key = "plugin.live"
	PluginByYou       Key = "plugin.byYou"
	PluginByOrb       Key = "plugin.byOrb"
	PluginUseVersion  Key = "plugin.useVersion"
	PluginScore       Key = "plugin.score"
	PluginScoreUp     Key = "plugin.score.up"
	PluginProblems    Key = "plugin.problems"
	PluginWaitingFeed Key = "plugin.waitingFeed"
	PluginDrafting    Key = "plugin.drafting"
	PluginOpenFeed    Key = "plugin.openFeed"
	PluginNotFound    Key = "plugin.notFound"
	PluginRequired    Key = "plugin.required"
	PluginProtected   Key = "plugin.protected"
	PluginFolder      Key = "plugin.folder"

	HistoryEmpty       Key = "history.empty"
	HistoryEmptyDetail Key = "history.empty.detail"
	HistoryYou         Key = "history.you"
	HistoryOrb         Key = "history.orb"
	HistoryUndo        Key = "history.undo"
	HistoryUndone      Key = "history.undone"

	ViewAtAGlance Key = "view.atAGlance"
	ViewPageOff   Key = "view.pageOff"
	ViewPageOffD  Key = "view.pageOff.d"
	ViewLoading   Key = "view.loading"
	ViewWebOff    Key = "view.webOff"

	SelfImprove     Key = "settings.selfImprove"
	SelfImproveD    Key = "settings.selfImprove.d"
	SelfImproveOff  Key = "settings.selfImprove.off"
	SelfImproveAsk  Key = "settings.selfImprove.ask"
	SelfImproveAuto Key = "settings.selfImprove.auto"
	ThemeLabel      Key = "appearance.theme"
	ThemeOwn        Key = "appearance.theme.own"
)

// Adds is the key naming a kind of contribution in a plugin's list of
// what it adds.
func Adds(k domain.ContributionKind) Key { return Key("plugin.adds." + string(k)) }

// Can is the key of a permission in plain words; scoped kinds take the
// scope as their one verb.
func Can(k domain.PermissionKind) Key { return Key("plugin.can." + string(k)) }

func init() {
	for k, v := range map[Key]string{
		PluginsTabPlugins: "Plugins", PluginsTabHistory: "History",
		PluginsAdded: "Added by you", PluginsBuiltIn: "Built in",
		PluginsBuiltInD:    "The parts Orb is made of. Plugins can tune the ones that allow it; the protected ones decide what Orb may change and are out of every plugin's reach.",
		PluginsEmpty:       "No plugins yet",
		PluginsEmptyDetail: "Ask Orb for something it can't do yet, like a focus timer on Home, and it can build one for itself.",
		PluginsInstallHint: "A folder, a git URL, or what Orb should make for itself", PluginsInstall: "Add",
		PluginsAttention: "Needs you", PluginsMake: "Make", PluginsMakeAsk: "Make yourself a plugin: %s",
		PluginOn: "On", PluginOff: "Off",
		PluginsMadeByOrb: "Made by Orb", PluginsOpen: "Open",
		PluginStatusDraft: "Draft", PluginStatusInvalid: "Has problems", PluginStatusAsk: "Waiting for you", PluginStatusFailed: "Broke",
		PluginTurnOn: "Turn on", PluginTurnOff: "Turn off",

		PluginBack: "Plugins", PluginVersion: "Version %s", PluginReload: "Reload", PluginRemove: "Remove",
		PluginRemoveAsk: "Remove %s? Its folder goes to the Trash.", PluginCancel: "Cancel",
		PluginAdds: "Adds", PluginCan: "Can", PluginCanNothing: "Nothing beyond its own folder",
		PluginAllowed: "Allowed", PluginNotAllowed: "Not allowed yet",
		PluginSettings: "Settings", PluginPatched: "Changed by other plugins", PluginPatchedBy: "by %s",
		PluginVersions: "Versions", PluginGeneration: "Version %d", PluginLive: "Live",
		PluginByYou: "by you", PluginByOrb: "by Orb", PluginUseVersion: "Use this version",
		PluginScore: "%d of %d passed", PluginScoreUp: "%d of %d passed, %+d over the version before",
		PluginProblems: "Problems", PluginWaitingFeed: "Waiting for your answer in the Feed.", PluginOpenFeed: "Answer",
		PluginDrafting: "Orb is still writing this. It runs only after it passes its checks and you say yes in the Feed.",
		PluginNotFound: "This plugin is gone.", PluginRequired: "Orb needs this part to run.",
		PluginProtected: "Protected: no plugin can change it.", PluginFolder: "Folder",

		HistoryEmpty: "Nothing changed yet", HistoryEmptyDetail: "Every change to Orb, yours or its own, shows up here with a way back.",
		HistoryYou: "You", HistoryOrb: "Orb", HistoryUndo: "Undo", HistoryUndone: "Undone",

		ViewAtAGlance: "At a glance", ViewPageOff: "This page's plugin is off",
		ViewPageOffD: "Turn it on in Plugins to see this page again.", ViewLoading: "Loading", ViewWebOff: "This page needs Orb's window to show.",

		SelfImprove:    "Self-improvement",
		SelfImproveD:   "How freely Orb changes itself. It always asks before adding a plugin or a new permission, and every change can be undone in Plugins → History.",
		SelfImproveOff: "Only when I ask", SelfImproveAsk: "Ask me first", SelfImproveAuto: "Within limits",
		ThemeLabel: "Theme", ThemeOwn: "Orb's own",

		"plugin.adds.skill": "Skill", "plugin.adds.connector": "Tool server", "plugin.adds.prompt": "Instructions",
		"plugin.adds.patch": "Setting", "plugin.adds.hook": "Hook", "plugin.adds.trigger": "Trigger",
		"plugin.adds.agent": "Worker preset", "plugin.adds.context": "Context", "plugin.adds.intent": "Voice shortcut",
		"plugin.adds.card": "Card", "plugin.adds.page": "Page", "plugin.adds.block": "Widget",
		"plugin.adds.tool": "Page tool", "plugin.adds.theme": "Theme", "plugin.adds.eval": "Evals",

		"plugin.can.network": "Reach %s", "plugin.can.files.read": "Read %s", "plugin.can.files.write": "Change files in %s",
		"plugin.can.exec": "Run its own programs", "plugin.can.feed": "Post to your Feed", "plugin.can.speak": "Speak up on its own",
		"plugin.can.settings": "Change your settings", "plugin.can.harness": "Change how Orb thinks and talks",
		"plugin.can.window": "Add to Orb's window", "plugin.can.secrets": "Use your %s key",
	} {
		en[k] = v
	}
	for k, v := range map[Key]string{
		PluginsTabPlugins: "插件", PluginsTabHistory: "历史",
		PluginsAdded: "你添加的", PluginsBuiltIn: "内置",
		PluginsBuiltInD:    "组成 Orb 的各个部分。插件可以调整允许调整的部分；受保护的部分决定 Orb 能改什么，任何插件都碰不到。",
		PluginsEmpty:       "还没有插件",
		PluginsEmptyDetail: "让 Orb 做一件它还不会的事，比如在首页放个专注计时器，它可以自己做一个。",
		PluginsInstallHint: "文件夹、Git 地址，或想让 Orb 给自己做的东西", PluginsInstall: "添加",
		PluginsAttention: "需要你处理", PluginsMake: "制作", PluginsMakeAsk: "给你自己做一个插件：%s",
		PluginOn: "开", PluginOff: "关",
		PluginsMadeByOrb: "Orb 自己做的", PluginsOpen: "打开",
		PluginStatusDraft: "草稿", PluginStatusInvalid: "有问题", PluginStatusAsk: "等你确认", PluginStatusFailed: "出错了",
		PluginTurnOn: "开启", PluginTurnOff: "关闭",

		PluginBack: "插件", PluginVersion: "版本 %s", PluginReload: "重新载入", PluginRemove: "移除",
		PluginRemoveAsk: "移除 %s？它的文件夹会移到废纸篓。", PluginCancel: "取消",
		PluginAdds: "添加了", PluginCan: "可以", PluginCanNothing: "只能动自己的文件夹",
		PluginAllowed: "已允许", PluginNotAllowed: "尚未允许",
		PluginSettings: "设置", PluginPatched: "被其他插件调整", PluginPatchedBy: "来自 %s",
		PluginVersions: "版本", PluginGeneration: "第 %d 版", PluginLive: "当前",
		PluginByYou: "你", PluginByOrb: "Orb", PluginUseVersion: "用这个版本",
		PluginScore: "通过 %d/%d", PluginScoreUp: "通过 %d/%d，比上一版 %+d",
		PluginProblems: "问题", PluginWaitingFeed: "等你在动态里回答。", PluginOpenFeed: "去回答",
		PluginDrafting: "Orb 还在写它。通过检查、你在动态里同意之后才会运行。",
		PluginNotFound: "这个插件已经不在了。", PluginRequired: "Orb 运行离不开这个部分。",
		PluginProtected: "受保护：任何插件都改不了它。", PluginFolder: "文件夹",

		HistoryEmpty: "还没有变更", HistoryEmptyDetail: "你或 Orb 对 Orb 的每次改动都会记在这里，随时可以撤销。",
		HistoryYou: "你", HistoryOrb: "Orb", HistoryUndo: "撤销", HistoryUndone: "已撤销",

		ViewAtAGlance: "一览", ViewPageOff: "这个页面的插件已关闭",
		ViewPageOffD: "在插件里重新开启，就能再看到这个页面。", ViewLoading: "载入中", ViewWebOff: "这个页面需要在 Orb 的窗口里显示。",

		SelfImprove:    "自我改进",
		SelfImproveD:   "Orb 改变自己的自由度。添加插件或新权限前它总会先问你，每次改动都能在 插件 → 历史 里撤销。",
		SelfImproveOff: "只在我要求时", SelfImproveAsk: "先问我", SelfImproveAuto: "在限度内自动",
		ThemeLabel: "主题", ThemeOwn: "Orb 默认",

		"plugin.adds.skill": "技能", "plugin.adds.connector": "工具服务", "plugin.adds.prompt": "指令",
		"plugin.adds.patch": "设置", "plugin.adds.hook": "钩子", "plugin.adds.trigger": "触发器",
		"plugin.adds.agent": "执行者预设", "plugin.adds.context": "上下文", "plugin.adds.intent": "语音快捷",
		"plugin.adds.card": "卡片", "plugin.adds.page": "页面", "plugin.adds.block": "组件",
		"plugin.adds.tool": "页面工具", "plugin.adds.theme": "主题", "plugin.adds.eval": "评测",

		"plugin.can.network": "访问 %s", "plugin.can.files.read": "读取 %s", "plugin.can.files.write": "修改 %s 里的文件",
		"plugin.can.exec": "运行自带的程序", "plugin.can.feed": "向动态发帖", "plugin.can.speak": "主动开口说话",
		"plugin.can.settings": "修改你的设置", "plugin.can.harness": "调整 Orb 的思考和说话方式",
		"plugin.can.window": "在 Orb 的窗口里添加内容", "plugin.can.secrets": "使用你的 %s 密钥",
	} {
		zh[k] = v
	}
}
