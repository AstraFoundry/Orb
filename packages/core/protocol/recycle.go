package protocol

import (
	"errors"
	"path/filepath"
	"strings"
)

// Build is the identity of one orbd binary, captured when that process starts
// and again by the host from the binary it would launch. Orca records the
// packaged app version in the daemon's pid record and replaces the process
// when the stamp differs. Orb also records the file itself, because a local
// reinstall can ship a new binary without changing the version string.
type Build struct {
	Version string `json:"version,omitempty"`
	Path    string `json:"path,omitempty"`
	Dev     uint64 `json:"dev,omitempty"`
	Ino     uint64 `json:"ino,omitempty"`
	Size    int64  `json:"size,omitempty"`
	Mtime   int64  `json:"mtime,omitempty"`
}

// Recycle is what a host should do with the daemon it just discovered.
type Recycle int

const (
	// RecycleCurrent means the running process is the binary this host would start.
	RecycleCurrent Recycle = iota
	// RecycleStale means a packaged host should ask the daemon to exit once it is idle.
	RecycleStale
	// RecycleUnverified means the host cannot prove the daemon is stale, so it keeps the process.
	RecycleUnverified
)

// Packaged reports whether path is an orbd inside a macOS app bundle.
// Development binaries, including ORB_DAEMON_BINARY, are not packaged.
func Packaged(path string) bool {
	return strings.Contains(filepath.ToSlash(path), ".app/Contents/")
}

// DecideRecycle compares the running daemon with the binary a host would start.
// An unpackaged host never recycles. A packaged host treats a discovery record
// with no build stamp as stale once, and refuses to recycle when the stamp or
// the bundled file is only partly known.
func DecideRecycle(packaged bool, running, bundled Build, bundledKnown bool) Recycle {
	if !packaged {
		return RecycleCurrent
	}
	if !bundledKnown || !bundled.complete() {
		return RecycleUnverified
	}
	if running.blank() {
		return RecycleStale
	}
	if !running.complete() {
		return RecycleUnverified
	}
	if running.Path != bundled.Path || running.Dev != bundled.Dev || running.Ino != bundled.Ino || running.Size != bundled.Size || running.Mtime != bundled.Mtime {
		return RecycleStale
	}
	if versionMismatch(running.Version, bundled.Version) {
		return RecycleStale
	}
	return RecycleCurrent
}

func (b Build) blank() bool { return b == (Build{}) }

func (b Build) complete() bool {
	return b.Path != "" && b.Ino != 0 && b.Size > 0 && b.Mtime != 0
}

func versionMismatch(running, bundled string) bool {
	if running == "" || bundled == "" || running == "dev" || bundled == "dev" {
		return false
	}
	return running != bundled
}

// ReadBuild stats the orbd a host would start, or the binary a daemon loaded.
func ReadBuild(path, version string) (Build, error) {
	if path == "" {
		return Build{}, errors.New("daemon path is empty")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return Build{}, err
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return Build{}, err
	}
	return statBuild(resolved, version)
}
