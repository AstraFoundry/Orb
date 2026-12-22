package realtime

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestBargeOutcomesMatchGrokTelemetry(t *testing.T) {
	got := []string{OutcomeBargedIn, OutcomeCallerHolds, OutcomeAnsweredLive, OutcomeCarriedLive}
	want := []string{
		"dropped_caller_barged_in",
		"dropped_caller_holds",
		"dropped_answered_live",
		"carried_by_live_response",
	}
	if len(got) != len(want) {
		t.Fatalf("outcomes = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("outcome[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestDefaultArbitrationPolicy(t *testing.T) {
	policy := DefaultArbitrationPolicy()
	if policy.MinBargeInDuration != 200*time.Millisecond || !policy.BackchannelGuard || policy.QuietAfterTurn != 800*time.Millisecond {
		t.Fatalf("default policy = %+v", policy)
	}
	if !policy.Enabled() || policy.Window() != 200*time.Millisecond || policy.QuietAfter() != 800*time.Millisecond {
		t.Fatalf("default window = %s quiet = %s", policy.Window(), policy.QuietAfter())
	}
	var zero ArbitrationPolicy
	if zero.Enabled() || zero.Window() != 0 || zero.QuietAfter() != 800*time.Millisecond {
		t.Fatalf("zero policy = %+v window %s", zero, zero.Window())
	}
}

func (s *fakeSession) ClassifyOverlap(ctx context.Context, text string) bool {
	return s.classify != nil && s.classify(ctx, text)
}

func TestSpeechContentIsIndependentOfLanguage(t *testing.T) {
	for _, text := range []string{"嗯", "对。", "好的", "okay", "Právě tak", "Oui", "停", "42", "👌"} {
		if !HasSpeechText(text) {
			t.Fatalf("missed %q", text)
		}
	}
	for _, text := range []string{"", "  ", "……", "。！"} {
		if HasSpeechText(text) {
			t.Fatalf("accepted noise %q", text)
		}
	}
}

func TestStaySilentPlan(t *testing.T) {
	speak := func(s TurnSignals, reason string) {
		t.Helper()
		got := StaySilentPlan(s)
		if got.Action != Speak || got.Reason != reason {
			t.Fatalf("signals %+v -> %+v, want speak %s", s, got, reason)
		}
	}
	silent := func(s TurnSignals, reason string) {
		t.Helper()
		got := StaySilentPlan(s)
		if got.Action != StaySilent || got.Reason != reason {
			t.Fatalf("signals %+v -> %+v, want stay silent %s", s, got, reason)
		}
	}

	speak(TurnSignals{}, ReasonClear)
	speak(TurnSignals{Urgent: true}, ReasonUrgent)
	speak(TurnSignals{Urgent: true, TheyJustTalked: true, QuietHours: true, AlreadySpokeThisTurn: true}, ReasonUrgent)
	speak(TurnSignals{NewsOwed: true}, ReasonNewsOwed)
	speak(TurnSignals{ReceiptOwed: true}, ReasonReceiptOwed)
	speak(TurnSignals{AlreadySpokeThisTurn: true, NewsOwed: true}, ReasonNewsOwed)
	speak(TurnSignals{AlreadySpokeThisTurn: true, ReceiptOwed: true}, ReasonReceiptOwed)

	silent(TurnSignals{Urgent: true, UserSpeaking: true}, ReasonUserSpeaking)
	silent(TurnSignals{Urgent: true, InputSuspended: true}, ReasonInputSuspended)
	silent(TurnSignals{UserSpeaking: true, NewsOwed: true}, ReasonUserSpeaking)
	silent(TurnSignals{InputSuspended: true}, ReasonInputSuspended)
	silent(TurnSignals{QuietHours: true}, ReasonQuietHours)
	silent(TurnSignals{QuietHours: true, NewsOwed: true, ReceiptOwed: true}, ReasonQuietHours)
	silent(TurnSignals{TheyJustTalked: true}, ReasonTheyJustTalked)
	silent(TurnSignals{TheyJustTalked: true, NewsOwed: true, ReceiptOwed: true}, ReasonTheyJustTalked)
	silent(TurnSignals{AlreadySpokeThisTurn: true}, ReasonAlreadySpoke)
	silent(TurnSignals{AlreadySpokeThisTurn: true, TheyJustTalked: true, NewsOwed: true}, ReasonTheyJustTalked)
}

func TestHoldCarriesBackchannelAndShortStop(t *testing.T) {
	now := time.Unix(0, 0)
	policy := DefaultArbitrationPolicy()

	t.Run("short blip", func(t *testing.T) {
		arb := TurnArbitrator{Policy: policy}
		if !arb.begin(now, "response", "notice") {
			t.Fatal("hold did not arm")
		}
		effect, commit, ok := arb.observeStop(now.Add(40 * time.Millisecond))
		if !ok || commit || effect.metric.Outcome != OutcomeCarriedLive || effect.metric.Interrupted || effect.metric.Backchannel {
			t.Fatalf("stop = %+v commit %v ok %v", effect.metric, commit, ok)
		}
		if effect.metric.Overlap != 40*time.Millisecond {
			t.Fatalf("overlap = %s", effect.metric.Overlap)
		}
		if arb.holding() {
			t.Fatal("hold stayed open")
		}
	})

	t.Run("backchannel past the window", func(t *testing.T) {
		arb := TurnArbitrator{Policy: policy}
		arb.begin(now, "response", "notice")
		arb.hold.backchannel = true
		if _, ok := arb.observeDeadline(now.Add(200 * time.Millisecond)); ok {
			t.Fatal("deadline flushed a backchannel")
		}
		effect, commit, ok := arb.observeStop(now.Add(350 * time.Millisecond))
		if !ok || commit || effect.metric.Outcome != OutcomeCarriedLive || !effect.metric.Backchannel || effect.metric.Interrupted {
			t.Fatalf("stop = %+v commit %v ok %v", effect.metric, commit, ok)
		}
	})

	t.Run("uh-huh", func(t *testing.T) {
		arb := TurnArbitrator{Policy: policy}
		arb.begin(now, "response", "notice")
		arb.hold.backchannel = true
		effect, commit, ok := arb.observeStop(now.Add(30 * time.Millisecond))
		if !ok || commit || !effect.metric.Backchannel || effect.metric.Outcome != OutcomeCarriedLive {
			t.Fatalf("stop = %+v commit %v ok %v", effect.metric, commit, ok)
		}
	})
}

func TestHoldCommitsGenuineSpeech(t *testing.T) {
	now := time.Unix(0, 0)
	policy := DefaultArbitrationPolicy()

	t.Run("window elapsed", func(t *testing.T) {
		arb := TurnArbitrator{Policy: policy}
		arb.begin(now, "response", "notice")
		if _, ok := arb.observeDeadline(now.Add(199 * time.Millisecond)); ok {
			t.Fatal("committed before the window")
		}
		effect, ok := arb.observeDeadline(now.Add(200 * time.Millisecond))
		if !ok || effect.metric.Outcome != OutcomeBargedIn || !effect.metric.Interrupted || effect.metric.Backchannel {
			t.Fatalf("deadline = %+v ok %v", effect.metric, ok)
		}
		if effect.metric.Overlap != 200*time.Millisecond {
			t.Fatalf("overlap = %s", effect.metric.Overlap)
		}
	})

	t.Run("stop phrase", func(t *testing.T) {
		arb := TurnArbitrator{Policy: policy}
		arb.begin(now, "response", "notice")
		effect := arb.commit(now.Add(15 * time.Millisecond))
		if effect.metric.Outcome != OutcomeBargedIn || !effect.metric.Interrupted || effect.metric.Backchannel {
			t.Fatalf("transcript = %+v", effect.metric)
		}
		if effect.metric.Overlap != 15*time.Millisecond {
			t.Fatalf("overlap = %s", effect.metric.Overlap)
		}
	})
}

func TestBackchannelAndShortBlipCarryPlayback(t *testing.T) {
	t.Run("short blip", func(t *testing.T) {
		metrics := make(chan BargeInMetric, 4)
		r, s := startPlayback(t, RuntimeOptions{
			Arbitration: DefaultArbitrationPolicy(),
			OnBargeIn:   func(m BargeInMetric) { metrics <- m },
		})
		s.events <- Event{Kind: SpeechStarted}
		s.events <- Event{Kind: SpeechStopped}
		rejectFlush(t, r, 300*time.Millisecond)
		metric := readMetric(t, metrics)
		if metric.Outcome != OutcomeCarriedLive || metric.Interrupted || metric.Backchannel {
			t.Fatalf("metric = %+v", metric)
		}
		if metric.Overlap >= 200*time.Millisecond {
			t.Fatalf("blip overlap = %s", metric.Overlap)
		}
		finishHeard(t, r, s)
	})

	for _, text := range []string{"嗯", "uh-huh", "Exacto", "はい"} {
		t.Run(text, func(t *testing.T) {
			metrics := make(chan BargeInMetric, 4)
			r, s := startPlayback(t, RuntimeOptions{
				Arbitration: DefaultArbitrationPolicy(),
				OnBargeIn:   func(m BargeInMetric) { metrics <- m },
			})
			started, release := make(chan struct{}), make(chan struct{})
			s.classify = func(ctx context.Context, got string) bool {
				close(started)
				select {
				case <-release:
					return got == text
				case <-ctx.Done():
					return false
				}
			}
			s.events <- Event{Kind: SpeechStarted, TracksSustain: true}
			s.events <- Event{Kind: TranscriptPartial, Text: text}
			awaitWhere(t, r, func(ev Event) bool {
				return ev.Kind == TranscriptPartial && ev.Text == text
			})
			final, accept := PendingTranscript(text, time.Now())
			s.events <- final
			readValue(t, started)
			requireOK(t, r.SendAudio([]byte{0, 0}))
			readValue(t, s.sounds)
			rejectFlush(t, r, 250*time.Millisecond)
			close(release)
			if readValue(t, accept) {
				t.Fatal("passive acknowledgement started a new response")
			}
			awaitWhere(t, r, func(ev Event) bool { return ev.Kind == PlaybackUnduck })
			metric := readMetric(t, metrics)
			if metric.Outcome != OutcomeCarriedLive || metric.Interrupted || !metric.Backchannel {
				t.Fatalf("metric = %+v", metric)
			}
			finishHeard(t, r, s)
		})
	}
}

func TestGenuineSpeechFlushesPlayback(t *testing.T) {
	t.Run("window elapsed", func(t *testing.T) {
		metrics := make(chan BargeInMetric, 4)
		r, s := startPlayback(t, RuntimeOptions{
			Arbitration: DefaultArbitrationPolicy(),
			OnBargeIn:   func(m BargeInMetric) { metrics <- m },
		})
		s.events <- Event{Kind: SpeechStarted}
		ev := kind(t, r, PlaybackFlush)
		if ev.DeliveryID != "notice" || ev.ResponseID != "announcement" || ev.Outcome != OutcomeBargedIn || !ev.Interrupted {
			t.Fatalf("flush = %+v", ev)
		}
		metric := readMetric(t, metrics)
		if metric.Outcome != OutcomeBargedIn || !metric.Interrupted || metric.Backchannel {
			t.Fatalf("metric = %+v", metric)
		}
		if metric.Overlap < 150*time.Millisecond {
			t.Fatalf("overlap = %s", metric.Overlap)
		}
	})

	t.Run("stop phrase", func(t *testing.T) {
		metrics := make(chan BargeInMetric, 4)
		r, s := startPlayback(t, RuntimeOptions{
			Arbitration: DefaultArbitrationPolicy(),
			OnBargeIn:   func(m BargeInMetric) { metrics <- m },
		})
		s.events <- Event{Kind: SpeechStarted}
		s.events <- Event{Kind: TranscriptFinal, Text: "停一下"}
		ev := kind(t, r, PlaybackFlush)
		if ev.DeliveryID != "notice" || ev.Outcome != OutcomeBargedIn {
			t.Fatalf("flush = %+v", ev)
		}
		metric := readMetric(t, metrics)
		if metric.Outcome != OutcomeBargedIn || !metric.Interrupted || metric.Backchannel {
			t.Fatalf("metric = %+v", metric)
		}
		if metric.Overlap <= 0 || metric.Overlap >= 200*time.Millisecond {
			t.Fatalf("overlap = %s", metric.Overlap)
		}
	})
}

func TestQuietHoursYieldsNonUrgentSpeech(t *testing.T) {
	p := newVoice()
	r := openTest(t, p, nil, RuntimeOptions{QuietHours: true})
	requireOK(t, r.Enqueue(Delivery{ID: "later", Text: "a later note"}))
	select {
	case text := <-p.Session.spoken:
		t.Fatalf("spoke during quiet hours: %s", text)
	case <-time.After(400 * time.Millisecond):
	}
	requireOK(t, r.Enqueue(Delivery{ID: "now", Text: "need you", Urgent: true}))
	if !strings.Contains(readValue(t, p.Session.spoken), "need you") {
		t.Fatal("urgent delivery stayed silent")
	}
}

func startPlayback(t *testing.T, opts RuntimeOptions) (*Runtime, *fakeSession) {
	t.Helper()
	p := newVoice()
	r := openTest(t, p, nil, opts)
	s := p.Session
	requireOK(t, r.Enqueue(Delivery{ID: "notice", Text: "a notification", Urgent: true}))
	deliveryState(t, r, DeliveryAccepted)
	readValue(t, s.spoken)
	s.events <- Event{Kind: ResponseAudio, ResponseID: "announcement", Audio: []byte{1, 2}}
	kind(t, r, ResponseAudio)
	requireOK(t, r.PlaybackStarted("announcement"))
	return r, s
}

func finishHeard(t *testing.T, r *Runtime, s *fakeSession) {
	t.Helper()
	requireOK(t, r.PlaybackCompleted("announcement"))
	s.events <- Event{Kind: ResponseDone, ResponseID: "announcement"}
	ev := awaitWhere(t, r, func(ev Event) bool {
		return ev.Kind == DeliveryChanged && ev.Delivery != nil && ev.Delivery.State == DeliveryHeard
	})
	if ev.DeliveryID != "notice" {
		t.Fatalf("heard delivery = %+v", ev)
	}
}

func awaitWhere(t *testing.T, r *Runtime, match func(Event) bool) Event {
	t.Helper()
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	for {
		select {
		case ev, ok := <-r.Events():
			if !ok {
				t.Fatal("voice event stream closed")
			}
			if ev.Kind == PlaybackFlush {
				t.Fatalf("playback flushed: %+v", ev)
			}
			if match(ev) {
				return ev
			}
		case <-timer.C:
			t.Fatal("timed out waiting for a voice event")
		}
	}
}

func rejectFlush(t *testing.T, r *Runtime, wait time.Duration) {
	t.Helper()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		select {
		case ev, ok := <-r.Events():
			if !ok {
				t.Fatal("voice event stream closed")
			}
			if ev.Kind == PlaybackFlush {
				t.Fatalf("playback flushed: %+v", ev)
			}
		case <-timer.C:
			return
		}
	}
}

func readMetric(t *testing.T, metrics <-chan BargeInMetric) BargeInMetric {
	t.Helper()
	select {
	case metric := <-metrics:
		return metric
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for a barge-in metric")
		return BargeInMetric{}
	}
}

func TestManagedTurnAfterGeneration(t *testing.T) {
	for _, tc := range []struct {
		text     string
		listener bool
	}{{"O K.", true}, {"好的。", true}, {"O.K.", true}, {"O. K.", true}, {"OK, stop.", false}, {"停下。", false}, {"yes", false}, {"好的。", false}, {"yes", true}} {
		t.Run(tc.text, func(t *testing.T) {
			r, s := startPlayback(t, RuntimeOptions{Arbitration: DefaultArbitrationPolicy()})
			s.classify = func(context.Context, string) bool { return tc.listener }
			s.events <- Event{Kind: ResponseDone, ResponseID: "announcement"}
			kind(t, r, ResponseDone)
			s.events <- Event{Kind: SpeechStarted, TracksSustain: true}
			kind(t, r, PlaybackDuck)
			final, reply := PendingTranscript(tc.text, time.Now())
			s.events <- final
			wantReply := !tc.listener
			if got := readValue(t, reply); got != wantReply {
				t.Fatalf("start reply = %v", got)
			}
			if wantReply {
				kind(t, r, PlaybackFlush)
				kind(t, r, TranscriptFinal)
			} else {
				if ev := kind(t, r, TranscriptFinal); ev.Outcome != OutcomeCarriedLive || ev.accept != nil {
					t.Fatalf("unexpected final %+v", ev)
				}
				kind(t, r, PlaybackUnduck)
				requireOK(t, r.PlaybackCompleted("announcement"))
				deliveryState(t, r, DeliveryHeard)
			}
		})
	}
}

func TestManagedSpeechDeadlineAndInputFence(t *testing.T) {
	for _, scenario := range []string{"sustained", "abandoned", "timeout", "stop"} {
		t.Run(scenario, func(t *testing.T) {
			r, s := startPlayback(t, RuntimeOptions{Arbitration: DefaultArbitrationPolicy()})
			s.events <- Event{Kind: SpeechStarted, TracksSustain: true}
			kind(t, r, PlaybackDuck)
			s.events <- Event{Kind: SpeechSustained, ResponseID: "stale"}
			if scenario != "sustained" {
				s.events <- Event{Kind: TranscriptPartial, Text: "好"}
				kind(t, r, TranscriptPartial)
			}
			requireOK(t, r.invoke(func(c *conversation) error {
				h := c.arbitrator.hold
				if h == nil || h.grace != 3*time.Second || c.resumeInput == nil {
					t.Error("stale signal changed the active input fence")
					return nil
				}
				h.at = time.Now().Add(-1500 * time.Millisecond)
				c.expireBarge(time.Now())
				if c.arbitrator.hold != h || c.resumeInput == nil {
					t.Error("short utterance did not wait for final recognition")
				}
				if scenario == "timeout" {
					c.expireBarge(h.at.Add(3 * time.Second))
				}
				return nil
			}))
			switch scenario {
			case "sustained":
				s.events <- Event{Kind: SpeechSustained, ResponseID: "announcement"}
			case "abandoned":
				s.events <- Event{Kind: SpeechStopped, Abandoned: true}
			case "stop":
				requireOK(t, r.Interrupt())
			}
			kind(t, r, PlaybackFlush)
			if scenario == "stop" || scenario == "abandoned" {
				final, accept := PendingTranscript("Click", time.Now())
				s.events <- final
				if readValue(t, accept) {
					t.Fatal("stale final launched a reply")
				}
			}
		})
	}
}

func TestPendingListenerDecisionHasOneOwner(t *testing.T) {
	for _, scenario := range []string{"timeout", "stop", "suspend"} {
		t.Run(scenario, func(t *testing.T) {
			r, s := startPlayback(t, RuntimeOptions{Arbitration: DefaultArbitrationPolicy()})
			started, cancelled := make(chan struct{}), make(chan struct{})
			s.classify = func(ctx context.Context, text string) bool {
				close(started)
				<-ctx.Done()
				close(cancelled)
				return true
			}
			s.events <- Event{Kind: SpeechStarted, TracksSustain: true}
			kind(t, r, PlaybackDuck)
			final, accept := PendingTranscript("okay", time.Now())
			s.events <- final
			readValue(t, started)
			switch scenario {
			case "timeout":
				requireOK(t, r.invoke(func(c *conversation) error {
					c.expireBarge(c.arbitrator.hold.decision.deadline)
					return nil
				}))
			case "stop":
				requireOK(t, r.Interrupt())
			case "suspend":
				requireOK(t, r.SuspendInput("test", time.Second))
			}
			readValue(t, cancelled)
			if got := readValue(t, accept); got != (scenario == "timeout") {
				t.Fatalf("start reply = %v", got)
			}
			kind(t, r, PlaybackFlush)
		})
	}
}
