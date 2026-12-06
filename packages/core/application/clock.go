package application

import "time"

// Clock is the time source Orb schedules on. Tests pass a clock they can advance.
type Clock interface {
	Now() time.Time
	// After reports when at least d has passed. A non-positive d reports immediately.
	After(d time.Duration) <-chan time.Time
}

type wallClock struct{}

func (wallClock) Now() time.Time { return time.Now() }

func (wallClock) After(d time.Duration) <-chan time.Time { return time.After(d) }
