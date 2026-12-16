package realtime

import (
	"strings"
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

// DefaultArbitrationPolicy ducks playback, waits 200ms, and lets bilingual
// backchannels carry the response that is already playing.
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
	text          string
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

func (a *TurnArbitrator) disarm() { a.hold = nil }

// observeTranscript commits immediately when the words are a real utterance.
// A backchannel keeps the hold open. Empty or punctuation-only text is ignored.
func (a *TurnArbitrator) observeTranscript(text string, now time.Time) (bargeEffect, bool) {
	if a.hold == nil {
		return bargeEffect{}, false
	}
	empty, back := utteranceClass(text)
	if empty {
		return bargeEffect{}, false
	}
	a.hold.text = text
	if back {
		a.hold.backchannel = true
		return bargeEffect{}, false
	}
	a.hold.backchannel = false
	return a.commit(now), true
}

// observeStop carries playback when the onset was a blip or a backchannel.
// Speech that already crossed the window without a backchannel commits.
func (a *TurnArbitrator) observeStop(now time.Time) (effect bargeEffect, commit bool, ok bool) {
	h := a.hold
	if h == nil {
		return bargeEffect{}, false, false
	}
	elapsed := now.Sub(h.at)
	empty, back := utteranceClass(h.text)
	if h.backchannel {
		back = true
	}
	window := a.Policy.Window()
	if back || (empty && elapsed < window) {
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
	_, back := utteranceClass(h.text)
	if h.backchannel || back {
		return bargeEffect{}, false
	}
	return a.commit(now), true
}

func (a *TurnArbitrator) carry(now time.Time) bargeEffect {
	h := a.hold
	a.hold = nil
	_, back := utteranceClass(h.text)
	if h.backchannel {
		back = true
	}
	return bargeEffect{
		responseID: h.responseID,
		deliveryID: h.deliveryID,
		metric: BargeInMetric{
			Outcome:     OutcomeCarriedLive,
			Overlap:     nonNegative(now.Sub(h.at)),
			Interrupted: false,
			Backchannel: back,
		},
	}
}

func (a *TurnArbitrator) commit(now time.Time) bargeEffect {
	h := a.hold
	a.hold = nil
	_, back := utteranceClass(h.text)
	return bargeEffect{
		responseID: h.responseID,
		deliveryID: h.deliveryID,
		metric: BargeInMetric{
			Outcome:     OutcomeBargedIn,
			Overlap:     nonNegative(now.Sub(h.at)),
			Interrupted: true,
			Backchannel: back && h.backchannel,
		},
	}
}

func nonNegative(d time.Duration) time.Duration {
	if d < 0 {
		return 0
	}
	return d
}

// IsBackchannel reports whether text is only a short acknowledgement.
// Empty text and real commands are not backchannels. Trailing punctuation
// and surrounding whitespace are ignored.
func IsBackchannel(text string) bool {
	_, back := utteranceClass(text)
	return back
}

func utteranceClass(text string) (empty, back bool) {
	normalized := normalizeUtterance(text)
	if normalized == "" {
		return true, false
	}
	return false, isBackchannelPhrase(normalized)
}

func isBackchannelPhrase(normalized string) bool {
	if backchannelWord[normalized] || normalized == "o k" || normalized == "o.k" || normalized == "o. k" {
		return true
	}
	parts := strings.Fields(normalized)
	if len(parts) == 0 || len(parts) > 3 {
		return false
	}
	for _, part := range parts {
		if !backchannelWord[part] {
			return false
		}
	}
	return true
}

func normalizeUtterance(text string) string {
	text = strings.ToLower(strings.TrimSpace(text))
	text = strings.TrimFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r)
	})
	text = strings.Map(func(r rune) rune {
		switch r {
		case '-', '‐', '‑', '–', '—', '−':
			return ' '
		default:
			return r
		}
	}, text)
	return strings.Join(strings.Fields(text), " ")
}

// backchannelWord lists short acknowledgements. "uh" and "huh" exist so
// "uh-huh" survives hyphen folding. "yes" is intentionally absent: it can
// answer a permission question.
var backchannelWord = map[string]bool{
	"嗯": true, "嗯嗯": true, "哦": true, "啊": true, "啊哼": true, "嗯哼": true, "啊哈": true, "嗯哈": true,
	"好的": true, "行": true, "对": true,
	"mm": true, "mmm": true, "mhm": true,
	"uh": true, "huh": true, "uhhuh": true, "aha": true,
	"yeah": true, "ok": true, "okay": true,
}

// IsBackchannelPartial covers unfinished acknowledgments. Never classify
// a final affirmative answer based solely on this prefix.
func IsBackchannelPartial(text string) bool {
	return normalizeUtterance(text) == "好" || IsBackchannel(text)
}
