// Package runtime composes the daemon's engine. The Phase 1 adapters stay
// here until their replacements can be wired without changing the host.
package runtime

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/infrastructure/acp"
	"orb.local/orbd/infrastructure/borrow"
	"orb.local/orbd/infrastructure/hearing"
	"orb.local/orbd/infrastructure/keychain"
	"orb.local/orbd/infrastructure/mcpicon"
	"orb.local/orbd/infrastructure/skills"
	"orb.local/orbd/infrastructure/speechmodel"
)

// openLegacy keeps direct-session controls, persisted UI settings, and skills
// available while their command routes are being migrated.
func openLegacy(ctx context.Context, dir string, log *slog.Logger, notify application.Notifier, st application.Store, keys *keychain.Store, speech *speechmodel.Store, ear *hearing.Ear, brains application.Brains, voices application.Voices, speechSources application.SpeechSources) (*application.App, *borrow.Scanner, func(), error) {
	agents := acp.New()
	scanner := &borrow.Scanner{
		DataDir: dir,
		Keys:    keys,
		Icons: &mcpicon.Loader{
			Dir:      filepath.Join(dir, "connector-icons"),
			Log:      log,
			Registry: mcpicon.NewRegistry(),
		},
	}
	deps := application.Deps{
		Agents:           agents,
		Store:            st,
		Skills:           &skills.Service{DataDir: dir, Author: authorWithAgent(log)},
		Borrowing:        scanner,
		Hearing:          ear,
		SpeechModels:     speech,
		Brains:           brains,
		Voices:           voices,
		SpeechSources:    speechSources,
		Notifier:         notify,
		Logger:           log,
		ExternalTriggers: true,
		SkipAgentProbe:   true,
	}
	app := application.New(deps)
	if speech != nil {
		speech.Publish = func(m domain.SpeechModel) { app.SetSpeechModel(m) }
		app.SetSpeechModel(speech.Detect(ctx))
	}
	if err := app.Start(ctx); err != nil {
		agents.Shutdown()
		return nil, nil, nil, fmt.Errorf("start engine: %w", err)
	}
	return app, scanner, agents.Shutdown, nil
}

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
		err := cmd.Run()
		if err != nil {
			log.Warn("skill authoring failed", "err", err)
			return fmt.Errorf("the agent could not write the skill")
		}
		return nil
	}
}
