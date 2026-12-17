package realtime

import (
	"regexp"
	"strings"
)

// Recognize explicit limits on interaction in the user's current words.
// This can only remove capabilities. It never grants input, chooses a target,
// or draws a mark. The local approval checks apply even on a missed phrase.
var onlyGuidance = regexp.MustCompile(`(?i)\b(?:(?:only|just)\s+(?:show(?:\s+me)?|point|mark|highlight|circle|indicate|draw|annotate)\b|(?:no\s+clicks?|do\s+not\s+click|don['’]?t\s+click)(?:\s+anything)?(?:\s*[,;.!?]|\s*$))|(?:只(?:要|需要|用|需)?|仅(?:需|仅)?)(?:给我|帮我)?(?:标出|标一下|标注|高亮|圈出|圈一下|指一下|指出|画|告诉我在哪)|(?:别|不要|不用)(?:点击|操作|动鼠标)`)

// A direct, single-clause request to show a location needs no mouse or
// keyboard input. Keep multi-step tasks and how-to questions available for
// reviewed navigation. No window titles, control names or tasks are matched.
var locate = regexp.MustCompile(`(?i)^(?:please\s+)?(?:show me|point (?:to|at)|where (?:is|are))\s+|(?:在哪儿|在哪里|在哪)[呢啊吗？?。]*$`)
var compound = regexp.MustCompile(`(?i)\b(?:and|then|before|after|how|using|by)\b|[,;.!?]\s*\S|[，；。？！].|然后|先|接着`)

// A discourse marker before a correction adds no desktop step. Strip
// only a leading, punctuated marker. Preserve every following clause.
var correctionPrefix = regexp.MustCompile(`(?i)^(?:no|actually|sorry|不对|不是|不|等等)\s*[,，.。!]\s*`)

func desktopRequest(text string) string {
	return correctionPrefix.ReplaceAllString(strings.TrimSpace(text), "")
}

// A standalone drawing request has no physical step. This also protects
// a spoken mark when a modifier is misheard but the verb survives.
var markRequest = regexp.MustCompile(`(?i)\b(?:highlight|circle|annotate|freehand|draw (?:an? )?(?:arrow|ring)|draw .{0,64}on (?:the )?overlay)\b|高亮|圈出|标注|手绘|画(?:一?个)?箭头`)

// RequestedSwitch matches only a single explicit setting request. This can end a turn or
// avoid an unnecessary input. It never selects, creates or grants a click.
func RequestedSwitch(request, label string) string {
	normalize := func(text string) string { return strings.ToLower(strings.Join(strings.Fields(text), " ")) }
	name := normalize(label)
	if name == "" || len(name) > 160 || MultipleDesktopSteps(request) {
		return ""
	}
	text := strings.TrimRight(normalize(desktopRequest(request)), ".!。！")
	text = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(text, "please "), "请"))
	switch text {
	case "turn on " + name, "turn " + name + " on", "enable " + name, "打开" + name, "开启" + name, "启用" + name:
		return "on"
	case "turn off " + name, "turn " + name + " off", "disable " + name, "关闭" + name, "禁用" + name:
		return "off"
	}
	return ""
}

// A direct on/off instruction can name a setting that contains a
// drawing verb. Explicit limits on guidance still take precedence.
var switchCommand = regexp.MustCompile(`(?i)^(?:(?:please\s+)?(?:turn\s+(?:on|off)\s+|turn\s+.+\s+(?:on|off)[.!]*$|(?:enable|disable)\s+)|(?:请)?(?:打开|开启|启用|关闭|禁用))`)
var physicalRequest = regexp.MustCompile(`(?i)\b(?:click|press|open|show me how|scroll|change|move|drag|type|save|select|switch|toggle|insert|then|edit|replace|apply|rename|create|record|capture|send)\b|点击|打开|切换|按下|然后|再把|滚动|拖动|移动|输入|修改|改变|改成|选择|保存|删除|截屏|录屏|发送`)

// Explicit references to overlay ink remove input tools. This classifier
// never creates an action, grants input or supplies coordinates. Preserve
// separate steps when the speaker also asks to operate the application.
var overlayTerm = regexp.MustCompile(`(?i)\b(?:overlay|freehand|drawing|sketch|doodle)\b|透明(?:图层|层)|手绘|笔迹|涂鸦`)
var overlayVerb = regexp.MustCompile(`(?i)\b(?:draw|redraw|write|sketch|doodle|mark|replace|erase|clear|remove|add|put)\b|画|绘|写|擦|清除|换|加`)
var reviseOverlay = regexp.MustCompile(`(?i)\b(?:replace|change|edit|move)\s+(?:(?:that|the|this|your|my|last|previous)\s+)*(?:drawing|sketch|doodle|overlay|freehand mark)\b|(?:修改|移动|替换)(?:之前的|刚才的|这个)?(?:笔迹|涂鸦)`)

var noOverlayInput = regexp.MustCompile(`(?i)\b(?:don't|don’t|do not|never)\s+(?:click|type|edit|open|move|change|press|save|touch)\b|(?:别|不要|不用)(?:点击|输入|编辑|打开|移动|修改|保存)`)

func OverlayOnly(text string) bool {
	text = desktopRequest(text)
	if !overlayTerm.MatchString(text) || !overlayVerb.MatchString(text) {
		return false
	}
	remaining := noOverlayInput.ReplaceAllString(reviseOverlay.ReplaceAllString(text, ""), "")
	return !physicalRequest.MatchString(remaining)
}

// A singular demonstrative can refer to the most recent drawing. Never
// use an application edit, a negative clause or a question to erase ink.
var replacePriorInk = regexp.MustCompile(`(?i)^(?:(?:please )?(?:replace|redraw) (?:that |this |the |your |my )?(?:last |previous )?(?:drawing|sketch|doodle|freehand mark|overlay)\b|(?:请)?(?:替换|重画)(?:刚才的|之前的|这个|上一笔)?(?:笔迹|涂鸦))`)

func ReplacePriorInk(text string) bool {
	return OverlayOnly(text) && replacePriorInk.MatchString(desktopRequest(text))
}

func GuidanceOnly(text string) bool {
	text = desktopRequest(text)
	return OverlayOnly(text) || onlyGuidance.MatchString(text) || (strings.Contains(strings.ToLower(text), "no clicking") && !KeyboardOnly(text)) || locate.MatchString(text) && !compound.MatchString(text) || markRequest.MatchString(text) && !physicalRequest.MatchString(text) && !switchCommand.MatchString(text)
}

// A leading prohibition is a constraint, not another operation. Only
// simplify a single negative clause followed by explicit guidance. Keep
// the full request for every permission check and for model context.
var prohibition = regexp.MustCompile(`(?i)^(?:(?:do not|don['’]?t|never)\s+|不要|不用|别)`)

// MultipleDesktopSteps identifies compound requests for readback and
// cue timing. It never authorizes an action or a new sharing session.
func MultipleDesktopSteps(text string) bool {
	text = desktopRequest(text)
	if prohibition.MatchString(text) {
		if i := strings.IndexAny(text, ",.;!?，。；！？"); i >= 0 && !compound.MatchString(text[:i]) {
			rest := strings.TrimLeft(text[i:], ",.;!?，。；！？ \t\n")
			if onlyGuidance.MatchString(rest) {
				text = rest
			}
		}
	}
	return compound.MatchString(text)
}

// GuidanceOperation is shared by the cascade schema and the tool handler.
// The handler enforces it even when the provider ignores the schema.
func GuidanceOperation(op string) bool {
	switch op {
	case "observe", "prime", "ink", "highlight", "circle", "arrow", "note", "clear", "stop":
		return true
	}
	return false
}

// CaptureRequest filters file-creating operations before local review.
// Only current user words may set it. A matching phrase never approves a
// capture, and an ordinary observation never requires a file.
type CaptureRequest struct {
	snapshot, recording bool
}

func (c CaptureRequest) Matches(op string) bool {
	switch op {
	case "snapshot":
		return c.snapshot
	case "record":
		return c.recording
	}
	return true
}

var noCapture = regexp.MustCompile(`(?i)\b(?:don['’]?t|do not|never|avoid|without|stop|cancel|no|how (?:do|can|to))\b|不要|不用|别|禁止|取消|停止|如何|怎么`)
var snapshotRequest = regexp.MustCompile(`(?i)\b(?:(?:take|save|grab|capture|make) (?:me )?(?:(?:an?|the|this) )?(?:window |screen )?(?:snapshot|screen ?shot)|(?:capture|screenshot) (?:my|the|this|that|current) (?:active |current |front )?(?:screen|window))\b|(?:^|请|帮我|给我|保存|来)(?:截(?:个|一张|一下)?图|截屏)|截(?:取|一下)(?:当前|这个)?(?:窗口|屏幕)`)
var recordingRequest = regexp.MustCompile(`(?i)\b(?:(?:record|film) (?:my|the|this|that|current) (?:active |current |front )?(?:screen|window)|(?:record|save|take|make|start) (?:an? |the )?(?:short |three.second |3.second |screen )?(?:clip|recording|screen recording))\b|录屏|录(?:制|一下)?(?:当前|这个)?(?:窗口|屏幕)`)

func RequestedCapture(text string) CaptureRequest {
	text = desktopRequest(text)
	if noCapture.MatchString(text) {
		return CaptureRequest{}
	}
	return CaptureRequest{snapshot: snapshotRequest.MatchString(text), recording: recordingRequest.MatchString(text)}
}

// A question asking for identification or explanation does not authorize
// manipulating the window. Keep location, how-to and compound requests on
// their existing paths. This classification can only remove capabilities.
var identification = regexp.MustCompile(`(?i)^(?:what(?:'s|’s|\b)|which\b|why\b|哪[一几]?[^里儿]|为什么|这(?:个|里|些)?是)`)
var alsoAct = regexp.MustCompile(`(?i)\b(?:please|then|show|point|circle|mark|highlight|draw|click|press|scroll|open|close|select|edit|change|save|send|move|replace|create|add|remove|delete|record|capture|take|do it)\b|(?:and|[?.,!])\s*(?:can|could|would|will) you\b|请|帮我|然后|顺便|指出|标出|高亮|圈|画个|点击|打开|关掉|选择|选中|修改|改成|保存|发送|删除|移到|截屏|截图|录屏`)

func InspectionOnly(text string) bool {
	text = desktopRequest(text)
	return windowRead(text) || identification.MatchString(text) && !alsoAct.MatchString(text)
}

// Keyboard-only instructions can narrow a desktop turn. They never select a
// shortcut or relax an independent read-only or guidance-only constraint.
var onlyKeys = regexp.MustCompile(`(?i)\b(?:(?:only|just) (?:press|use (?:the )?keyboard)|(?:use )?(?:the )?keyboard only)\b|(?:只|仅)(?:用键盘|按下)|仅限键盘`)

func KeyboardOnly(text string) bool { return onlyKeys.MatchString(desktopRequest(text)) }

func KeyboardOperation(op string) bool {
	switch op {
	case "observe", "prime", "key", "stop":
		return true
	}
	return false
}

var saveMention = regexp.MustCompile(`(?i)\b(?:save|persist|(?:control|command|ctrl|cmd)[ +\-]+s)\b|保存|存盘|存一下`)
var noSave = regexp.MustCompile(`(?i)\b(?:(?:do not|don['’]?t|never|avoid|without|stop|cancel|no)\s+(?:\w+\s+){0,2}(?:save|saving|persist|(?:control|command|ctrl|cmd)[ +\-]+s)|unsaved)\b|(?:不要|不用|别|不必|禁止|取消|停止|不)(?:再|去|点|先)?(?:保存|存盘|存一下)`)

// MentionsSave is a language hint only. It cannot approve an action.
func MentionsSave(text string) bool { return saveMention.MatchString(text) }

// Filter unsolicited Save proposals after text entry. A mention in a
// tool result or an earlier request cannot satisfy this constraint.
func requestedSave(text string) bool {
	return MentionsSave(text) && !noSave.MatchString(text)
}
