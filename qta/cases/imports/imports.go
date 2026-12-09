// Package imports loads every QTA case package so the catalog sees them.
package imports

import (
	_ "orb.local/qta/cases/daemon"
	_ "orb.local/qta/cases/discovery"
	_ "orb.local/qta/cases/facade"
	_ "orb.local/qta/cases/feed"
	_ "orb.local/qta/cases/hearing"
	_ "orb.local/qta/cases/journal"
	_ "orb.local/qta/cases/models"
	_ "orb.local/qta/cases/speech"
	_ "orb.local/qta/cases/store"
)
