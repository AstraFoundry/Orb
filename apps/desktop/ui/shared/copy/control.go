package copy

const (
	ControlSaved           Key = "control.saved"
	ControlStream          Key = "control.stream"
	ControlPace            Key = "control.pace"
	ControlSlow            Key = "control.slow"
	ControlBalanced        Key = "control.balanced"
	ControlFast            Key = "control.fast"
	ControlCollapse        Key = "control.collapse"
	ControlExpand          Key = "control.expand"
	ControlInterrupt       Key = "control.interrupt"
	ControlScroll          Key = "control.scroll"
	ControlEdited          Key = "control.edited"
	ControlMode            Key = "control.mode"
	ControlAutomatic       Key = "control.automatic"
	ControlAutomaticHint   Key = "control.automaticHint"
	ControlPreferenceError Key = "control.preferenceError"
	ControlMore            Key = "control.more"
	ControlLess            Key = "control.less"
	ControlStop            Key = "control.stop"
	ControlHint            Key = "control.hint"
	ControlOff             Key = "control.off"
	ControlInstall         Key = "control.install"
	ControlPrompt          Key = "control.prompt"
	ControlBrowse          Key = "control.browse"
	ControlAllow           Key = "control.allow"
	ControlDecline         Key = "control.decline"
	ControlWorking         Key = "control.working"
	ControlCheck           Key = "control.check"
	ControlFailed          Key = "control.failed"
	ControlDenied          Key = "control.denied"
	ControlPoint           Key = "control.point"
	ControlVoice           Key = "control.voice"
	ControlMute            Key = "control.mute"
	ControlUnavailable     Key = "control.unavailable"
)

func init() {
	for k, pair := range map[Key][2]string{
		ControlSaved:           {"Saved to Downloads", "已保存至下载"},
		"control.snapshot":     {"Save window screenshot", "保存窗口截图"},
		"control.record":       {"Record window · 3s", "录制窗口 3 秒"},
		ControlStream:          {"Share active window images with the voice model", "向语音模型共享前台窗口画面"},
		ControlPace:            {"Action speed", "操作速度"},
		ControlSlow:            {"Slow", "慢"},
		ControlBalanced:        {"Balanced", "适中"},
		ControlFast:            {"Fast", "快"},
		ControlCollapse:        {"Collapse", "收起"},
		ControlExpand:          {"Expand", "展开"},
		ControlInterrupt:       {"Stop task", "停止任务"},
		ControlScroll:          {"Allow scrolling without asking", "滚动时无需确认"},
		ControlEdited:          {"Edit verified", "已核对"},
		"control.select_text":  {"Select text", "选中文字"},
		"control.replace":      {"Replace with", "替换为"},
		ControlMode:            {"Computer control", "电脑控制"},
		ControlAutomatic:       {"Automatically approve navigation", "自动授权常用导航操作"},
		ControlAutomaticHint:   {"Open apps, scroll, switch settings panes and visit Safari homepages. Other inputs still ask.", "允许打开应用、滚动、切换设置页面和在 Safari 访问网站首页。其他操作仍需确认。"},
		ControlPreferenceError: {"Check the computer control preference. Changes may not persist.", "电脑控制偏好读写失败，重启后请检查设置。"},
		ControlMore:            {"More settings", "更多设置"},
		ControlLess:            {"Show less", "收起设置"},
		ControlStop:            {"Stop control", "停止控制"},
		ControlHint:            {"Control starts on request. Press ⌥⇧Space to start or stop a session.", "收到操作指令后开始控制。按 ⌥⇧空格可开始或停止本次控制。"},
		ControlOff:             {"Enable screen viewing first.", "请先在电脑使用设置中开启「查看屏幕」。"},
		ControlInstall:         {"The computer control helper is missing. Reinstall Orb.", "缺少电脑控制组件，请重新安装 Orb。"},
		ControlPrompt:          {"Ask Orb…", "输入指令…"},
		ControlBrowse:          {"Browse for this task", "本次允许浏览"},
		ControlAllow:           {"Allow once", "允许一次"},
		ControlDecline:         {"Decline", "拒绝"},
		ControlWorking:         {"Working…", "正在操作…"},
		ControlCheck:           {"Check the result", "请核对结果"},
		ControlFailed:          {"Check the front window", "请检查前台窗口"},
		ControlDenied:          {"Declined", "已拒绝"},
		ControlPoint:           {"Highlighted", "已标记"},
		ControlVoice:           {"Unmute", "打开麦克风"},
		ControlMute:            {"Mute", "关闭麦克风"},
		ControlUnavailable:     {"Shortcut unavailable. Use Settings.", "快捷键不可用，请从设置启动。"},
		"control.double_click": {"Double-click", "双击"},
		"control.right_click":  {"Right-click", "右键点按"},
		"control.open_app":     {"Open app", "打开应用"},
		"control.focus":        {"Bring window forward", "切到此窗口"},
		"control.click":        {"Click", "点击"},
		"control.drag":         {"Drag", "拖动"},
		"control.type":         {"Type", "键入"},
		"control.key":          {"Press", "按键"},
		"control.scroll_up":    {"Scroll up", "向上滚动"},
		"control.scroll_down":  {"Scroll down", "向下滚动"},
	} {
		en[k], zh[k] = pair[0], pair[1]
	}
}
