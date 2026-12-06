package acp

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
)

func TestLiveMatrix(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" {
		t.Skip("set ORB_IT=1 to probe the local agents")
	}
	c := New()
	t.Cleanup(c.Shutdown)
	known := c.Known()
	fmt.Println("AGENT\tAVAILABILITY\tVERSION\tLOAD\tMODES\tMODELS\tPROBLEM")
	probed := make([]domain.Agent, 0, len(known))
	for _, agent := range known {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		got := c.Probe(ctx, agent)
		cancel()
		probed = append(probed, got)
		fmt.Println(matrixLine(got))
		t.Log(matrixLine(got))
	}

	dir := t.TempDir()
	for _, id := range []domain.AgentID{"cursor", "opencode"} {
		var agent domain.Agent
		for _, a := range probed {
			if a.ID == id {
				agent = a
			}
		}
		if agent.Availability == domain.AgentMissing {
			t.Fatalf("%s is not installed", id)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		sid := domain.SessionID("live-" + string(id))
		remote, err := c.Start(ctx, agent, sid, dir, "")
		if err != nil {
			cancel()
			t.Fatalf("%s start: %v", id, err)
		}
		t.Logf("%s session %s", id, remote)
		if err := c.Prompt(ctx, sid, "Reply with exactly: pong"); err != nil {
			cancel()
			_ = c.Close(sid)
			t.Fatalf("%s prompt: %v", id, err)
		}
		text, stop, fail := waitPong(t, c.Events(), sid, 3*time.Minute)
		_ = c.Close(sid)
		cancel()
		fmt.Printf("PING %s stop=%s text=%q err=%v\n", id, stop, text, fail)
		t.Logf("PING %s stop=%s text=%q err=%v", id, stop, text, fail)
		if fail != nil {
			t.Fatalf("%s failed: %v", id, fail)
		}
		if stop != "end_turn" || !strings.Contains(strings.ToLower(text), "pong") {
			t.Fatalf("%s stop=%s text=%q", id, stop, text)
		}
	}
}

func matrixLine(a domain.Agent) string {
	modes := strings.Join(a.Modes, ",")
	if len(modes) > 100 {
		modes = modes[:100] + "…"
	}
	model := "-"
	if n := len(a.Models); n > 0 {
		model = fmt.Sprintf("%d, current %s", n, a.Models[0])
	}
	load := "no"
	if a.CanLoadSession {
		load = "yes"
	}
	ver := a.Version
	if ver == "" {
		ver = "-"
	}
	return fmt.Sprintf("%s\t%s\t%s\t%s\t%s\t%s\t%s", a.ID, a.Availability, ver, load, modes, model, a.Problem)
}

func waitPong(t *testing.T, ch <-chan application.AgentEvent, id domain.SessionID, d time.Duration) (string, string, error) {
	t.Helper()
	deadline := time.After(d)
	var text string
	for {
		select {
		case ev := <-ch:
			if ev.Session != id {
				continue
			}
			switch ev.Kind {
			case application.AgentEntry:
				if ev.Entry.Kind == domain.EntryAgent {
					text = ev.Entry.Text
				}
			case application.AgentTurnEnded:
				return text, ev.StopReason, nil
			case application.AgentFailed:
				return text, "", ev.Err
			}
		case <-deadline:
			t.Fatalf("%s timed out waiting for a turn, text so far %q", id, text)
			return text, "", nil
		}
	}
}
