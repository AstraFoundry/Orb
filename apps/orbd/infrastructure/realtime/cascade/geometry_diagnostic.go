package cascade

import (
	"context"
	"log/slog"
)

type geometryRejection struct {
	reason   string
	previews int
	repaired bool
}

func (e *geometryRejection) Error() string { return errDrawingProtocol.Error() + ": " + e.reason }
func (e *geometryRejection) Unwrap() error { return errDrawingProtocol }

// Keep the latest rejection local until the bounded correction has finished.
// A valid repair must not report a failed turn.
func (p *inkStream) rejectGeometry(reason string) bool {
	p.rejection = reason
	return false
}

// Follow computerTrace's Arion-derived policy. Emit local categories and
// counts only, excluding provider IDs, arguments, labels and host errors.
func (p *inkStream) geometryError(ctx context.Context, reason string, calls int) error {
	if p.display == nil {
		return errDrawingProtocol
	}
	format := "points"
	switch {
	case p.display.Tool == "text":
		format = "label"
	case p.grid != nil:
		format = "placement"
	case p.usesContours():
		format = "contours"
	}
	slog.WarnContext(ctx, "Drawing geometry rejected", "stage", "geometry_validation", "reason", reason, "format", format,
		"calls", calls, "preview_attempted", p.attempted, "preview_acks", p.seq)
	return &geometryRejection{reason: reason, previews: p.seq, repaired: p.repairAttempted}
}
