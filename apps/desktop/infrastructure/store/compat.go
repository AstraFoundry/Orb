// Package store keeps the Phase 1 desktop bootstrap working until the daemon cutover.
package store

import daemon "orb.local/orbd/infrastructure/store"

type Store = daemon.Store

func Open(dir string) (*Store, error) { return daemon.Open(dir) }
