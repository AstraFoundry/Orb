package store

import "orb.local/qta/catalog"

func init() {
	add("store.uses-data-dir", "TestUsesDataDir")
	add("store.preference-history", "TestPreferenceHistory")
}

func add(id, test string) {
	catalog.Register(catalog.Case{
		ID:         id,
		TimeoutMin: 1,
		Priority:   catalog.High,
		Status:     catalog.Ready,
		Tags:       []catalog.Tag{catalog.Store, catalog.Hermetic},
		Test:       test,
		Dir:        "cases/store",
	})
}
