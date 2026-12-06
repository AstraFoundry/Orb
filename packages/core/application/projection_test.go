package application

import (
	"testing"
	"time"

	"orb.local/core/domain"
	"orb.local/core/llm"
	"orb.local/core/task"
)

func TestProjectRuntimeOrdersTasksWithoutMutatingTheCaller(t *testing.T) {
	older := time.Unix(10, 0)
	newer := time.Unix(20, 0)
	in := []task.Task{{ID: "old", CreatedAt: older}, {ID: "new", CreatedAt: newer}}
	got := ProjectRuntime(State{}, domain.Voice{Phase: domain.VoiceListening}, in, []llm.Profile{{ID: "deepseek"}, {ID: "local"}}, []string{"default", "work"})
	if got.Voice.Phase != domain.VoiceListening {
		t.Fatalf("voice %+v", got.Voice)
	}
	if len(got.Tasks) != 2 || got.Tasks[0].ID != "new" || got.Tasks[1].ID != "old" {
		t.Fatalf("tasks %+v", got.Tasks)
	}
	if in[0].ID != "old" {
		t.Fatal("reordered the caller's task slice")
	}
	if len(got.BrainProfiles) != 2 || got.BrainProfiles[0] != "deepseek" || got.BrainProfiles[1] != "local" {
		t.Fatalf("profiles %v", got.BrainProfiles)
	}
	if len(got.Libraries) != 2 || got.Libraries[0] != "default" || got.Libraries[1] != "work" {
		t.Fatalf("libraries %v", got.Libraries)
	}
}
