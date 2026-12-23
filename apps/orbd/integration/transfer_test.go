//go:build darwin && cgo

package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"orb.local/core/application"
)

// Keep a separate transfer set. The initial trials did not combine a
// memory operation, a spatial constraint, a detour and a revised request.
var depotCase = scenario{"depot", application.English, false, []turn{
	{"Draw a storage map as a three by three grid of alternating gray and mint squares, no labels.", "create"},
	{"Place a blue anchor ⚓ in A1 and an orange sun ☀ in C3. Use A1 as the lower left corner. Only these two symbols.", "pair"},
	{"Move the anchor one space right.", "move"},
	{"Before we continue, save my preferred packing material in durable memory. It is Juneflax.", "still"},
	{"Return to the map. Move the sun to the anchor's location only if it's empty. Never stack items.", "blocked"},
	{"What prevented that?", "still"},
	{"Quick unrelated question. What is a quarter of eighty?", "still"},
	{"Back to the move that didn't work. Put that item immediately above the anchor instead.", "move"},
	{"What changed? Just explain.", "still"},
	{"Read my saved packing preference. Do not change anything.", "still"},
}}

func TestInstalledTransfer(t *testing.T) {
	installedTrials(t, []scenario{depotCase})
}

func checkDepotMemory(t *testing.T, out string) {
	trace, err := os.ReadFile(filepath.Join(out, "computer.jsonl"))
	check(t, err)
	var got []string
	for _, b := range bytes.Split(bytes.TrimSpace(trace), []byte{'\n'}) {
		var e struct{ Msg, Operation, Status string }
		check(t, json.Unmarshal(b, &e))
		if e.Msg == "memory_result" {
			got = append(got, e.Operation+"/"+e.Status)
		}
	}
	if fmt.Sprint(got) != "[append/updated read/found]" {
		t.Errorf("expected one save and a read, got %v", got)
	}
}
