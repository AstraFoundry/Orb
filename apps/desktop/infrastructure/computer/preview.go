package computer

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"time"

	"orb.local/core/protocol"
)

const previewAge = protocol.WindowPictureAge

// Called with s.mu held. A live frame can supply at most one picture.
func (s *Session) pendingPreview() bool {
	return s.live && s.frame != "" && s.previewLease%2 == 1 && !s.window.NoPreview &&
		time.Since(s.observed) <= previewAge && s.sharingLease() == s.previewLease
}

// Preview uses a current observation without consuming its action or
// extending its lease. No image survives a foreground or session change.
func (s *Session) Preview(parent context.Context, frame string, capture func(context.Context, Window) ([]byte, error)) []byte {
	data, _ := s.PreviewReport(parent, frame, capture)
	return data
}

// PreviewReport describes one acquisition attempt without another capture.
func (s *Session) PreviewReport(parent context.Context, frame string, capture func(context.Context, Window) ([]byte, error)) ([]byte, string) {
	session := s.current()
	if session == nil || frame == "" || parent.Err() != nil || !s.lane.TryLock() {
		return nil, "busy"
	}
	defer s.lane.Unlock()
	s.mu.Lock()
	w, query, lease, observed := s.window, s.query, s.previewLease, s.observed
	epoch := s.frameRevision
	ok := s.ctx == session && s.frame == frame && s.pendingPreview() && s.revision() == epoch && !s.InputChanged()
	if ok {
		s.previewLease = 0
	}
	s.mu.Unlock()
	if !ok || w.ID == 0 || time.Since(observed) > previewAge {
		switch {
		case w.NoPreview:
			return nil, "protection"
		case s.InputChanged():
			return nil, "manual_input"
		case time.Since(observed) > previewAge:
			return nil, "expired"
		default:
			return nil, "invalid_frame"
		}
	}
	ctx, cancel := context.WithTimeout(parent, 1700*time.Millisecond)
	defer cancel()
	detach := context.AfterFunc(session, cancel)
	defer detach()
	matches := func() bool {
		current, err := s.Driver.Read(ctx)
		if err != nil || ctx.Err() != nil || session != s.current() {
			return false
		}
		if matchesPreview(w, current, query) {
			return true
		}
		// Drop the stale frame. Remember only the timing hint, scoped
		// to this window, session and sharing generation.
		if sameSurface(w, current) && !current.NoPreview && s.Sharing() == lease {
			s.mu.Lock()
			if session == s.ctx && s.frame == frame {
				s.unstableUntil, s.unstableLease = time.Now().Add(45*time.Second), lease
			}
			s.mu.Unlock()
		}
		return false
	}
	// The preceding Step already walked the controls. Verify the foreground
	// identity immediately, then verify the issued items and focus after capture.
	if s.Front != nil {
		if !s.Front(ctx, w) {
			return nil, "focus"
		}
	} else if !matches() {
		return nil, "preview_changed"
	}
	if ctx.Err() != nil || session.Err() != nil || s.Sharing() != lease || s.revision() != epoch || s.InputChanged() {
		return nil, "session_changed"
	}
	data := s.recent(session, w)
	var err error
	if len(data) == 0 {
		data, err = capture(ctx, w)
	}
	if err != nil || len(data) == 0 || len(data) > 2<<20 || ctx.Err() != nil {
		return nil, "capture_failed"
	}
	if !matches() || s.Sharing() != lease {
		return nil, "preview_changed"
	}
	projected := project(w, query)
	// Only the original foreground picture can anchor ink or a grid
	// click. Exclude the generated icon strip from recognition.
	digest, _ := pictureDigest(data)
	proof := pictureProof{digest: digest, capture: capture}
	if s.Paint != nil {
		proof.tiles = tiles(data)
	}
	projected.Items = iconKeys(projected.Items)
	data, icons := iconPreview(data, projected)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx != session || s.frame != frame || ctx.Err() != nil || s.Sharing() != lease || s.revision() != epoch || s.InputChanged() {
		return nil, "session_changed"
	}
	s.picturedLease, s.picturedIcons, s.picture = lease, icons, proof
	return data, "available"
}

// Incidental changes to unexposed static text need not discard a picture.
// Keep all focused controls in the comparison, even outside a search.
// Physical input still requires the full tree on every preflight.
func matchesPreview(before, after Window, query string) bool {
	if before.NoPreview || after.NoPreview || !sameSurface(before, after) || !same(project(before, query), project(after, query)) {
		return false
	}
	focus := func(w Window) []Item {
		var fields []Item
		for _, item := range w.Items {
			if item.Focused {
				fields = append(fields, item)
			}
		}
		return fields
	}
	return slices.Equal(focus(before), focus(after))
}

// WindowJPEG is for ephemeral voice observations only. Never fall back to
// grabbing the entire display if the window ID has gone away.
func WindowJPEG(ctx context.Context, w Window) ([]byte, error) {
	unavailable := errors.New("window preview unavailable")
	if ctx.Err() != nil || w.ID == 0 || w.NoPreview {
		return nil, unavailable
	}
	id := strconv.FormatUint(uint64(w.ID), 10)
	switch runtime.GOOS {
	case "darwin":
		dir, err := os.MkdirTemp("", "orb-preview-*")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(dir)
		path := filepath.Join(dir, "view.jpg")
		if err = exec.CommandContext(ctx, "/usr/sbin/screencapture", "-x", "-o", "-l", id, "-t", "jpg", path).Run(); err != nil {
			return nil, err
		}
		if err = exec.CommandContext(ctx, "/usr/bin/sips", "-Z", "1280", path).Run(); err != nil {
			return nil, err
		}
		if meta, err := os.Stat(path); err != nil || meta.Size() > 2<<20 {
			return nil, unavailable
		}
		return os.ReadFile(path)
	case "linux":
		display := os.Getenv("ORB_TEST_DISPLAY")
		if display != "" && os.Getenv("DISPLAY") == display {
			// X11 supplies the frame format and dimensions. Waiting for
			// FFmpeg to probe a stream of small frames wastes the lease.
			// x11grab also paces the first frame. Request one short
			// interval here, independently of the recording frame rate.
			return exec.CommandContext(ctx, "/usr/bin/ffmpeg", "-nostdin", "-v", "error", "-f", "x11grab", "-draw_mouse", "0", "-framerate", "120", "-window_id", id, "-probesize", "32", "-analyzeduration", "1", "-i", display, "-frames:v", "1", "-vf", "scale=1280:1280:force_original_aspect_ratio=decrease", "-q:v", "3", "-threads", "1", "-f", "image2pipe", "-vcodec", "mjpeg", "pipe:1").Output()
		}
	}
	return nil, unavailable
}
