package discovery

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"orb.local/core/protocol"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: orbd.json can be mode 0644, a short token, port 0, or pid 0.
// Goal: ReadEndpoint rejects each of those records.
// Flow:
// 1. Write an unsafe orbd.json. Expected: ReadEndpoint rejects it, the error omits the token, and the returned token is empty.
// Value: A tampered or incomplete record is not a daemon endpoint.
func TestRejectsUnsafeRecords(t *testing.T) {
	token := strings.Repeat("ef", 32)
	cases := []struct {
		name string
		file protocol.Endpoint
		mode os.FileMode
	}{
		{name: "mode 0644", file: protocol.Endpoint{Port: 9, Token: token, PID: 9}, mode: 0o644},
		{name: "short token", file: protocol.Endpoint{Port: 9, Token: "qta-short-token-secret", PID: 9}, mode: 0o600},
		{name: "port 0", file: protocol.Endpoint{Port: 0, Token: token, PID: 9}, mode: 0o600},
		{name: "pid 0", file: protocol.Endpoint{Port: 9, Token: token, PID: 0}, mode: 0o600},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			catalog.Bind(t, "discovery.rejects-unsafe-records")
			dir := t.TempDir()
			qt.Step(t, "Write an unsafe orbd.json.")
			body, err := json.Marshal(tc.file)
			qt.NoError(t, "marshal", err)
			path := filepath.Join(dir, protocol.DiscoveryFile)
			qt.NoError(t, "write orbd.json", os.WriteFile(path, body, 0o600))
			qt.NoError(t, "chmod orbd.json", os.Chmod(path, tc.mode))
			got, err := protocol.ReadEndpoint(dir)
			qt.True(t, "ReadEndpoint rejects it", err != nil)
			if err != nil {
				qt.True(t, "the error omits the token", !strings.Contains(err.Error(), tc.file.Token))
			}
			qt.Equal(t, "the returned token is empty", got.Token, "")
		})
	}
}
