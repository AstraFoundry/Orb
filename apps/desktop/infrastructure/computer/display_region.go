package computer

import (
	"context"
	"errors"
	"fmt"
	"image"
	"slices"

	"orb.local/core/inputgate"
	"orb.local/core/protocol"
)

// Snapshot follows Skydive's Picture-to-command correlation. Orb uses a
// single private frame and the existing window ink tile digests. No screen
// image remains on the board and the frame grants no input authority.
func (b *DisplayBoard) Snapshot(ctx context.Context, p protocol.ComputerStep) (protocol.ScreenSnapshot, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.canSnapshot || p.Frame == "" || p.Frame != b.frame {
		return protocol.ScreenSnapshot{}, errors.New("invalid display frame")
	}
	b.canSnapshot = false
	if p != (protocol.ComputerStep{Op: protocol.DisplaySnapshot, Frame: p.Frame}) {
		b.frame = ""
		return protocol.ScreenSnapshot{}, errors.New("invalid display snapshot request")
	}
	data, proof, err := b.capturePicture(ctx)
	if err != nil {
		b.frame = ""
		return protocol.ScreenSnapshot{}, fmt.Errorf("display snapshot: %w", err)
	}
	b.picture = proof
	return protocol.ScreenSnapshot{Image: data}, nil
}

// Caller holds the board lock. A late discard cannot affect a different
// turn or dismiss a confirmed mark.
func (b *DisplayBoard) retireSnapshot() {
	if b.canSnapshot || len(b.picture.hashes) != 0 {
		b.canSnapshot = false
		b.picture = tileMap{}
		b.frame = ""
	}
}

var errDisplayChanged = errors.New("display observation expired")

// Check before reading and before handing a picture to the model or painting.
// A speech hold invalidates this observation, even if the display is unchanged.
func (b *DisplayBoard) pictureCurrent(ctx context.Context) bool {
	if ctx.Err() != nil || !b.valid(ctx) {
		return false
	}
	held, err := inputgate.BeforeDispatch(ctx)
	return err == nil && !held && b.valid(ctx)
}

func (b *DisplayBoard) capturePicture(ctx context.Context) ([]byte, tileMap, error) {
	if !b.pictureCurrent(ctx) {
		return nil, tileMap{}, errDisplayChanged
	}
	if b.Locator.Capture == nil {
		return nil, tileMap{}, errors.New("display capture unavailable")
	}
	data, err := b.Locator.Capture(ctx)
	if err != nil {
		return nil, tileMap{}, fmt.Errorf("capture display: %w", err)
	}
	if !b.valid(ctx) {
		return nil, tileMap{}, errDisplayChanged
	}
	// Bound both transport size and decode allocation before materializing pixels.
	size := b.screen.captureSize(data)
	if size == (image.Point{}) || len(data) > 5<<20 || size.X > 16384 || size.Y > 16384 || size.X*size.Y > 8192*4320 {
		return nil, tileMap{}, errors.New("invalid display capture")
	}
	proof := decodedTiles(data)
	if len(proof.hashes) == 0 {
		return nil, tileMap{}, errors.New("unreadable display capture")
	}
	if !b.pictureCurrent(ctx) {
		return nil, tileMap{}, errDisplayChanged
	}
	return data, proof, nil
}

func (b *DisplayBoard) markRegion(ctx context.Context, p protocol.ComputerStep, clock *stepClock) Result {
	if p.Region == nil || p != (protocol.ComputerStep{Op: protocol.DisplayRegion, Frame: p.Frame, Region: p.Region}) {
		return Result{Status: "invalid_ink: isolated display region required"}
	}
	r := *p.Region
	if r.Left < 0 || r.Top < 0 || r.Right > 1000 || r.Bottom > 1000 || r.Left >= r.Right || r.Top >= r.Bottom {
		return Result{Status: "invalid_ink: invalid display region"}
	}
	_, current, err := b.capturePicture(ctx)
	if err != nil && !errors.Is(err, errDisplayChanged) && b.valid(ctx) {
		return Result{Status: "display_unavailable"}
	}
	if err != nil || current.size != b.picture.size || !b.valid(ctx) {
		return Result{Status: "display_changed: drawing cancelled"}
	}
	if !b.picture.matchesRegion(current, r) {
		return Result{Status: "display_changed: drawing cancelled", Diagnostic: "region_moved"}
	}
	box := regionRect(r, b.screen.bounds())
	return b.commit(ctx, p.Op, displayRing(b.scene, b.screen, box), true, "highlighted", layerTransition{}, clock)
}

// Scale each edge from the original top-left coordinate space. Round outward
// so the sample covers the full proposal even at fractional Retina scales.
func regionRect(r protocol.DisplayRegionBox, bounds image.Rectangle) image.Rectangle {
	w, h := bounds.Dx(), bounds.Dy()
	return image.Rect(r.Left*w/1000, r.Top*h/1000, (r.Right*w+999)/1000, (r.Bottom*h+999)/1000).Add(bounds.Min)
}

// A clock or voice animation elsewhere must not invalidate a stable object.
// Equal pixels establish freshness only. Object identity is a model judgment.
func (a tileMap) matchesRegion(b tileMap, region protocol.DisplayRegionBox) bool {
	if a.size != b.size || len(a.hashes) == 0 || len(a.hashes) != len(b.hashes) {
		return false
	}
	box := regionRect(region, image.Rectangle{Max: a.size})
	cols := (a.size.X + tileSize - 1) / tileSize
	left, right := box.Min.X/tileSize, (box.Max.X+tileSize-1)/tileSize
	for y := box.Min.Y / tileSize; y*tileSize < box.Max.Y; y++ {
		start, end := y*cols+left, y*cols+right
		if !slices.Equal(a.hashes[start:end], b.hashes[start:end]) {
			return false
		}
	}
	return true
}
