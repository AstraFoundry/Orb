package copy

const (
	ControlSaved       Key = "control.saved"
	ControlStream      Key = "control.stream"
	ControlPace        Key = "control.pace"
	ControlSlow        Key = "control.slow"
	ControlBalanced    Key = "control.balanced"
	ControlFast        Key = "control.fast"
	ControlCollapse    Key = "control.collapse"
	ControlExpand      Key = "control.expand"
	ControlInterrupt   Key = "control.interrupt"
	ControlScroll      Key = "control.scroll"
	ControlEdited      Key = "control.edited"
	ControlStart       Key = "control.start"
	ControlStop        Key = "control.stop"
	ControlHint        Key = "control.hint"
	ControlOff         Key = "control.off"
	ControlInstall     Key = "control.install"
	ControlPrompt      Key = "control.prompt"
	ControlAllow       Key = "control.allow"
	ControlDecline     Key = "control.decline"
	ControlWorking     Key = "control.working"
	ControlCheck       Key = "control.check"
	ControlFailed      Key = "control.failed"
	ControlDenied      Key = "control.denied"
	ControlPoint       Key = "control.point"
	ControlVoice       Key = "control.voice"
	ControlMute        Key = "control.mute"
	ControlUnavailable Key = "control.unavailable"
)

func init() {
	for k, pair := range map[Key][2]string{
		ControlSaved:           {"Saved to Downloads", "已保存至下载"},
		"control.snapshot":     {"Save window screenshot", "保存窗口截图"},
		"control.record":       {"Record window · 3s", "录制窗口 3 秒"},
		ControlStream:          {"Share active window with voice", "与语音助手共享前台窗口"},
		ControlPace:            {"Action speed", "操作速度"},
		ControlSlow:            {"Slow", "慢"},
		ControlBalanced:        {"Balanced", "适中"},
		ControlFast:            {"Fast", "快"},
		ControlCollapse:        {"Collapse", "收起"},
		ControlExpand:          {"Expand", "展开"},
		ControlInterrupt:       {"Stop task", "停止任务"},
		ControlScroll:          {"Allow scrolling without asking", "允许直接滚动"},
		ControlEdited:          {"Edit verified", "已核对"},
		"control.select_text":  {"Select text", "选中文字"},
		"control.replace":      {"Replace with", "替换为"},
		ControlStart:           {"Start", "开始"},
		ControlStop:            {"Stop control", "停止控制"},
		ControlHint:            {"Share front window text with your model", "与模型共享前台窗口文字"},
		ControlOff:             {"Enable screen viewing first.", "请先开启屏幕查看。"},
		ControlInstall:         {"The computer control helper is missing. Reinstall Orb.", "缺少电脑控制组件，请重新安装 Orb。"},
		ControlPrompt:          {"Ask Orb…", "输入指令…"},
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
