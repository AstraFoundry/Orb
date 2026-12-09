//go:build darwin

package daemon

import (
	"bytes"
	"strconv"
	"unsafe"

	"golang.org/x/sys/unix"
)

// fdTarget reads the path behind an open fd. Darwin does not expose
// /proc/self/fd, so F_GETPATH answers the same question.
func fdTarget(root, name string) (string, error) {
	// root is the directory Linux reads with Readlink. Darwin answers from the fd.
	_ = root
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
