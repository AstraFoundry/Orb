//go:build !darwin

package voiceguard

import "errors"

func openEngine(string, bool, bool) (engine, error) {
	return nil, errors.New("voice protection requires macOS")
}
