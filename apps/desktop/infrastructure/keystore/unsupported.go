//go:build !darwin && !windows

package keystore

import "orb.local/desktop/infrastructure/account"

func (Store) Put(string) error     { return account.ErrUnsupported }
func (Store) Get() (string, error) { return "", account.ErrUnsupported }
func (Store) Delete() error        { return account.ErrUnsupported }
