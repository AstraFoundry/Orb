package computer

import (
	"context"
	"time"

	"orb.local/core/protocol"
)

// Only the most recent authorized foreground picture is retained. It grants
// neither a computer action nor an ink update. A tool still needs Preview.
type livePicture struct {
	sequence                   uint64
	view                       Window
	image                      []byte
	started                    time.Time
	lease, epoch, input, fence uint64
}

func (s *Session) ForgetPicture() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.published != nil {
		close(s.published)
		s.published = make(chan struct{})
	}
	s.invalidation++
	s.latest = livePicture{}
	s.frame = ""
	s.cached = Window{}
	s.sampled = time.Time{}
	s.previewLease, s.picturedLease = 0, 0
	s.picture = pictureProof{}
	s.board = board{}
}

// A review waits on the user without reading controls. During other steps
// the foreground walker has priority over background sampling.
func (s *Session) requestReview(ctx, session context.Context, display Review, clock *stepClock) bool {
	s.mu.Lock()
	if s.ctx != session || ctx.Err() != nil || s.Review == nil {
		s.mu.Unlock()
		return false
	}
	s.reviewing = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.ctx == session {
			s.reviewing = false
		}
		s.mu.Unlock()
	}()
	start := time.Now()
	approved := s.Review(ctx, display)
	clock.ReviewUS = max(1, time.Since(start).Microseconds())
	return approved
}

// Called by the single sampling worker outside the input lane. Check both
// sides of encoding, including transitions away and back to the same ID.
func (s *Session) collect(session context.Context, w Window, p livePicture) {
	if s.LiveCapture == nil || p.lease%2 == 0 || w.NoPreview || w.ID == 0 || w.W <= 0 || w.H <= 0 || s.Front == nil {
		return
	}
	// The accessibility walk precedes image acquisition. Measure image
	// age from capture while retaining the pre-walk generation checks.
	p.started = time.Now()
	ctx, cancel := context.WithTimeout(session, previewAge)
	defer cancel()
	current := func() bool {
		return ctx.Err() == nil && time.Since(p.started) <= previewAge && p.lease == s.Sharing() && p.epoch == s.revision() && p.input == s.inputGeneration() && s.Front(ctx, w)
	}
	if !current() {
		return
	}
	data, err := s.LiveCapture(ctx, w)
	if err != nil || len(data) == 0 || len(data) > 2<<20 || !current() {
		return
	}
	if digest, _ := pictureDigest(data); digest == ([32]byte{}) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx == session && s.invalidation == p.fence && s.sharingLease() == p.lease && p.epoch == s.revision() && p.input == s.inputGeneration() && ctx.Err() == nil {
		p.view, p.image = w, data
		s.sequence++
		p.sequence = s.sequence
		s.latest = p
		close(s.published)
		s.published = make(chan struct{})
	}
}

func (s *Session) recent(session context.Context, w Window) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.validPicture(session, w, s.latest) {
		return nil
	}
	return s.latest.image
}

// Caller holds s.mu. The input baseline belongs to the observation.
func (s *Session) validPicture(session context.Context, w Window, p livePicture) bool {
	return s.ctx == session && len(p.image) > 0 && s.sharingLease() == p.lease &&
		p.epoch == s.revision() && p.input == s.inputGeneration() &&
		time.Since(p.started) <= previewAge && sameSurface(p.view, w) && same(p.view, w)
}

// LiveFrame never falls back to a display grab. Reject a frame if the
// document or protected state changed after the sample was encoded.
func (s *Session) LiveFrame(ctx context.Context) []byte {
	return s.checkedFrame(ctx, protocol.FrameCursor{}).Image
}

// WarmWindow coalesces speech onset into the existing local sampler.
// It never returns pixels, updates input approval or issues a frame.
func (s *Session) WarmWindow() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx == nil || s.Composing() || s.sharingLease()%2 == 0 || time.Since(s.latest.started) < previewAge/2 {
		return
	}
	select {
	case s.warm <- struct{}{}:
	default:
	}
}

func (s *Session) checkedFrame(ctx context.Context, after protocol.FrameCursor) protocol.ScreenSnapshot {
	session := s.current()
	if session == nil || s.Front == nil || s.Sharing == nil || s.Sharing()%2 == 0 || ctx.Err() != nil {
		return protocol.ScreenSnapshot{}
	}
	// Never wait behind an accessibility walk when no image is ready.
	// Validate the specific picture that existed before this recheck.
	s.mu.Lock()
	p := s.latest
	s.mu.Unlock()
	if p.lease == after.Lease && p.sequence <= after.Sequence || len(p.image) == 0 || time.Since(p.started) > previewAge {
		return protocol.ScreenSnapshot{}
	}
	w, err := s.backgroundWindow(ctx)
	if err != nil || w.ID == 0 || w.NoPreview || !s.Front(ctx, w) || ctx.Err() != nil {
		return protocol.ScreenSnapshot{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.sequence != s.latest.sequence || !s.validPicture(session, w, p) || p.fence != s.invalidation || ctx.Err() != nil {
		return protocol.ScreenSnapshot{}
	}
	return protocol.ScreenSnapshot{FrameCursor: protocol.FrameCursor{Sequence: p.sequence, Lease: p.lease}, CapturedMS: p.started.UnixMilli(), Image: p.image}
}

// NextFrame waits for a single fresh sample, never the entire backlog.
// Use the same sharing generation throughout the wait.
func (s *Session) NextFrame(parent context.Context) []byte {
	return s.NextSample(parent, protocol.FrameCursor{}).Image
}

func (s *Session) NextSample(parent context.Context, after protocol.FrameCursor) protocol.ScreenSnapshot {
	session := s.current()
	if session == nil || s.LiveCapture == nil {
		return protocol.ScreenSnapshot{}
	}
	ctx, cancel := context.WithTimeout(parent, 1400*time.Millisecond)
	defer cancel()
	s.mu.Lock()
	lease := s.sharingLease()
	s.mu.Unlock()
	if lease%2 == 0 {
		return protocol.ScreenSnapshot{}
	}
	for {
		s.mu.Lock()
		wake := s.published
		current := s.ctx == session && lease == s.sharingLease()
		s.mu.Unlock()
		if !current {
			return protocol.ScreenSnapshot{}
		}
		if data := s.checkedFrame(ctx, after); len(data.Image) > 0 && ctx.Err() == nil && session.Err() == nil && lease == s.Sharing() {
			return data
		}
		select {
		case <-session.Done():
			return protocol.ScreenSnapshot{}
		case <-ctx.Done():
			return protocol.ScreenSnapshot{}
		case <-wake:
		}
	}
}
