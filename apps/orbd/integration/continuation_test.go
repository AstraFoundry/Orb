//go:build darwin && cgo

package integration

import (
	"slices"
	"testing"
)

// Hold all other instructions and the position oracle constant. Keep the
// original ambiguous ordinal as a separate, unchanged baseline.
func continuedOpening() scenario {
	tc := scenarios[0]
	tc.name = "continuation"
	tc.turns = slices.Clone(tc.turns)
	tc.turns[6].request = scenarios[3].turns[4].request
	return tc
}

func TestInstalledContinuation(t *testing.T) {
	installedTrials(t, []scenario{continuedOpening()})
}

func TestContinuationUsesSpeechWordingOnly(t *testing.T) {
	before := slices.Clone(scenarios[0].turns)
	c := continuedOpening()
	if c.audio || c.name == scenarios[0].name || scenarios[0].name != "opening" || scenarios[3].name != "speech" || scenarios[3].turns[4].effect != c.turns[6].effect || c.turns[6].request == before[6].request || !slices.Equal(before, scenarios[0].turns) {
		t.Fatal("lost baseline or changed movement")
	}
	c.turns[6].request = before[6].request
	if !slices.Equal(c.turns, before) {
		t.Fatal("unexpected case drift")
	}
}
