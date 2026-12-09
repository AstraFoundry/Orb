package discovery

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"orb.local/core/protocol"
	"orb.local/qta/qt"
)

func assertDiscoveryFile(t *testing.T, dir string, want protocol.Endpoint) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	qt.NoError(t, "read discovery dir", err)
	var sawRecord bool
	for _, entry := range entries {
		name := entry.Name()
		qt.True(t, "no temp discovery file remains", !strings.HasPrefix(name, ".orbd-"))
		if name == protocol.DiscoveryFile {
			sawRecord = true
		}
	}
	qt.True(t, "orbd.json is present", sawRecord)
	info, err := os.Stat(filepath.Join(dir, protocol.DiscoveryFile))
	qt.NoError(t, "stat orbd.json", err)
	qt.True(t, "mode 0600", info.Mode().IsRegular() && info.Mode().Perm() == 0o600)
	got, err := protocol.ReadEndpoint(dir)
	qt.NoError(t, "ReadEndpoint", err)
	qt.Equal(t, "endpoint", got, want)
	qt.Equal(t, "token length", len(got.Token), 64)
}
