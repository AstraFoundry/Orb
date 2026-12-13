package proactive

import (
	"fmt"
	"strings"
	"time"

	"orb.local/core/domain"
)

// Recurrence follows qwen-audio-agent's task/recurrence.mjs.
type Recurrence string

const (
	Once     Recurrence = "once"
	Daily    Recurrence = "daily"
	Weekly   Recurrence = "weekly"
	Weekdays Recurrence = "weekdays"
)

func nextFire(rule Rule, after time.Time, first bool) (time.Time, error) {
	loc := time.Local
	if rule.TimeZone != "" {
		var err error
		loc, err = time.LoadLocation(rule.TimeZone)
		if err != nil {
			return time.Time{}, fmt.Errorf("load trigger time zone: %w", err)
		}
	}
	switch rule.Trigger.Kind {
	case domain.TriggerSchedule:
		if every, ok := parseInterval(rule.Trigger.Spec); ok {
			if every < time.Minute {
				return time.Time{}, fmt.Errorf("an interval is at least a minute")
			}
			return after.Add(every), nil
		}
		return nextCron(rule.Trigger.Spec, after.In(loc))
	case domain.TriggerReminder:
		start, err := time.Parse(time.RFC3339Nano, rule.Trigger.Spec)
		if err != nil {
			return time.Time{}, fmt.Errorf("parse reminder time: %w", err)
		}
		switch rule.Repeat {
		case "", Once:
			if first {
				return start, nil
			}
			return time.Time{}, nil
		case Daily, Weekly, Weekdays:
			if rule.TimeZone == "" {
				loc = start.Location()
			}
			if first && !start.After(after) && (rule.Trigger.LastFired.IsZero() || rule.Trigger.LastFired.Before(start)) {
				return start, nil
			}
			return nextOccurrence(start, after, loc, rule.Repeat)
		default:
			return time.Time{}, fmt.Errorf("invalid reminder recurrence %q", rule.Repeat)
		}
	}
	return time.Time{}, nil
}

// parseInterval reads a plugin interval stored as a schedule spec:
// "every 15m". A cron spec does not match.
func parseInterval(spec string) (time.Duration, bool) {
	spec = strings.TrimSpace(spec)
	rest, ok := strings.CutPrefix(spec, "every ")
	if !ok {
		return 0, false
	}
	d, err := time.ParseDuration(strings.TrimSpace(rest))
	if err != nil || d <= 0 {
		return 0, false
	}
	return d, true
}

func nextOccurrence(start, after time.Time, loc *time.Location, repeat Recurrence) (time.Time, error) {
	start, after = start.In(loc), after.In(loc)
	wallStart, wallAfter := wallTime(start), wallTime(after)
	step := 1
	if repeat == Weekly {
		step = 7
	}
	dayDiff := wallAfter.Truncate(24*time.Hour).Unix()/86400 - wallStart.Truncate(24*time.Hour).Unix()/86400
	days := 0
	if !start.After(after) {
		days = max(step, (int(dayDiff)+step-1)/step*step)
	}
	for range 8 {
		wanted := wallStart.AddDate(0, 0, days)
		if repeat != Weekdays || (wanted.Weekday() != time.Saturday && wanted.Weekday() != time.Sunday) {
			if candidate := resolveWall(wanted, loc); candidate.After(after) {
				return candidate, nil
			}
		}
		days += step
	}
	return time.Time{}, fmt.Errorf("no next reminder occurrence")
}

func wallTime(at time.Time) time.Time {
	return time.Date(at.Year(), at.Month(), at.Day(), at.Hour(), at.Minute(), at.Second(), at.Nanosecond(), time.UTC)
}

// Choose the first occurrence in a repeated hour and advance by the size of
// the gap for a skipped hour, as in qwen-audio-agent's zonedPartsToEpoch.
func resolveWall(wanted time.Time, loc *time.Location) time.Time {
	var exact, later, laterWall time.Time
	for offset := -72; offset <= 72; offset++ {
		_, seconds := wanted.Add(time.Duration(offset) * time.Hour).In(loc).Zone()
		candidate := wanted.Add(-time.Duration(seconds) * time.Second).In(loc)
		actual := wallTime(candidate)
		switch {
		case actual.Equal(wanted) && (exact.IsZero() || candidate.Before(exact)):
			exact = candidate
		case actual.After(wanted) && (later.IsZero() || actual.Before(laterWall) ||
			(actual.Equal(laterWall) && candidate.Before(later))):
			later, laterWall = candidate, actual
		}
	}
	if exact.IsZero() {
		return later
	}
	return exact
}

func sessionSpec(spec string) (event, agent string, err error) {
	parts := strings.FieldsFunc(strings.ToLower(spec), func(r rune) bool {
		return strings.ContainsRune(" :@/\t\r\n", r)
	})
	if len(parts) < 1 || len(parts) > 2 {
		return "", "", fmt.Errorf("session trigger needs an event and optional agent")
	}
	switch parts[0] {
	case "finished", "waiting", "failed":
	default:
		return "", "", fmt.Errorf("invalid session event %q", parts[0])
	}
	if len(parts) == 2 {
		agent = parts[1]
	}
	return parts[0], agent, nil
}
