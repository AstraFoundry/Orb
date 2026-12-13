package plugin

import (
	"strings"
	"testing"
	"time"

	"orb.local/core/domain"
)

func TestGenerations(t *testing.T) {
	var gens []Generation
	if NextGeneration(gens) != 1 {
		t.Fatal(NextGeneration(gens))
	}
	for i := 1; i <= 25; i++ {
		gens = append(gens, Generation{N: i, Note: "n", At: time.Unix(int64(i), 0)})
	}
	gens = append(gens, Generation{N: 25, Note: "later"})
	kept := KeepGenerations(gens)
	if len(kept) != GenerationKeep || kept[0].N != 25 || kept[0].Note != "later" || kept[len(kept)-1].N != 6 {
		t.Fatalf("%d first %d last %d", len(kept), kept[0].N, kept[len(kept)-1].N)
	}
	if next := NextGeneration(kept); next != 26 {
		t.Fatal(next)
	}
	live, ok := LiveGeneration(kept, 25)
	if !ok || live.Note != "later" {
		t.Fatal(live, ok)
	}
	if err := RollbackTarget(kept, 25, 25); err == nil || !strings.Contains(err.Error(), "already live") {
		t.Fatal(err)
	}
	if err := RollbackTarget(kept, 25, 10); err != nil {
		t.Fatal(err)
	}
	if err := RollbackTarget(kept, 25, 1); err == nil {
		t.Fatal("generation 1 was dropped")
	}
	if err := RollbackTarget(kept, 25, 0); err == nil {
		t.Fatal("zero")
	}
	state := StateFile{Plugins: map[domain.PluginID]PluginState{
		"focus-timer": {Enabled: true, Live: 25, Dev: true, Generations: kept},
	}}
	if !state.Plugins["focus-timer"].Dev {
		t.Fatal("state")
	}
}
