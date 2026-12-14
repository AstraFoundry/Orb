package copy

const (
	GuardTitle          Key = "guard.title"
	GuardWake           Key = "guard.wake"
	GuardWakeHint       Key = "guard.wakeHint"
	GuardPrompt         Key = "guard.prompt"
	GuardReady          Key = "guard.ready"
	GuardRestricted     Key = "guard.restricted"
	GuardRestrictedHint Key = "guard.restrictedHint"
	GuardNone           Key = "guard.none"
	GuardProfile        Key = "guard.profile"
	GuardTrust          Key = "guard.trust"
	GuardRemove         Key = "guard.remove"
	GuardRecord         Key = "guard.record"
	GuardClose          Key = "guard.close"
	GuardInstructions   Key = "guard.instructions"
	GuardRecording      Key = "guard.recording"
	GuardPreparing      Key = "guard.preparing"
	GuardCheck          Key = "guard.check"
	GuardModel          Key = "guard.model"
	GuardMic            Key = "guard.mic"
	GuardSample         Key = "guard.sample"
	GuardSave           Key = "guard.save"
	GuardLoad           Key = "guard.load"
)

func init() {
	for k, pair := range map[Key][2]string{
		GuardTitle:          {"Voice protection", "语音抗干扰"},
		GuardWake:           {"Require a wake phrase", "使用唤醒词"},
		GuardWakeHint:       {"With the mic on, say “Hey Orbit” or “你好小欧” before each request. After a pause, speak within six seconds.", "打开麦克风后，每次提问前说“你好小欧”或“Hey Orbit”。单独唤醒后，请在 6 秒内说出指令。"},
		GuardPrompt:         {"Say “Hey Orbit”", "请说“你好小欧”"},
		GuardReady:          {"Go ahead, I’m listening", "我在听，请说"},
		GuardRestricted:     {"Only trusted voices", "仅响应受信任的声纹"},
		GuardRestrictedHint: {"Only matching voices can speak to Orb or interrupt a reply. Matching takes a moment.", "只有匹配的声音才能对话或打断播报。验证声纹需要一点时间。"},
		GuardNone:           {"No trusted voices. Voice input is blocked.", "暂无受信任的声纹，已拦截所有语音输入。"},
		GuardProfile:        {"Voiceprint %d", "声纹 %d"},
		GuardTrust:          {"Trust %s", "信任%s"},
		GuardRemove:         {"Delete %s", "删除%s"},
		GuardRecord:         {"Record voiceprint", "录制声纹"},
		GuardClose:          {"Turn off mic to record", "关闭麦克风以录制"},
		GuardInstructions:   {"Speak alone for five seconds. Orb trusts new voices and keeps only a voiceprint on this Mac.", "请独自说话 5 秒。新声纹会自动受信任，仅在这台 Mac 上保存声纹特征。"},
		GuardRecording:      {"Recording · %d of 5 seconds. Describe your plans for today.", "正在录制 · %d / 5 秒。请说说你今天的计划。"},
		GuardPreparing:      {"Preparing on-device voice models…", "正在准备本地语音模型…"},
		GuardCheck:          {"Check voice protection in Settings", "请在设置中检查语音抗干扰功能"},
		GuardModel:          {"Couldn’t prepare the voice model. Check your connection and try again.", "无法加载语音模型，请检查网络后重试。"},
		GuardMic:            {"Couldn’t open the microphone. Check microphone access.", "无法打开麦克风，请检查麦克风权限。"},
		GuardSample:         {"Try again in a quiet place with one person speaking clearly.", "请在安静处重试，由一人清晰地连续说话。"},
		GuardSave:           {"Couldn’t save changes. Your previous settings still apply.", "无法保存更改，仍使用原有设置。"},
		GuardLoad:           {"Couldn’t read voiceprints. Voice input is blocked.", "无法读取声纹，已拦截所有语音输入。"},
	} {
		en[k] = pair[0]
		zh[k] = pair[1]
	}
}
