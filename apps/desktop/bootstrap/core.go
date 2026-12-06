package bootstrap

import (
	"errors"
	"log/slog"

	"orb.local/core/application"
)

// buildCore wires the real core. Until every adapter is in place it reports
// an error, and main falls back to the preview.
func buildCore(log *slog.Logger) (application.Orb, func(), error) {
	return nil, nil, errors.New("core not wired yet")
}
