package daemon

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
	"orb.local/orbd/infrastructure/daemonlock"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: orbd takes one exclusive lock file in the data directory.
// Goal: Closing the holder releases the lock, and the file stays behind.
// Flow:
// 1. Take the daemon lock. Expected: a second lock returns EWOULDBLOCK and one fd holds the file.
// 2. Close the lock. Expected: no fd remains.
// 3. Take and close the lock again. Expected: orbd.lock still exists and no fd remains.
// Value: A crashed daemon does not leave the lock held, and a second orbd can start.
func TestLockReleasesOnClose(t *testing.T) {
	catalog.Bind(t, "daemon.lock-releases-on-close")
	dir := t.TempDir()
	var held *os.File
	t.Cleanup(func() {
		if held != nil {
			_ = held.Close()
			held = nil
		}
	})

	qt.Step(t, "Take the daemon lock.")
	first, err := daemonlock.Lock(dir)
	qt.NoError(t, "first lock", err)
	held = first
	_, err = daemonlock.Lock(dir)
	qt.ErrorIs(t, "a second lock returns EWOULDBLOCK", err, syscall.EWOULDBLOCK)
	qt.Equal(t, "one fd holds the file", len(openLockFDs(t, dir)), 1)

	qt.Step(t, "Close the lock.")
	qt.NoError(t, "close", held.Close())
	held = nil
	qt.Equal(t, "no fd remains", len(openLockFDs(t, dir)), 0)

	qt.Step(t, "Take and close the lock again.")
	third, err := daemonlock.Lock(dir)
	qt.NoError(t, "third lock", err)
	held = third
	qt.NoError(t, "close", held.Close())
	held = nil
	qt.Equal(t, "no fd remains", len(openLockFDs(t, dir)), 0)
	_, err = os.Stat(filepath.Join(dir, "orbd.lock"))
	qt.NoError(t, "orbd.lock still exists", err)
}

func openLockFDs(t *testing.T, dir string) []string {
	t.Helper()
	want, err := filepath.EvalSymlinks(filepath.Join(dir, "orbd.lock"))
	qt.NoError(t, "lock path", err)
	root := "/proc/self/fd"
	if _, err := os.Stat(root); err != nil {
		root = "/dev/fd"
	}
	entries, err := os.ReadDir(root)
	qt.NoError(t, "list fds", err)
	var hits []string
	for _, entry := range entries {
		target, err := fdTarget(root, entry.Name())
		if err != nil || target == "" {
			continue
		}
		if resolved, err := filepath.EvalSymlinks(target); err == nil {
			target = resolved
		}
		if target == want {
			hits = append(hits, entry.Name())
		}
	}
	return hits
}

// fdTarget reads the path behind an open fd. Linux exposes it through
// /proc/self/fd. Darwin does not, so F_GETPATH answers the same question.
func fdTarget(root, name string) (string, error) {
	if runtime.GOOS == "linux" {
		return os.Readlink(filepath.Join(root, name))
	}
	fd, err := strconv.Atoi(name)
	if err != nil {
		return "", err
	}
	buf := make([]byte, 1024)
	_, _, errno := unix.Syscall(unix.SYS_FCNTL, uintptr(fd), uintptr(unix.F_GETPATH), uintptr(unsafe.Pointer(&buf[0])))
	if errno != 0 {
		return "", errno
	}
	if n := bytes.IndexByte(buf, 0); n >= 0 {
		buf = buf[:n]
	}
	return string(buf), nil
}
