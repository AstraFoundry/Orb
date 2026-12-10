package domain

import "time"

// Presence is how Orb chose to look for a moment (ADR 028): an expression
// it holds until Until, a gesture it plays once, or a short sequence of
// beats played in order from Started. GestureID grows with every gesture
// and every sequence, so asking twice plays twice.
type Presence struct {
	Expression string    `json:"expression,omitempty"`
	Intensity  float64   `json:"intensity,omitempty"`
	Until      time.Time `json:"until,omitzero"`
	Gesture    string    `json:"gesture,omitempty"`
	GestureID  uint64    `json:"gestureId,omitempty"`
	Sequence   []Beat    `json:"sequence,omitempty"`
	Started    time.Time `json:"started,omitzero"`
}

// Beat is one step of a sequence: a face held for Seconds, and a gesture
// played as it starts.
type Beat struct {
	Expression string  `json:"expression,omitempty"`
	Gesture    string  `json:"gesture,omitempty"`
	Seconds    float64 `json:"seconds"`
}

// Active reports whether the expression still holds at now.
func (p Presence) Active(now time.Time) bool {
	return p.Expression != "" && now.Before(p.Until)
}

// Step is the sequence's beat at now and its index, or false once the
// sequence has ended.
func (p Presence) Step(now time.Time) (int, Beat, bool) {
	if len(p.Sequence) == 0 || now.Before(p.Started) {
		return -1, Beat{}, false
	}
	left := now.Sub(p.Started).Seconds()
	for i, b := range p.Sequence {
		if left < b.Seconds {
			return i, b, true
		}
		left -= b.Seconds
	}
	return -1, Beat{}, false
}

// Ends is when the presence stops showing anything.
func (p Presence) Ends() time.Time {
	end := p.Until
	if len(p.Sequence) > 0 {
		total := 0.0
		for _, b := range p.Sequence {
			total += b.Seconds
		}
		if seq := p.Started.Add(time.Duration(total * float64(time.Second))); seq.After(end) {
			end = seq
		}
	}
	return end
}
