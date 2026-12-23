package cascade

import (
	"encoding/json"
	"time"
)

// The only durable continuity record is a read-only outcome. Keep the
// library separate from the selected app, layer versions and live grants.
// Even a forged record can describe only a past result, never an action.
type movementCheckpoint struct {
	At        time.Time
	From, To  string
	Rejection string
}

const outcomeLifetime = 24 * time.Hour

func cellCoordinates(s string) (int, int) {
	if len(s) < 2 || len(s) > 6 {
		return 0, 0
	}
	col, row := 0, 0
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z' && row == 0:
			col = col*26 + int(r-'a') + 1
		case r >= '0' && r <= '9':
			row = row*10 + int(r-'0')
		default:
			return 0, 0
		}
	}
	if row < 1 || col < 1 || col > maxTiles/row || cellName(col, row) != s {
		return 0, 0
	}
	return col, row
}

func validAddress(s string) bool {
	col, _ := cellCoordinates(s)
	return col != 0
}

func (c movementCheckpoint) valid(now time.Time) bool {
	if c.At.IsZero() || c.At.After(now) || !now.Before(c.At.Add(outcomeLifetime)) {
		return false
	}
	if c.Rejection != "" && editIssueDetail(c.Rejection) == "" {
		return false
	}
	if c.From == "" && c.To == "" {
		return c.Rejection != ""
	}
	return c.From != c.To && validAddress(c.From) && validAddress(c.To)
}

func (c movementCheckpoint) reference() taskAttempt {
	a := taskAttempt{Operation: "edit_object", Historical: true, at: c.At, Stage: "planning", Status: "failed", Cause: c.Rejection, Detail: editIssueDetail(c.Rejection)}
	if c.Rejection == "" {
		a.Stage, a.Status, a.Effect = "receipt", "confirmed", "translate"
		a.Detail = "A previous confirmed translation went from " + c.From + " to " + c.To + "."
	} else if c.From != "" {
		a.Rejected = &rejectedTravel{c.From, c.To, c.Rejection}
	}
	return a
}

// NewContinuation restores no commands, user words, geometry or approval.
// The writer receives nil to retire a record. It runs in publication order
// and must not call back into Cascade.
func NewContinuation(saved []byte, write func([]byte)) *DesktopContinuation {
	d := &DesktopContinuation{writeOutcome: write}
	if len(saved) > 0 {
		var c movementCheckpoint
		if len(saved) <= 512 && json.Unmarshal(saved, &c) == nil && c.valid(time.Now()) {
			d.outcome = c
		} else if write != nil {
			write(nil)
		}
	}
	return d
}

func (d *DesktopContinuation) updateOutcome(c movementCheckpoint) {
	if c == d.outcome {
		return
	}
	d.outcome = c
	if d.writeOutcome == nil {
		return
	}
	if c.At.IsZero() {
		d.writeOutcome(nil)
		return
	}
	data, _ := json.Marshal(c)
	d.writeOutcome(data)
}

// Only an observed translation or a reason supplied by a bounded validator
// survives. Retire a superseded outcome even on uncertain delivery.
func (d *DesktopContinuation) recordOutcome(r *response, a taskAttempt) {
	if a.Operation == "request" {
		d.updateOutcome(movementCheckpoint{})
		return
	}
	if r.result == nil {
		return
	}
	c := movementCheckpoint{At: a.at}
	if a.Operation == "edit_object" && a.Status == "failed" && editIssueDetail(a.Cause) != "" {
		c.Rejection = a.Cause
		if a.Rejected != nil && a.Rejected.Issue == a.Cause {
			c.From, c.To = a.Rejected.From, a.Rejected.To
		}
	} else if a.Status == "confirmed" && r.effect.Action == "translate" && len(r.effect.Changes) == 1 && r.effect.Retired == nil {
		b := r.effect.Changes[0]
		if b.Before != nil && b.After != nil && b.Before.ID == b.After.ID {
			c.From, c.To = b.Before.Cell, b.After.Cell
		}
	}
	if !c.valid(a.at) {
		c = movementCheckpoint{}
	}
	d.updateOutcome(c)
}
