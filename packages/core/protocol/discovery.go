package protocol

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
)

const DiscoveryFile = "orbd.json"

// Endpoint is the mode-0600 discovery record for the owner's daemon.
// Build is the binary that process loaded. A record without it is a daemon
// from before build stamps; a packaged host treats that as stale once.
type Endpoint struct {
	Port  int    `json:"port"`
	Token string `json:"token"`
	PID   int    `json:"pid"`
	Build Build  `json:"build,omitempty"`
}

func (e Endpoint) URL() string {
	u := url.URL{Scheme: "ws", Host: "127.0.0.1:" + strconv.Itoa(e.Port), Path: Path}
	return u.String()
}

func ReadEndpoint(dir string) (Endpoint, error) {
	var e Endpoint
	f, err := os.Open(filepath.Join(dir, DiscoveryFile))
	if err != nil {
		return e, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return e, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		return e, fmt.Errorf("daemon discovery file must be private")
	}
	if err := json.NewDecoder(io.LimitReader(f, 4096)).Decode(&e); err != nil {
		return e, fmt.Errorf("read daemon discovery: %w", err)
	}
	if e.Port < 1 || e.Port > 65535 || e.PID < 1 || len(e.Token) != 64 {
		return Endpoint{}, fmt.Errorf("invalid daemon discovery record")
	}
	return e, nil
}

func (e Endpoint) Publish(dir string) error {
	f, err := os.CreateTemp(dir, ".orbd-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	writeErr := json.NewEncoder(f).Encode(e)
	modeErr := f.Chmod(0o600)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if modeErr != nil {
		return modeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(dir, DiscoveryFile))
}
