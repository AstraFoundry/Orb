package daemon

import "orb.local/qta/catalog"

func init() {
	add("daemon.lock-releases-on-close", "TestLockReleasesOnClose")
}

func add(id, test string) {
	catalog.Register(catalog.Case{
		ID:         id,
		TimeoutMin: 1,
		Priority:   catalog.High,
		Status:     catalog.Ready,
		Tags:       []catalog.Tag{catalog.Daemon, catalog.Hermetic},
		Test:       test,
		Dir:        "cases/daemon",
	})
}
