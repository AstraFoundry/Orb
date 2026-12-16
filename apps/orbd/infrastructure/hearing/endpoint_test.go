package hearing

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"orb.local/core/application"
)

type pendingDecode struct {
	ctx    context.Context
	answer chan transcript
}

type controlledDecoder chan pendingDecode

func (d controlledDecoder) Decode(ctx context.Context, _ []float32, _ string, _ []string) (string, error) {
	request := pendingDecode{ctx, make(chan transcript, 1)}
	d <- request
	// A worker is allowed to return even after cancellation.
	answer := <-request.answer
	return answer.text, answer.err
}

func localStream() (*stream, controlledDecoder) {
	d := make(controlledDecoder, 8)
	s := newStream(&Ear{}, d, &levelVAD{}, nil)
	s.local = true
	go s.run()
	return s, d
}

func TestLocalEndpointWaitsForSilence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, requests := localStream()
		defer s.Close()
		feed(s, sampleRate*3/10, 0.2)
		waitKind(t, s, application.SpeechStarted)
		feed(s, sampleRate/5, 0)
		req := <-requests
		req.answer <- transcript{text: "Show me."}
		synctest.Wait()
		if len(s.events) != 0 {
			t.Fatal("early transcript submitted during pause")
		}
		feed(s, sampleRate*4/10, 0)
		if got := waitKind(t, s, application.SpeechFinal); got != "Show me." {
			t.Fatalf("got %q", got)
		}
		synctest.Wait()
		if len(requests) != 0 || len(s.events) != 0 {
			t.Fatal("duplicate decode or event")
		}
	})
}

func TestResumeCancelsEndpoint(t *testing.T) {
	for _, pause := range []int{200, 700} {
		synctest.Test(t, func(t *testing.T) {
			s, requests := localStream()
			defer s.Close()
			feed(s, sampleRate*3/10, 0.2)
			waitKind(t, s, application.SpeechStarted)
			feed(s, sampleRate*pause/1000, 0)
			first := <-requests
			synctest.Wait()
			feed(s, sampleRate/5, 0.2)
			synctest.Wait()
			if first.ctx.Err() == nil {
				t.Fatalf("%d ms pause, resumed speech did not cancel decode", pause)
			}
			first.answer <- transcript{text: "Click."}
			synctest.Wait()
			// A resumed long turn may have scheduled a fresh partial.
			if len(requests) > 0 {
				(<-requests).answer <- transcript{}
				synctest.Wait()
			}
			if len(s.events) != 0 {
				t.Fatal("obsolete command or duplicate onset")
			}
			feed(s, sampleRate*6/10, 0)
			second := <-requests
			second.answer <- transcript{text: "Click. No, only point."}
			if got := waitKind(t, s, application.SpeechFinal); got != "Click. No, only point." {
				t.Fatalf("got %q", got)
			}
		})
	}
}

func TestLocalEndpointNeverUsesDraftOnFailure(t *testing.T) {
	for _, err := range []error{nil, errors.New("worker failed")} {
		synctest.Test(t, func(t *testing.T) {
			s, requests := localStream()
			defer s.Close()
			feed(s, sampleRate, 0.2)
			(<-requests).answer <- transcript{text: "Click."}
			waitKind(t, s, application.SpeechPartial)
			feed(s, sampleRate, 0)
			(<-requests).answer <- transcript{err: err}
			synctest.Wait()
			if len(s.events) != 1 {
				t.Fatalf("events %d", len(s.events))
			}
			if event := <-s.events; event.Kind != application.SpeechAbandoned || event.Text != "" {
				t.Fatalf("draft escaped %+v", event)
			}
		})
	}
}

func TestLocalCloseAbortsEndpoint(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, requests := localStream()
		feed(s, sampleRate/4, 0.2)
		waitKind(t, s, application.SpeechStarted)
		feed(s, sampleRate, 0)
		req := <-requests
		s.Close()
		synctest.Wait()
		if req.ctx.Err() == nil {
			t.Fatal("worker still active")
		}
		if _, ok := <-s.events; ok {
			t.Fatal("event after close")
		}
		req.answer <- transcript{text: "Click."}
	})
}

func TestStalePreviewDoesNotClearNewPreview(t *testing.T) {
	s := &stream{gen: 1, previewing: true}
	if events := s.onPreview(previewResult{text: "Click."}); len(events) > 0 || !s.previewing {
		t.Fatal("stale preview changed current turn")
	}
}

func TestQueuedSpeechTakesPriorityOverCompletedDecode(t *testing.T) {
	s := newStream(&Ear{}, &fakeDecoder{}, &levelVAD{}, nil)
	defer s.Close()
	s.local = true
	s.turn = turnState{started: true, ended: true, heard: sampleRate / 3}
	ctx, cancel := context.WithCancel(s.streamCtx)
	defer cancel()
	s.endpoint = &endpointDecode{cancel: cancel, terminal: []application.HearingEvent{{Kind: application.SpeechFinal}}}
	feed(s, sampleRate/10, 0)
	feed(s, sampleRate/50, 0.2)
	if !s.submitEndpoint(transcript{text: "Click."}) || len(s.events) != 0 || ctx.Err() == nil || s.turn.ended {
		t.Fatal("lost queued correction to completed result")
	}
}

func TestFailedCloudDecodeDoesNotSubmitDraft(t *testing.T) {
	s := newStream(&Ear{}, &fakeDecoder{}, &levelVAD{}, nil)
	defer s.Close()
	s.draft = "Click."
	events := s.completeTurn([]application.HearingEvent{{Kind: application.SpeechFinal, Text: s.draft}}, "", errors.New("offline"))
	if len(events) != 1 || events[0].Kind != application.SpeechAbandoned || events[0].Text != "" {
		t.Fatal(events)
	}
}

func TestDeepSeekFinalRemainsInterruptibleWithoutEarlyUpload(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		requests := make(controlledDecoder, 4)
		s := newStream(&Ear{}, &cloudDecoder{target: CloudTarget{Provider: "deepseek"}}, &levelVAD{}, nil)
		s.dec = requests
		go s.run()
		defer s.Close()
		feed(s, sampleRate*3/10, .2)
		waitKind(t, s, application.SpeechStarted)
		feed(s, sampleRate/5, 0)
		synctest.Wait()
		if len(requests) != 0 {
			t.Fatal("early final request")
		}
		feed(s, sampleRate*4/10, 0)
		first := <-requests
		feed(s, sampleRate/5, .2)
		synctest.Wait()
		if first.ctx.Err() == nil {
			t.Fatal("late HTTP response could execute the superseded request")
		}
		first.answer <- transcript{text: "Click."}
		synctest.Wait()
		if len(requests) > 0 {
			(<-requests).answer <- transcript{}
			synctest.Wait()
		}
		if len(s.events) != 0 {
			t.Fatal("stale speech emitted")
		}
		feed(s, sampleRate*6/10, 0)
		next := <-requests
		next.answer <- transcript{text: "Click. No, just point."}
		if got := waitKind(t, s, application.SpeechFinal); got != "Click. No, just point." {
			t.Fatal(got)
		}
	})
}

func TestCloudRouteOverridesResidentLocalDecoder(t *testing.T) {
	target := CloudTarget{Provider: "deepseek", APIKey: "test"}
	e := &Ear{decoder: make(controlledDecoder), newActivity: func() activity { return &levelVAD{} }, ResolveCloud: func(context.Context) (CloudTarget, bool) { return target, true }}
	if err := e.Warm(t.Context()); err != nil {
		t.Fatal(err)
	}
	d, err := e.resolve(t.Context())
	if _, ok := d.(*cloudDecoder); err != nil || !ok {
		t.Fatal("resident local worker overrode selected cloud ASR")
	}
	target.APIKey = ""
	if _, err := e.resolve(t.Context()); err == nil {
		t.Fatal("missing key silently fell back")
	}
	if d := e.Check(t.Context()); d.State != application.NotReady {
		t.Fatal(d)
	}
}

func TestDeepSeekSustainedRequiresVoicedSamples(t *testing.T) {
	s := newStream(&Ear{}, &cloudDecoder{target: CloudTarget{Provider: "deepseek"}}, &levelVAD{}, nil)
	defer s.Close()
	chunk := func(ms int, voiced bool) []application.HearingEvent {
		t.Helper()
		samples := make([]float32, sampleRate*ms/1000)
		if voiced {
			for i := range samples {
				samples[i] = .2
			}
		}
		events, _, done := s.consume(samples)
		if done {
			t.Fatal("unexpected endpoint")
		}
		return events
	}
	if e := chunk(192, true); len(e) != 1 || e[0].Kind != application.SpeechStarted || !e[0].TracksSustain {
		t.Fatal(e)
	}
	if len(chunk(400, false)) != 0 || len(chunk(192, true)) != 0 {
		t.Fatal("long pause was counted as continued speech")
	}
	s.reset()
	chunk(192, true)
	chunk(128, false)
	chunk(128, true)
	if len(chunk(128, false)) != 0 {
		t.Fatal("trailing silence caused interruption")
	}
	if e := chunk(64, true); len(e) != 1 || e[0].Kind != application.SpeechSustained {
		t.Fatalf("missing duration signal: %v", e)
	}
	if len(chunk(128, true)) != 0 {
		t.Fatal("duplicate duration signal")
	}
}
