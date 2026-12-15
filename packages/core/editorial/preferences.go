package editorial

import (
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Instructions are a single Markdown document. Typed bullets are deterministic.
// Ordinary prose is editorial guidance, never an access grant or a hard filter.
type Rule struct {
	Kind  string    `json:"kind"`
	Value string    `json:"value"`
	Until time.Time `json:"until,omitzero"`
}

type Plan struct {
	Rules   []Rule    `json:"rules"`
	Expires time.Time `json:"expires,omitzero"`
}

func Compile(markdown string, now time.Time) (Plan, error) {
	var plan Plan
	if !utf8.ValidString(markdown) || len(markdown) > 8192 || strings.ContainsRune(markdown, 0) {
		return plan, ErrInvalid
	}
	for _, line := range strings.Split(markdown, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "# ") {
			continue
		}
		if len(plan.Rules) >= 48 || len(line) > 1024 {
			return Plan{}, ErrInvalid
		}
		rule := Rule{Kind: "cover", Value: line}
		if strings.HasPrefix(line, "- ") {
			kind, value, typed := strings.Cut(line[2:], ":")
			if typed {
				switch kind {
				case "focus", "only", "exclude", "less", "source", "cover", "language", "style", "depth", "visual", "layout":
				default:
					return Plan{}, ErrInvalid
				}
				rule.Kind = kind
				rule.Value = strings.TrimSpace(value)
			}
		}
		value, until, hasExpiry := strings.Cut(rule.Value, " | until=")
		rule.Value = strings.TrimSpace(value)
		if rule.Value == "" {
			return Plan{}, ErrInvalid
		}
		if hasExpiry {
			at, err := time.Parse(time.RFC3339, until)
			if err != nil || at.IsZero() {
				return Plan{}, ErrInvalid
			}
			if !at.After(now) {
				continue
			}
			rule.Until = at.UTC()
			if plan.Expires.IsZero() || at.Before(plan.Expires) {
				plan.Expires = at.UTC()
			}
		}
		// Later matching rules win. Temporary overrides reveal earlier rules on expiry.
		plan.Rules = slices.DeleteFunc(plan.Rules, func(old Rule) bool {
			switch rule.Kind {
			case "language", "depth", "layout":
				return old.Kind == rule.Kind
			case "focus", "less":
				return (old.Kind == "focus" || old.Kind == "less") && strings.EqualFold(old.Value, rule.Value)
			}
			return old.Kind == rule.Kind && strings.EqualFold(old.Value, rule.Value)
		})
		plan.Rules = append(plan.Rules, rule)
	}
	return plan, nil
}

// SelectionKey changes only when the set of possible subjects changes.
func (p Profile) SelectionKey(plan Plan) string {
	parts := []string{"reader-v2"}
	for _, list := range [][]string{p.Interests, p.MutedTopics} {
		parts = append(parts, "")
		parts = append(parts, list...)
	}
	for _, r := range plan.Rules {
		switch r.Kind {
		case "focus", "only", "exclude", "less", "source", "cover":
			parts = append(parts, r.Kind, r.Value)
		}
	}
	return Key(strings.Join(parts, "\x00"))
}

func (p Plan) Match(st Story) (allowed, focus, less bool) {
	text := strings.ToLower(st.Topic + " " + st.Title + " " + st.Summary)
	var only, hit bool
	for _, r := range p.Rules {
		switch r.Kind {
		case "source":
			focus = focus || st.Source == r.Value
		case "focus":
			focus = focus || matchesInterest(text, r.Value)
		case "less":
			less = less || matchesInterest(text, r.Value)
		case "only":
			only = true
			hit = hit || matchesInterest(text, r.Value)
		case "exclude":
			if matchesInterest(text, r.Value) {
				return false, false, false
			}
		}
	}
	return !only || hit, focus || hit, less
}

const VoteLifetime = 7 * 24 * time.Hour

type Signal struct {
	ID       string    `json:"id"`
	Revision int64     `json:"revision"`
	Kind     string    `json:"kind"`
	Value    string    `json:"value"`
	Weight   float64   `json:"weight"`
	Expires  time.Time `json:"expires"`
}

type Affinity struct {
	Topic   map[string]float64
	Source  map[string]float64
	Signals []Signal
}

func clamp(n float64) float64 { return max(-0.9, min(0.9, n)) }

// Learn derives cross-story effects from the effective vote only. Unknown
// timestamps on legacy votes never become evidence of a new preference.
func Learn(p Profile, all []Story, now time.Time) Affinity {
	a := Affinity{Topic: map[string]float64{}, Source: map[string]float64{}}
	for _, s := range all {
		f := s.Feedback
		if f.Vote == 0 || f.VotedAt.IsZero() || !p.Visible(s) || now.Sub(f.VotedAt) > VoteLifetime {
			continue
		}
		weight := float64(f.Vote) * 0.6 * math.Exp2(-max(0, now.Sub(f.VotedAt).Hours())/72)
		kind, value := "topic", s.Topic
		switch f.Reason {
		case "duplicate", "evidence":
			continue
		case "source":
			kind, value = "source", s.Source
		}
		if value == "" {
			continue
		}
		a.Signals = append(a.Signals, Signal{s.ID, f.Revision, kind, value, weight, f.VotedAt.Add(VoteLifetime)})
	}
	slices.SortFunc(a.Signals, func(x, y Signal) int {
		if c := y.Expires.Compare(x.Expires); c != 0 {
			return c
		}
		return strings.Compare(x.ID, y.ID)
	})
	for _, s := range a.Signals {
		if s.Kind == "source" {
			a.Source[s.Value] += s.Weight
		} else {
			a.Topic[strings.ToLower(s.Value)] += s.Weight
		}
	}
	for _, m := range []map[string]float64{a.Topic, a.Source} {
		for k, v := range m {
			m[k] = clamp(v)
		}
	}
	return a
}

type Edition struct {
	Checked time.Time `json:"checked,omitzero"`
	Next    time.Time `json:"next,omitzero"`
	Outcome string    `json:"outcome,omitempty"`
}

// Edit keeps only previous instructions. Neither undo nor client-supplied
// history can restore grants, votes or notification settings.
func (p Profile) Edit(next Profile, reset bool) (Profile, error) {
	if p.Revision != next.Revision {
		return p, ErrConflict
	}
	if reset {
		next = Defaults()
	} else {
		next.History = p.History
		switch next.Action {
		case "", "refresh":
			if p.Instructions != next.Instructions {
				next.History = append([]string{p.Instructions}, p.History[:min(2, len(p.History))]...)
			}
		case "undo", "forget":
			action := next.Action
			next = p
			if action == "undo" {
				if len(p.History) == 0 {
					return p, ErrInvalid
				}
				next.Instructions, next.History = p.History[0], p.History[1:]
			} else {
				next.Instructions = ""
				next.History = nil
			}
		default:
			return p, ErrInvalid
		}
	}
	next.Action = ""
	if !next.Valid() {
		return p, ErrInvalid
	}
	next.Revision = p.Revision + 1
	return next, nil
}

// Snapshot is captured before any network activity.
type Snapshot struct {
	Profile Profile
	Plan    Plan
	Stories []Story
	At      time.Time
}

func (s Snapshot) Current(p Profile, now time.Time) bool {
	return p.Revision == s.Profile.Revision && !p.Paused && (s.Plan.Expires.IsZero() || now.Before(s.Plan.Expires))
}
