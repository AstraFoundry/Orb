//go:build !darwin

package hearing

import (
	"context"
	"errors"
)

func (e *Ear) ensureVADOnly() error {
	return errors.New("Speech recognition models are not installed.")
}

func (e *Ear) ensure(context.Context) error {
	return errors.New("Download the speech model in Settings")
}

func (e *Ear) platformVAD() (activity, error) {
	return nil, errors.New("Speech recognition models are not installed.")
}
