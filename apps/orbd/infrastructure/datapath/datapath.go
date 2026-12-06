// Package datapath resolves Orb's on-disk home.
// The default is ~/Library/Application Support/Orb. ORB_DATA_DIR overrides it.
package datapath

import (
	"fmt"
	"os"
	"path/filepath"
)

// Dir returns the directory that holds orb.db, skills, and borrowed config.
func Dir() (string, error) {
	if d := os.Getenv("ORB_DATA_DIR"); d != "" {
		return d, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("datapath: home: %w", err)
	}
	return filepath.Join(home, "Library", "Application Support", "Orb"), nil
}
