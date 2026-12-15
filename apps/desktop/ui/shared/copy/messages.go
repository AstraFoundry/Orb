package copy

// Message keys. Grouped by where they show.
const (
	AppName Key = "app.name"

	// Navigation.
	NavHome     Key = "nav.home"
	NavModels   Key = "nav.models"
	NavPlugins  Key = "nav.plugins"
	NavTriggers Key = "nav.triggers"
	NavSettings Key = "nav.settings"
	// The AstraFoundry account and the avatar menu (ADR 025).
	AccountTitle         Key = "account.title"
	AccountSignIn        Key = "account.signIn"
	AccountSignOut       Key = "account.signOut"
	AccountWaiting       Key = "account.waiting"
	AccountChecking      Key = "account.checking"
	AccountCancel        Key = "account.cancel"
	AccountLocal         Key = "account.local"
	AccountTimeout       Key = "account.timeout"
	AccountExpired       Key = "account.expired"
	AccountOffline       Key = "account.offline"
	AccountFailed        Key = "account.failed"
	AccountCallbackTitle Key = "account.callbackTitle"
	AccountCallbackBody  Key = "account.callbackBody"
	AccountMenu          Key = "account.menu"
	// Home's right rail, the board behind Orb's reply (ADR 027).
	BoardMentioned Key = "board.mentioned"
	BoardRunning   Key = "board.running"
	BoardOpenGoals Key = "board.openGoals"
	BoardDecide    Key = "board.decide"
	NavFeed        Key = "nav.feed"
	NavGoals       Key = "nav.goals"

	// Models.
	ModelsTabLLM      Key = "models.tab.llm"
	ModelsTabASR      Key = "models.tab.asr"
	ModelsTabTTS      Key = "models.tab.tts"
	ModelsTabRealtime Key = "models.tab.realtime"
	ModelRecommended  Key = "models.recommended"
	ModelFromShared   Key = "models.from-shared"
	ModelRegion       Key = "models.region"
	ModelRegionCN     Key = "models.region.cn"
	ModelRegionIntl   Key = "models.region.intl"
	ModelDownload     Key = "models.download"
	ModelDownloading  Key = "models.downloading"
	ModelLocalReady   Key = "models.local-ready"
	ModelAddProvider  Key = "models.add-provider"
	ModelCascadeTitle Key = "models.cascade.title"
	ModelCascadeSub   Key = "models.cascade.sub"
	ModelMacOSSay     Key = "models.macos-say"
	ModelKokoro       Key = "models.kokoro"
	ModelVoiceField   Key = "models.voice"

	// Goals.
	GoalActive          Key = "goal.active"
	GoalNeedsYou        Key = "goal.needs-you"
	GoalWaitingExternal Key = "goal.waiting-external"
	GoalCompleted       Key = "goal.completed"
	GoalArchived        Key = "goal.archived"
	GoalProgress        Key = "goal.progress"
	GoalBranches        Key = "goal.branches"
	GoalFollowUpTalk    Key = "goal.followUpTalk"
	GoalNoProject       Key = "goal.noProject"
	GoalNeedYouN        Key = "goal.needYouN"
	GoalInProgressN     Key = "goal.inProgressN"
	GoalFollowUpComment Key = "goal.followUpComment"
	GoalNone            Key = "goal.none"
	GoalPlanning        Key = "goal.planning"
	GoalWaitsFor        Key = "goal.waitsFor"
	GoalStuckOn         Key = "goal.stuckOn"
	GoalAttempt         Key = "goal.attempt"
	GoalsWaitingN       Key = "goal.waiting-n"
	GoalPaceWaiting     Key = "goal.pace.waiting"
	GoalLeft            Key = "goal.left"
	GoalLeftRough       Key = "goal.left.rough"
	GoalLeftPace        Key = "goal.left.pace"
	GoalLeftSiblings    Key = "goal.left.siblings"
	GoalLeftHalfway     Key = "goal.left.halfway"
	TaskPreparingReply  Key = "task.preparing-reply"
	TaskQueued          Key = "task.queued"
	TaskRunning         Key = "task.running"
	TaskNeedsYou        Key = "task.needs-you"
	TaskWaiting         Key = "task.waiting-external"
	TaskDone            Key = "task.done"
	TaskFailed          Key = "task.failed"
	TaskCancelled       Key = "task.cancelled"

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
	TalkShortcut    Key = "voice.shortcut"
	TalkAnywhere    Key = "voice.anywhere"
	TalkHere        Key = "voice.here"
	TalkUnavailable Key = "voice.unavailable"
	OnbLocalSpeech  Key = "onb.local-speech"
	OnbCloudSpeech  Key = "onb.cloud-speech"
	OnbStartVoice   Key = "onb.start-voice"
	OnbSpeechFailed Key = "onb.speech-failed"
	StageListenHint Key = "stage.listen-hint"
	TaskOpenReply   Key = "task.open-reply"
	TaskElapsed     Key = "task.elapsed"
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
	FeedOpenPost     Key = "feed.open-post"
	FeedCommentHint  Key = "feed.comment-hint"
	FeedReply        Key = "feed.reply"
	FeedAskWaiting   Key = "feed.ask-waiting"
	FeedAskExpired   Key = "feed.ask-expired"
	FeedDraft        Key = "feed.draft"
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
	FeedMoreFilesN   Key = "feed.more-files-n"
	FeedBlockingN    Key = "feed.blocking-n"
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
	SessionWorking  Key = "session.working"
	SessionWaiting  Key = "session.waiting"
	SessionIdle     Key = "session.idle"
	SessionFailed   Key = "session.failed"
	SessionClosed   Key = "session.closed"
	SessionStarting Key = "session.starting"

	// Agents.
	AgentReady     Key = "agent.ready"
	AgentProbing   Key = "agent.probing"
	AgentNeedsAuth Key = "agent.needs-auth"
	AgentMissing   Key = "agent.missing"
	AgentBroken    Key = "agent.broken"
	AgentUnknown   Key = "agent.unknown"
	AgentRescan    Key = "agent.rescan"

	// Microphone guide.
	GuideMicrophone     Key = "guide.microphone"
	GuideMicrophoneHost Key = "guide.microphone-host"

	// Skills.
	PluginsSkills         Key = "plugins.skills"
	PluginsConnectors     Key = "plugins.connectors"
	ConnectorsEmpty       Key = "connectors.empty"
	ConnectorsEmptyDetail Key = "connectors.empty-detail"
	ConnectorLocal        Key = "connector.local"
	ConnectorRemote       Key = "connector.remote"
	ConnectorRemove       Key = "connector.remove"
	SkillsLearnHint       Key = "skills.learn-hint"
	SkillsLearn           Key = "skills.learn"
	SkillsEmpty           Key = "skills.empty"
	SkillsEmptyDetail     Key = "skills.empty-detail"
	SkillLearning         Key = "skill.learning"
	SkillFailed           Key = "skill.failed"
	SkillDelete           Key = "skill.delete"
	SkillKindWeb          Key = "skill.kind.web"
	SkillKindApp          Key = "skill.kind.app"
	SkillKindCLI          Key = "skill.kind.cli"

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
	BrainDashScope      Key = "brain.dashscope"
	BrainCompatible     Key = "brain.compatible"
	BrainLocal          Key = "brain.local"
	BrainOpenAI         Key = "brain.openai"
	BrainChatGPT        Key = "brain.chatgpt"
	BrainOpenAIAuth     Key = "brain.openai.auth"
	BrainOpenAIAPI      Key = "brain.openai.api"
	BrainOpenAIOAuth    Key = "brain.openai.oauth"
	BrainOAuthLead      Key = "brain.oauth.lead"
	BrainOAuthSignIn    Key = "brain.oauth.sign-in"
	BrainOAuthWaiting   Key = "brain.oauth.waiting"
	BrainAnthropic      Key = "brain.anthropic"
	BrainGoogle         Key = "brain.google"
	BrainOpenRouter     Key = "brain.openrouter"
	BrainAnthropicLike  Key = "brain.anthropic-compatible"
	BrainInUse          Key = "brain.in-use"
	BrainUse            Key = "brain.use"
	BrainFromArion      Key = "brain.from-arion"
	BrainAdd            Key = "brain.add"
	BrainKey            Key = "brain.key"
	BrainModelField     Key = "brain.model"
	BrainBaseURL        Key = "brain.base-url"
	BrainConnect        Key = "brain.connect"
	BrainChecking       Key = "brain.checking"
	BrainBack           Key = "brain.back"
	VoicePlay           Key = "voice.play"
	OnbVoiceTitle       Key = "onb.voice.title"
	OnbChooseOutput     Key = "onb.choose-output"
	OnbVoiceLead        Key = "onb.voice.lead"
	OnbVoiceTabLive     Key = "onb.voice.tab.live"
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
	SettingsSuggestions Key = "settings.suggestions"
	SuggestionsHint     Key = "settings.suggestions.hint"
	SuggestionsAdd      Key = "settings.suggestions.add"
	SuggestionsSave     Key = "settings.suggestions.save"
	SuggestionsRemove   Key = "settings.suggestions.remove"
	SuggestionsReset    Key = "settings.suggestions.reset"
	DaemonDown          Key = "daemon.down"
	LangEnglish         Key = "lang.en"
	LangChinese         Key = "lang.zh"

	// Onboarding.
	OnbTyping         Key = "onb.typing"
	RequestDenied     Key = "feed.denied"
	TaskAwaitReply    Key = "task.await-reply"
	OnbOptions        Key = "onb.options"
	OnbHear           Key = "onb.hear"
	OnbSpeak          Key = "onb.speak"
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
	OnbHearTitle      Key = "onb.hear.title"
	OnbHearLead       Key = "onb.hear.lead"
	OnbHearDownload   Key = "onb.hear.download"
	OnbHearReused     Key = "onb.hear.reused"
	OnbHearReady      Key = "onb.hear.ready"
	OnbHearVerifying  Key = "onb.hear.verifying"
	OnbHearProgress   Key = "onb.hear.progress"
	OnbHearBackground Key = "onb.hear.background"
	OnbHearRetry      Key = "onb.hear.retry"
	OnbHandsTitle     Key = "onb.hands.title"
	OnbHandsLead      Key = "onb.hands.lead"
	OnbHandsNone      Key = "onb.hands.none"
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

	NavHome: "Orb", NavModels: "Models", NavPlugins: "Plugins", NavTriggers: "Triggers", NavSettings: "Settings",
	AccountTitle: "AstraFoundry account", AccountSignIn: "Sign in", AccountSignOut: "Sign out",
	AccountWaiting: "Finish signing in in your browser", AccountChecking: "Signing back in…", AccountCancel: "Cancel",
	AccountLocal:   "Everything works without an account.",
	AccountTimeout: "Sign-in took too long. Try again.", AccountExpired: "Your sign-in expired. Sign in again.",
	AccountOffline: "Couldn't reach AstraFoundry. Check the connection.", AccountFailed: "Sign-in didn't finish. Try again.",
	AccountCallbackTitle: "You're signed in to Orb", AccountCallbackBody: "You can close this tab and go back to Orb.",
	AccountMenu:    "Account and settings",
	BoardMentioned: "In this reply", BoardRunning: "In progress", BoardOpenGoals: "Open Goals", BoardDecide: "Answer on this goal",
	NavFeed: "Feed", NavGoals: "Goals",

	ModelsTabLLM: "LLM", ModelsTabASR: "ASR", ModelsTabTTS: "TTS", ModelsTabRealtime: "Realtime",
	ModelRecommended: "Recommended", ModelFromShared: "Key saved in Orb",
	ModelRegion: "Region", ModelRegionCN: "China (Beijing)", ModelRegionIntl: "International (Singapore)",
	ModelDownload: "Download · %s", ModelDownloading: "Downloading %s / %s",
	ModelLocalReady: "On this Mac", ModelAddProvider: "Connect a provider",
	ModelCascadeTitle: "Local cascade", ModelCascadeSub: "Uses the active ASR, LLM, and TTS",
	ModelMacOSSay: "macOS System Voice", ModelKokoro: "Kokoro Multilingual", ModelVoiceField: "Voice",

	GoalActive: "In progress", GoalNeedsYou: "Needs you", GoalWaitingExternal: "Waiting on others",
	GoalCompleted: "Done", GoalArchived: "Archived",
	GoalProgress: "%d of %d done", GoalBranches: "Branches", GoalFollowUpTalk: "Said to Orb", GoalNoProject: "No project", GoalNeedYouN: "%d need you", GoalInProgressN: "%d in progress", GoalFollowUpComment: "From a comment",
	GoalNone: "Tell Orb what you want done. It opens a goal and splits the work.", GoalPlanning: "Orb is planning the branches",
	GoalWaitsFor: "Starts after %s", GoalStuckOn: "Held: %s did not finish", GoalAttempt: "Try %d",
	GoalsWaitingN:   "%d goals need you",
	GoalPaceWaiting: "Waiting", GoalLeft: "≈%s left", GoalLeftRough: "Roughly %s left",
	GoalLeftPace:       "At the pace so far: the time since Orb split the goal, scaled by the branches still open.",
	GoalLeftSiblings:   "From how long the finished branches took.",
	GoalLeftHalfway:    "A rough guess that takes each running branch to be halfway.",
	TaskPreparingReply: "Preparing the reply", TaskQueued: "Queued", TaskRunning: "Running", TaskNeedsYou: "Needs you", TaskWaiting: "Waiting on others",
	TaskDone: "Done", TaskFailed: "Failed", TaskCancelled: "Cancelled",

	OrbToggleListen: "Orb — click to start or stop listening",
	OrbMicOn:        "Listening", OrbMicOff: "Not listening",
	PhaseOff: "Asleep", PhaseStarting: "Waking up…", PhaseListening: "Listening", PhaseHearing: "Hearing you",
	PhaseThinking: "Thinking…", PhaseSpeaking: "Speaking",
	ComposerHint: "Type here and press Enter to send", ComposerSend: "Send", StopSpeaking: "Stop",
	Interrupted:     "interrupted",
	GreetingMorning: "Good morning", GreetingDay: "Good afternoon", GreetingEvening: "Good evening",
	TalkShortcut: "Press Option + Space in any app to start or stop listening.", TalkAnywhere: "Talk in any app", TalkHere: "Talk to Orb", TalkUnavailable: "Global shortcut unavailable. Click here to talk.",
	OnbLocalSpeech: "%s transcribes on this Mac. %s reads replies aloud.",
	OnbCloudSpeech: "Audio goes to %s for transcription using your connected account. %s reads replies on this Mac.",
	OnbStartVoice:  "Start listening", OnbSpeechFailed: "Voice setup is incomplete. Check both speech settings.",
	StageListenHint: "I’m listening. Pause to send.", TaskOpenReply: "View reply", TaskElapsed: "%d s elapsed", StageAsleep: "Type below or tap Orb to talk", StageAwake: "Go ahead, I'm listening",
	SumWaiting: "%d needs you", SumWorking: "%d working", SumDone: "%d done", SumFailed: "%d failed",
	Suggest1: "Where are things?", Suggest2: "Find the TODOs in this repo", Suggest3: "Tell me when the MyGo repo has a new release",

	FeedTitle: "Feed", FeedEmpty: "Nothing needs you", FeedEmptyDetail: "Finished work, Orb's questions and anything you asked it to watch land here.",
	FeedDismiss: "Dismiss", FeedAllow: "Allow", FeedDeny: "Deny",
	FeedOpen: "Open Feed", FeedRefresh: "Refresh",
	FeedAll: "All", FeedBlocking: "Blocking", FeedDelivered: "Deliverables", FeedWatching: "Watch", FeedIdeas: "Ideas",
	FeedNoneHere: "Nothing in this view", FeedPick: "Pick a post to read it here",
	FeedComments: "Comments", FeedCommentsN: "%d comments", FeedNoComments: "No comments yet",
	FeedOpenPost:    "Open post",
	FeedCommentHint: "Reply to Orb", FeedReply: "Reply", FeedAskWaiting: "Waiting on you", FeedAskExpired: "No longer needed", FeedDraft: "Draft",
	FeedAnswered: "Answered", FeedRecommended: "Recommended", FeedCopy: "Copy",
	FeedFailed:       "That didn't go through. Try again.",
	FeedNotDelivered: "Saved, but Orb didn't get it. Try again.",
	FeedPin:          "Pin", FeedUnpin: "Unpin", FeedMute: "Mute", FeedUnmute: "Unmute",
	FeedFile: "1 file", FeedFilesN: "%d files", FeedMoreFilesN: "+%d more", FeedBlockingN: "%d waiting on you",
	FeedCopied:      "Copied",
	KindDeliverable: "Deliverable", KindBrief: "Brief", KindWatch: "Watch", KindIdea: "Idea", KindGoal: "Goal",
	RankBlocking: "Blocking", RankSpeak: "Worth a look", RankQuiet: "Quiet",
	RoleExecutor: "Executor", RoleReviewer: "Reviewer", RoleWatcher: "Watcher", RoleHuman: "You",

	SessionWorking: "Working", SessionWaiting: "Needs you", SessionIdle: "Done", SessionFailed: "Failed",
	SessionClosed: "Closed", SessionStarting: "Starting",

	AgentReady: "Ready", AgentProbing: "Checking…", AgentNeedsAuth: "Needs sign-in", AgentMissing: "Not installed",
	AgentBroken: "Not working", AgentUnknown: "Not checked", AgentRescan: "Check again",

	GuideMicrophone:     "Find it in the list above and switch it on. Scroll down if the list is long.",
	GuideMicrophoneHost: "Orb runs from this app, so macOS lists it instead: switch it on above.",

	PluginsSkills: "Skills", PluginsConnectors: "Connectors",
	ConnectorsEmpty: "No connectors yet", ConnectorsEmptyDetail: "Ask Orb to connect an app or a service, like Linear or GitHub.",
	ConnectorLocal: "Local", ConnectorRemote: "Remote", ConnectorRemove: "Remove",
	SkillsLearnHint: "A website address or an app", SkillsLearn: "Learn",
	SkillsEmpty: "No skills yet", SkillsEmptyDetail: "Give Orb a website or an app and it turns it into commands it can call.",
	SkillLearning: "Learning…", SkillFailed: "Couldn't learn this", SkillDelete: "Remove",
	SkillKindWeb: "Website", SkillKindApp: "App", SkillKindCLI: "Command",

	TriggersTitle: "Triggers", TriggersLead: "What Orb does on its own, and when.",
	TriggersEmpty: "No triggers yet", TriggersEmptyDetail: "Ask Orb to check something every morning, or to tell you when a task finishes.",
	TriggerByOrb: "Set up by Orb", TriggerNext: "Next %s", TriggerLast: "Last %s", TriggerDelete: "Remove",
	TriggerWhenFinished: "When a task finishes", TriggerWhenWaiting: "When a goal needs you", TriggerWhenFailed: "When a task fails",
	TriggerWatching: "Watching %s", TriggerOff: "Off",

	SettingsTitle: "Settings", SettingsLanguage: "Language", SettingsProactivity: "Speaking up",
	ProactivityQuiet: "Quiet", ProactivityBalanced: "Balanced", ProactivityEager: "Eager",
	ProactivityQuietD: "No spoken updates. You can still ask questions.",
	ProactivityBalD:   "Orb tells you when work finishes or a goal needs you.",
	ProactivityEagerD: "Orb also suggests things it could do and sets up triggers for you to approve.",
	SettingsApproval:  "Agent permissions", ApprovalAsk: "Always ask", ApprovalReads: "Allow reads",
	ApprovalD:         "Allow reads lets agents read, search and fetch on their own; Orb asks you before anything else.",
	SettingsWorkspace: "Default folder", SettingsBrain: "Thinking", BrainDeepSeek: "DeepSeek", BrainDashScope: "Qwen (DashScope)", BrainCompatible: "OpenAI-compatible", BrainLocal: "On this Mac",
	BrainOpenAI: "OpenAI", BrainChatGPT: "ChatGPT (OAuth)", BrainOpenAIAuth: "Authentication", BrainOpenAIAPI: "API key", BrainOpenAIOAuth: "ChatGPT subscription (OAuth)",
	BrainOAuthLead:   "Sign in with your ChatGPT account in the browser. Orb listens briefly on localhost:1455 and stores only the refresh token in Keychain.",
	BrainOAuthSignIn: "Sign in with ChatGPT", BrainOAuthWaiting: "Waiting for browser…",
	BrainAnthropic: "Anthropic", BrainGoogle: "Google Gemini", BrainOpenRouter: "OpenRouter", BrainAnthropicLike: "Anthropic-compatible",
	BrainInUse: "In use", BrainUse: "Use", BrainFromArion: "Set up in Arion", BrainAdd: "Connect a model", BrainKey: "API key",
	BrainModelField: "Model", BrainBaseURL: "Endpoint", BrainConnect: "Connect", BrainChecking: "Checking…", BrainBack: "Back",
	VoicePlay: "Listen", OnbVoiceTitle: "How Orb hears and speaks", OnbChooseOutput: "Choose how replies sound", OnbVoiceLead: "Choose how Orb hears you and reads replies. Cloud services receive audio or text.", OnbVoiceTabLive: "Live chat",
	SettingsVoice: "Voice", SettingsQuiet: "Quiet hours", SettingsHealth: "Status",
	HealthMic: "Microphone", HealthHearing: "Hearing", HealthBrain: "Thinking", HealthVoice: "Voice",
	HealthReady: "Ready", HealthPreparing: "Preparing", HealthNotReady: "Not ready", HealthUnavailable: "Unavailable",
	SettingsAgents: "Hands", LangEnglish: "English", LangChinese: "简体中文",
	SettingsRealtime: "Voice engine", RealtimeCascade: "On this Mac", RealtimeOpenAI: "OpenAI", RealtimeQwen: "Qwen", RealtimeGemini: "Gemini",
	SettingsVisual: "Seeing the screen", VisualOff: "Off", VisualOnDemand: "When asked", VisualLive: "Always",
	VisualOnDemandD:     "Orb looks at the screen only when you ask about it.",
	VisualLiveD:         "Orb keeps a low-rate view of the screen while you talk.",
	SettingsSuggestions: "Starter prompts", SuggestionsHint: "Add a starter prompt", SuggestionsAdd: "Add",
	SuggestionsSave: "Save", SuggestionsRemove: "Remove", SuggestionsReset: "Reset",
	DaemonDown: "Orb's runtime isn't running. Reconnecting…",

	OnbTyping: "Use keyboard", RequestDenied: "Request declined", TaskAwaitReply: "Working. The reply will appear here.", OnbOptions: "More settings", OnbHear: "Listen", OnbSpeak: "Speak",
	OnbContinue: "Continue", OnbBack: "Back", OnbSkip: "Skip", OnbFinish: "Open Orb",
	OnbWelcomeTitle:   "Talk or type to Orb",
	OnbWelcomeLead:    "Choose how to start. With the keyboard, your microphone stays off. You can turn it on later.",
	OnbMicTitle:       "Let Orb hear you",
	OnbHearTitle:      "Let Orb understand you",
	OnbHearLead:       "Orb recognizes speech on this Mac with Qwen3-ASR, Chinese and English mixed.",
	OnbHearDownload:   "Download · %s",
	OnbHearReused:     "Using the speech model Arion already has on this Mac. Nothing to download.",
	OnbHearReady:      "Ready, on this Mac.",
	OnbHearVerifying:  "Checking the download…",
	OnbHearProgress:   "%s of %s",
	OnbHearBackground: "Go on; it keeps downloading.",
	OnbHearRetry:      "Try again",
	OnbMicLead:        "Allow access now. Orb only starts listening once you finish setup and open Home.",
	OnbMicAllow:       "Allow microphone",
	OnbMicGranted:     "Microphone allowed. Continue setup.",
	OnbMicDenied:      "Orb can't hear you. Allow the microphone in System Settings, then come back.",
	OnbMicTry:         "Open System Settings",
	OnbHandsTitle:     "Your agents become Orb's hands",
	OnbHandsLead:      "Orb hands work to these agents and follows it up for you.",
	OnbHandsNone:      "No coding agents found yet. Orb can still talk, watch and remember.",

	OnbBrainTitle:     "How Orb thinks",
	OnbBrainLead:      "Choose a model to answer your questions. You can change it later in Settings.",
	OnbBrainFound:     "Found a DeepSeek key in your keychain",
	OnbProactiveTitle: "How often should Orb speak up?",
	OnbProactiveLead:  "You can change this any time, or just tell Orb.",
	OnbHelloTitle:     "Orb is ready",
	OnbHelloLead:      "Open Home to ask a question. You can always type in the box at the bottom.",

	TimeNow: "now", TimeMinutes: "%dm", TimeHours: "%dh", TimeDays: "%dd",

	MenuOpen: "Open Orb", MenuListen: "Listen", MenuMute: "Stop listening", MenuQuit: "Quit Orb", Close: "Close",
}

var zh = map[Key]string{
	AppName: "Orb",

	NavHome: "Orb", NavModels: "模型", NavPlugins: "插件", NavTriggers: "触发器", NavSettings: "设置",
	AccountTitle: "AstraFoundry 账号", AccountSignIn: "登录", AccountSignOut: "退出登录",
	AccountWaiting: "请在浏览器中完成登录", AccountChecking: "正在恢复登录…", AccountCancel: "取消",
	AccountLocal:   "不登录也能使用全部功能。",
	AccountTimeout: "登录超时，请重试。", AccountExpired: "登录已过期，请重新登录。",
	AccountOffline: "无法连接 AstraFoundry，请检查网络。", AccountFailed: "登录没有完成，请重试。",
	AccountCallbackTitle: "已登录 Orb", AccountCallbackBody: "可以关闭这个页面，回到 Orb。",
	AccountMenu:    "账号与设置",
	BoardMentioned: "刚才提到", BoardRunning: "正在进行", BoardOpenGoals: "打开目标", BoardDecide: "在目标中回答",
	NavFeed: "动态", NavGoals: "目标",

	ModelsTabLLM: "LLM", ModelsTabASR: "ASR", ModelsTabTTS: "TTS", ModelsTabRealtime: "实时语音",
	ModelRecommended: "推荐", ModelFromShared: "已复用本机密钥",
	ModelRegion: "地域", ModelRegionCN: "中国大陆（北京）", ModelRegionIntl: "国际（新加坡）",
	ModelDownload: "下载 · %s", ModelDownloading: "正在下载 %s / %s",
	ModelLocalReady: "本机运行", ModelAddProvider: "连接提供商",
	ModelCascadeTitle: "本机串联", ModelCascadeSub: "使用当前选中的 ASR、LLM 和 TTS",
	ModelMacOSSay: "macOS 系统语音", ModelKokoro: "Kokoro 多语言", ModelVoiceField: "音色",

	GoalActive: "进行中", GoalNeedsYou: "等你处理", GoalWaitingExternal: "等待外部",
	GoalCompleted: "已完成", GoalArchived: "已归档",
	GoalProgress: "已完成 %d/%d", GoalBranches: "分支任务", GoalFollowUpTalk: "对 Orb 说的", GoalNoProject: "未归入项目", GoalNeedYouN: "%d 个等你", GoalInProgressN: "%d 个进行中", GoalFollowUpComment: "来自评论",
	GoalNone: "告诉 Orb 你想完成什么，它会建立目标并拆分任务。", GoalPlanning: "Orb 正在拆分任务",
	GoalWaitsFor: "等%s完成后开始", GoalStuckOn: "暂停：%s没有完成", GoalAttempt: "第 %d 次",
	GoalsWaitingN:   "%d 个目标等你处理",
	GoalPaceWaiting: "等待中", GoalLeft: "预计还需 %s", GoalLeftRough: "粗估还需 %s",
	GoalLeftPace:       "按目前的速度推算：从 Orb 拆分目标至今的用时，按仍未完成的分支折算。",
	GoalLeftSiblings:   "按已完成分支的用时推算。",
	GoalLeftHalfway:    "粗略推算：假设每个进行中的分支已过半。",
	TaskPreparingReply: "正在整理结果", TaskQueued: "排队中", TaskRunning: "进行中", TaskNeedsYou: "等你处理", TaskWaiting: "等待外部",
	TaskDone: "已完成", TaskFailed: "失败", TaskCancelled: "已取消",

	OrbToggleListen: "Orb — 点击开始或停止聆听",
	OrbMicOn:        "正在聆听", OrbMicOff: "未在聆听",
	PhaseOff: "休眠中", PhaseStarting: "唤醒中…", PhaseListening: "正在聆听", PhaseHearing: "正在听你说",
	PhaseThinking: "思考中…", PhaseSpeaking: "正在说话",
	ComposerHint: "在这里输入，按回车发送", ComposerSend: "发送", StopSpeaking: "停下",
	Interrupted:     "已打断",
	GreetingMorning: "早上好", GreetingDay: "下午好", GreetingEvening: "晚上好",
	TalkShortcut: "在任意应用中按 Option + 空格，开始或停止聆听。", TalkAnywhere: "跨应用说话", TalkHere: "和 Orb 说话", TalkUnavailable: "全局快捷键不可用，点这里说话。",
	OnbLocalSpeech: "在本机用 %s 识别语音，用 %s 朗读回答。",
	OnbCloudSpeech: "语音会发给已连接的 %s 识别，回答由本机的 %s 朗读。",
	OnbStartVoice:  "开始聆听", OnbSpeechFailed: "语音设置尚未完成，请检查识别和朗读选项。",
	StageListenHint: "我在听，说完停顿就会发送", TaskOpenReply: "查看回复", TaskElapsed: "已用 %d 秒", StageAsleep: "在下方打字，或点一下 Orb 说话", StageAwake: "说吧，我在听",
	SumWaiting: "%d 个等你", SumWorking: "%d 个进行中", SumDone: "%d 个已完成", SumFailed: "%d 个失败",
	Suggest1: "现在进展怎么样？", Suggest2: "找出这个仓库里的 TODO", Suggest3: "MyGo 仓库发新版本时告诉我",

	FeedTitle: "动态", FeedEmpty: "暂时没有需要你的事", FeedEmptyDetail: "完成的工作、Orb 的提问和你让它盯着的东西，都会出现在这里。",
	FeedDismiss: "忽略", FeedAllow: "允许", FeedDeny: "拒绝",
	FeedOpen: "打开动态详情", FeedRefresh: "刷新",
	FeedAll: "全部", FeedBlocking: "阻塞", FeedDelivered: "交付", FeedWatching: "关注", FeedIdeas: "想法",
	FeedNoneHere: "这个视图里没有内容", FeedPick: "选一条帖子在这里阅读",
	FeedComments: "评论", FeedCommentsN: "%d 条评论", FeedNoComments: "还没有评论",
	FeedOpenPost:    "打开动态",
	FeedCommentHint: "回复 Orb", FeedReply: "回复", FeedAskWaiting: "等你决定", FeedAskExpired: "已不需要", FeedDraft: "草稿",
	FeedAnswered: "已回答", FeedRecommended: "推荐", FeedCopy: "复制",
	FeedFailed:       "没有发送成功，请再试一次。",
	FeedNotDelivered: "已保存，但 Orb 没有收到，请再试一次。",
	FeedPin:          "置顶", FeedUnpin: "取消置顶", FeedMute: "静音", FeedUnmute: "取消静音",
	FeedFile: "1 个文件", FeedFilesN: "%d 个文件", FeedMoreFilesN: "另 %d 个", FeedBlockingN: "%d 件等你处理",
	FeedCopied:      "已复制",
	KindDeliverable: "交付", KindBrief: "简报", KindWatch: "关注", KindIdea: "想法", KindGoal: "目标",
	RankBlocking: "阻塞", RankSpeak: "值得一看", RankQuiet: "安静",
	RoleExecutor: "执行", RoleReviewer: "评审", RoleWatcher: "观察", RoleHuman: "你",

	SessionWorking: "进行中", SessionWaiting: "等你回复", SessionIdle: "已完成", SessionFailed: "失败",
	SessionClosed: "已关闭", SessionStarting: "启动中",

	AgentReady: "可用", AgentProbing: "检查中…", AgentNeedsAuth: "需要登录", AgentMissing: "未安装",
	AgentBroken: "无法使用", AgentUnknown: "未检查", AgentRescan: "重新检查",

	GuideMicrophone:     "在上方列表里找到它并打开开关，列表较长时向下滚动。",
	GuideMicrophoneHost: "Orb 从这个应用启动，macOS 把权限记在它名下：在上方列表里打开它。",

	PluginsSkills: "技能", PluginsConnectors: "连接器",
	ConnectorsEmpty: "还没有连接器", ConnectorsEmptyDetail: "让 Orb 连接一个应用或服务，比如 Linear 或 GitHub。",
	ConnectorLocal: "本地", ConnectorRemote: "远程", ConnectorRemove: "移除",
	SkillsLearnHint: "网址或应用", SkillsLearn: "学习",
	SkillsEmpty: "还没有技能", SkillsEmptyDetail: "给 Orb 一个网站或应用，它会把它变成可以调用的命令。",
	SkillLearning: "学习中…", SkillFailed: "没能学会", SkillDelete: "移除",
	SkillKindWeb: "网站", SkillKindApp: "应用", SkillKindCLI: "命令",

	TriggersTitle: "触发器", TriggersLead: "Orb 会自己做的事，以及什么时候做。",
	TriggersEmpty: "还没有触发器", TriggersEmptyDetail: "让 Orb 每天早上检查点什么，或者在任务完成时告诉你。",
	TriggerByOrb: "Orb 设置的", TriggerNext: "下次 %s", TriggerLast: "上次 %s", TriggerDelete: "移除",
	TriggerWhenFinished: "任务完成时", TriggerWhenWaiting: "目标需要你时", TriggerWhenFailed: "任务失败时",
	TriggerWatching: "关注 %s", TriggerOff: "已关闭",

	SettingsTitle: "设置", SettingsLanguage: "语言", SettingsProactivity: "主动程度",
	ProactivityQuiet: "安静", ProactivityBalanced: "适中", ProactivityEager: "积极",
	ProactivityQuietD: "不主动播报，仍可随时提问。",
	ProactivityBalD:   "工作完成或目标需要你时，Orb 会告诉你。",
	ProactivityEagerD: "Orb 还会提出它能做的事，并设置触发器等你确认。",
	SettingsApproval:  "助手权限", ApprovalAsk: "每次询问", ApprovalReads: "允许读取",
	ApprovalD:         "允许读取：助手可以自行读取、搜索和抓取；其他操作 Orb 都会先问你。",
	SettingsWorkspace: "默认文件夹", SettingsBrain: "思考", BrainDeepSeek: "DeepSeek", BrainDashScope: "通义千问 (百炼)", BrainCompatible: "OpenAI 兼容", BrainLocal: "本机",
	BrainOpenAI: "OpenAI", BrainChatGPT: "ChatGPT (OAuth 订阅)", BrainOpenAIAuth: "连接方式", BrainOpenAIAPI: "API 密钥", BrainOpenAIOAuth: "ChatGPT 订阅 (OAuth)",
	BrainOAuthLead:   "在浏览器中登录你的 ChatGPT 账号。Orb 会临时监听 localhost:1455 接收回调，并仅在钥匙串中保存刷新令牌。",
	BrainOAuthSignIn: "使用 ChatGPT 登录", BrainOAuthWaiting: "等待浏览器完成登录…",
	BrainAnthropic: "Anthropic", BrainGoogle: "Google Gemini", BrainOpenRouter: "OpenRouter", BrainAnthropicLike: "Anthropic 兼容",
	BrainInUse: "正在使用", BrainUse: "使用", BrainFromArion: "Arion 里已配好", BrainAdd: "连接模型", BrainKey: "API 密钥",
	BrainModelField: "模型", BrainBaseURL: "接口地址", BrainConnect: "连接", BrainChecking: "正在检查…", BrainBack: "返回",
	VoicePlay: "试听", OnbVoiceTitle: "Orb 怎么听和说", OnbChooseOutput: "选择朗读声音", OnbVoiceLead: "分别选好怎么听、怎么读。使用云服务时，语音或文字会发给对应服务商。", OnbVoiceTabLive: "实时对话",
	SettingsVoice: "声音", SettingsQuiet: "免打扰时段", SettingsHealth: "状态",
	HealthMic: "麦克风", HealthHearing: "听写", HealthBrain: "思考", HealthVoice: "声音",
	HealthReady: "就绪", HealthPreparing: "准备中", HealthNotReady: "未就绪", HealthUnavailable: "不可用",
	SettingsAgents: "助手", LangEnglish: "English", LangChinese: "简体中文",
	SettingsRealtime: "语音引擎", RealtimeCascade: "本机", RealtimeOpenAI: "OpenAI", RealtimeQwen: "通义", RealtimeGemini: "Gemini",
	SettingsVisual: "看屏幕", VisualOff: "关闭", VisualOnDemand: "问到时", VisualLive: "持续",
	VisualOnDemandD:     "只在你问到屏幕时才看一眼。",
	VisualLiveD:         "通话时以低帧率持续看着屏幕。",
	SettingsSuggestions: "建议提问", SuggestionsHint: "添加一条建议提问", SuggestionsAdd: "添加",
	SuggestionsSave: "保存", SuggestionsRemove: "移除", SuggestionsReset: "恢复默认",
	DaemonDown: "Orb 的后台运行时没有在运行，正在重连…",

	OnbTyping: "只用键盘", RequestDenied: "已拒绝这次请求", TaskAwaitReply: "处理中，结果会自动显示在这里", OnbOptions: "更多设置", OnbHear: "听你说", OnbSpeak: "读出回答",
	OnbContinue: "继续", OnbBack: "返回", OnbSkip: "跳过", OnbFinish: "进入 Orb",
	OnbWelcomeTitle:   "和 Orb 说话，或打字提问",
	OnbWelcomeLead:    "选一种方式开始。只用键盘时，麦克风会保持关闭，之后随时可以打开。",
	OnbMicTitle:       "让 Orb 听见你",
	OnbHearTitle:      "让 Orb 听懂你",
	OnbHearLead:       "Orb 用 Qwen3-ASR 在这台 Mac 上识别语音，中英混说也能听准。",
	OnbHearDownload:   "下载 · %s",
	OnbHearReused:     "已复用本机 Arion 的语音模型，无需下载。",
	OnbHearReady:      "已就绪，在本机运行。",
	OnbHearVerifying:  "正在校验…",
	OnbHearProgress:   "%s / %s",
	OnbHearBackground: "可以继续，下载会在后台完成。",
	OnbHearRetry:      "重试",
	OnbMicLead:        "先允许使用麦克风。完成设置进入主页后，Orb 才会开始听你说话。",
	OnbMicAllow:       "允许使用麦克风",
	OnbMicGranted:     "已允许使用麦克风，请继续设置。",
	OnbMicDenied:      "Orb 听不到你。请在系统设置里允许麦克风，然后回来。",
	OnbMicTry:         "打开系统设置",
	OnbHandsTitle:     "你的助手，就是 Orb 的手",
	OnbHandsLead:      "Orb 会把工作交给这些助手，并替你跟进。",
	OnbHandsNone:      "还没找到编程助手。Orb 依然可以对话、关注和记忆。",

	OnbBrainTitle:     "Orb 用什么思考",
	OnbBrainLead:      "选一个模型来回答你的问题。之后可以在设置里更换。",
	OnbBrainFound:     "在钥匙串里找到了 DeepSeek 密钥",
	OnbProactiveTitle: "Orb 应该多主动？",
	OnbProactiveLead:  "随时可以改，或者直接告诉 Orb。",
	OnbHelloTitle:     "Orb 准备好了",
	OnbHelloLead:      "进入主页后就可以提问。你也可以在底部输入框里打字。",

	TimeNow: "刚刚", TimeMinutes: "%d 分钟", TimeHours: "%d 小时", TimeDays: "%d 天",

	MenuOpen: "打开 Orb", MenuListen: "开始聆听", MenuMute: "停止聆听", MenuQuit: "退出 Orb", Close: "关闭",
}
