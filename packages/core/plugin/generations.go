package plugin

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"orb.local/core/domain"
)

// GenerationKeep is how many archived generations state keeps.
const GenerationKeep = 20

// StateFile is plugins/state.json. Only orbd writes it.
type StateFile struct {
	Plugins map[domain.PluginID]PluginState `json:"plugins"`
}

// PluginState is one plugin's record in state.json.
type PluginState struct {
	Enabled bool                      `json:"enabled"`
	Granted []domain.PluginPermission `json:"granted,omitempty"`
	Live    int                       `json:"live"`
	Dev     bool                      `json:"dev"`
	// Path is the dev-linked folder when Dev is set. Empty when the
	// plugin lives under plugins/<id>/.
	Path        string              `json:"path,omitempty"`
	Settings    json.RawMessage     `json:"settings,omitempty"`
	Source      domain.PluginSource `json:"source,omitempty"`
	InstalledAt time.Time           `json:"installed_at,omitzero"`
	// Proposal is a generation waiting on a Feed answer. 0 means none.
	Proposal int `json:"proposal,omitempty"`
	// Asked are the permissions that open Feed ask is about.
	Asked       []domain.PluginPermission `json:"asked,omitempty"`
	Generations []Generation              `json:"generations,omitempty"`
}

// Generation is one archived generation: its note and its score.
type Generation struct {
	N       int                 `json:"n"`
	Version string              `json:"version,omitempty"`
	At      time.Time           `json:"at,omitzero"`
	By      domain.PluginSource `json:"by,omitempty"`
	Note    string              `json:"note,omitempty"`
	Score   *domain.EvalScore   `json:"score,omitempty"`
	// Problems are why this generation did not go live.
	Problems []domain.PluginProblem `json:"problems,omitempty"`
	// Bullets are helpful and harmful counts for prompt bullets. They stay
	// out of the prompt text (self-improvement §5).
	Bullets []BulletCount `json:"bullets,omitempty"`
	// Signal is the watch target this generation was written for.
	Signal string `json:"signal,omitempty"`
}

// Store is how orbd loads and saves state.json. This package does not
// touch the disk.
type Store interface {
	Load() (StateFile, error)
	Save(StateFile) error
}

// NextGeneration is one past the highest N, or 1 when there are none.
func NextGeneration(gens []Generation) int {
	maxN := 0
	for _, gen := range gens {
		if gen.N > maxN {
			maxN = gen.N
		}
	}
	return maxN + 1
}

// KeepGenerations returns the newest GenerationKeep generations, newest first.
// A repeated N keeps the later note.
func KeepGenerations(gens []Generation) []Generation {
	byN := map[int]Generation{}
	var order []int
	for _, gen := range gens {
		if gen.N <= 0 {
			continue
		}
		if _, ok := byN[gen.N]; !ok {
			order = append(order, gen.N)
		}
		byN[gen.N] = gen
	}
	sort.Sort(sort.Reverse(sort.IntSlice(order)))
	if len(order) > GenerationKeep {
		order = order[:GenerationKeep]
	}
	out := make([]Generation, len(order))
	for i, n := range order {
		out[i] = byN[n]
	}
	return out
}

// LiveGeneration returns the archived generation whose N is live.
func LiveGeneration(gens []Generation, live int) (Generation, bool) {
	for _, gen := range gens {
		if gen.N == live {
			return gen, true
		}
	}
	return Generation{}, false
}

// RollbackTarget reports whether n can become the live generation.
func RollbackTarget(gens []Generation, live, n int) error {
	if n <= 0 {
		return fmt.Errorf("generation %d is not in the archive", n)
	}
	if n == live {
		return fmt.Errorf("generation %d is already live", n)
	}
	if _, ok := LiveGeneration(gens, n); !ok {
		return fmt.Errorf("generation %d is not in the archive", n)
	}
	return nil
}
