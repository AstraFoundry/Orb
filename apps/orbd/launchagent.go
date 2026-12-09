package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"orb.local/orbd/infrastructure/daemonlock"
)

const label = "si.astrafoundry.orbd"

func launchAgent(ctx context.Context, dir, operation string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("resolve LaunchAgents directory: %w", err)
	}
	domain := fmt.Sprintf("gui/%d", os.Getuid())
	service := domain + "/" + label
	path := filepath.Join(home, "Library", "LaunchAgents", label+".plist")
	loaded := exec.CommandContext(ctx, "/bin/launchctl", "print", service).Run() == nil
	if operation == "uninstall" {
		if loaded {
			if err := launchctl(ctx, "bootout", service); err != nil {
				return err
			}
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove LaunchAgent: %w", err)
		}
		return nil
	}

	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve orbd executable: %w", err)
	}
	if loaded {
		return nil
	}
	// A manually started instance has the same lock but is not supervised
	// by launchd. Avoid bootstrapping a second process that would keep exiting.
	lock, err := daemonlock.Lock(dir)
	if err != nil {
		return fmt.Errorf("the daemon data directory must be idle for installation: %w", err)
	}
	if err := lock.Close(); err != nil {
		return fmt.Errorf("release installation lock: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create LaunchAgents directory: %w", err)
	}
	if err := writeLaunchAgent(path, exe, dir); err != nil {
		return err
	}
	return launchctl(ctx, "bootstrap", domain, path)
}

func writeLaunchAgent(path, exe, dir string) error {
	var escapedExe, escapedDir bytes.Buffer
	_ = xml.EscapeText(&escapedExe, []byte(exe))
	_ = xml.EscapeText(&escapedDir, []byte(dir))
	data := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "https://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key><array><string>%s</string><string>-data-dir</string><string>%s</string></array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
</dict>
</plist>
`, label, &escapedExe, &escapedDir)
	file, err := os.CreateTemp(filepath.Dir(path), ".orbd-*.plist")
	if err != nil {
		return fmt.Errorf("create LaunchAgent: %w", err)
	}
	defer os.Remove(file.Name())
	_, writeErr := file.WriteString(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return fmt.Errorf("write LaunchAgent: %w", err)
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return fmt.Errorf("publish LaunchAgent: %w", err)
	}
	return nil
}

func launchctl(ctx context.Context, args ...string) error {
	out, err := exec.CommandContext(ctx, "/bin/launchctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl %s: %w: %s", args[0], err, out)
	}
	return nil
}
