package feed

import "orb.local/qta/catalog"

func init() {
	add("feed.new-post-body-not-repeated", "TestNewPostBodyNotRepeated", catalog.High)
	add("feed.goal-links-its-post", "TestGoalLinksItsPost", catalog.Normal)
	add("feed.board-without-reader", "TestBoardWithoutReader", catalog.High)
	add("feed.illustrated-discussion", "TestIllustratedDiscussion", catalog.Normal)
	add("feed.reader-fortnight", "TestReaderFortnight", catalog.Normal)
	add("feed.edition-preferences", "TestEditionPreferences", catalog.Normal)
}

func add(id, test string, priority catalog.Priority) {
	catalog.Register(catalog.Case{
		ID:         id,
		TimeoutMin: 1,
		Priority:   priority,
		Status:     catalog.Ready,
		Tags:       []catalog.Tag{catalog.Feed, catalog.Hermetic},
		Test:       test,
		Dir:        "cases/feed",
	})
}
