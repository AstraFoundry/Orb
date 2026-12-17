package realtime

import "regexp"

// Qwen Live Harness routes work to agents. Orb also has a locally reviewed
// desktop path. These limits can only remove tools, never authorize a step,
// cancel an existing job, or infer consent from a complaint.
type TurnLimits struct{ scope toolScope }

type toolScope uint8

const (
	_ toolScope = iota
	localTools
	taskStatusOnly
	computerOnly
	noTools
)

var (
	rejectHandoff = regexp.MustCompile(`(?i)(?:不是(?:要)?让你|别|不要|不用|不许|停止)(?:再|继续)?(?:派活|派单|分派|转交|委派|委托|转派|交给|找人)|\b(?:do not|don['’]t|stop|never|no more) (?:delegate|delegating|hand(?:ing)? (?:it |this |that )?off|assign(?:ing)? (?:it|this|that))\b`)
	directControl = regexp.MustCompile(`(?i)(?:^|[,，.?!。！？]\s*|\byou |\bplease |\bthen )(?:click|double-click|right-click|use the mouse|scroll (?:up|down)|move the (?:mouse|pointer))\b|(?:^|请|帮我|你|去|直接|[,，.?!。！？])(?:点击|点进去|点一下|点开|双击|右键|操作鼠标|用鼠标|滚动|往[上下]滑)`)
	visibleObject = regexp.MustCompile(`(?i)\b(?:on (?:my |the |this )?(?:screen|desktop)|this (?:screen|window|panel|interface)|active window)\b|(?:电脑)?桌面上|屏幕上|(?:这个|当前|刚才的|眼前的)的?(?:界面|窗口|面板|屏幕|页面)|当前桌面`)
	referent      = regexp.MustCompile(`(?i)(?:看|读|展开|打开|显示).{0,12}(?:这个|那个|[他它]的|面板|diff)|\b(?:look at|show|read|expand|open) (?:it|this|that|its|the panel|the diff)\b`)
	assignment    = regexp.MustCompile(`(?i)\b(?:ask|delegate|assign|review|second opinion|audit)\b|(?:让|叫|请|找|派给|交给|委托|安排)\s*(?:[a-z]|助手|搭档|别人|其他|代理)|派活|派单|审查|审阅|评审|独立检查`)
	furtherAction = regexp.MustCompile(`(?i)\b(?:cancel|stop the|do it yourself|type|press|highlight|open|show|look at)\b|取消|停掉|终止|你自己|输入|按下|高亮|打开|看一下|看看|标出`)
)

// Bound single-window observations and explicit revocations at dispatch.
var (
	windowSubject   = regexp.MustCompile(`(?i)\b(?:this|the|current|active|front|foreground) window\b|(?:这个|当前|前台|最前面|该|那个)的?窗口`)
	displaySubject  = regexp.MustCompile(`(?i)\b(?:screen|desktop|(?:whole|entire|main) display)\b|桌面|屏幕|全屏|主显示器`)
	displayQuestion = regexp.MustCompile(`(?i)\b(?:what|which|how many|describe|see|visible|look at|read|identify|list)\b|看(?:到|不|得|一下|看|下|一眼)|能看|描述|显示|有什么|什么|啥|哪些|几个|读(?:取|一下|到|得|下)`)
	displayFollowUp = regexp.MustCompile(`(?i)^(?:(?:and |then |now )?(?:describe (?:it|what you see)|what (?:else|do you see))|(?:那|那么)?(?:你)?(?:再)?描述一下(?:[，, ]*现在有(?:什么|哪些|啥)(?:东西)?)?|(?:那)?现在有(?:什么|哪些|啥)(?:东西)?)[呢呀吧?.？。]*$`)
	otherRequest    = regexp.MustCompile(`(?i)\b(?:draw|sketch|annotate|highlight|circle|point|mark|compare|save|fix|implement|build|stop|don['’]?t|do not)\b|画(?:[^面]|$)|绘|标出|标注|高亮|圈出|指出|开发|修复|停止|别看|不要看|不用看`)
	circleRefusal   = regexp.MustCompile(`(?i)(?:不要|不用|别|停止|不许).{0,22}圈|\b(?:don't|don’t|do not|stop|never) (?:find|circle|circling)\b`)
	noDrawing       = regexp.MustCompile(`(?i)^(?:(?:please )?(?:don['’]?t|do not|stop|never) (?:draw|sketch|doodle|redraw|eras(?:e|ing)|clear)\b|(?:请|你|帮我|给我|现在|就|在.{0,6}(?:屏幕|桌面|画布)上?面?)*(?:别|不用|不要|停止)(?:再|继续)?(?:在.{0,6}(?:屏幕|桌面|画布)上?面?)?(?:画|手绘|绘制|涂鸦|擦|清空))`)
	stopSearch      = regexp.MustCompile(`(?i)^(?:(?:别查了?|不要查了?|不用查了?|别找了?|不用找了?|不要找了?|别再查了?|stop searching|do not search|don['’]t search)[！!。,.，?？ ]*)+$`)
)

// ContextLimits applies after semantic selection and again at dispatch.
// A refusal or a narrower source is binding. A complaint, pronoun, product
// name or reference to the desktop never chooses the tool or the worker.
func ContextLimits(text string) TurnLimits {
	text = desktopRequest(text)
	if stopSearch.MatchString(text) || circleRefusal.MatchString(text) || noDrawing.MatchString(text) {
		return TurnLimits{noTools}
	}
	if windowRead(text) {
		return TurnLimits{computerOnly}
	}
	if rejectHandoff.MatchString(text) {
		return TurnLimits{localTools}
	}
	return TurnLimits{}
}

// Providers without a separate context selector still need the independent
// handoff restriction after a display read. Never initiate a task here.
func LimitTurn(text string, screen, previousView bool) TurnLimits {
	text = desktopRequest(text)
	if l := ContextLimits(text); l.scope != 0 && l.scope != localTools {
		return l
	}
	direct := directControl.MatchString(text)
	if rejectHandoff.MatchString(text) {
		if !direct && !furtherAction.MatchString(text) {
			return TurnLimits{taskStatusOnly}
		}
		return TurnLimits{localTools}
	}
	if assignment.MatchString(text) && !direct {
		return TurnLimits{}
	}
	if screen && (direct || visibleObject.MatchString(text) || previousView && (referent.MatchString(text) || displayFollowUp.MatchString(text))) {
		return TurnLimits{localTools}
	}
	return TurnLimits{}
}

// An explicit read of one window cannot expand to a whole-screen capture.
func windowRead(text string) bool {
	return windowSubject.MatchString(text) && displayQuestion.MatchString(text) &&
		!displaySubject.MatchString(text) && !physicalRequest.MatchString(text) &&
		!otherRequest.MatchString(text) && !directControl.MatchString(text) && !assignment.MatchString(text)
}

func (l TurnLimits) FeedbackOnly() bool { return l.scope == noTools }

func (l TurnLimits) Allows(name string) bool {
	switch l.scope {
	case noTools:
		return false
	case computerOnly:
		return name == "computer_step"
	case taskStatusOnly:
		return name == ToolTaskStatus
	case localTools:
		return name != ToolSpawnThinking && name != ToolUpdateTask
	}
	return true
}
