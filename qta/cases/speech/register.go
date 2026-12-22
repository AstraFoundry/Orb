package speech

import "orb.local/qta/catalog"

func init() {
	add("speech.browser-clarification", "TestBrowserClarification")
	add("speech.cancelled-cloud-tts-does-not-fall-back", "TestCancelledCloudTTSDoesNotFallBack")
	add("speech.cloud-provider-error-still-falls-back", "TestCloudProviderErrorStillFallsBack")
	add("speech.blip-does-not-abort", "TestSpeechBlipDoesNotAbortLiveResponse")
	add("speech.backchannel-does-not-abort", "TestBackchannelDoesNotAbortLiveResponse")
	add("speech.real-barge-after-window-interrupts", "TestRealBargeAfterWindowInterrupts")
}

func add(id, test string) {
	catalog.Register(catalog.Case{
		ID:         id,
		TimeoutMin: 1,
		Priority:   catalog.High,
		Status:     catalog.Ready,
		Tags:       []catalog.Tag{catalog.Speech, catalog.Hermetic},
		Test:       test,
		Dir:        "cases/speech",
	})
}
