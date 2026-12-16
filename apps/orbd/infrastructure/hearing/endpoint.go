package hearing

import (
	"context"
	"slices"

	"orb.local/core/application"
)

// A local decode can run during a pause. DeepSeek starts at the ordinary
// endpoint and waits asynchronously. Only the stream loop may end
// the turn. A separate, buffered result per attempt lets the microphone
// keep running even if cancellation reaches the worker late.
type endpointDecode struct {
	cancel   context.CancelFunc
	done     chan transcript
	terminal []application.HearingEvent
	preRoll  []float32
}

type transcript struct {
	text string
	err  error
}

func (s *stream) beginEndpoint() {
	ctx, cancel := context.WithCancel(s.streamCtx)
	job := &endpointDecode{cancel: cancel, done: make(chan transcript, 1)}
	s.endpoint = job
	samples, draft := slices.Clone(s.tail), s.draft
	go func() {
		text, err := s.decodeAll(ctx, samples, draft)
		job.done <- transcript{text, err}
	}()
}

func (s *stream) dropEndpoint() {
	if s.endpoint != nil {
		s.endpoint.cancel()
		s.endpoint = nil
	}
}

// A nil channel disables the select arm until the ordinary silence rule fires.
func (s *stream) endpointResult() <-chan transcript {
	if s.endpoint == nil || len(s.endpoint.terminal) == 0 {
		return nil
	}
	return s.endpoint.done
}

// Speech can resume even after the silence threshold while the decoder is
// finishing a decode. Keep it in the same turn until we submit the final.
func (s *stream) continueEndpoint(pcm []float32, speech bool) bool {
	job := s.endpoint
	if job == nil {
		return false
	}
	if speech {
		s.tail = append(s.tail, job.preRoll...)
		s.turn.ended = false
		s.dropEndpoint()
		return false
	}
	if !s.turn.ended {
		return false
	}
	job.preRoll = append(job.preRoll, pcm...)
	if len(job.preRoll) > preRoll {
		job.preRoll = job.preRoll[len(job.preRoll)-preRoll:]
	}
	return true
}

// A select may pick a finished decode while the user is already speaking
// again. Check the bounded set of frames queued at receipt before publishing.
func (s *stream) submitEndpoint(result transcript) bool {
	job := s.endpoint
	for range len(s.in) {
		if !s.processPCM(<-s.in) {
			return false
		}
		if job != s.endpoint {
			return true
		}
	}
	if s.streamCtx.Err() != nil {
		return false
	}
	return s.emit(s.completeTurn(job.terminal, result.text, result.err))
}
