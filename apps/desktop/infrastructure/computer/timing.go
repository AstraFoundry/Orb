package computer

import (
	"time"

	"orb.local/core/protocol"
)

// One clock per Step, including early refusals. Keep it off the shared
// board and session so concurrent or delayed cleanup cannot stamp a reply.
type stepClock struct {
	start time.Time
	protocol.ComputerTiming
}

func (c *stepClock) offset() int64 {
	return max(1, time.Since(c.start).Microseconds())
}

func (c *stepClock) painted() {
	c.LastPaintUS = c.offset()
	if c.FirstPaintUS == 0 {
		c.FirstPaintUS = c.LastPaintUS
	}
}

func (c *stepClock) finish(result *Result) {
	c.ElapsedUS = c.offset()
	result.Timing = &c.ComputerTiming
}
