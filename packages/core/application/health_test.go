package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/application/fakes"
)

func TestHealthOmitsSentencesWhenUnconfigured(t *testing.T) {
	app := application.New(application.Deps{Store: fakes.NewStore(), ExternalTriggers: true, SkipAgentProbe: true})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := app.Start(ctx); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		h := app.Snapshot().Health
		if !h.CheckedAt.IsZero() {
			if h.Brain.State != application.NotReady || h.Brain.Detail != "" || h.Brain.Progress != -1 {
				t.Fatalf("brain %+v", h.Brain)
			}
			if h.Voice.State != application.NotReady || h.Voice.Detail != "" || h.Voice.Progress != -1 {
				t.Fatalf("voice %+v", h.Voice)
			}
			if strings.Contains(h.Brain.Detail, "No language") || strings.Contains(h.Voice.Detail, "Not configured") {
				t.Fatalf("%+v %+v", h.Brain, h.Voice)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("health was not checked")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
