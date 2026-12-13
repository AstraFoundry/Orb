package plugin

import (
	"fmt"
	"time"

	"orb.local/core/domain"
)

// ProposalsPerDay is how many changes Orb may propose on its own initiative.
const ProposalsPerDay = 3

// Proposal is one call to propose a draft.
type Proposal struct {
	Initiative    bool
	Proactive     bool
	UserAsked     bool
	NewPlugin     bool
	NewPermission bool
	// Passed is true when the eval gate accepted the candidate.
	Passed bool
	// Evidence is why this change is proposed. A Not now blocks the same
	// evidence until it changes.
	Evidence         string
	DeclinedEvidence string
	Mode             domain.SelfImprove
	// ProposalsToday counts initiative proposals already made today.
	ProposalsToday int
}

// ProposalDecision is what the host does with a candidate.
type ProposalDecision int

const (
	ProposalRefuse ProposalDecision = iota
	ProposalAsk
	ProposalShip
)

// Decide applies the self-improvement policy table. A proactive turn never
// proposes. auto ships only a passing change of an existing plugin that
// asks for nothing new.
func Decide(p Proposal) (ProposalDecision, string) {
	if p.Proactive {
		return ProposalRefuse, "A proactive turn can draft, and does not propose."
	}
	if p.DeclinedEvidence != "" && p.DeclinedEvidence == p.Evidence {
		return ProposalRefuse, "That change was declined, and the evidence has not changed."
	}
	if p.Initiative && !p.UserAsked && p.Mode == domain.SelfImproveOff {
		return ProposalRefuse, "Self-improvement is off, so Orb does not propose this."
	}
	if p.Initiative && !p.UserAsked && p.ProposalsToday >= ProposalsPerDay {
		return ProposalRefuse, "Orb has already proposed three changes today."
	}
	if !p.Passed {
		return ProposalRefuse, "The evals did not accept this change."
	}
	if p.NewPlugin || p.NewPermission {
		return ProposalAsk, ""
	}
	if p.Mode == domain.SelfImproveAuto && (p.UserAsked || p.Initiative) {
		return ProposalShip, ""
	}
	return ProposalAsk, ""
}

// WatchFor and WatchTurns are the watch window: the longer of the two.
const (
	WatchFor     = 24 * time.Hour
	WatchTurns   = 30
	WatchSamples = 10
	// WatchWorse is the fraction a target signal may worsen before rollback.
	WatchWorse = 0.20
)

// SignalDir is whether a lower value, a higher value, or a value closer to
// Target is better.
type SignalDir int

const (
	LowerBetter  SignalDir = -1
	HigherBetter SignalDir = 1
	CloserBetter SignalDir = 0
)

// Regressed reports a change of more than WatchWorse for the worse.
// baseline and current are the signal. target is used when dir is closer.
func Regressed(baseline, current, target float64, dir SignalDir) bool {
	switch dir {
	case HigherBetter:
		if baseline <= 0 {
			return false
		}
		return current < baseline*(1-WatchWorse)
	case CloserBetter:
		base := abs(baseline - target)
		next := abs(current - target)
		if base == 0 {
			return next > 0
		}
		return next > base*(1+WatchWorse)
	default:
		if baseline <= 0 {
			return current > 0
		}
		return current > baseline*(1+WatchWorse)
	}
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// SignalDirection is the better-direction of a watch signal.
func SignalDirection(name string) (SignalDir, bool) {
	switch name {
	case "correction_rate", "barge_in_rate", "time_to_first_audio", "plugin_health":
		return LowerBetter, true
	case "tool_call_validity", "branch_success", "surface_check":
		return HigherBetter, true
	case "reply_length":
		return CloserBetter, true
	default:
		return LowerBetter, false
	}
}

// WindowOpen reports whether the watch is still running. It stays open
// until both 24 hours and WatchTurns have passed, whichever is longer.
func WindowOpen(started, now time.Time, turns int) bool {
	if now.Sub(started) < WatchFor {
		return true
	}
	return turns < WatchTurns
}

// FormatScoreLine is the one-line eval note the Feed and history show.
func FormatScoreLine(passed, total, baseline int, note string) string {
	line := fmt.Sprintf("%d/%d cases", passed, total)
	if baseline >= 0 && passed != baseline {
		line = fmt.Sprintf("%s; was %d/%d", line, baseline, total)
	}
	if note != "" {
		line += "; " + note
	}
	return line
}
