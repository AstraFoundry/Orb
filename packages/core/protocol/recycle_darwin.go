//go:build darwin

package protocol

import (
	"fmt"
	"syscall"
)

func statBuild(path, version string) (Build, error) {
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err != nil {
		return Build{}, fmt.Errorf("stat daemon binary: %w", err)
	}
	return Build{
		Version: version,
		Path:    path,
		Dev:     uint64(st.Dev),
		Ino:     st.Ino,
		Size:    st.Size,
		Mtime:   st.Mtimespec.Sec*1e9 + st.Mtimespec.Nsec,
	}, nil
}
