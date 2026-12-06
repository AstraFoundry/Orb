// Command orb is Orb, AstraFoundry's full-duplex voice super agent for the
// Mac: one place you talk to, which drives the coding agents you already use.
package main

import (
	"log"
	"log/slog"
	"os"

	"orb.local/desktop/bootstrap"
)

func main() {
	opts := bootstrap.Options{
		Preview: os.Getenv("ORB_PREVIEW") == "1",
		Fresh:   os.Getenv("ORB_FRESH") == "1",
		Path:    os.Getenv("ORB_PATH"),
		Mic:     bootstrap.ParseFileMic(os.Getenv("ORB_E2E_SPEECH"), os.Getenv("ORB_E2E_OUT")),

		SkipOnboarding: os.Getenv("ORB_SKIP_ONBOARDING") == "1",
		Listen:         os.Getenv("ORB_LISTEN") == "1",
	}
	app, err := bootstrap.New(opts)
	if err != nil && !opts.Preview {
		slog.Warn("core unavailable, running the preview", "err", err)
		opts.Preview = true
		app, err = bootstrap.New(opts)
	}
	if err != nil {
		log.Fatal(err)
	}
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
