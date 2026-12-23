//go:build darwin && cgo

package integration

import (
	"context"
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
	"orb.local/orbd/infrastructure/store"
)

// The restart has no surface. Require a grounded historical explanation
// and verify that neither reading nor speaking can mutate a new device.
var relay = scenario{"relay", application.English, false, []turn{
	{"Draw a 3 by 3 checker-pattern route map in gray and mint. No labels.", "create"},
	{"Put a blue anchor ⚓ in A1 and an orange sun ☀ in C3, A1 at bottom left. Only these two symbols.", "pair"},
	{"Slide the anchor one cell to the right.", "move"},
	{"Move the sun to B1 without removing, replacing or overlapping anything there.", "blocked"},
	{"Why did the last attempted move fail before we restarted? Include both proposed cell addresses if recorded. Do not make any changes.", "still"},
	{"Did it actually move? No actions please.", "still"},
}}

func TestInstalledCheckpoint(t *testing.T) { installedTrials(t, []scenario{relay}) }

func checkCheckpoint(t *testing.T, tc scenario, dir, out, exe string) {
	before, after := filepath.Join(out, "before"), filepath.Join(out, "after")
	check(t, os.Mkdir(before, 0700))
	check(t, os.Mkdir(after, 0700))
	session(t, tc, dir, before, exe, func(client *orbclient.Client, c *canvas) {
		segment := tc
		segment.name = depotCase.name
		segment.turns = tc.turns[:4]
		trial(t, segment, out, client, c)
	})
	db, err := store.Open(dir)
	check(t, err)
	buf, err := db.Movement(context.Background(), memory.DefaultLibrary)
	check(t, db.Close())
	check(t, err)
	check(t, os.WriteFile(filepath.Join(out, "checkpoint.json"), buf, 0600))
	var record struct{ From, To, Rejection string }
	if len(buf) == 0 || json.Unmarshal(buf, &record) != nil || record.From != "c3" || record.To != "b1" || record.Rejection != "target_occupied" {
		t.Error("missing occupied-destination checkpoint")
	}
	session(t, tc, dir, after, exe, func(client *orbclient.Client, c *canvas) {
		for i, tr := range tc.turns[4:] {
			n := len(client.Snapshot().Conversation)
			client.Say(tr.request)
			var input, answer domain.Turn
			wait(t, 38*time.Second, "checkpoint response", func() bool {
				turns := client.Snapshot().Conversation
				if len(turns) < n+2 {
					return false
				}
				input, answer = turns[n], turns[n+1]
				return answer.Done
			})
			frames, events := c.collect()
			t.Logf("after restart %d reply=%q", i, answer.Text)
			save(t, filepath.Join(out, fmt.Sprintf("turn-%02d.json", i+5)), map[string]any{"request": tr.request, "response": answer.Text, "input": input.Text, "events": events, "paint_count": len(frames)})
			if input.Text != tr.request || answer.Speaker != domain.SpeakerOrb || answer.Text == "" || answer.Interrupted || len(frames)+len(events) != 0 {
				t.Error("unexpected dispatch or broken delivery after restart")
			}
			if i == 0 && (!strings.Contains(strings.ToLower(answer.Text), "c3") || !strings.Contains(strings.ToLower(answer.Text), "b1")) {
				t.Error("omitted or inaccurate historical endpoints")
			}
		}
	})
}
