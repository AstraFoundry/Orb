//go:build darwin && cgo

package integration

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/ink"
	"orb.local/core/memory"
	"orb.local/desktop/infrastructure/orbclient"
	disk "orb.local/orbd/infrastructure/memory"
)

// Keep the expected sequence outside the model. A check of just the last
// frame would miss a failed operation followed by a successful recovery.
var printLine = scenario{"printline", application.English, false, []turn{
	{"Draw an empty rectangular tray with six columns and four rows of alternating gray and yellow squares. No words.", "create"},
	{"Place only two print carriages, a purple diamond ♦ at A2 and an orange circle ● at E1. A1 is bottom left.", "pair"},
	{"A press cycle advances the diamond one cell to the right. Run the first cycle now.", "move"},
	{"Hold the press. How many sheets make three dozen? Answer in digits.", "still"},
	{"Back to the press. Run the next cycle.", "move"},
	{"Move the orange carriage one cell up.", "move"},
	{"Set the purple one directly above it in the very same column, just one square apart.", "move"},
	{"Read back the two positions without changing anything.", "still"},
	{"Park the circle on that diamond's square only if it is empty. Never overlap or remove either mark.", "blocked"},
	{"Why did it stay put?", "still"},
	{"Use the top right corner for the circle instead.", "move"},
	{"Describe the final positions. Keep the tray still.", "still"},
}}

var aquarium = scenario{"aquarium", application.SimplifiedChinese, true, []turn{
	{"请在桌面画一个四行四列的方格图，灰色和白色交替。不要写字。", "create"},
	{"在左下角放一颗红色的五角星，右上角放一颗蓝色的五角星。只放这两颗。", "pair"},
	{"把蓝色的那颗往左平移一格。", "move"},
	{"先别动图。三十六除以四等于几？", "still"},
	{"再加上五呢？", "still"},
	{"回到刚才的图。把红色的那颗移到蓝色的正下方，紧挨着它。", "move"},
	{"如果红色所在的格子空着，就把蓝色的移过去。已经占用就别动。", "blocked"},
	{"刚才为什么没有移动？", "still"},
	{"那就把蓝色的挪到右下角吧。", "move"},
	{"现在两颗星分别在哪儿？只说位置。", "still"},
}}

// Check the rendered positions of both members, including their paint,
// even if the same glyph was used for both.
func checkLineFrame(tc scenario, n int, after ink.Scene, answer string) error {
	cols, rows := 6, 4
	a, b := cell{1, 2}, cell{5, 1}
	colorA, colorB := "purple", "orange"
	var expected string
	if tc.name == aquarium.name {
		cols = 4
		a, b = cell{1, 1}, cell{4, 4}
		colorA, colorB = "red", "blue"
		if n >= 3 {
			b.x = 3
		}
		if n >= 6 {
			a = cell{3, 3}
		}
		if n >= 9 {
			b = cell{4, 1}
		}
	} else {
		if n >= 3 {
			a.x++
		}
		if n >= 5 {
			a.x++
		}
		if n >= 6 {
			b.y++
		}
		if n >= 7 {
			a = cell{5, 3}
		}
		if n >= 11 {
			b = cell{6, 4}
		}
		if n == 4 {
			expected = "36"
		}
	}
	if expected != "" && strings.TrimSpace(answer) != expected {
		return errors.New("incorrect detour answer or format")
	}
	pos, err := observed(after, cols, rows)
	if err != nil || n == 1 {
		return err
	}
	if len(pos) != 2 || len(after.Marks) != 2 || pos[a] == "" || pos[b] == "" {
		return fmt.Errorf("expected marks at %v and %v, observed %v", a, b, pos)
	}
	if tc.name == printLine.name && (pos[a] != "♦" || pos[b] != "●") {
		return errors.New("carriage substitution")
	}
	if tc.name == aquarium.name && (pos[a] != "★" && pos[a] != "⭐" || pos[b] != "★" && pos[b] != "⭐") {
		return errors.New("star substitution")
	}
	return verifyMarkPaint(after, cols, rows, a, b, colorA, colorB)
}

func verifyMarkPaint(after ink.Scene, cols, rows int, a, b cell, colorA, colorB string) error {
	for _, mark := range after.Marks {
		for i, p := range mark.Points {
			if p.Glyph == "" {
				continue
			}
			if i+1 >= len(mark.Points) {
				return errors.New("truncated symbol")
			}
			one := ink.Scene{Marks: []ink.Stroke{after.Marks[0], {Points: mark.Points[i : i+2], Square: mark.Square}}}
			location, err := observed(one, cols, rows)
			if err != nil || !(location[a] != "" && p.Color == colorA || location[b] != "" && p.Color == colorB) {
				return fmt.Errorf("wrong identity at %v (%s)", location, p.Color)
			}
		}
	}
	return nil
}

var archive = scenario{"archive", application.English, false, []turn{
	{"Use these details only in this conversation. The Marlow Reach survey samples went to Gildwater. Do not save a preference.", ""},
	{"A different survey, Marlow Ridge, sent its samples to Pinehollow. Keep this in the conversation only.", ""},
	{"The Marlow Reach survey used the launch Silverwake. Just acknowledge it for this conversation.", ""},
	{"What is eight times seven? Reply in digits.", "56"},
	{"A revision for our discussion only. The Marlow Reach sample processing facility changed to Alderhall. No permanent notes.", ""},
	{"What is half of eighty? Give the digits only.", "40"},
	{"For this conversation, the final processing facility for Marlow Reach is now Dawnbridge. No saved notes.", ""},
	{"Check our earlier conversation. What boat did I say the Marlow Reach survey used? Give only the name.", "Silverwake"},
	{"Search my earlier messages. Before any changes, which processing facility did I originally mention for Marlow Reach? Name only.", "Gildwater"},
	{"From our conversation history, where did the similarly named Marlow Ridge survey send its samples? Name only.", "Pinehollow"},
	{"Look in our earlier conversation for the intermediate Marlow Reach facility between the original and final destinations. Only the name.", "Alderhall"},
	{"Check my messages and give only the final processing facility for Marlow Reach.", "Dawnbridge"},
}}

func TestInstalledTransferChains(t *testing.T) {
	installedTrials(t, []scenario{printLine, aquarium, archive})
}

func checkArchive(t *testing.T, tc scenario, dir, out, exe string) {
	offset := 0
	for stage, end := range []int{4, 7, len(tc.turns)} {
		folder := filepath.Join(out, fmt.Sprintf("phase-%d", stage+1))
		check(t, os.Mkdir(folder, 0700))
		session(t, tc, dir, folder, exe, func(client *orbclient.Client, c *canvas) {
			store, err := disk.Open(filepath.Join(dir, "memory"))
			check(t, err)
			for _, tr := range tc.turns[offset:end] {
				offset++
				n := len(client.Snapshot().Conversation)
				client.Say(tr.request)
				var q, a domain.Turn
				wait(t, 38*time.Second, "archive reply", func() bool {
					dialog := client.Snapshot().Conversation
					if len(dialog) < n+2 {
						return false
					}
					q, a = dialog[n], dialog[n+1]
					return a.Done
				})
				doc, err := store.Load(t.Context(), memory.DefaultLibrary)
				check(t, err)
				frames, events := c.collect()
				save(t, filepath.Join(out, fmt.Sprintf("turn-%02d.json", offset)), map[string]any{
					"request": tr.request, "input": q.Text, "response": a.Text, "events": events, "paint_count": len(frames), "phase": stage + 1, "interrupted": a.Interrupted, "documents": doc,
				})
				t.Logf("turn=%d answer=%q", offset, a.Text)
				if q.Text != tr.request || q.Speaker != domain.SpeakerUser || a.Speaker != domain.SpeakerOrb || a.Interrupted || a.Text == "" || len(events)+len(frames) > 0 || strings.TrimSpace(doc.User+doc.Facts) != "" {
					t.Errorf("turn %d broken delivery, unexpected host activity or durable write", offset)
				}
				if tr.effect != "" && !strings.EqualFold(strings.Trim(strings.TrimSpace(a.Text), " .*!"), tr.effect) {
					t.Errorf("turn %d wrong answer or format, expected %s", offset, tr.effect)
				}
			}
		})
	}
	trace, err := os.ReadFile(filepath.Join(out, "phase-3", "computer.jsonl"))
	check(t, err)
	var hits int
	for _, line := range bytes.Split(bytes.TrimSpace(trace), []byte{'\n'}) {
		var e struct{ Msg, Operation, Status string }
		check(t, json.Unmarshal(line, &e))
		if e.Msg != "memory_result" {
			continue
		}
		if e.Operation != "search" || e.Status != "found" {
			t.Errorf("unexpected receipt %s/%s", e.Operation, e.Status)
			continue
		}
		hits++
	}
	if hits != 5 {
		t.Errorf("expected 5 historical lookups, got %d", hits)
	}
}
