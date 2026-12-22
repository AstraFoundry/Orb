package computer

import (
	"context"
	"time"

	"orb.local/core/ink"
	"orb.local/core/inputgate"
	"orb.local/core/protocol"
)

// Paint receives an immutable scene. It cannot invoke the input driver.
// The native renderer must check the epoch on the UI thread before drawing.
type Painter func(context.Context, Window, ink.Scene, uint64) error

type board struct {
	scene        ink.Scene
	frame        string
	epoch, lease uint64
	window       Window
	digest       [32]byte
	tiles        tileMap
}

func (s *Session) revision() uint64 {
	if s.OverlayRevision != nil {
		return s.OverlayRevision()
	}
	return 0
}

// Caller owns the lane. The same picture may supply successive drawing
// packets but can never subsequently supply a click or a keyboard action.
func (s *Session) draw(parent, session context.Context, p protocol.ComputerStep, clock *stepClock) (result Result) {
	stale := Result{Status: "screen_changed: observe again before drawing"}
	if !p.InkOnly() || s.Paint == nil {
		return Result{Status: "invalid_step: drawing unavailable"}
	}
	s.mu.Lock()
	controlID := s.controlID
	w, proof, lease, epoch, prior := s.window, s.picture, s.picturedLease, s.frameRevision, s.board
	valid := s.ctx == session && s.frame != "" && p.Frame == s.frame && lease%2 == 1 && s.sharingLease() == lease && !w.NoPreview && w.W > 0 && w.H > 0
	s.mu.Unlock()
	// A failed packet retires only its own observation. Never let a cached
	// pre-move window become the next attempt's source of coordinates.
	defer func() {
		if result.Status != stale.Status {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.ctx == session && p.Frame != "" && s.frame == p.Frame {
			s.frame = ""
			s.cached = Window{}
			s.sampled = time.Time{}
			s.latest = livePicture{}
			s.invalidation++
			s.picture = pictureProof{}
			s.picturedLease = 0
		}
	}()
	if !valid || s.revision() != epoch || s.InputChanged() {
		return stale
	}
	var scene ink.Scene
	if prior.lease == lease && prior.epoch == epoch && sameSurface(prior.window, w) && same(prior.window, w) {
		// As with Skydive's distinct stroke regions, a new picture can
		// retain completed ink when only distant tiles changed. A preview
		// remains tied to its exact frame. Never extend this to physical input.
		confirmed := prior.scene.Confirmed()
		if prior.digest == proof.digest {
			scene = confirmed
			if prior.frame == p.Frame {
				scene = prior.scene
			}
		} else if prior.frame != p.Frame && prior.tiles.compatible(proof.tiles, w, confirmed) {
			scene = confirmed
		}
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	detach := context.AfterFunc(session, cancel)
	defer detach()
	current := func(c context.Context) bool {
		return c.Err() == nil && session.Err() == nil && s.Sharing() == lease && s.revision() == epoch && !s.InputChanged() && (s.Front == nil || s.Front(c, w))
	}
	matches := func(c context.Context) bool {
		if !current(c) {
			return false
		}
		fresh, e := s.Driver.Read(c)
		return e == nil && sameSurface(w, fresh) && same(w, fresh) && current(c)
	}
	proof.recheckInk = matches
	u := *p.Ink
	if u.Anchor != "" {
		if !validCaption(u.Anchor) || u.Phase != "ready" || u.Seq != 0 || scene.Preview != nil {
			return Result{Status: "invalid_ink: text anchor needs one complete mark"}
		}
		if !matches(ctx) {
			return stale
		}
		size, words := proof.words(ctx, w)
		box, ok := matchCaption(w, size, words, u.Anchor)
		if !matches(ctx) {
			return stale
		}
		if !ok {
			return Result{Status: "caption_unverified"}
		}
		// Pad the vertical extent to keep a baseline clear of the glyphs.
		lo := ink.Point{X: (box.X - w.X) * 1000 / w.W, Y: max(0, box.Y-w.Y-2) * 1000 / w.H}
		hi := ink.Point{X: (box.X - w.X + box.W) * 1000 / w.W, Y: min(w.H, box.Y-w.Y+box.H+2) * 1000 / w.H}
		resolved, e := u.ResolveAnchor(lo, hi)
		if e != nil {
			return Result{Status: "invalid_ink: invalid relative path"}
		}
		u = resolved
	}
	next, paint, err := scene.Apply(u)
	if err != nil {
		return Result{Status: "invalid_ink: " + err.Error()}
	}
	// Pausing and retransmitting do not add pixels. Erasing or cancelling
	// only removes them. Avoid a second capture for those packets. A final
	// packet still checks the picture even if all its points were previewed.
	removeOnly := p.Ink.Phase == "cancel" || p.Ink.Phase == "erase"
	checkImage := paint && !removeOnly && p.Ink.Phase != "pause"
	if p.Ink.Phase == "pause" || (p.Ink.Phase == "ready" && !u.Replace && scene.Preview != nil && len(next.Marks[len(next.Marks)-1].Points) == len(scene.Preview.Points)) {
		paint = false
	}
	proof.compatibleInk = func(data []byte) bool { return proof.tiles.compatible(tiles(data), w, next) }
	for {
		if !matches(ctx) {
			return stale
		}
		if checkImage {
			if data, _ := proof.check(ctx, w); len(data) == 0 || !matches(ctx) {
				return stale
			}
		}
		again, err := inputgate.BeforeDispatch(ctx)
		if err != nil || !current(ctx) {
			return stale
		}
		if !again {
			break
		}
	}
	if paint {
		if err := s.Paint(ctx, w, next, epoch); err != nil {
			return stale
		}
		if p.Ink.Phase != "cancel" {
			clock.painted()
		}
	}
	s.mu.Lock()
	if ctx.Err() != nil || s.ctx != session || s.sharingLease() != lease || s.revision() != epoch || s.InputChanged() {
		owner := s.ctx
		rollback := paint && !removeOnly && owner != nil && s.controlID == controlID && s.sharingLease() == lease && s.revision() == epoch
		s.mu.Unlock()
		if rollback {
			// Cancellation may race a synchronous main-thread paint. Restore
			// the confirmed layer while this command still owns the lane.
			cleanup, done := context.WithTimeout(owner, 500*time.Millisecond)
			defer done()
			_ = s.Paint(cleanup, w, scene.Confirmed(), epoch)
		}
		return stale
	}
	defer s.mu.Unlock()
	s.board = board{scene: next, window: w, lease: lease, frame: p.Frame, epoch: epoch, digest: proof.digest, tiles: proof.tiles}
	s.last = time.Now()
	return Result{Status: "ink_" + p.Ink.Phase}
}

// A new observation ends a partially delivered stroke. Keep earlier marks
// only while the original window and sharing authorization are still current.
func (s *Session) discardPreview(ctx context.Context, session context.Context, frame string) {
	s.mu.Lock()
	b := s.board
	if s.ctx != session || frame != "" && frame != b.frame || b.scene.Preview == nil || s.Paint == nil {
		s.mu.Unlock()
		return
	}
	if s.frame == b.frame {
		s.frame = ""
	}
	b.scene = b.scene.Confirmed()
	s.board = b
	s.mu.Unlock()
	if b.epoch != s.revision() || s.Sharing() != b.lease {
		return
	}
	_ = s.Paint(ctx, b.window, b.scene, b.epoch)
}

// DiscardInk is scoped to the interrupted response's private picture. A late
// cancellation cannot erase a later response or grant access to another frame.
func (s *Session) DiscardInk(ctx context.Context, frame string) {
	if frame == "" {
		return
	}
	session := s.current()
	if session == nil {
		return
	}
	// Never wait for an unrelated accessibility sample to finish. This
	// still waits for the owner of an in-flight paint or input dispatch.
	s.lane.RLock()
	defer s.lane.RUnlock()
	if ctx.Err() == nil {
		s.discardPreview(ctx, session, frame)
	}
}

// Wait for a paint that may have been on the main thread when editing
// started. An older withdrawal cannot roll back a later frame.
func (s *Session) withdrawDraftPreview(session context.Context, frame string) {
	s.lane.Lock()
	defer s.lane.Unlock()
	ctx, cancel := context.WithTimeout(session, 500*time.Millisecond)
	defer cancel()
	s.discardPreview(ctx, session, frame)
}
