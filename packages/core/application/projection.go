package application

import (
	"slices"
	"sort"

	"orb.local/core/domain"
	"orb.local/core/llm"
	"orb.local/core/task"
)

// ProjectRuntime adds the replacement runtime's state to the desktop
// snapshot. The settings and other migratable collections retain their
// existing facade so this boundary does not leak into the window code.
func ProjectRuntime(base State, voice domain.Voice, receipts []task.Task, profiles []llm.Profile, libraries []string) State {
	base.Voice = voice
	base.Tasks = slices.Clone(receipts)
	sort.SliceStable(base.Tasks, func(i, j int) bool {
		return base.Tasks[i].CreatedAt.After(base.Tasks[j].CreatedAt)
	})
	base.BrainProfiles = make([]string, 0, len(profiles))
	for _, profile := range profiles {
		base.BrainProfiles = append(base.BrainProfiles, profile.ID)
	}
	base.Libraries = slices.Clone(libraries)
	return base
}
