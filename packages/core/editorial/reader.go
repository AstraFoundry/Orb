// Package editorial owns reader preferences, evidence-backed stories and
// ranking. Neither work receipts nor Goal identifiers are publication inputs.
package editorial

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrInvalid     = errors.New("invalid reading request")
	ErrConflict    = errors.New("reading state changed")
	ErrUnavailable = errors.New("source unavailable")
)

type Profile struct {
	Instructions    string   `json:"instructions"`
	History         []string `json:"history,omitempty"`
	Action          string   `json:"action,omitempty"`
	Revision        int64    `json:"revision"`
	Interests       []string `json:"interests"`
	Sources         []string `json:"sources"`
	MutedTopics     []string `json:"mutedTopics"`
	MutedSources    []string `json:"mutedSources"`
	Paused          bool     `json:"paused"`
	Alerts          bool     `json:"alerts"`
	IntervalMinutes int      `json:"intervalMinutes"`
	QuietStart      int      `json:"quietStart"`
	QuietEnd        int      `json:"quietEnd"`
}

func Defaults() Profile { return Profile{IntervalMinutes: 60, QuietStart: 22, QuietEnd: 8} }

func (p Profile) Valid() bool {
	if _, err := Compile(p.Instructions, time.Time{}); err != nil {
		return false
	}
	if len(p.Sources) > 24 || p.IntervalMinutes < 5 || p.IntervalMinutes > 1440 || p.QuietStart < 0 || p.QuietStart > 23 || p.QuietEnd < 0 || p.QuietEnd > 23 {
		return false
	}
	for _, list := range [][]string{p.Interests, p.Sources, p.MutedTopics, p.MutedSources} {
		if len(list) > 100 {
			return false
		}
		for _, v := range list {
			if strings.ContainsRune(v, 0) || strings.TrimSpace(v) == "" || len(v) > 1024 || strings.TrimSpace(v) != v {
				return false
			}
		}
	}
	for _, src := range p.Sources {
		u, err := url.Parse(src)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return false
		}
	}
	return true
}

func (p Profile) Allows(src string) bool {
	return slices.Contains(p.Sources, src) && !slices.Contains(p.MutedSources, src)
}
func (p Profile) Visible(s Story) bool {
	return p.Allows(s.Source) && !slices.ContainsFunc(p.MutedTopics, func(t string) bool { return strings.EqualFold(t, s.Topic) })
}
func (p Profile) CanAlert(now, last time.Time) bool {
	h := now.Hour()
	inQuiet := h >= p.QuietStart && h < p.QuietEnd
	if p.QuietStart > p.QuietEnd {
		inQuiet = h >= p.QuietStart || h < p.QuietEnd
	}
	return !inQuiet && !p.Paused && p.Alerts && now.Sub(last) >= 6*time.Hour
}

// Story is a list projection. The full article and its anchored comments
// stay in the post surface. Signals are stable codes localized by the UI.
type Story struct {
	ID           string    `json:"id"`
	Subject      string    `json:"subject"`
	Title        string    `json:"title"`
	Summary      string    `json:"summary"`
	Author       string    `json:"author"`
	Source       string    `json:"source"`
	Topic        string    `json:"topic"`
	Quote        string    `json:"quote"`
	Why          string    `json:"why"`
	At           time.Time `json:"at"`
	SourceAt     time.Time `json:"sourceAt"`
	Preview      Preview   `json:"preview"`
	Feedback     Feedback  `json:"feedback"`
	Comments     int       `json:"comments"`
	Participated bool      `json:"participated"`
	Signals      []string  `json:"signals,omitempty"`
	Timely       bool      `json:"timely,omitempty"`
}

type Preview struct {
	Rights      string `json:"rights"`
	Relation    string `json:"relation,omitempty"`
	SmallDigest string `json:"smallDigest"`
	Asset       string `json:"asset"`
	Digest      string `json:"digest"`
	Kind        string `json:"kind"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	Alt         string `json:"alt"`
	Credit      string `json:"credit"`
	Fit         string `json:"fit"`
	Small       string `json:"small,omitempty"`
}

type Feedback struct {
	VotedAt     time.Time `json:"votedAt,omitzero"`
	Revision    int64     `json:"revision"`
	Vote        int       `json:"vote"`
	Reason      string    `json:"reason,omitempty"`
	Saved       bool      `json:"saved"`
	SeenAt      time.Time `json:"seenAt,omitzero"`
	ReadThrough uint64    `json:"readThrough,omitempty"`
}

type Vote struct {
	RequestID string `json:"requestId"`
	Base      int64  `json:"base"`
	Value     int    `json:"value"`
	Reason    string `json:"reason,omitempty"`
	Saved     *bool  `json:"saved,omitempty"`
}

func (f Feedback) Apply(v Vote) (Feedback, error) {
	if v.RequestID == "" || len(v.RequestID) > 128 {
		return f, ErrInvalid
	}
	if v.Base != f.Revision {
		return f, ErrConflict
	}
	if v.Saved != nil {
		f.Saved = *v.Saved
	} else {
		if v.Value < -1 || v.Value > 1 || v.Value >= 0 && v.Reason != "" {
			return f, ErrInvalid
		}
		switch v.Reason {
		case "", "duplicate", "evidence", "source", "topic":
		default:
			return f, ErrInvalid
		}
		if v.Value == 0 {
			f.VotedAt = time.Time{}
		} else if f.Vote != v.Value || f.Reason != v.Reason {
			f.VotedAt = time.Now().UTC()
		}
		f.Vote = v.Value
		f.Reason = v.Reason
	}
	f.Revision++
	return f, nil
}

type Page struct {
	ValidUntil time.Time `json:"validUntil,omitzero"`
	Signals    []Signal  `json:"signals,omitempty"`
	Edition    Edition   `json:"edition"`
	Stories    []Story   `json:"stories"`
	Cursor     string    `json:"cursor,omitempty"`
	Profile    Profile   `json:"profile"`
}

func Key(text string) string {
	key := strings.ToLower(strings.Join(strings.Fields(text), " "))
	hash := sha256.Sum256([]byte(key))
	return hex.EncodeToString(hash[:16])
}

// Rank recalculates from effective votes, so replacing or clearing a vote
// leaves no accumulated boost. Disagreement in a thread has no vote weight.
func Rank(p Profile, all []Story, mode string, now time.Time) []Story {
	plan, err := Compile(p.Instructions, now)
	if err != nil {
		return nil
	}
	var affinity Affinity
	if mode == "for-you" {
		affinity = Learn(p, all, now)
	}
	type scored struct {
		s     Story
		score float64
	}
	var candidates []scored
	for _, s := range all {
		if !p.Visible(s) || mode == "discussions" && !s.Participated || mode == "saved" && !s.Feedback.Saved {
			continue
		}
		s.Signals = nil
		score := 0.0
		if mode == "for-you" {
			score = 3 / (1 + max(0, now.Sub(s.At).Hours())/24)
			if s.Feedback.SeenAt.IsZero() {
				score += 1
			}
			if s.Feedback.Reason == "duplicate" {
				continue
			}
			if s.Feedback.Vote < 0 {
				score -= 5
			}
			if s.Feedback.Saved {
				score += 0.25
			}
			text := strings.ToLower(s.Topic + " " + s.Title + " " + s.Summary)
			allowed, focused, less := plan.Match(s)
			if !allowed {
				continue
			}
			if less {
				score -= 4
			} else if focused || slices.ContainsFunc(p.Interests, func(i string) bool { return matchesInterest(text, i) }) {
				score += 4
				s.Signals = append(s.Signals, "interest")
			}
			weight := affinity.Topic[strings.ToLower(s.Topic)]
			if weight > 0 {
				s.Signals = append(s.Signals, "similar")
			}
			score += clamp(weight + affinity.Source[s.Source])

			if len(s.Signals) == 0 {
				s.Signals = []string{"discovery"}
			}
		}
		candidates = append(candidates, scored{s, score})
	}
	slices.SortFunc(candidates, func(a, b scored) int {
		if a.score > b.score {
			return -1
		}
		if a.score < b.score {
			return 1
		}
		if c := b.s.At.Compare(a.s.At); c != 0 {
			return c
		}
		return strings.Compare(a.s.ID, b.s.ID)
	})
	out := make([]Story, 0, len(candidates))
	for len(candidates) > 0 {
		i := 0
		if mode == "for-you" && len(out) > 0 {
			prev := out[len(out)-1]
			best := math.Inf(-1)
			for j, c := range candidates[:min(10, len(candidates))] {
				score := c.score
				if c.s.Author == prev.Author {
					score -= 0.6
				}
				if strings.EqualFold(c.s.Topic, prev.Topic) {
					score -= 1
				}
				if len(out)%6 == 5 && slices.Contains(c.s.Signals, "discovery") && c.s.Feedback.Vote >= 0 {
					score += 0.4
				}
				if score > best {
					best = score
					i = j
				}
			}
		}
		out = append(out, candidates[i].s)
		candidates = append(candidates[:i], candidates[i+1:]...)
	}
	return out
}

// Keep short Latin interests such as Go from matching inside unrelated
// words. Han text can adjoin either side without a separating space.
func matchesInterest(text, interest string) bool {
	term := strings.TrimSpace(strings.ToLower(interest))
	if term == "" {
		return false
	}
	word := func(r rune) bool { return unicode.Is(unicode.Latin, r) || unicode.IsDigit(r) }
	first, _ := utf8.DecodeRuneInString(term)
	last, _ := utf8.DecodeLastRuneInString(term)
	offset := 0
	for {
		before, after, ok := strings.Cut(text[offset:], term)
		if !ok {
			return false
		}
		left, _ := utf8.DecodeLastRuneInString(text[:offset+len(before)])
		right, _ := utf8.DecodeRuneInString(after)
		if !(word(first) && word(left)) && !(word(last) && word(right)) {
			return true
		}
		if after == "" {
			return false
		}
		// Keep the preceding rune so the next match still has a left boundary.
		offset += len(before) + len(term)
	}
}
