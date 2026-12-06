package bootstrap

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"time"

	"orb.local/core/application"
	"orb.local/desktop/infrastructure/acp"
	"orb.local/desktop/infrastructure/audio"
	"orb.local/desktop/infrastructure/borrow"
	"orb.local/desktop/infrastructure/brain"
	"orb.local/desktop/infrastructure/datapath"
	"orb.local/desktop/infrastructure/hearing"
	"orb.local/desktop/infrastructure/keychain"
	"orb.local/desktop/infrastructure/skills"
	"orb.local/desktop/infrastructure/speech"
	"orb.local/desktop/infrastructure/store"
	"orb.local/desktop/infrastructure/watch"
)

// core is the wired application and what must be released on quit.
type core struct {
	orb    *application.App
	agents *acp.Connector
	store  *store.Store
	cancel context.CancelFunc
}

// buildCore wires Orb's application to its adapters on this Mac.
func buildCore(log *slog.Logger, notify application.Notifier, mic micOverride) (*core, error) {
	dir, err := datapath.Dir()
	if err != nil {
		return nil, fmt.Errorf("data directory: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("data directory: %w", err)
	}
	st, err := store.Open(dir)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	keys := &keychain.Store{}

	settings, _, err := st.LoadSettings()
	if err != nil {
		log.Warn("settings unreadable, using defaults", "err", err)
	}
	b := brain.New(brain.Config{
		Provider: settings.Brain,
		Model:    settings.BrainModel,
		BaseURL:  settings.BrainBaseURL,
		Secrets:  keys,
		Log:      log,
	})

	agents := acp.New()
	var duplex application.AudioDuplex = micDuplex{audio.New()}
	if mic != nil {
		duplex = mic(duplex)
	}
	deps := application.Deps{
		Agents:    agents,
		Store:     st,
		Brain:     b,
		Hearing:   hearing.New(),
		Speech:    speech.New(),
		Audio:     duplex,
		Skills:    &skills.Service{DataDir: dir, Author: authorWithAgent(log)},
		Borrowing: &borrow.Scanner{DataDir: dir, Keys: keys},
		Watcher:   &watch.Watcher{DataDir: dir},
		Notifier:  notify,
		Logger:    log,
	}
	app := application.New(deps)
	ctx, cancel := context.WithCancel(context.Background())
	if err := app.Start(ctx); err != nil {
		cancel()
		agents.Shutdown()
		_ = st.Close()
		return nil, fmt.Errorf("start: %w", err)
	}
	// Keep the brain's connection warm so the first turn answers fast.
	go func() {
		wctx, wcancel := context.WithTimeout(ctx, 15*time.Second)
		defer wcancel()
		if err := b.Warm(wctx); err != nil {
			log.Info("brain warmup failed", "err", err)
		}
	}()
	return &core{orb: app, agents: agents, store: st, cancel: cancel}, nil
}

func (c *core) close() {
	c.cancel()
	c.agents.Shutdown()
	_ = c.store.Close()
}

// micDuplex is the real duplex device, asking for the microphone under
// the name the core looks for.
type micDuplex struct{ *audio.Duplex }

func (d micDuplex) RequestMicrophone(ctx context.Context) error {
	return d.Duplex.RequestPermission(ctx)
}

// micOverride replaces the microphone side of the duplex device, for
// end-to-end runs that speak recorded audio to Orb.
type micOverride func(application.AudioDuplex) application.AudioDuplex

// authorWithAgent writes a skill by handing its instructions to a mounted
// coding agent: Orb's hands build its skills. Cursor's agent is used when it
// is installed, else Claude Code.
func authorWithAgent(log *slog.Logger) skills.Author {
	return func(ctx context.Context, instructions, dir string) error {
		var cmd *exec.Cmd
		switch {
		case lookPath("cursor-agent") != "":
			cmd = exec.CommandContext(ctx, lookPath("cursor-agent"), "-p", "--force", "--trust", "--model", "grok-4.7-high", "--workspace", dir, instructions)
		case lookPath("claude") != "":
			cmd = exec.CommandContext(ctx, lookPath("claude"), "-p", "--dangerously-skip-permissions", instructions)
		default:
			return fmt.Errorf("no coding agent is installed to write the skill")
		}
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "PATH="+agentPath())
		out, err := cmd.CombinedOutput()
		if err != nil {
			log.Warn("skill authoring failed", "err", err, "tail", tail(string(out), 400))
			return fmt.Errorf("the agent could not write the skill")
		}
		return nil
	}
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}
