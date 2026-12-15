package realtime

import (
	"strings"
	"testing"
	"time"

	"orb.local/core/task"
)

func priorReceipt() task.Task {
	return task.Task{ID: "trip", Owner: "local", ConversationID: "previous", State: task.Completed, Origin: task.FromVoice, UpdatedAt: time.Now().Add(-time.Minute), Result: "The ferry leaves at 8:40."}
}

func TestReturnBriefYieldsPermanently(t *testing.T) {
	for _, reason := range []string{"speech", "typed", "stop", "suspend", "quiet", "stale", "other owner", "shared", "muted", "already heard", "expired", "another notice", "notified"} {
		t.Run(reason, func(t *testing.T) {
			receipt := priorReceipt()
			b := ReturnBrief{TaskID: receipt.ID, UpdatedAt: receipt.UpdatedAt, Text: "Trip update", Eligible: func() bool { return reason != "muted" }}
			p := newVoice()
			box := &taskBox{tasks: []task.Task{receipt}}
			r := openTest(t, p, box, RuntimeOptions{Owner: "local", ResultsSince: time.Now(), QuietHours: reason == "quiet"})
			requireOK(t, r.OfferReturn(b))
			switch reason {
			case "speech":
				p.Session.events <- Event{Kind: SpeechStarted}
				kind(t, r, SpeechStarted)
				p.Session.events <- Event{Kind: SpeechStopped, Abandoned: true}
				kind(t, r, SpeechStopped)
			case "typed":
				requireOK(t, r.SendText("New question"))
			case "stop":
				requireOK(t, r.Interrupt())
			case "suspend":
				requireOK(t, r.SuspendInput("dictation", time.Second))
				requireOK(t, r.ResumeInput("dictation"))
			case "another notice":
				requireOK(t, r.Enqueue(Delivery{ID: "alarm", Text: "Alarm", Urgent: true}))
				if !strings.Contains(readValue(t, p.Session.spoken), "Alarm") {
					t.Fatal("lost urgent notice")
				}
			default:
				box.mu.Lock()
				switch reason {
				case "stale":
					box.tasks[0].UpdatedAt = receipt.UpdatedAt.Add(time.Second)
				case "other owner":
					box.tasks[0].Owner = "other"
				case "shared":
					box.tasks[0].Audiences = []string{"one", "two"}
				case "already heard":
					box.tasks[0].Heard = true
				case "notified":
					box.tasks[0].Notified = true
				}
				box.mu.Unlock()
			}
			requireOK(t, r.invoke(func(c *conversation) error {
				if c.opening != nil {
					due := c.opening.ready
					if reason == "expired" {
						due = due.Add(2 * time.Second)
					}
					c.tryOpening(due)
				}
				if c.opening != nil || c.deliveries["result:trip"] != nil {
					t.Error("return survived", reason)
				}
				return nil
			}))
			requireOK(t, r.OfferReturn(b))
			requireOK(t, r.invoke(func(c *conversation) error {
				if c.opening != nil {
					t.Error("same session got a second chance")
				}
				return nil
			}))
		})
	}
}

func TestReturnBriefBargeInDropsEvenBeforePlayback(t *testing.T) {
	for _, started := range []bool{false, true} {
		p := newVoice()
		receipt := priorReceipt()
		box := &taskBox{tasks: []task.Task{receipt}}
		r := openTest(t, p, box, RuntimeOptions{Owner: "local", ResultsSince: time.Now(), Arbitration: DefaultArbitrationPolicy()})
		b := ReturnBrief{TaskID: receipt.ID, UpdatedAt: receipt.UpdatedAt, Text: "Trip update", Eligible: func() bool { return true }}
		requireOK(t, r.OfferReturn(b))
		noValue(t, p.Session.spoken)
		accepted := deliveryState(t, r, DeliveryAccepted)
		if accepted.ResultTaskID() != "trip" || !strings.Contains(readValue(t, p.Session.spoken), b.Text) {
			t.Fatal("lost opening identity")
		}
		if started {
			p.Session.events <- Event{Kind: ResponseAudio, ResponseID: accepted.ResponseID, Audio: []byte{1, 2}}
			kind(t, r, ResponseAudio)
			requireOK(t, r.PlaybackStarted(accepted.ResponseID))
		}
		p.Session.events <- Event{Kind: SpeechStarted}
		kind(t, r, PlaybackFlush)
		deliveryState(t, r, DeliveryDropped)
		requireOK(t, r.PlaybackCompleted(accepted.ResponseID))
		requireOK(t, r.invoke(func(c *conversation) error {
			if len(c.queue) > 0 || c.current != nil || c.opening != nil {
				t.Error("interrupted opening would replay")
			}
			return nil
		}))
		box.mu.Lock()
		if box.heard || box.notified != started {
			t.Error("wrong receipt after interruption")
		}
		box.mu.Unlock()
	}
}

func TestReturnDropsLateFirstAudio(t *testing.T) {
	p := newVoice()
	receipt := priorReceipt()
	box := &taskBox{tasks: []task.Task{receipt}}
	r := openTest(t, p, box, RuntimeOptions{Owner: "local", ResultsSince: time.Now()})
	requireOK(t, r.OfferReturn(ReturnBrief{TaskID: receipt.ID, UpdatedAt: receipt.UpdatedAt, Text: "Trip update", Eligible: func() bool { return true }}))
	accepted := deliveryState(t, r, DeliveryAccepted)
	requireOK(t, r.invoke(func(c *conversation) error {
		c.current.delivery.ready = time.Now().Add(-5 * time.Second)
		c.onResponse(Event{Kind: ResponseAudio, ResponseID: accepted.ResponseID, Audio: []byte{1, 2}})
		if c.current != nil || len(c.queue) > 0 {
			t.Error("late opener survived")
		}
		return nil
	}))
	deliveryState(t, r, DeliveryDropped)
	box.mu.Lock()
	defer box.mu.Unlock()
	if box.heard || box.notified {
		t.Fatal("late opening consumed receipt")
	}
}
