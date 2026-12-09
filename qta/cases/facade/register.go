package facade

import "orb.local/qta/catalog"

func init() {
	add("facade.barge-in-stops-speech", "TestBargeInStopsSpeechAndKeepsSession")
	add("facade.backchannel-does-not-flush", "TestBackchannelDoesNotFlushUtterance")
	add("facade.barge-in-permission-reject-once", "TestBargeInPermissionIsRejectOnce")
	add("facade.orb-trigger-starts-disabled", "TestOrbTriggerStartsDisabled")
}

func add(id, test string) {
	catalog.Register(catalog.Case{
		ID:         id,
		TimeoutMin: 1,
		Priority:   catalog.High,
		Status:     catalog.Ready,
		Tags:       []catalog.Tag{catalog.Facade, catalog.Hermetic},
		Test:       test,
		Dir:        "cases/facade",
	})
}
