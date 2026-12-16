package computer

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Publish only after the host rechecks the original surface. During a
// recording the cheap foreground check can also cancel the encoder.
func GuardedCapture(driver Driver, front func(context.Context, Window) bool) func(context.Context, Window, bool) (string, error) {
	return func(ctx context.Context, w Window, video bool) (string, error) {
		if driver == nil || front == nil || w.ID == 0 || w.NoPreview || ctx.Err() != nil {
			return "", errors.New("capture unavailable")
		}
		current := func() bool { return ctx.Err() == nil && front(ctx, w) }
		confirm := func() bool {
			if !current() {
				return false
			}
			latest, err := driver.Read(ctx)
			if err != nil || !current() {
				return false
			}
			return sameSurface(w, latest) && same(w, latest)
		}
		return captureWindow(ctx, w, video, current, confirm)
	}
}

func runCapture(parent context.Context, current func() bool, run func(context.Context) error) error {
	if parent.Err() != nil || !current() {
		return errors.New("capture target changed")
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- run(ctx) }()
	tick := time.NewTicker(125 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			return err
		case <-tick.C:
			if current() {
				continue
			}
		case <-parent.Done():
		}
		cancel()
		<-done
		return errors.New("capture interrupted")
	}
}

// Save only the approved window. The caller cannot set the path or duration.
func captureWindow(ctx context.Context, w Window, video bool, current, confirm func() bool) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, "Downloads")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	id := strconv.FormatUint(uint64(w.ID), 10)
	ext := ".png"
	var program string
	var args []string
	switch runtime.GOOS {
	case "darwin":
		program = "/usr/sbin/screencapture"
		args = []string{"-x", "-l", id}
		if video {
			args = append(args, "-v", "-V", "3")
			ext = ".mov"
		}
	case "linux":
		if os.Getenv("ORB_TEST_DISPLAY") == "" || os.Getenv("ORB_TEST_DISPLAY") != os.Getenv("DISPLAY") {
			return "", errors.New("requires isolated test desktop")
		}
		program = "/usr/bin/ffmpeg"
		args = []string{"-v", "error", "-nostdin", "-y", "-f", "x11grab", "-framerate", "15", "-window_id", id, "-i", os.Getenv("DISPLAY"), "-an"}
		if video {
			args = append(args, "-t", "3", "-c:v", "libx264", "-vf", "pad=ceil(iw/2)*2:ceil(ih/2)*2", "-pix_fmt", "yuv420p", "-preset", "veryfast")
			ext = ".mp4"
		} else {
			args = append(args, "-frames:v", "1")
		}
	default:
		return "", errors.New("capture unavailable")
	}
	return publishCapture(ctx, dir, ext, confirm, func(file string) error {
		return runCapture(ctx, current, func(runCtx context.Context) error {
			return exec.CommandContext(runCtx, program, append(args, file)...).Run()
		})
	})
}

// A private staging directory keeps an incomplete recording out of file
// pickers. Link the completed file without replacing an existing destination.
func publishCapture(ctx context.Context, dir, ext string, confirm func() bool, write func(string) error) (string, error) {
	stage, err := os.MkdirTemp(dir, ".orb-capture-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	file := filepath.Join(stage, "capture"+ext)
	if err := write(file); err != nil {
		return "", err
	}
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || ctx.Err() != nil || !confirm() || ctx.Err() != nil {
		return "", errors.New("capture not verified")
	}
	if err := os.Chmod(file, 0600); err != nil {
		return "", err
	}
	name := "Orb-" + strings.TrimPrefix(filepath.Base(stage), ".orb-capture-") + ext
	path := filepath.Join(dir, name)
	if err := os.Link(file, path); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		os.Remove(path)
		return "", err
	}
	return "Downloads/" + name, nil
}
