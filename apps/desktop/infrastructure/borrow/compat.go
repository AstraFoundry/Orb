// Package borrow keeps the Phase 1 desktop bootstrap working until the daemon cutover.
package borrow

import daemon "orb.local/orbd/infrastructure/borrow"

type SecretWriter = daemon.SecretWriter
type Scanner = daemon.Scanner
