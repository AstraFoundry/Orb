package domain

import "time"

// FeedKind classifies an item Orb pushes to the user's feed.
type FeedKind string

const (
	// FeedSessionDone: a mounted agent finished a task.
	FeedSessionDone FeedKind = "session-done"
	// FeedNeedsYou: something waits on the user (a permission, a question).
	FeedNeedsYou FeedKind = "needs-you"
	// FeedBrief: Orb's digest (morning brief, end of day).
	FeedBrief FeedKind = "brief"
	// FeedWatch: a watched page, repository or file changed.
	FeedWatch FeedKind = "watch"
	// FeedSuggestion: Orb proposes something it could do or set up.
	FeedSuggestion FeedKind = "suggestion"
	// FeedLearned: Orb learned a skill or borrowed configuration.
	FeedLearned FeedKind = "learned"
)

// FeedID identifies a feed item.
type FeedID string

// FeedActionKind says what a feed action does when chosen.
type FeedActionKind string

const (
	FeedOpenSession FeedActionKind = "open-session" // Ref is a SessionID
	FeedApprove     FeedActionKind = "approve"      // Ref is a SessionID; Option an option ID
	FeedReject      FeedActionKind = "reject"
	FeedAccept      FeedActionKind = "accept"   // accept a suggestion: Orb carries it out
	FeedOpenURL     FeedActionKind = "open-url" // Ref is a URL
	FeedAsk         FeedActionKind = "ask"      // Ref is text Orb is asked, as if spoken
	// FeedPluginOn turns on a proposed plugin generation and grants the
	// permissions its card listed (ADR 031). Ref is a PluginID; Option the
	// generation number.
	FeedPluginOn FeedActionKind = "plugin-on"
)

// FeedAction is a button on a feed item.
type FeedAction struct {
	ID     string
	Label  string
	Kind   FeedActionKind
	Ref    string
	Option string
	// Primary marks the one action the card leads with.
	Primary bool
}

// FeedItem is one card in Orb's proactive feed.
type FeedItem struct {
	ID    FeedID
	Kind  FeedKind
	Title string
	// Body is short Markdown: the substance, not a restatement of the title.
	Body string
	// Source names where it came from ("Codex", "Daily brief", "github.com/…").
	Source string
	// SessionID, TriggerID or SkillID it refers to, when it refers to one.
	SessionID SessionID
	TriggerID TriggerID
	SkillID   SkillID
	// Plugin is the plugin a proposal or a permission ask is about.
	Plugin  PluginID
	Actions []FeedAction
	// Spoken is set when Orb already said it aloud.
	Spoken bool
	// Urgent items interrupt silence: Orb may speak them unprompted.
	Urgent    bool
	CreatedAt time.Time
	// ResolvedAt is set once acted on or dismissed; resolved items leave the feed.
	ResolvedAt time.Time
}

// TriggerID identifies a trigger.
type TriggerID string

// TriggerKind is what fires a trigger.
type TriggerKind string

const (
	// TriggerSchedule fires on a cron-like schedule (Spec: "0 9 * * 1-5").
	TriggerSchedule TriggerKind = "schedule"
	// TriggerSession fires on a session event (Spec: "finished", "waiting", "failed"; optional agent).
	TriggerSession TriggerKind = "session"
	// TriggerWatchURL fires when a page's content changes (Spec: URL; polled).
	TriggerWatchURL TriggerKind = "watch-url"
	// TriggerWatchPath fires when files under a path change (Spec: path).
	TriggerWatchPath TriggerKind = "watch-path"
	// TriggerMonitorScreen fires when a visual condition holds on screen (Spec: the condition).
	TriggerMonitorScreen TriggerKind = "monitor-screen"
	// TriggerMonitorAudio fires when an audio condition holds (Spec: the condition).
	TriggerMonitorAudio TriggerKind = "monitor-audio"
	// TriggerReminder fires once at a time (Spec: RFC 3339 time).
	TriggerReminder TriggerKind = "reminder"
)

// Trigger is an automation: when it fires, Orb carries out Instruction.
type Trigger struct {
	ID   TriggerID
	Name string
	Kind TriggerKind
	Spec string
	// Instruction is what Orb does, in natural language, as if the user said it.
	Instruction string
	// ByOrb is set when Orb configured the trigger itself.
	ByOrb     bool
	Enabled   bool
	LastFired time.Time
	NextFire  time.Time
	// LastOutcome is a one-line result of the last run.
	LastOutcome string
	CreatedAt   time.Time
}

// SkillID identifies a skill.
type SkillID string

// SkillKind is what a skill drives.
type SkillKind string

const (
	// SkillWeb drives a website through the user's browser session.
	SkillWeb SkillKind = "web"
	// SkillApp drives a desktop (Electron) app through its debugging port.
	SkillApp SkillKind = "app"
	// SkillCLI wraps a command-line tool.
	SkillCLI SkillKind = "cli"
	// SkillBorrowed came from another agent's skills directory.
	SkillBorrowed SkillKind = "borrowed"
	// SkillDocument is a SKILL.md procedure Orb keeps and can revise.
	// The self-evolving skill is one of these. It is not a command wrapper.
	SkillDocument SkillKind = "document"
)

// SkillStatus is where a skill stands.
type SkillStatus string

const (
	SkillLearning SkillStatus = "learning" // Orb is exploring the target and writing commands
	SkillReady    SkillStatus = "ready"
	SkillFailed   SkillStatus = "failed"
)

// SkillCommand is one operation a skill offers ("search", "unread", "send").
type SkillCommand struct {
	Name        string
	Description string
	// Args are named parameters, in order.
	Args []string
}

// Skill is a capability Orb learned or borrowed and can call by name.
type Skill struct {
	ID          SkillID
	Name        string
	Kind        SkillKind
	Description string
	// Target is the URL, app bundle path or command it drives.
	Target   string
	Commands []SkillCommand
	// Origin names where a borrowed skill came from ("Claude Code").
	Origin  string
	Status  SkillStatus
	Problem string
	// Path is where its definition lives on disk.
	Path      string
	UsedAt    time.Time
	CreatedAt time.Time
}

// FactID identifies a remembered fact.
type FactID string

// Fact is something Orb remembers about the user or their work.
type Fact struct {
	ID     FactID
	Text   string
	Source string
	At     time.Time
}
