// Command orbd runs Orb's resident local service.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/protocol"
	"orb.local/orbd/infrastructure/datapath"
	"orb.local/orbd/internal/runtime"
	"orb.local/orbd/internal/server"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error("orbd", "err", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	dir, err := datapath.Dir()
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet("orbd", flag.ContinueOnError)
	flags.StringVar(&dir, "data-dir", dir, "Orb data directory")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("resolve data directory: %w", err)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	switch flags.Arg(0) {
	case "":
		return serve(ctx, dir)
	case "install", "uninstall":
		return launchAgent(ctx, dir, flags.Arg(0))
	default:
		return fmt.Errorf("usage: orbd [-data-dir directory] [install|uninstall]")
	}
}

func serve(ctx context.Context, dir string) error {
	lock, err := lockDaemon(dir)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		slog.Info("Orb daemon is already running")
		return nil
	}
	if err != nil {
		return err
	}
	defer lock.Close()

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listen on loopback: %w", err)
	}
	defer ln.Close()
	var key [32]byte
	rand.Read(key[:])
	endpoint := protocol.Endpoint{Port: ln.Addr().(*net.TCPAddr).Port, Token: hex.EncodeToString(key[:]), PID: os.Getpid()}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	host := &server.Server{Token: endpoint.Token, Context: ctx}
	host.Audio = &server.Audio{Server: host}
	var audio application.AudioDuplex = host.Audio
	if os.Getenv("ORB_IT") == "1" {
		if file := runtime.ParseFileMic(os.Getenv("ORB_E2E_SPEECH"), os.Getenv("ORB_E2E_OUT")); file != nil {
			audio = file
		}
	}
	orb, closeEngine, err := runtime.Open(ctx, dir, slog.Default(), notifier{host}, audio, host)
	if err != nil {
		return err
	}
	host.Orb = orb
	defer func() {
		cancel()
		host.Close()
		closeEngine()
		_ = audio.Stop()
	}()
	if err := endpoint.Publish(dir); err != nil {
		return fmt.Errorf("publish daemon endpoint: %w", err)
	}
	defer os.Remove(filepath.Join(dir, protocol.DiscoveryFile))

	httpServer := &http.Server{Handler: host, ReadHeaderTimeout: 3 * time.Second}
	stop := context.AfterFunc(ctx, func() { _ = httpServer.Close() })
	defer stop()
	slog.Info("Orb daemon ready", "pid", endpoint.PID)
	if err := httpServer.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve Orb protocol: %w", err)
	}
	return nil
}

func lockDaemon(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	file, err := os.OpenFile(filepath.Join(dir, "orbd.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open daemon lock: %w", err)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("lock daemon: %w", err)
	}
	return file, nil
}

type notifier struct{ host *server.Server }

func (n notifier) Notify(item domain.FeedItem) error {
	ctx, cancel := context.WithTimeout(n.host.Context, 3*time.Second)
	defer cancel()
	_, err := n.host.Action(ctx, "notification.show", item)
	if errors.Is(err, server.ErrNoHost) {
		// The feed remains in daemon state until a host opens it.
		return nil
	}
	return err
}
