// Package trace records the current QTA step for one test.
package trace

import "sync"

var (
	mu    sync.Mutex
	count = map[any]int{}
	name  = map[any]string{}
)

// Step records that t entered a named step.
func Step(t any, step string) {
	mu.Lock()
	defer mu.Unlock()
	count[t]++
	name[t] = step
}

// Count is how many steps t has taken.
func Count(t any) int {
	mu.Lock()
	defer mu.Unlock()
	return count[t]
}

// Current is t's latest step name, or "(none)" before the first step.
func Current(t any) string {
	mu.Lock()
	defer mu.Unlock()
	if name[t] == "" {
		return "(none)"
	}
	return name[t]
}
