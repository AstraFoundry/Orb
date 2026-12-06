package proactive

import (
	"context"
	"sync"

	"orb.local/core/perception"
	"orb.local/core/proactive"
	"orb.local/core/realtime"
	"orb.local/core/task"
)

// Run owns daemon-lifetime scheduling, media evaluation and task observation.
func Run(ctx context.Context, scheduler *proactive.Scheduler, tasks task.Manager, screen perception.Screen, media *proactive.Media, monitor proactive.Evaluator) error {
	if tasks != nil {
		unsubscribe := tasks.Subscribe(func(event task.Event) {
			if err := scheduler.ObserveTask(ctx, event); err != nil && scheduler.OnError != nil {
				scheduler.OnError(err)
			}
		})
		defer unsubscribe()
	}
	if err := scheduler.RecoverRuns(ctx); err != nil {
		return err
	}
	var workers sync.WaitGroup
	workers.Go(func() { scheduler.RunMonitors(ctx, screen, media, monitor) })
	scheduler.Run(ctx)
	workers.Wait()
	return nil
}

// QueueVoice feeds existing and new announcements into one live connection.
// Continue draining Runtime.Events on a separate worker, including receipts.
func QueueVoice(ctx context.Context, scheduler *proactive.Scheduler, voice *realtime.Runtime) error {
	for {
		changes := scheduler.Changed()
		if err := scheduler.QueueFeed(voice.Enqueue); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changes:
		}
	}
}
