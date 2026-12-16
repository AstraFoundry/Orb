package server_test

import (
	"context"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/inputgate"
	"orb.local/core/protocol"
	"orb.local/desktop/infrastructure/orbclient"
)

func TestComputerReviewDoesNotBlockAudioAndCancelsOnBargeIn(t *testing.T) {
	testCancellation(t, protocol.ActionComputer, protocol.ComputerStep{Op: "click"})
}

func TestWindowPreviewDoesNotBlockAudioAndCancelsOnBargeIn(t *testing.T) {
	testCancellation(t, protocol.ActionWindowPreview, protocol.WindowPreview{Frame: "only-this-call"})
}

func testCancellation(t *testing.T, action string, args any) {
	t.Helper()
	dir := t.TempDir()
	s, _ := start(t, dir, "voice")
	started, stopped := make(chan struct{}), make(chan struct{})
	c := orbclient.New(orbclient.Options{Dir: dir, NewAudio: func() application.AudioDuplex { return &device{} },
		Action: func(ctx context.Context, a protocol.Action) (any, error) {
			if a.Name == action {
				close(started)
				<-ctx.Done()
				close(stopped)
				return nil, ctx.Err()
			}
			return a.Name, nil
		}})
	t.Cleanup(c.Disconnect)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if err := c.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	turn, interrupt := context.WithCancel(ctx)
	defer interrupt()
	done := make(chan error, 1)
	go func() {
		_, err := s.Action(turn, action, args)
		done <- err
	}()
	await(t, started)
	c.Listen(true)
	wait(t, func() bool { return s.Orb.Levels().Mic.Level > 0 })
	interrupt()
	if err := await(t, done); err != context.Canceled {
		t.Fatalf("interrupt: %v", err)
	}
	await(t, stopped)
}

func TestHostWaitsForTurnBeforeDispatch(t *testing.T) {
	dir := t.TempDir()
	s, _ := start(t, dir, "voice")
	checks := 0
	c := orbclient.New(orbclient.Options{Dir: dir, Action: func(ctx context.Context, a protocol.Action) (any, error) {
		if a.Name != protocol.ActionComputer {
			return a.Name, nil
		}
		for {
			again, err := inputgate.BeforeDispatch(ctx)
			if err != nil {
				return nil, err
			}
			if !again {
				return "ok", nil
			}
		}
	}})
	t.Cleanup(c.Disconnect)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if err := c.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	ctx = inputgate.With(ctx, func(context.Context) (bool, error) { checks++; return checks == 1, nil })
	got, err := s.Action(ctx, protocol.ActionComputer, protocol.ComputerStep{Op: "click"})
	if err != nil || string(got) != "\"ok\"" || checks != 2 {
		t.Fatalf("reply=%s checks=%d err=%v", got, checks, err)
	}
}
