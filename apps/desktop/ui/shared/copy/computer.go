package copy

const (
	ComputerTitle       Key = "computer.title"
	ComputerScreen      Key = "computer.screen"
	ComputerControl     Key = "computer.control"
	ComputerScreenHint  Key = "computer.screen.hint"
	ComputerControlHint Key = "computer.control.hint"
	ComputerGranted     Key = "computer.granted"
	ComputerMissing     Key = "computer.missing"
	ComputerBoth        Key = "computer.both"
	ComputerOne         Key = "computer.one"
	ComputerOnly        Key = "computer.only"
	ComputerOpen        Key = "computer.open"
	ComputerOpening     Key = "computer.opening"
	ComputerFailed      Key = "computer.failed"
	ComputerBundle      Key = "computer.bundle"
	GuideDrag           Key = "guide.drag"
	GuideDrop           Key = "guide.drop"
	GuideSwitch         Key = "guide.switch"
	GuideFind           Key = "guide.find"
	GuideRestart        Key = "guide.restart"
	GuideStep           Key = "guide.step"
)

func init() {
	for k, pair := range map[Key][2]string{
		ComputerTitle:       {"Computer use", "电脑使用权限"},
		ComputerScreen:      {"Screen Recording", "屏幕录制"},
		ComputerControl:     {"Accessibility", "辅助功能"},
		ComputerScreenHint:  {"Allows Orb to see what’s on your screen.", "允许 Orb 查看屏幕内容。"},
		ComputerControlHint: {"Allows control of other apps. Optional for screen viewing.", "允许控制其他应用。只看屏幕无需开启。"},
		ComputerGranted:     {"Granted", "已授权"},
		ComputerMissing:     {"Not granted", "未授权"},
		ComputerBoth:        {"Drag Orb into each list in System Settings.", "在系统设置中，依次将 Orb 拖入两个列表。"},
		ComputerOne:         {"Drag Orb into the list or turn on its switch.", "将 Orb 拖入列表，或打开已有的开关。"},
		ComputerOnly:        {"Open %s only", "仅打开「%s」"},
		ComputerOpen:        {"Open System Settings", "打开系统设置"},
		ComputerOpening:     {"Opening…", "正在打开…"},
		ComputerFailed:      {"Couldn’t open the guide. Try again.", "无法打开授权引导，请重试。"},
		ComputerBundle:      {"Open Orb.app to set up permissions for Orb.", "请从 Orb.app 启动，再为 Orb 授权。"},
		GuideDrag:           {"Drag this into the list above", "拖到上方列表中"},
		GuideDrop:           {"Drop it anywhere in the list", "在列表任意位置松开"},
		GuideSwitch:         {"Still off? Turn on its switch", "还没开启？请打开开关"},
		GuideFind:           {"Find %s in the list above.", "在上方列表中找到 %s。"},
		GuideRestart:        {"Turn on %s and reopen Orb if prompted.", "打开 %s 的开关，按系统提示重新打开 Orb。"},
		GuideStep:           {"Step %d of %d", "第 %d 步，共 %d 步"},
	} {
		en[k], zh[k] = pair[0], pair[1]
	}
}
