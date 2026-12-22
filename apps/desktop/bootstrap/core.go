package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/protocol"
	"orb.local/desktop/infrastructure/audio"
	"orb.local/desktop/infrastructure/datapath"
	"orb.local/desktop/infrastructure/macos"
	"orb.local/desktop/infrastructure/orbclient"
	"orb.local/desktop/infrastructure/voiceguard"
)

func connectDaemon(log *slog.Logger, notify notifier) (*orbclient.Client, error) {
	dir, err := datapath.Dir()
	if err != nil {
		return nil, err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve daemon data directory: %w", err)
	}
	notify.app.computer.preference = filepath.Join(dir, "computer-control")
	guard := voiceguard.New(dir, func() application.AudioDuplex { return audio.New() })
	notify.app.guard = guard
	bundled, known, packaged := bundledDaemon()
	return orbclient.New(orbclient.Options{
		Dir: dir, Logger: log,
		NewAudio:     func() application.AudioDuplex { return &micDuplex{Duplex: audio.New(), guard: guard} },
		Start:        func() error { return startDaemon(dir) },
		Packaged:     packaged,
		Bundled:      bundled,
		BundledKnown: known,
		Action: func(ctx context.Context, action protocol.Action) (any, error) {
			switch action.Name {
			case protocol.ActionComputer:
				var step protocol.ComputerStep
				if err := json.Unmarshal(action.Args, &step); err != nil {
					return nil, fmt.Errorf("decode computer step: %w", err)
				}
				if step.Op == protocol.DisplaySnapshot {
					ctx, cancel := notify.app.computer.session.WithControl(ctx)
					defer cancel()
					if ctx.Err() != nil {
						return protocol.ScreenSnapshot{Reason: "session_changed"}, nil
					}
					if !macos.ScreenRecordingGranted() {
						return protocol.ScreenSnapshot{Reason: protocol.ScreenRecordingRequired}, nil
					}
					return notify.app.computer.canvas.Snapshot(ctx, step)
				}
				if step.Region != nil && step.Op != protocol.DisplayRegion {
					return nil, errors.New("unexpected display region")
				}
				result := notify.app.computerStep(ctx, step)
				// Record the host decision without labels, the model's arguments,
				// opaque handles or the free-form part of a receipt.
				switch step.Op {
				case "observe", "prime", "ink", protocol.DisplayBegin, protocol.DisplayInk, protocol.DisplayClear, protocol.DisplayCircle, protocol.DisplayWindow, protocol.DisplayRegion:
					code, _, _ := strings.Cut(result.Status, ":")
					switch code {
					case "own_window", "no_accessible_window", "user_takeover_or_screen_changed", "display_changed", "display_disabled", "display_unconfirmed", "display_missing", "display_ambiguous", "display_unavailable", "mark_unconfirmed", "invalid_ink":
						log.Warn("Visual request stopped", "operation", step.Op, "reason", code)
					case "observed", "canvas", "ink_ready", "cleared", "inactive", "highlighted":
						log.Debug("Visual receipt", "operation", step.Op, "status", code)
					}
				}
				return result, nil
			case protocol.ActionDiscardInk:
				var req protocol.WindowPreview
				if json.Unmarshal(action.Args, &req) == nil {
					notify.app.computer.canvas.Discard(req.Frame)
					notify.app.computer.session.DiscardInk(ctx, req.Frame)
				}
				return struct{}{}, nil
			case protocol.ActionWindowPreview:
				cc := &notify.app.computer
				lease := cc.frames.Load()
				var req protocol.WindowPreview
				if lease%2 == 0 || json.Unmarshal(action.Args, &req) != nil {
					return protocol.ScreenSnapshot{Reason: "not_shared"}, nil
				}
				data, reason := cc.session.PreviewReport(ctx, req.Frame, macos.WindowJPEG)
				if ctx.Err() != nil || lease != cc.frames.Load() || !cc.session.Active() {
					return protocol.ScreenSnapshot{Reason: "session_changed"}, nil
				}
				return protocol.ScreenSnapshot{Image: data, Reason: reason}, nil
			case protocol.ActionWarmWindow:
				if ctx.Err() == nil {
					notify.app.computer.session.WarmWindow()
				}
				return struct{}{}, nil
			case protocol.ActionComputerFrame:
				cc := &notify.app.computer
				lease := cc.frames.Load()
				if lease%2 == 0 || !cc.session.Active() {
					return protocol.ScreenSnapshot{}, nil
				}
				var after protocol.FrameCursor
				if len(action.Args) > 0 && json.Unmarshal(action.Args, &after) != nil {
					return protocol.ScreenSnapshot{}, nil
				}
				sample := cc.session.NextSample(ctx, after)
				if ctx.Err() != nil || lease != cc.frames.Load() || !cc.session.Active() {
					return protocol.ScreenSnapshot{}, nil
				}
				return sample, nil
			case "screen.snapshot":
				// A missing grant is actionable. A transport or capture error
				// alone cannot diagnose a permission problem.
				if !macos.ScreenRecordingGranted() {
					return protocol.ScreenSnapshot{Reason: protocol.ScreenRecordingRequired}, nil
				}
				data, err := notify.app.computer.session.TrackScreen(ctx, func() ([]byte, error) {
					return captureScreen(ctx, action)
				})
				if err != nil {
					return nil, err
				}
				return protocol.ScreenSnapshot{Image: data}, nil
			case protocol.ActionPageTool:
				return notify.app.runPageTool(action.Args)
			case "notification.show":
				var item domain.FeedItem
				if err := json.Unmarshal(action.Args, &item); err != nil {
					return nil, fmt.Errorf("decode notification: %w", err)
				}
				go func() {
					if err := notify.Notify(item); err != nil {
						log.Warn("notification unavailable", "err", err)
					}
				}()
				return nil, nil
			default:
				return nil, fmt.Errorf("unsupported host action")
			}
		},
	}), nil
}

func startDaemon(dir string) error {
	path, err := daemonPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create daemon data directory: %w", err)
	}
	log, err := os.OpenFile(filepath.Join(dir, "orbd.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open daemon log: %w", err)
	}
	defer log.Close()
	// A new session keeps orbd alive after the window closes and after the
	// host process exits. Qwen-Live-Harness detaches the daemon the same way.
	cmd := daemonCommand(path, dir, log)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start daemon: %w", err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// bundledDaemon is the orbd this host would start. A developer override
// (ORB_DAEMON_BINARY) is unpackaged, so it never retires a running daemon.
func bundledDaemon() (protocol.Build, bool, bool) {
	if os.Getenv("ORB_DAEMON_BINARY") != "" {
		return protocol.Build{}, false, false
	}
	path, err := daemonPath()
	if err != nil {
		return protocol.Build{}, false, false
	}
	packaged := protocol.Packaged(path)
	build, err := protocol.ReadBuild(path, "")
	if err != nil {
		return protocol.Build{}, false, packaged
	}
	return build, true, packaged
}

func daemonPath() (string, error) {
	if path := os.Getenv("ORB_DAEMON_BINARY"); path != "" {
		return filepath.Abs(path)
	}
	self, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve desktop executable: %w", err)
	}
	// Beside the executable, or in the bundle's Resources, where mygo build
	// copies resources/darwin-arm64.
	dir := filepath.Dir(self)
	for _, candidate := range []string{filepath.Join(dir, "orbd"), filepath.Join(dir, "..", "Resources", "orbd")} {
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return filepath.Clean(candidate), nil
		}
	}
	path, err := exec.LookPath("orbd")
	if err != nil {
		return "", fmt.Errorf("locate orbd beside Orb or on PATH: %w", err)
	}
	return path, nil
}

// daemonCommand starts orbd in its own session so the host cannot signal it
// by exiting. The caller waits only to reap the process, and does not stop it.
func daemonCommand(path, dir string, log *os.File) *exec.Cmd {
	cmd := exec.Command(path, "-data-dir", dir)
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd
}

func captureScreen(ctx context.Context, action protocol.Action) ([]byte, error) {
	var opts protocol.ScreenOptions
	if len(action.Args) != 0 {
		if err := json.Unmarshal(action.Args, &opts); err != nil {
			return nil, fmt.Errorf("decode screen options: %w", err)
		}
	}
	dir, err := os.MkdirTemp("", "orb-screen-")
	if err != nil {
		return nil, fmt.Errorf("prepare screen snapshot: %w", err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "screen.jpg")
	if err := exec.CommandContext(ctx, "/usr/sbin/screencapture", "-x", "-m", "-t", "jpg", path).Run(); err != nil {
		return nil, fmt.Errorf("Orb could not capture the screen: %w", err)
	}
	if opts.MaxHeight > 0 {
		snapshot, err := os.Open(path)
		if err != nil {
			return nil, fmt.Errorf("open screen snapshot: %w", err)
		}
		config, _, err := image.DecodeConfig(snapshot)
		_ = snapshot.Close()
		if err != nil {
			return nil, fmt.Errorf("read screen snapshot size: %w", err)
		}
		if config.Height > opts.MaxHeight {
			if err := exec.CommandContext(ctx, "/usr/bin/sips", "--resampleHeight", strconv.Itoa(opts.MaxHeight), path).Run(); err != nil {
				return nil, fmt.Errorf("resize screen snapshot: %w", err)
			}
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read screen snapshot: %w", err)
	}
	if len(data) > 5<<20 {
		return nil, fmt.Errorf("screen snapshot exceeds the size limit")
	}
	return data, nil
}

type micDuplex struct {
	*audio.Duplex
	guard  *voiceguard.Guard
	stream *voiceguard.Stream
}

func (d *micDuplex) Start(ctx context.Context, send func([]float32)) error {
	stream, err := d.guard.Open(send)
	if err != nil {
		return err
	}
	d.stream = stream
	if err = d.Duplex.Start(ctx, stream.Feed); err != nil {
		_ = d.Stop()
		return err
	}
	return nil
}
func (d *micDuplex) Stop() error {
	err := d.Duplex.Stop()
	if d.stream != nil {
		d.stream.Finish()
		d.stream = nil
	}
	return err
}

func (d *micDuplex) RequestMicrophone(ctx context.Context) error {
	return d.Duplex.RequestPermission(ctx)
}
