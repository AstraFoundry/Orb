package copy

// Message keys. Grouped by where they show.
const (
	AppName Key = "app.name"

	// Navigation.
	NavHome     Key = "nav.home"
	NavSkills   Key = "nav.skills"
	NavTriggers Key = "nav.triggers"
	NavMemory   Key = "nav.memory"
	NavSettings Key = "nav.settings"
	NavHands    Key = "nav.hands"
	NavNewTask  Key = "nav.new-task"
	NavMore     Key = "nav.more"
	NavLess     Key = "nav.less"
	NavFeed     Key = "nav.feed"
	NavGoals    Key = "nav.goals"
	NavOther    Key = "nav.other"

	// Goals.
	GoalActive          Key = "goal.active"
	GoalNeedsYou        Key = "goal.needs-you"
	GoalWaitingExternal Key = "goal.waiting-external"
	GoalCompleted       Key = "goal.completed"
	GoalArchived        Key = "goal.archived"

	// The Orb and the voice loop.
	OrbToggleListen Key = "orb.toggle"
	OrbMicOn        Key = "orb.mic-on"
	OrbMicOff       Key = "orb.mic-off"
	PhaseOff        Key = "phase.off"
	PhaseStarting   Key = "phase.starting"
	PhaseListening  Key = "phase.listening"
	PhaseHearing    Key = "phase.hearing"
	PhaseThinking   Key = "phase.thinking"
	PhaseSpeaking   Key = "phase.speaking"
	ComposerHint    Key = "composer.hint"
	ComposerSend    Key = "composer.send"
	StopSpeaking    Key = "orb.stop"
	Interrupted     Key = "turn.interrupted"
	GreetingMorning Key = "greet.morning"
	GreetingDay     Key = "greet.day"
	GreetingEvening Key = "greet.evening"
	StageAsleep     Key = "stage.asleep"
	SumWaiting      Key = "sum.waiting"
	SumWorking      Key = "sum.working"
	SumDone         Key = "sum.done"
	SumFailed       Key = "sum.failed"
	Suggest1        Key = "suggest.1"
	Suggest2        Key = "suggest.2"
	Suggest3        Key = "suggest.3"
	StageAwake      Key = "stage.awake"

	// Feed.
	FeedTitle        Key = "feed.title"
	FeedEmpty        Key = "feed.empty"
	FeedEmptyDetail  Key = "feed.empty-detail"
	FeedDismiss      Key = "feed.dismiss"
	FeedAllow        Key = "feed.allow"
	FeedDeny         Key = "feed.deny"
	FeedOpen         Key = "feed.open"
	FeedRefresh      Key = "feed.refresh"
	FeedPosts        Key = "feed.posts"
	FeedGoals        Key = "feed.goals"
	FeedAll          Key = "feed.all"
	FeedBlocking     Key = "feed.blocking"
	FeedDelivered    Key = "feed.deliverables"
	FeedWatching     Key = "feed.watch"
	FeedIdeas        Key = "feed.ideas"
	FeedNoneHere     Key = "feed.none-here"
	FeedPick         Key = "feed.pick"
	FeedComments     Key = "feed.comments"
	FeedCommentsN    Key = "feed.comments-n"
	FeedNoComments   Key = "feed.no-comments"
	FeedCommentHint  Key = "feed.comment-hint"
	FeedReply        Key = "feed.reply"
	FeedAskReview    Key = "feed.ask-review"
	FeedAskReviewD   Key = "feed.ask-review.d"
	FeedReviewAsk    Key = "feed.review-ask"
	FeedAnswered     Key = "feed.answered"
	FeedRecommended  Key = "feed.recommended"
	FeedCopy         Key = "feed.copy"
	FeedFailed       Key = "feed.failed"
	FeedNotDelivered Key = "feed.not-delivered"
	FeedPin          Key = "feed.pin"
	FeedUnpin        Key = "feed.unpin"
	FeedMute         Key = "feed.mute"
	FeedUnmute       Key = "feed.unmute"
	FeedFile         Key = "feed.file"
	FeedFilesN       Key = "feed.files-n"
	FeedBlockingN    Key = "feed.blocking-n"
	FeedOpenSession  Key = "feed.open-session"
	FeedCopied       Key = "feed.copied"
	KindDeliverable  Key = "kind.deliverable"
	KindBrief        Key = "kind.brief"
	KindWatch        Key = "kind.watch"
	KindIdea         Key = "kind.idea"
	KindGoal         Key = "kind.goal"
	RankBlocking     Key = "rank.blocking"
	RankSpeak        Key = "rank.speak"
	RankQuiet        Key = "rank.quiet"
	RoleExecutor     Key = "role.executor"
	RoleReviewer     Key = "role.reviewer"
	RoleWatcher      Key = "role.watcher"
	RoleHuman        Key = "role.human"

	// Sessions.
	SessionWorking   Key = "session.working"
	SessionWaiting   Key = "session.waiting"
	SessionIdle      Key = "session.idle"
	SessionFailed    Key = "session.failed"
	SessionClosed    Key = "session.closed"
	SessionStarting  Key = "session.starting"
	SessionCancel    Key = "session.cancel"
	SessionClose     Key = "session.close"
	SessionMessage   Key = "session.message"
	SessionThought   Key = "session.thought"
	SessionPlan      Key = "session.plan"
	SessionByOrb     Key = "session.by-orb"
	SessionYou       Key = "session.you"
	SessionAnswered  Key = "session.answered"
	SessionEmpty     Key = "session.empty"
	SessionNotFound  Key = "session.not-found"
	SessionFiles     Key = "session.files"
	SessionNewTitle  Key = "session.new-title"
	SessionNewPrompt Key = "session.new-prompt"
	SessionNewStart  Key = "session.new-start"
	SessionNewFolder Key = "session.new-folder"
	SessionAgent     Key = "session.agent"

	// Agents.
	AgentReady     Key = "agent.ready"
	AgentProbing   Key = "agent.probing"
	AgentNeedsAuth Key = "agent.needs-auth"
	AgentMissing   Key = "agent.missing"
	AgentBroken    Key = "agent.broken"
	AgentUnknown   Key = "agent.unknown"
	AgentRescan    Key = "agent.rescan"

	// Skills.
	SkillsTitle       Key = "skills.title"
	SkillsLead        Key = "skills.lead"
	SkillsLearnHint   Key = "skills.learn-hint"
	SkillsLearn       Key = "skills.learn"
	SkillsEmpty       Key = "skills.empty"
	SkillsEmptyDetail Key = "skills.empty-detail"
	SkillLearning     Key = "skill.learning"
	SkillFailed       Key = "skill.failed"
	SkillFrom         Key = "skill.from"
	SkillDelete       Key = "skill.delete"
	SkillKindWeb      Key = "skill.kind.web"
	SkillKindApp      Key = "skill.kind.app"
	SkillKindCLI      Key = "skill.kind.cli"
	SkillKindBorrowed Key = "skill.kind.borrowed"

	// Triggers.
	TriggersTitle       Key = "triggers.title"
	TriggersLead        Key = "triggers.lead"
	TriggersEmpty       Key = "triggers.empty"
	TriggersEmptyDetail Key = "triggers.empty-detail"
	TriggerByOrb        Key = "trigger.by-orb"
	TriggerNext         Key = "trigger.next"
	TriggerLast         Key = "trigger.last"
	TriggerDelete       Key = "trigger.delete"
	TriggerWhenFinished Key = "trigger.when-finished"
	TriggerWhenWaiting  Key = "trigger.when-waiting"
	TriggerWhenFailed   Key = "trigger.when-failed"
	TriggerWatching     Key = "trigger.watching"
	TriggerOff          Key = "trigger.off"

	// Memory.
	MemoryTitle       Key = "memory.title"
	MemoryFacts       Key = "memory.facts"
	MemoryFactsEmpty  Key = "memory.facts-empty"
	MemoryBorrowed    Key = "memory.borrowed"
	MemoryBorrowedNo  Key = "memory.borrowed-none"
	MemoryForget      Key = "memory.forget"
	MemoryScan        Key = "memory.scan"
	BorrowMCP         Key = "borrow.mcp"
	BorrowSkill       Key = "borrow.skill"
	BorrowRule        Key = "borrow.rule"
	BorrowAction      Key = "borrow.action"
	BorrowDone        Key = "borrow.done"
	BorrowConflict    Key = "borrow.conflict"
	BorrowFoundDetail Key = "borrow.found-detail"

	// Settings.
	SettingsTitle       Key = "settings.title"
	SettingsLanguage    Key = "settings.language"
	SettingsProactivity Key = "settings.proactivity"
	ProactivityQuiet    Key = "proactivity.quiet"
	ProactivityBalanced Key = "proactivity.balanced"
	ProactivityEager    Key = "proactivity.eager"
	ProactivityQuietD   Key = "proactivity.quiet.d"
	ProactivityBalD     Key = "proactivity.balanced.d"
	ProactivityEagerD   Key = "proactivity.eager.d"
	SettingsApproval    Key = "settings.approval"
	ApprovalAsk         Key = "approval.ask"
	ApprovalReads       Key = "approval.reads"
	ApprovalD           Key = "approval.d"
	SettingsWorkspace   Key = "settings.workspace"
	SettingsBrain       Key = "settings.brain"
	BrainDeepSeek       Key = "brain.deepseek"
	BrainCompatible     Key = "brain.compatible"
	BrainLocal          Key = "brain.local"
	SettingsVoice       Key = "settings.voice"
	SettingsQuiet       Key = "settings.quiet"
	SettingsHealth      Key = "settings.health"
	HealthMic           Key = "health.mic"
	HealthHearing       Key = "health.hearing"
	HealthBrain         Key = "health.brain"
	HealthVoice         Key = "health.voice"
	HealthReady         Key = "health.ready"
	HealthPreparing     Key = "health.preparing"
	HealthNotReady      Key = "health.not-ready"
	HealthUnavailable   Key = "health.unavailable"
	SettingsAgents      Key = "settings.agents"
	SettingsRealtime    Key = "settings.realtime"
	RealtimeCascade     Key = "realtime.cascade"
	RealtimeOpenAI      Key = "realtime.openai"
	RealtimeQwen        Key = "realtime.qwen"
	RealtimeGemini      Key = "realtime.gemini"
	SettingsVisual      Key = "settings.visual"
	VisualOff           Key = "visual.off"
	VisualOnDemand      Key = "visual.on-demand"
	VisualLive          Key = "visual.live"
	VisualOnDemandD     Key = "visual.on-demand.d"
	VisualLiveD         Key = "visual.live.d"
	SettingsLibrary     Key = "settings.library"
	DaemonDown          Key = "daemon.down"
	LangEnglish         Key = "lang.en"
	LangChinese         Key = "lang.zh"

	// Onboarding.
	OnbContinue       Key = "onb.continue"
	OnbBack           Key = "onb.back"
	OnbSkip           Key = "onb.skip"
	OnbFinish         Key = "onb.finish"
	OnbWelcomeTitle   Key = "onb.welcome.title"
	OnbWelcomeLead    Key = "onb.welcome.lead"
	OnbMicTitle       Key = "onb.mic.title"
	OnbMicLead        Key = "onb.mic.lead"
	OnbMicAllow       Key = "onb.mic.allow"
	OnbMicGranted     Key = "onb.mic.granted"
	OnbMicDenied      Key = "onb.mic.denied"
	OnbMicTry         Key = "onb.mic.try"
	OnbHandsTitle     Key = "onb.hands.title"
	OnbHandsLead      Key = "onb.hands.lead"
	OnbHandsNone      Key = "onb.hands.none"
	OnbBorrowTitle    Key = "onb.borrow.title"
	OnbBorrowLead     Key = "onb.borrow.lead"
	OnbBorrowNone     Key = "onb.borrow.none"
	OnbBrainTitle     Key = "onb.brain.title"
	OnbBrainLead      Key = "onb.brain.lead"
	OnbBrainFound     Key = "onb.brain.found"
	OnbProactiveTitle Key = "onb.proactive.title"
	OnbProactiveLead  Key = "onb.proactive.lead"
	OnbHelloTitle     Key = "onb.hello.title"
	OnbHelloLead      Key = "onb.hello.lead"

	// Time.
	TimeNow     Key = "time.now"
	TimeMinutes Key = "time.minutes"
	TimeHours   Key = "time.hours"
	TimeDays    Key = "time.days"

	// Menu bar.
	MenuOpen   Key = "menu.open"
	MenuListen Key = "menu.listen"
	MenuMute   Key = "menu.mute"
	MenuQuit   Key = "menu.quit"
	Close      Key = "close"
)

var en = map[Key]string{
	AppName: "Orb",

	NavHome: "Orb", NavSkills: "Skills", NavTriggers: "Triggers", NavMemory: "Memory", NavSettings: "Settings",
	NavHands: "Hands", NavNewTask: "New task", NavMore: "Show more", NavLess: "Show less",
	NavFeed: "Feed", NavGoals: "Goals", NavOther: "Other sessions",

	GoalActive: "In progress", GoalNeedsYou: "Needs you", GoalWaitingExternal: "Waiting on others",
	GoalCompleted: "Done", GoalArchived: "Archived",

	OrbToggleListen: "Orb — click to start or stop listening",
	OrbMicOn:        "Listening", OrbMicOff: "Not listening",
	PhaseOff: "Asleep", PhaseStarting: "Waking up…", PhaseListening: "Listening", PhaseHearing: "Hearing you",
	PhaseThinking: "Thinking…", PhaseSpeaking: "Speaking",
	ComposerHint: "Talk, or type to Orb", ComposerSend: "Send", StopSpeaking: "Stop",
	Interrupted:     "interrupted",
	GreetingMorning: "Good morning", GreetingDay: "Good afternoon", GreetingEvening: "Good evening",
	StageAsleep: "Tap the orb and talk", StageAwake: "Go ahead, I'm listening",
	SumWaiting: "%d needs you", SumWorking: "%d working", SumDone: "%d done", SumFailed: "%d failed",
	Suggest1: "What are my agents working on?", Suggest2: "Ask Claude Code to find TODOs in this repo", Suggest3: "Tell me when the MyGo repo has a new release",

	FeedTitle: "Feed", FeedEmpty: "Nothing needs you", FeedEmptyDetail: "Finished work, questions from your agents and anything you asked Orb to watch land here.",
	FeedDismiss: "Dismiss", FeedAllow: "Allow", FeedDeny: "Deny",
	FeedOpen: "Open Feed", FeedRefresh: "Refresh", FeedPosts: "Posts", FeedGoals: "Goals",
	FeedAll: "All", FeedBlocking: "Blocking", FeedDelivered: "Deliverables", FeedWatching: "Watch", FeedIdeas: "Ideas",
	FeedNoneHere: "Nothing in this view", FeedPick: "Pick a post to read it here",
	FeedComments: "Comments", FeedCommentsN: "%d comments", FeedNoComments: "No comments yet",
	FeedCommentHint: "Comment, or @mention an agent", FeedReply: "Reply",
	FeedAskReview:  "Ask review",
	FeedAskReviewD: "Ask an agent to check this against its evidence. Agents only review when you ask.",
	FeedReviewAsk:  "Please review this against its evidence.",
	FeedAnswered:   "Answered", FeedRecommended: "Recommended", FeedCopy: "Copy",
	FeedFailed:       "That didn't go through. Try again.",
	FeedNotDelivered: "Saved, but the agent didn't get it. Try again.",
	FeedPin:          "Pin", FeedUnpin: "Unpin", FeedMute: "Mute", FeedUnmute: "Unmute",
	FeedFile: "1 file", FeedFilesN: "%d files", FeedBlockingN: "%d waiting on you",
	FeedOpenSession: "Open session", FeedCopied: "Copied",
	KindDeliverable: "Deliverable", KindBrief: "Brief", KindWatch: "Watch", KindIdea: "Idea", KindGoal: "Goal",
	RankBlocking: "Blocking", RankSpeak: "Worth a look", RankQuiet: "Quiet",
	RoleExecutor: "Executor", RoleReviewer: "Reviewer", RoleWatcher: "Watcher", RoleHuman: "You",

	SessionWorking: "Working", SessionWaiting: "Needs you", SessionIdle: "Done", SessionFailed: "Failed",
	SessionClosed: "Closed", SessionStarting: "Starting",
	SessionCancel: "Stop", SessionClose: "Close", SessionMessage: "Message %s", SessionThought: "Thought",
	SessionPlan: "Plan", SessionByOrb: "Orb", SessionYou: "You", SessionAnswered: "Answered: %s",
	SessionEmpty: "No messages yet", SessionNotFound: "This session is gone",
	SessionFiles:    "%d files",
	SessionNewTitle: "New task", SessionNewPrompt: "What should it do?", SessionNewStart: "Start",
	SessionNewFolder: "Folder", SessionAgent: "Agent",

	AgentReady: "Ready", AgentProbing: "Checking…", AgentNeedsAuth: "Needs sign-in", AgentMissing: "Not installed",
	AgentBroken: "Not working", AgentUnknown: "Not checked", AgentRescan: "Check again",

	SkillsTitle: "Skills", SkillsLead: "Websites, apps and tools Orb can use for you.",
	SkillsLearnHint: "A website address or an app", SkillsLearn: "Learn",
	SkillsEmpty: "No skills yet", SkillsEmptyDetail: "Give Orb a website or an app and it turns it into commands it can call.",
	SkillLearning: "Learning…", SkillFailed: "Couldn't learn this", SkillFrom: "From %s", SkillDelete: "Remove",
	SkillKindWeb: "Website", SkillKindApp: "App", SkillKindCLI: "Command", SkillKindBorrowed: "Borrowed",

	TriggersTitle: "Triggers", TriggersLead: "What Orb does on its own, and when.",
	TriggersEmpty: "No triggers yet", TriggersEmptyDetail: "Ask Orb to check something every morning, or to tell you when a task finishes.",
	TriggerByOrb: "Set up by Orb", TriggerNext: "Next %s", TriggerLast: "Last %s", TriggerDelete: "Remove",
	TriggerWhenFinished: "When a task finishes", TriggerWhenWaiting: "When an agent needs you", TriggerWhenFailed: "When a task fails",
	TriggerWatching: "Watching %s", TriggerOff: "Off",

	MemoryTitle: "Memory", MemoryFacts: "What Orb remembers", MemoryFactsEmpty: "Tell Orb something worth remembering and it shows up here.",
	MemoryBorrowed: "Borrowed from your agents", MemoryBorrowedNo: "Nothing found in your other agents' settings.",
	MemoryForget: "Forget", MemoryScan: "Look again",
	BorrowMCP: "Tool servers", BorrowSkill: "Skills", BorrowRule: "Instructions", BorrowAction: "Borrow",
	BorrowDone: "Borrowed", BorrowConflict: "Same name as %s", BorrowFoundDetail: "%d found in %s",

	SettingsTitle: "Settings", SettingsLanguage: "Language", SettingsProactivity: "Speaking up",
	ProactivityQuiet: "Quiet", ProactivityBalanced: "Balanced", ProactivityEager: "Eager",
	ProactivityQuietD: "Orb only talks when you talk to it. Everything else waits in the feed.",
	ProactivityBalD:   "Orb tells you when work finishes or an agent needs you.",
	ProactivityEagerD: "Orb also suggests things it could do and sets up triggers for you to approve.",
	SettingsApproval:  "Agent permissions", ApprovalAsk: "Always ask", ApprovalReads: "Allow reads",
	ApprovalD:         "Allow reads lets agents read, search and fetch on their own; Orb asks you before anything else.",
	SettingsWorkspace: "Default folder", SettingsBrain: "Thinking", BrainDeepSeek: "DeepSeek", BrainCompatible: "OpenAI-compatible", BrainLocal: "On this Mac",
	SettingsVoice: "Voice", SettingsQuiet: "Quiet hours", SettingsHealth: "Status",
	HealthMic: "Microphone", HealthHearing: "Hearing", HealthBrain: "Thinking", HealthVoice: "Voice",
	HealthReady: "Ready", HealthPreparing: "Preparing", HealthNotReady: "Not ready", HealthUnavailable: "Unavailable",
	SettingsAgents: "Hands", LangEnglish: "English", LangChinese: "简体中文",
	SettingsRealtime: "Voice engine", RealtimeCascade: "On this Mac", RealtimeOpenAI: "OpenAI", RealtimeQwen: "Qwen", RealtimeGemini: "Gemini",
	SettingsVisual: "Seeing the screen", VisualOff: "Off", VisualOnDemand: "When asked", VisualLive: "Always",
	VisualOnDemandD: "Orb looks at the screen only when you ask about it.",
	VisualLiveD:     "Orb keeps a low-rate view of the screen while you talk.",
	SettingsLibrary: "Memory library",
	DaemonDown:      "Orb's runtime isn't running. Reconnecting…",

	OnbContinue: "Continue", OnbBack: "Back", OnbSkip: "Skip", OnbFinish: "Say hello",
	OnbWelcomeTitle:   "One voice for all your agents",
	OnbWelcomeLead:    "Talk to Orb, and it drives the coding agents already on your Mac — and tells you when they're done.",
	OnbMicTitle:       "Let Orb hear you",
	OnbMicLead:        "Speech is recognized on this Mac. You can talk over Orb at any time.",
	OnbMicAllow:       "Allow microphone",
	OnbMicGranted:     "Say something",
	OnbMicDenied:      "Orb can't hear you. Allow the microphone in System Settings, then come back.",
	OnbMicTry:         "Open System Settings",
	OnbHandsTitle:     "Your agents become Orb's hands",
	OnbHandsLead:      "Orb opens sessions on these agents and keeps track of them for you.",
	OnbHandsNone:      "No coding agents found yet. Orb can still talk, watch and remember.",
	OnbBorrowTitle:    "Borrow what you've already set up",
	OnbBorrowLead:     "Tool servers and skills from your agents, ready for Orb to use. Secrets stay in your keychain.",
	OnbBorrowNone:     "Nothing to borrow yet.",
	OnbBrainTitle:     "How Orb thinks",
	OnbBrainLead:      "Orb needs a fast model to keep up with conversation. Your agents keep using their own.",
	OnbBrainFound:     "Found a DeepSeek key in your keychain",
	OnbProactiveTitle: "How often should Orb speak up?",
	OnbProactiveLead:  "You can change this any time, or just tell Orb.",
	OnbHelloTitle:     "Orb is ready",
	OnbHelloLead:      "Say hello. Ask it to start a task on one of your agents, or to keep an eye on something.",

	TimeNow: "now", TimeMinutes: "%dm", TimeHours: "%dh", TimeDays: "%dd",

	MenuOpen: "Open Orb", MenuListen: "Listen", MenuMute: "Stop listening", MenuQuit: "Quit Orb", Close: "Close",
}

var zh = map[Key]string{
	AppName: "Orb",

	NavHome: "Orb", NavSkills: "技能", NavTriggers: "触发器", NavMemory: "记忆", NavSettings: "设置",
	NavHands: "助手", NavNewTask: "新任务", NavMore: "显示更多", NavLess: "收起",
	NavFeed: "动态", NavGoals: "目标", NavOther: "其他会话",

	GoalActive: "进行中", GoalNeedsYou: "等你处理", GoalWaitingExternal: "等待外部",
	GoalCompleted: "已完成", GoalArchived: "已归档",

	OrbToggleListen: "Orb — 点击开始或停止聆听",
	OrbMicOn:        "正在聆听", OrbMicOff: "未在聆听",
	PhaseOff: "休眠中", PhaseStarting: "唤醒中…", PhaseListening: "正在聆听", PhaseHearing: "正在听你说",
	PhaseThinking: "思考中…", PhaseSpeaking: "正在说话",
	ComposerHint: "直接说，或输入给 Orb", ComposerSend: "发送", StopSpeaking: "停下",
	Interrupted:     "已打断",
	GreetingMorning: "早上好", GreetingDay: "下午好", GreetingEvening: "晚上好",
	StageAsleep: "点一下 Orb，然后说话", StageAwake: "说吧，我在听",
	SumWaiting: "%d 个等你", SumWorking: "%d 个进行中", SumDone: "%d 个已完成", SumFailed: "%d 个失败",
	Suggest1: "我的助手们在忙什么？", Suggest2: "让 Claude Code 找出这个仓库里的 TODO", Suggest3: "MyGo 仓库发新版本时告诉我",

	FeedTitle: "动态", FeedEmpty: "暂时没有需要你的事", FeedEmptyDetail: "完成的工作、助手的提问和你让 Orb 盯着的东西，都会出现在这里。",
	FeedDismiss: "忽略", FeedAllow: "允许", FeedDeny: "拒绝",
	FeedOpen: "打开动态详情", FeedRefresh: "刷新", FeedPosts: "帖子", FeedGoals: "目标",
	FeedAll: "全部", FeedBlocking: "阻塞", FeedDelivered: "交付", FeedWatching: "关注", FeedIdeas: "想法",
	FeedNoneHere: "这个视图里没有内容", FeedPick: "选一条帖子在这里阅读",
	FeedComments: "评论", FeedCommentsN: "%d 条评论", FeedNoComments: "还没有评论",
	FeedCommentHint: "写评论，或 @ 一个助手", FeedReply: "回复",
	FeedAskReview:  "请求评审",
	FeedAskReviewD: "请一个助手对照证据检查这条内容。只有你请求时，助手才会评审。",
	FeedReviewAsk:  "请对照证据评审这条内容。",
	FeedAnswered:   "已回答", FeedRecommended: "推荐", FeedCopy: "复制",
	FeedFailed:       "没有发送成功，请再试一次。",
	FeedNotDelivered: "已保存，但助手没有收到，请再试一次。",
	FeedPin:          "置顶", FeedUnpin: "取消置顶", FeedMute: "静音", FeedUnmute: "取消静音",
	FeedFile: "1 个文件", FeedFilesN: "%d 个文件", FeedBlockingN: "%d 件等你处理",
	FeedOpenSession: "打开会话", FeedCopied: "已复制",
	KindDeliverable: "交付", KindBrief: "简报", KindWatch: "关注", KindIdea: "想法", KindGoal: "目标",
	RankBlocking: "阻塞", RankSpeak: "值得一看", RankQuiet: "安静",
	RoleExecutor: "执行", RoleReviewer: "评审", RoleWatcher: "观察", RoleHuman: "你",

	SessionWorking: "进行中", SessionWaiting: "等你回复", SessionIdle: "已完成", SessionFailed: "失败",
	SessionClosed: "已关闭", SessionStarting: "启动中",
	SessionCancel: "停止", SessionClose: "关闭", SessionMessage: "给 %s 发消息", SessionThought: "思考",
	SessionPlan: "计划", SessionByOrb: "Orb", SessionYou: "你", SessionAnswered: "已回复：%s",
	SessionEmpty: "还没有消息", SessionNotFound: "这个会话已不存在",
	SessionFiles:    "%d 个文件",
	SessionNewTitle: "新任务", SessionNewPrompt: "要它做什么？", SessionNewStart: "开始",
	SessionNewFolder: "文件夹", SessionAgent: "助手",

	AgentReady: "可用", AgentProbing: "检查中…", AgentNeedsAuth: "需要登录", AgentMissing: "未安装",
	AgentBroken: "无法使用", AgentUnknown: "未检查", AgentRescan: "重新检查",

	SkillsTitle: "技能", SkillsLead: "Orb 能替你使用的网站、应用和工具。",
	SkillsLearnHint: "网址或应用", SkillsLearn: "学习",
	SkillsEmpty: "还没有技能", SkillsEmptyDetail: "给 Orb 一个网站或应用，它会把它变成可以调用的命令。",
	SkillLearning: "学习中…", SkillFailed: "没能学会", SkillFrom: "来自 %s", SkillDelete: "移除",
	SkillKindWeb: "网站", SkillKindApp: "应用", SkillKindCLI: "命令", SkillKindBorrowed: "借用",

	TriggersTitle: "触发器", TriggersLead: "Orb 会自己做的事，以及什么时候做。",
	TriggersEmpty: "还没有触发器", TriggersEmptyDetail: "让 Orb 每天早上检查点什么，或者在任务完成时告诉你。",
	TriggerByOrb: "Orb 设置的", TriggerNext: "下次 %s", TriggerLast: "上次 %s", TriggerDelete: "移除",
	TriggerWhenFinished: "任务完成时", TriggerWhenWaiting: "助手需要你时", TriggerWhenFailed: "任务失败时",
	TriggerWatching: "关注 %s", TriggerOff: "已关闭",

	MemoryTitle: "记忆", MemoryFacts: "Orb 记得的事", MemoryFactsEmpty: "告诉 Orb 值得记住的事，就会出现在这里。",
	MemoryBorrowed: "从你的助手借来的", MemoryBorrowedNo: "在其他助手的设置里没有找到可借用的内容。",
	MemoryForget: "忘掉", MemoryScan: "重新查找",
	BorrowMCP: "工具服务", BorrowSkill: "技能", BorrowRule: "说明", BorrowAction: "借用",
	BorrowDone: "已借用", BorrowConflict: "与 %s 同名", BorrowFoundDetail: "在 %[2]s 找到 %[1]d 个",

	SettingsTitle: "设置", SettingsLanguage: "语言", SettingsProactivity: "主动程度",
	ProactivityQuiet: "安静", ProactivityBalanced: "适中", ProactivityEager: "积极",
	ProactivityQuietD: "只在你对它说话时开口，其余的都放进动态。",
	ProactivityBalD:   "工作完成或助手需要你时，Orb 会告诉你。",
	ProactivityEagerD: "Orb 还会提出它能做的事，并设置触发器等你确认。",
	SettingsApproval:  "助手权限", ApprovalAsk: "每次询问", ApprovalReads: "允许读取",
	ApprovalD:         "允许读取：助手可以自行读取、搜索和抓取；其他操作 Orb 都会先问你。",
	SettingsWorkspace: "默认文件夹", SettingsBrain: "思考", BrainDeepSeek: "DeepSeek", BrainCompatible: "OpenAI 兼容", BrainLocal: "本机",
	SettingsVoice: "声音", SettingsQuiet: "免打扰时段", SettingsHealth: "状态",
	HealthMic: "麦克风", HealthHearing: "听写", HealthBrain: "思考", HealthVoice: "声音",
	HealthReady: "就绪", HealthPreparing: "准备中", HealthNotReady: "未就绪", HealthUnavailable: "不可用",
	SettingsAgents: "助手", LangEnglish: "English", LangChinese: "简体中文",
	SettingsRealtime: "语音引擎", RealtimeCascade: "本机", RealtimeOpenAI: "OpenAI", RealtimeQwen: "通义", RealtimeGemini: "Gemini",
	SettingsVisual: "看屏幕", VisualOff: "关闭", VisualOnDemand: "问到时", VisualLive: "持续",
	VisualOnDemandD: "只在你问到屏幕时才看一眼。",
	VisualLiveD:     "通话时以低帧率持续看着屏幕。",
	SettingsLibrary: "记忆库",
	DaemonDown:      "Orb 的后台运行时没有在运行，正在重连…",

	OnbContinue: "继续", OnbBack: "返回", OnbSkip: "跳过", OnbFinish: "打个招呼",
	OnbWelcomeTitle:   "一个声音，指挥你所有的助手",
	OnbWelcomeLead:    "和 Orb 说话，它会驱动你 Mac 上已有的编程助手，并在它们完成时告诉你。",
	OnbMicTitle:       "让 Orb 听见你",
	OnbMicLead:        "语音在这台 Mac 上识别。你随时可以打断 Orb。",
	OnbMicAllow:       "允许使用麦克风",
	OnbMicGranted:     "说点什么试试",
	OnbMicDenied:      "Orb 听不到你。请在系统设置里允许麦克风，然后回来。",
	OnbMicTry:         "打开系统设置",
	OnbHandsTitle:     "你的助手，就是 Orb 的手",
	OnbHandsLead:      "Orb 会在这些助手上开启会话，并替你记着每一个。",
	OnbHandsNone:      "还没找到编程助手。Orb 依然可以对话、关注和记忆。",
	OnbBorrowTitle:    "借用你已经配置好的",
	OnbBorrowLead:     "来自你助手的工具服务和技能，Orb 可以直接用。密钥留在钥匙串里。",
	OnbBorrowNone:     "暂时没有可借用的。",
	OnbBrainTitle:     "Orb 用什么思考",
	OnbBrainLead:      "Orb 需要一个够快的模型才能跟上对话。你的助手继续用它们自己的。",
	OnbBrainFound:     "在钥匙串里找到了 DeepSeek 密钥",
	OnbProactiveTitle: "Orb 应该多主动？",
	OnbProactiveLead:  "随时可以改，或者直接告诉 Orb。",
	OnbHelloTitle:     "Orb 准备好了",
	OnbHelloLead:      "打个招呼吧。让它在某个助手上开始一个任务，或者帮你盯着点什么。",

	TimeNow: "刚刚", TimeMinutes: "%d 分钟", TimeHours: "%d 小时", TimeDays: "%d 天",

	MenuOpen: "打开 Orb", MenuListen: "开始聆听", MenuMute: "停止聆听", MenuQuit: "退出 Orb", Close: "关闭",
}
