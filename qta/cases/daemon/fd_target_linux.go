//go:build linux

package daemon

import (
	"os"
	"path/filepath"
)

// fdTarget reads the path behind an open fd. Linux exposes it through
// /proc/self/fd.
func fdTarget(root, name string) (string, error) {
	return os.Readlink(filepath.Join(root, name))
}
