package discovery

import "orb.local/qta/catalog"

func init() {
	add("discovery.publishes-private-endpoint", "TestPublishesPrivateEndpoint")
	add("discovery.rejects-unsafe-records", "TestRejectsUnsafeRecords")
}

func add(id, test string) {
	catalog.Register(catalog.Case{
		ID:         id,
		TimeoutMin: 1,
		Priority:   catalog.High,
		Status:     catalog.Ready,
		Tags:       []catalog.Tag{catalog.Discovery, catalog.Hermetic},
		Test:       test,
		Dir:        "cases/discovery",
	})
}
