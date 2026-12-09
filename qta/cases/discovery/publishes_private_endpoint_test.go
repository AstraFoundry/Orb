package discovery

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"orb.local/core/protocol"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: The daemon publishes its endpoint into the data directory.
// Goal: A second publish replaces the file, and the previous token is gone.
// Flow:
// 1. Publish a private endpoint. Expected: orbd.json is mode 0600 and the token is 64 characters.
// 2. Publish a second endpoint. Expected: the file matches the second record and the first token is gone.
// Value: Discovery never leaves a world-readable token or a stale one.
func TestPublishesPrivateEndpoint(t *testing.T) {
	catalog.Bind(t, "discovery.publishes-private-endpoint")
	dir := t.TempDir()
	firstToken := strings.Repeat("ab", 32)
	secondToken := strings.Repeat("cd", 32)

	qt.Step(t, "Publish a private endpoint.")
	first := protocol.Endpoint{Port: 18443, Token: firstToken, PID: 4242}
	qt.NoError(t, "Publish", first.Publish(dir))
	assertDiscoveryFile(t, dir, first)

	qt.Step(t, "Publish a second endpoint.")
	second := protocol.Endpoint{Port: 18444, Token: secondToken, PID: 4243}
	qt.NoError(t, "Publish", second.Publish(dir))
	assertDiscoveryFile(t, dir, second)
	body, err := os.ReadFile(filepath.Join(dir, protocol.DiscoveryFile))
	qt.NoError(t, "read orbd.json", err)
	qt.True(t, "the first token is gone", !strings.Contains(string(body), firstToken))
}
