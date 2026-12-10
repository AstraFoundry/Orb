//go:build !darwin

package protocol

import "errors"

func statBuild(string, string) (Build, error) {
	return Build{}, errors.New("daemon build identity is unavailable on this platform")
}
