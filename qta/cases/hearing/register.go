package hearing

import "orb.local/qta/catalog"

func init() {
	add("hearing.chinese-sentence-enders", "TestChineseSentenceEnders")
	add("hearing.hypothesis-before-onset", "TestHypothesisBeforeOnset")
	add("hearing.quiet-after-final", "TestQuietAfterFinalUntilReset")
	add("hearing.chatter-below-onset", "TestChatterBelowOnsetThenRealStart")
}

func add(id, test string) {
	catalog.Register(catalog.Case{
		ID:         id,
		TimeoutMin: 1,
		Priority:   catalog.High,
		Status:     catalog.Ready,
		Tags:       []catalog.Tag{catalog.Hearing, catalog.Hermetic},
		Test:       test,
		Dir:        "cases/hearing",
	})
}
