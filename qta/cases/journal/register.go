package journal

import "orb.local/qta/catalog"

func init() {
	add("journal.pending-work-publishes", "TestPendingWorkPublishes")
}

func add(id, test string) {
	catalog.Register(catalog.Case{
		ID:         id,
		TimeoutMin: 1,
		Priority:   catalog.High,
		Status:     catalog.Ready,
		Tags:       []catalog.Tag{catalog.Journal, catalog.Hermetic},
		Test:       test,
		Dir:        "cases/journal",
	})
}
