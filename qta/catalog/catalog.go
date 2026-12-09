package catalog

import (
	"fmt"
	"strings"
)

// Priority is the QTA priority of one case.
type Priority string

const (
	BVT    Priority = "BVT"
	High   Priority = "High"
	Normal Priority = "Normal"
	Low    Priority = "Low"
)

// Status is the QTA lifecycle status of one case.
type Status string

const (
	Design    Status = "Design"
	Implement Status = "Implement"
	Review    Status = "Review"
	Ready     Status = "Ready"
	Suspend   Status = "Suspend"
)

// Tag selects cases. A case has one surface tag and one of Hermetic or Live.
// Gate is optional and is added only after a person accepts the case.
type Tag string

const (
	Hearing   Tag = "Hearing"
	Models    Tag = "Models"
	Discovery Tag = "Discovery"
	Journal   Tag = "Journal"
	Daemon    Tag = "Daemon"
	Facade    Tag = "Facade"
	Store     Tag = "Store"
	Speech    Tag = "Speech"
	Feed      Tag = "Feed"
	Hermetic  Tag = "Hermetic"
	Live      Tag = "Live"
	Gate      Tag = "Gate"
)

// Case is one QTA case. The catalog has no owner field.
type Case struct {
	ID         string
	TimeoutMin int
	Priority   Priority
	Status     Status
	Tags       []Tag
	Test       string
	Dir        string
}

var registered []Case

func reset() { registered = nil }

// Register adds a case. Validation is separate so a batch can be checked together.
func Register(c Case) {
	registered = append(registered, c)
}

// All returns the registered cases.
func All() []Case {
	out := make([]Case, len(registered))
	copy(out, registered)
	return out
}

// Validate reports duplicate ids and cases that break the tag, timeout, or field rules.
func Validate(cases []Case) error {
	var probs []string
	seen := map[string]int{}
	for _, c := range cases {
		if c.ID != "" {
			seen[c.ID]++
		}
		probs = append(probs, c.problems()...)
	}
	for id, n := range seen {
		if n > 1 {
			probs = append(probs, "duplicate id "+id)
		}
	}
	if len(probs) == 0 {
		return nil
	}
	return fmt.Errorf("%s", strings.Join(probs, "; "))
}

func (c Case) problems() []string {
	var probs []string
	if c.ID == "" {
		probs = append(probs, "missing id")
	}
	if c.TimeoutMin < 1 {
		probs = append(probs, fmt.Sprintf("%s: timeout %d", c.ID, c.TimeoutMin))
	}
	switch c.Priority {
	case BVT, High, Normal, Low:
	default:
		probs = append(probs, fmt.Sprintf("%s: priority %q", c.ID, c.Priority))
	}
	switch c.Status {
	case Design, Implement, Review, Ready, Suspend:
	default:
		probs = append(probs, fmt.Sprintf("%s: status %q", c.ID, c.Status))
	}
	if c.Test == "" {
		probs = append(probs, c.ID+": missing test")
	}
	if c.Dir == "" {
		probs = append(probs, c.ID+": missing dir")
	}
	surfaces, layers, gates := 0, 0, 0
	for _, tag := range c.Tags {
		switch tag {
		case Hearing, Models, Discovery, Journal, Daemon, Facade, Store, Speech, Feed:
			surfaces++
		case Hermetic, Live:
			layers++
		case Gate:
			gates++
		default:
			probs = append(probs, fmt.Sprintf("%s: unknown tag %s", c.ID, tag))
		}
	}
	if surfaces != 1 {
		probs = append(probs, fmt.Sprintf("%s: %d surface tags", c.ID, surfaces))
	}
	if layers != 1 {
		probs = append(probs, fmt.Sprintf("%s: %d layer tags", c.ID, layers))
	}
	if gates > 1 {
		probs = append(probs, fmt.Sprintf("%s: %d gate tags", c.ID, gates))
	}
	return probs
}
