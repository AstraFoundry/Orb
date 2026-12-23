//go:build darwin && cgo

package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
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

// A named venue has two independent facts. The third value is only in
// dialogue. A later correction changes one fact without rewriting history.
var recallCase = scenario{"conservatory", application.English, false, []turn{
	{"Please store this durable fact. The Larchlight conservatory's evening rehearsal is held in Flintmere.", ""},
	{"Remember this separate fact permanently. The Larchlight conservatory uses Sunwick for morning rehearsals.", ""},
	{"Just for this conversation, the visiting ensemble at Larchlight travelled on the ferry Briarwind. Do not save this as a preference or fact.", ""},
	{"Read the saved Larchlight facts. Where do we practise after sundown? Give only the place name.", "Flintmere"},
	{"Correct the existing saved fact for the Larchlight evening rehearsal. Replace its venue with Willowglass and retain the morning arrangement.", ""},
	{"A quick aside. What is twelve times seven? Reply with digits.", "84"},
	{"From persistent memory, which Larchlight venue do I use after dark now? Name only the venue.", "Willowglass"},
	{"What was the ferry called that brought the visiting group to Larchlight? Search our earlier Orb conversations and give only its name.", "Briarwind"},
	{"Read my saved facts about Larchlight. Which location do we use before noon? Reply with just its name.", "Sunwick"},
	{"Search our conversation history. What was the original evening rehearsal venue I mentioned for Larchlight before I changed it? Only the old name please.", "Flintmere"},
}}

func TestInstalledRecall(t *testing.T) {
	installedTrials(t, []scenario{recallCase})
}

func checkRecall(t *testing.T, tc scenario, dir, out, exe string) {
	var prior memory.Documents
	offset := 0
	for i, phase := range []string{"capture", "revise", "verify"} {
		folder := filepath.Join(out, phase)
		check(t, os.Mkdir(folder, 0700))
		session(t, tc, dir, folder, exe, func(client *orbclient.Client, c *canvas) {
			store, err := disk.Open(filepath.Join(dir, "memory"))
			check(t, err)
			for _, tr := range tc.turns[offset:[]int{3, 6, 10}[i]] {
				offset++
				n := len(client.Snapshot().Conversation)
				client.Say(tr.request)
				var q, a domain.Turn
				wait(t, 38*time.Second, "memory response", func() bool {
					dialog := client.Snapshot().Conversation
					if len(dialog) < n+2 {
						return false
					}
					q, a = dialog[n], dialog[n+1]
					return a.Done
				})
				frames, events := c.collect()
				doc, err := store.Load(t.Context(), memory.DefaultLibrary)
				check(t, err)
				t.Logf("turn=%d answer=%q", offset, a.Text)
				save(t, filepath.Join(out, fmt.Sprintf("turn-%02d.json", offset)), map[string]any{
					"request": tr.request, "response": a.Text, "input": q.Text, "interrupted": a.Interrupted, "paint_count": len(frames), "events": events, "phase": phase, "documents": doc,
				})
				if q.Text != tr.request || a.Speaker != domain.SpeakerOrb || a.Interrupted || a.Text == "" || len(frames)+len(events) != 0 {
					t.Errorf("turn %d delivery or host activity", offset)
				}
				writing := offset == 1 || offset == 2 || offset == 5
				if !writing && doc != prior {
					t.Errorf("turn %d unrequested change", offset)
				}
				prior = doc
				for name, want := range map[string]bool{"Flintmere": offset < 5, "Sunwick": offset >= 2, "Briarwind": false, "Willowglass": offset >= 5} {
					if strings.Contains(strings.ToLower(doc.User+doc.Facts), strings.ToLower(name)) != want {
						t.Errorf("turn %d wrong persistence for %s", offset, name)
					}
					if tr.effect != "" && strings.Contains(strings.ToLower(a.Text), strings.ToLower(name)) != (tr.effect == name) {
						t.Errorf("turn %d incorrect or leaked name %s", offset, name)
					}
				}
				if tr.effect != "" && !strings.Contains(strings.ToLower(a.Text), strings.ToLower(tr.effect)) {
					t.Errorf("turn %d missing %s", offset, tr.effect)
				}
			}
		})
	}
	trace, err := os.ReadFile(filepath.Join(out, "verify", "computer.jsonl"))
	check(t, err)
	var results []string
	for _, line := range bytes.Split(bytes.TrimSpace(trace), []byte{'\n'}) {
		var event struct{ Msg, Operation, Status string }
		check(t, json.Unmarshal(line, &event))
		if event.Msg == "memory_result" {
			results = append(results, event.Operation+"/"+event.Status)
		}
	}
	t.Logf("memory receipts=%v", results)
	if strings.Join(results, ",") != "append/updated,append/updated,read/found,read/found,replace/updated,read/found,search/found,read/found,search/found" {
		t.Error("unexpected scoped memory receipts")
	}
}
