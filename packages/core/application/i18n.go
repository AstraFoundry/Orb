package application

// Phrase returns the sentence for the user's language. Unknown languages use English.
func Phrase(lang Language, en, zh string) string {
	if lang == SimplifiedChinese && zh != "" {
		return zh
	}
	return en
}

// UserText translates a sentence this process wrote, when the desktop shows
// it as-is. Text that is already in the user's language, or that we did not
// write, is returned unchanged.
func UserText(lang Language, sentence string) string {
	if lang != SimplifiedChinese {
		return sentence
	}
	if zh, ok := zhSentences[sentence]; ok {
		return zh
	}
	return sentence
}

// zhSentences are the English sentences the daemon and adapters store before
// the snapshot is shown. Health details are names, not entries here.
var zhSentences = map[string]string{
	"Language models cannot be set up here.":    "这里还不能设置语言模型。",
	"No language model is connected.":           "还没有连接语言模型。",
	"The agent refused.":                        "助手拒绝了。",
	"The session failed.":                       "这次会话失败了。",
	"Microphone is not available.":              "麦克风不可用。",
	"Microphone is unavailable.":                "麦克风不可用。",
	"there is no microphone":                    "没有麦克风。",
	"this device cannot ask for the microphone": "这台设备不能请求麦克风权限。",
	"Hearing stopped.":                          "听写停了。",
	"Needs you":                                 "等你处理",
	"Something failed":                          "出了点问题",
	"Session finished":                          "会话结束了",
	"Done.":                                     "好了。",
	"Open":                                      "打开",
	"Sign in to this agent before using it.":    "使用前先登录这个助手。",
	"The ACP agent could not start a session.":  "这个助手没能开始会话。",
	"Orb is offline, so the speech model could not be downloaded.": "当前离线，语音模型没能下载。",
	"There is not enough disk space for the speech model.":         "磁盘空间不够，装不下语音模型。",
	"The downloaded speech model did not match its checksum.":      "下载的语音模型和校验不一致。",
	"The speech model could not be saved.":                         "语音模型没能保存。",
	"The speech model could not be installed.":                     "语音模型没能安装。",
	"Download the speech model in Settings":                        "在设置里下载语音模型。",
	"The speech recognition worker is not installed.":              "语音识别组件还没装好。",
	"Downloading the speech model":                                 "正在下载语音模型",
	"Checking the speech model":                                    "正在检查语音模型",
}
