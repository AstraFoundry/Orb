package realtime

import (
	"context"
	"time"
	"unicode"
)

// Barge-in outcomes aligned with Grok 1.7 voice telemetry.
const (
	OutcomeBargedIn     = "dropped_caller_barged_in" // caller speech replaced in-flight playback
	OutcomeCallerHolds  = "dropped_caller_holds"     // caller still holds the floor, so a line is dropped
	OutcomeAnsweredLive = "dropped_answered_live"    // a live reply already covered the queued line
	OutcomeCarriedLive  = "carried_by_live_response" // playback survived a backchannel or a short blip
)

const (
	defaultBargeWindow    = 200 * time.Millisecond
	defaultQuietAfterTurn = 800 * time.Millisecond
)

// ArbitrationPolicy configures full-duplex barge-in. The zero value preserves
// immediate SpeechStarted interruption. QuietAfterTurn of zero still uses the
// historical 800ms quiet window.
type ArbitrationPolicy struct {
	MinBargeInDuration time.Duration
	BackchannelGuard   bool
	QuietAfterTurn     time.Duration
}

// DefaultArbitrationPolicy ducks playback while the speaker takes the floor.
// A provider can identify a passive acknowledgement in any language.
func DefaultArbitrationPolicy() ArbitrationPolicy {
	return ArbitrationPolicy{
		MinBargeInDuration: defaultBargeWindow,
		BackchannelGuard:   true,
		QuietAfterTurn:     defaultQuietAfterTurn,
	}
}

// Enabled reports whether speech onset should open a provisional hold
// instead of flushing playback immediately.
func (p ArbitrationPolicy) Enabled() bool {
	return p.BackchannelGuard || p.MinBargeInDuration > 0
}

// Window is how long a speech onset may stay provisional. A backchannel
// guard with no explicit duration uses 200ms.
func (p ArbitrationPolicy) Window() time.Duration {
	if p.MinBargeInDuration > 0 {
		return p.MinBargeInDuration
	}
	if p.BackchannelGuard {
		return defaultBargeWindow
	}
	return 0
}

// QuietAfter is how long non-urgent speech waits after the user or Orb
// finishes a turn. Zero keeps the historical 800ms window.
func (p ArbitrationPolicy) QuietAfter() time.Duration {
	if p.QuietAfterTurn > 0 {
		return p.QuietAfterTurn
	}
	return defaultQuietAfterTurn
}

// SilenceAction is the proactive-speech choice.
type SilenceAction string

const (
	Speak      SilenceAction = "speak"
	StaySilent SilenceAction = "stay_silent"
)

// Reasons returned by StaySilentPlan.
const (
	ReasonUserSpeaking   = "user_speaking"
	ReasonInputSuspended = "input_suspended"
	ReasonUrgent         = "urgent"
	ReasonQuietHours     = "quiet_hours"
	ReasonTheyJustTalked = "they_just_talked"
	ReasonAlreadySpoke   = "already_spoke"
	ReasonNewsOwed       = "news_owed"
	ReasonReceiptOwed    = "receipt_owed"
	ReasonClear          = "clear"
)

// TurnSignals is the input to the silence plan. Urgent lines still speak
// unless the user is talking or input is suspended.
type TurnSignals struct {
	TheyJustTalked       bool
	NewsOwed             bool
	ReceiptOwed          bool
	AlreadySpokeThisTurn bool
	QuietHours           bool
	Urgent               bool
	UserSpeaking         bool
	InputSuspended       bool
}

// SilenceDecision is whether Orb should speak and why.
type SilenceDecision struct {
	Action SilenceAction
	Reason string
}

// StaySilentPlan decides whether a proactive line may start. Urgent
// permission asks still speak unless the user is actively talking or input
// is suspended. Other lines yield during the quiet window, quiet hours, or
// after Orb already spoke this turn without new news or a receipt owed.
func StaySilentPlan(s TurnSignals) SilenceDecision {
	switch {
	case s.UserSpeaking:
		return SilenceDecision{Action: StaySilent, Reason: ReasonUserSpeaking}
	case s.InputSuspended:
		return SilenceDecision{Action: StaySilent, Reason: ReasonInputSuspended}
	case s.Urgent:
		return SilenceDecision{Action: Speak, Reason: ReasonUrgent}
	case s.QuietHours:
		return SilenceDecision{Action: StaySilent, Reason: ReasonQuietHours}
	case s.TheyJustTalked:
		return SilenceDecision{Action: StaySilent, Reason: ReasonTheyJustTalked}
	case s.AlreadySpokeThisTurn && !s.NewsOwed && !s.ReceiptOwed:
		return SilenceDecision{Action: StaySilent, Reason: ReasonAlreadySpoke}
	case s.NewsOwed:
		return SilenceDecision{Action: Speak, Reason: ReasonNewsOwed}
	case s.ReceiptOwed:
		return SilenceDecision{Action: Speak, Reason: ReasonReceiptOwed}
	default:
		return SilenceDecision{Action: Speak, Reason: ReasonClear}
	}
}

// BargeInMetric is one resolved provisional barge-in.
type BargeInMetric struct {
	Outcome     string
	Overlap     time.Duration
	Interrupted bool
	Backchannel bool
}

// TurnArbitrator applies ArbitrationPolicy to one live playback. The runtime
// owns the hold; the zero value does not arm one.
type TurnArbitrator struct {
	Policy ArbitrationPolicy
	hold   *bargeHold
}

type bargeHold struct {
	grace         time.Duration
	tracksSustain bool
	at            time.Time
	responseID    string
	deliveryID    string
	decision      *overlapDecision
	backchannel   bool
}

type bargeEffect struct {
	responseID string
	deliveryID string
	metric     BargeInMetric
}

// begin opens a provisional hold. A second call while one is open is ignored.
func (a *TurnArbitrator) begin(now time.Time, responseID, deliveryID string) bool {
	if a.hold != nil {
		return false
	}
	a.hold = &bargeHold{at: now, responseID: responseID, deliveryID: deliveryID}
	return true
}

func (a *TurnArbitrator) holding() bool { return a.hold != nil }

func (a *TurnArbitrator) disarm() {
	if a.hold != nil && a.hold.decision != nil {
		a.hold.decision.cancel()
		a.hold.decision.final.accept <- false
	}
	a.hold = nil
}

// HasSpeechText suppresses empty and punctuation-only recognition results
// without assigning a meaning to the speaker's words.
func HasSpeechText(text string) bool {
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsSymbol(r) {
			return true
		}
	}
	return false
}

// The final belongs to exactly one playback hold. Dropping the hold also
// rejects its pending transcript. A late verdict has no independent owner.
type overlapDecision struct {
	final    Event
	deadline time.Time
	cancel   context.CancelFunc
	passive  chan bool
}

// Recognition is optional. A final with no acknowledgement decision
// always gets the floor. An interim transcript never authorizes input.
type overlapClassifier interface {
	ClassifyOverlap(context.Context, string) bool
}

// observeStop carries only brief noise and confirmed listener responses.
func (a *TurnArbitrator) observeStop(now time.Time) (effect bargeEffect, commit bool, ok bool) {
	h := a.hold
	if h == nil {
		return bargeEffect{}, false, false
	}
	elapsed := now.Sub(h.at)
	if h.backchannel || elapsed < a.Policy.Window() {
		return a.carry(now), false, true
	}
	return a.commit(now), true, true
}

// observeDeadline commits when the window elapsed and the caller has not
// been classified as a backchannel. Backchannels wait for speech to stop.
func (a *TurnArbitrator) observeDeadline(now time.Time) (bargeEffect, bool) {
	h := a.hold
	if h == nil || now.Sub(h.at) < a.Policy.Window() {
		return bargeEffect{}, false
	}
	if h.backchannel {
		return bargeEffect{}, false
	}
	return a.commit(now), true
}

func (a *TurnArbitrator) carry(now time.Time) bargeEffect {
	h := a.hold
	a.disarm()
	return bargeEffect{
		responseID: h.responseID,
		deliveryID: h.deliveryID,
		metric: BargeInMetric{
			Outcome:     OutcomeCarriedLive,
			Overlap:     nonNegative(now.Sub(h.at)),
			Interrupted: false,
			Backchannel: h.backchannel,
		},
	}
}

func (a *TurnArbitrator) commit(now time.Time) bargeEffect {
	h := a.hold
	a.disarm()
	return bargeEffect{
		responseID: h.responseID,
		deliveryID: h.deliveryID,
		metric: BargeInMetric{
			Outcome:     OutcomeBargedIn,
			Overlap:     nonNegative(now.Sub(h.at)),
			Interrupted: true,
			Backchannel: false,
		},
	}
}

func nonNegative(d time.Duration) time.Duration {
	if d < 0 {
		return 0
	}
	return d
}
