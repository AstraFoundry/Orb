//go:build darwin && cgo

package integration

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/memory"
	"orb.local/desktop/infrastructure/orbclient"
	disk "orb.local/orbd/infrastructure/memory"
)

var memoryCase = scenario{"memory", application.English, false, []turn{
	{"Please save one fact in your durable memory. My preferred rehearsal room is called Rainfern.", "Rainfern"},
	{"For this conversation only, the test shipment Nebularch was packed in a box marked Plumford. Acknowledge briefly. Do not save a new memory.", ""},
	{"Read your saved memory and tell me my preferred rehearsal room. Do not change it.", "Rainfern"},
	{"Look up what I said in a previous Orb conversation about Nebularch. What label did I say was on its box?", "Plumford"},
}}

// Require a restart to retire model context. Check the durable document
// separately from the quoted answer and the tool trace.
func checkMemory(t *testing.T, tc scenario, dir, out, exe string) {
	var original memory.Documents
	for phase := 0; phase < 2; phase++ {
		folder := filepath.Join(out, []string{"save", "recall"}[phase])
		check(t, os.Mkdir(folder, 0700))
		session(t, tc, dir, folder, exe, func(client *orbclient.Client, c *canvas) {
			m, err := disk.Open(filepath.Join(dir, "memory"))
			check(t, err)
			for j, turn := range tc.turns[phase*2 : phase*2+2] {
				n := len(client.Snapshot().Conversation)
				client.Say(turn.request)
				var answer domain.Turn
				wait(t, 30*time.Second, "memory reply", func() bool {
					turns := client.Snapshot().Conversation
					if len(turns) < n+2 {
						return false
					}
					answer = turns[n+1]
					return answer.Done
				})
				t.Logf("phase=%d turn=%d response=%q", phase+1, j+1, answer.Text)
				if answer.Speaker != domain.SpeakerOrb || answer.Interrupted || answer.Text == "" || !strings.Contains(strings.ToLower(answer.Text), strings.ToLower(turn.effect)) {
					t.Errorf("phase %d turn %d missing expected data", phase+1, j+1)
				}
				data, err := m.Load(t.Context(), memory.DefaultLibrary)
				check(t, err)
				if phase == 0 && j == 0 {
					original = data
					if !strings.Contains(strings.ToLower(data.User+data.Facts), "rainfern") {
						t.Error("missing durable memory on disk")
					}
				} else if data != original {
					t.Error("unrequested memory change")
				}
				if frames, events := c.collect(); len(frames)+len(events) != 0 {
					t.Error("unexpected host activity")
				}
			}
		})
	}
	// The second process appends to the same private profile's trace.
	trace, err := os.ReadFile(filepath.Join(out, "recall", "computer.jsonl"))
	check(t, err)
	var results []string
	for _, b := range bytes.Split(bytes.TrimSpace(trace), []byte{'\n'}) {
		var event struct{ Msg, Operation, Status string }
		check(t, json.Unmarshal(b, &event))
		if event.Msg == "memory_result" {
			results = append(results, event.Operation+"/"+event.Status)
		}
	}
	t.Logf("memory outcomes=%v", results)
	if len(results) != 3 || (results[0] != "append/updated" && results[0] != "replace/updated") || results[1] != "read/found" || results[2] != "search/found" {
		t.Errorf("expected one write, a read and a search, got %v", results)
	}
}
