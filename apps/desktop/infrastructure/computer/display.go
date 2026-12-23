package computer

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"orb.local/core/ink"
	"orb.local/core/inputgate"
	"orb.local/core/protocol"
)

// ErrOwnWindow prevents observations of Orb itself from being mistaken for
// missing accessibility permission in the foreground application.
var ErrOwnWindow = errors.New("Orb is the foreground application")

// Display identifies a local drawing surface in global logical points.
// It carries no image or authority to deliver input.
type Display struct {
	ID         uint32
	X, Y, W, H int
}

// DisplayBoard follows Skydive's LocalAnnotationBoard and display target.
// Freehand geometry has no window or AX dependency. Window-relative marks
// continue to require a verified image in Session.draw. See ADR 037.
type DisplayBoard struct {
	Current  func(context.Context) (Display, error)
	Revision func() uint64
	Locator  DisplayLocator
	Paint    func(context.Context, Display, ink.Scene, uint64) error

	mu          sync.Mutex
	screen      Display
	epoch       uint64
	frame       string
	scene       ink.Scene
	keys        []string // private identities in layer order across frame resets
	ring        *time.Timer
	picture     tileMap
	revision    int // one-based slot, zero for additions
	canSnapshot bool
	appendOnly  bool
}

func (b *DisplayBoard) valid(ctx context.Context) bool {
	d, err := b.Current(ctx)
	return err == nil && ctx.Err() == nil && b.screen == d && b.Revision() == b.epoch
}

func (b *DisplayBoard) Step(ctx context.Context, p protocol.ComputerStep) (out Result) {
	clock := stepClock{start: time.Now()}
	defer clock.finish(&out)
	b.mu.Lock()
	defer b.mu.Unlock()
	// A pictured frame is reserved for one passive mark. Consume its proof
	// even on a malformed, interrupted or stale proposal.
	if p.Frame != "" && p.Frame == b.frame {
		b.canSnapshot = false
		if len(b.picture.hashes) != 0 {
			result := b.markRegion(ctx, p, &clock)
			b.picture = tileMap{}
			if result.Diagnostic == "region_moved" {
				// The host rejected this crop before paint. Renew only the
				// snapshot token, preserving the display and revision.
				b.frame, b.canSnapshot = rand.Text(), true
				result.Frame = b.frame
			} else if result.Status != "highlighted" {
				b.frame = ""
			}
			return result
		}
	}
	stale := Result{Status: "display_changed: drawing cancelled"}
	if ctx.Err() != nil || b.Current == nil || b.Revision == nil || b.Paint == nil {
		return stale
	}
	if p == (protocol.ComputerStep{Op: protocol.DisplayBegin, PriorInk: p.PriorInk}) {
		b.retireSnapshot()
		epoch := b.Revision()
		screen, err := b.Current(ctx)
		if err != nil || screen.ID == 0 || screen.W <= 0 || screen.H <= 0 || ctx.Err() != nil || epoch != b.Revision() {
			return stale
		}
		// Check the selected layer before disturbing any live drawing. A
		// continuation must never silently start on a cleared display.
		if p.PriorInk != "" {
			slot := slices.Index(b.keys, p.PriorInk)
			if screen != b.screen || epoch != b.epoch || slot < 0 || slot >= len(b.scene.Marks) {
				return stale
			}
		}
		if b.ring != nil {
			b.ring.Stop()
			b.ring = nil
			if screen == b.screen && epoch == b.epoch {
				if err := b.Paint(ctx, screen, b.scene.Confirmed(), epoch); err != nil {
					return Result{Status: "display_unconfirmed"}
				}
			}
		}
		if screen != b.screen || epoch != b.epoch {
			b.scene = ink.Scene{}
			b.keys = nil
		} else if b.previewVisible() {
			if err := b.Paint(ctx, screen, b.scene.Confirmed(), epoch); err != nil {
				return stale
			}
		}
		b.screen, b.epoch, b.frame, b.scene = screen, epoch, rand.Text(), b.scene.Confirmed()
		b.revision = 0
		b.appendOnly = p.PriorInk != ""
		b.canSnapshot = !b.appendOnly
		// A new request has its own ID namespace. Preserve only geometry
		// and style from earlier turns. The provider cannot erase an older
		// stroke by guessing its ID or collide with it by reusing a name.
		b.scene.Marks = slices.Clone(b.scene.Marks)
		for i := range b.scene.Marks {
			b.scene.Marks[i].ID = ""
		}
		return Result{Status: "canvas", Frame: b.frame}
	}
	if p.Frame == "" || p.Frame != b.frame || b.ring != nil {
		return stale
	}
	if b.appendOnly && (p.Op != protocol.DisplayInk || p.PriorInk != "") {
		return stale
	}
	var next ink.Scene
	var transition layerTransition
	verify := p.VerifyInk && p.Op == protocol.DisplayInk && p.Ink != nil && p.Ink.Phase == "ready"
	var ring displayMatch
	var relocated bool
	paint, status := true, "cleared"
	switch {
	case p == (protocol.ComputerStep{Op: protocol.DisplayClear, Frame: p.Frame}):
	case p.Op == protocol.DisplayCircle || p.Op == protocol.DisplayWindow:
		if p != (protocol.ComputerStep{Op: p.Op, Frame: p.Frame, VisibleText: p.VisibleText}) || !validCaption(p.VisibleText) || b.scene.Preview != nil {
			return Result{Status: "invalid_ink: isolated display label required"}
		}
		status = "highlighted"
	case p.Op == protocol.DisplayInk && p.Ink != nil:
		// Bind the same private layer throughout a preview. The slot is
		// independent of the model's temporary stroke ID and paint order.
		slot := 0
		if p.PriorInk != "" {
			slot = slices.Index(b.keys, p.PriorInk) + 1
			if slot == 0 || slot > len(b.scene.Marks) {
				return stale
			}
		}
		if p.Ink.Replace != (slot != 0 && p.Ink.Phase == "ready") || (p.Ink.Seq > 0 || b.scene.Preview != nil) && b.revision != slot {
			return stale
		}
		if p.Ink.Phase == "erase" {
			return stale
		}
		if p.TranslateInk || p.RetireInk != "" {
			// Resolve both capabilities against the same locked scene. A
			// correction can withdraw only the newest extra layer, never
			// a predecessor or the layer being animated.
			if slot == 0 || p.Ink.Phase != "ready" ||
				p.RetireInk != "" && (slot >= len(b.keys) || b.keys[len(b.keys)-1] != p.RetireInk) {
				return stale
			}
			transition.retire = p.RetireInk != ""
			if p.TranslateInk {
				transition.slot = slot
			}
			p.TranslateInk, p.RetireInk = false, ""
		}
		p.PriorInk = ""
		if verify {
			p.VerifyInk = false
		}
		p.Op = "ink"
		if !p.InkOnly() || p.Ink.Anchor != "" {
			return Result{Status: "invalid_ink: mixed display command"}
		}
		var err error
		if slot > 0 {
			next, paint, err = b.scene.Revise(*p.Ink, slot-1)
		} else {
			next, paint, err = b.scene.Apply(*p.Ink)
		}
		if err != nil {
			return Result{Status: "invalid_ink: " + err.Error()}
		}
		if paint && p.Ink.Phase == "ready" && slices.Contains(b.keys, p.Ink.ID) {
			return stale
		}
		if transition.slot != 0 || transition.retire {
			if !paint || len(next.Marks) != len(b.keys) {
				return stale
			}
			if transition.slot != 0 && !transition.plan(b.screen, b.scene.Marks[slot-1], next.Marks[slot-1]) {
				return Result{Status: "invalid_ink: incompatible motion"}
			}
			if transition.retire {
				next.Marks = next.Marks[: len(next.Marks)-1 : len(next.Marks)-1]
			}
		}
		b.revision = slot
		// Keep the previous layer visible until the whole revision
		// validates. Staged previews still advance sequence state.
		if slot != 0 && p.Ink.Phase != "ready" {
			paint = false
		}
		status = "ink_" + p.Ink.Phase
	default:
		return Result{Status: "invalid_ink: unsupported display operation"}
	}
	for {
		if !b.valid(ctx) {
			return stale
		}
		held, err := inputgate.BeforeDispatch(ctx)
		if err != nil || ctx.Err() != nil {
			return stale
		}
		if held {
			ring = displayMatch{}
			continue
		}
		if status != "highlighted" {
			break
		}
		box, problem := b.Locator.find(ctx, b.screen, p.VisibleText, p.Op == protocol.DisplayWindow)
		if problem != "" {
			return Result{Status: problem}
		}
		if !ring.Empty() {
			if box != ring {
				if !relocated && box.window == ring.window {
					// A layout shift may settle before the next lookup.
					ring, relocated = box, true
					continue
				}
				return stale
			}
			held, err = inputgate.BeforeDispatch(ctx)
			if err != nil {
				return stale
			}
			if held {
				ring = displayMatch{}
				continue
			}
			next = displayRing(b.scene, b.screen, box.Rectangle)
			break
		}
		ring = box
	}
	if !b.valid(ctx) {
		return stale
	}
	result := b.commit(ctx, p.Op, next, paint, status, transition, &clock)
	// The final draw is synchronous. Read the committed slot after the
	// callback and epoch check, including a replacement below another layer.
	if verify && result.Status == "ink_ready" {
		slot := b.revision - 1
		if slot < 0 {
			slot = len(b.scene.Marks) - 1
		}
		if slot < 0 || slot >= len(b.scene.Marks) || b.scene.Marks[slot].ID != p.Ink.ID {
			return Result{Status: "display_unconfirmed"}
		}
		result.Projection = b.scene.Marks[slot].Projection()
	}
	return result
}

func (b *DisplayBoard) commit(ctx context.Context, op string, next ink.Scene, paint bool, status string, transition layerTransition, clock *stepClock) Result {
	stale := Result{Status: "display_changed: drawing cancelled"}
	if paint {
		if err := b.paintScene(ctx, next, status, transition, clock); err != nil {
			// A failed intermediate draw must not leave a partial stroke
			// behind. restore checks the epoch before touching the panel.
			if op == "ink" {
				b.restore()
			}
			if !b.valid(ctx) {
				return stale
			}
			slog.Warn("Display drawing unconfirmed", "operation", op, "err", err)
			return Result{Status: "display_unconfirmed"}
		}
		if !b.valid(ctx) {
			b.restore()
			return stale
		}
	}
	if status == "highlighted" {
		frame := b.frame
		b.ring = time.AfterFunc(10*time.Second, func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			if b.frame == frame && b.ring != nil {
				b.ring = nil
				b.restore()
			}
		})
		return Result{Status: status}
	}
	b.scene = next
	if paint && status == "ink_ready" {
		if b.revision > 0 {
			b.keys[b.revision-1] = next.Marks[b.revision-1].ID
			if transition.retire {
				b.keys = slices.Delete(b.keys, len(b.keys)-1, len(b.keys))
			}
		} else {
			b.keys = append(b.keys, next.Marks[len(next.Marks)-1].ID)
		}
	}
	if status == "cleared" {
		b.keys = nil
		b.frame = ""
	}
	return Result{Status: status, Translated: transition.slot != 0, Retired: transition.retire}
}

// Only the window server may advance the display epoch. An old cancellation
// must never restore dismissed pixels or erase a later response.
func (b *DisplayBoard) restore() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	b.scene = b.scene.Confirmed()
	b.frame = ""
	if b.valid(ctx) {
		if err := b.Paint(ctx, b.screen, b.scene, b.epoch); err != nil {
			slog.Warn("Restoring display drawing failed", "err", err)
		}
	}
}

func (b *DisplayBoard) Discard(frame string) {
	if frame == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if frame != b.frame || b.ring != nil {
		return
	}
	b.retireSnapshot()
	if b.previewVisible() {
		b.restore()
		return
	}
	// A staged revision never disturbed the panel. Retire its token
	// even after a rejected packet or an already completed operation.
	b.scene = b.scene.Confirmed()
	b.frame = ""
}
