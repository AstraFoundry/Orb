// Command orb is Orb, AstraFoundry's full-duplex voice super agent for the
// Mac: one place you talk to, which drives the coding agents you already use.
package main

import (
	"log/slog"
	"os"

	"orb.local/desktop/bootstrap"
)

func main() {
	opts := bootstrap.Options{
		Preview: os.Getenv("ORB_PREVIEW") == "1",
		Fresh:   os.Getenv("ORB_FRESH") == "1",
		Path:    os.Getenv("ORB_PATH"),

		SkipOnboarding: os.Getenv("ORB_SKIP_ONBOARDING") == "1",
		Listen:         os.Getenv("ORB_LISTEN") == "1",
	}
	app, err := bootstrap.New(opts)
	if err != nil {
		slog.Error("desktop host", "err", err)
		os.Exit(1)
	}
	if err := app.Run(); err != nil {
		slog.Error("desktop host", "err", err)
		os.Exit(1)
	}
}
