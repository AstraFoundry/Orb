package feed

import (
	"context"
	"path/filepath"
	"testing"

	"orb.local/orbd/infrastructure/surface"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: A finished task reaches the Feed as a composer event, and the same event is delivered again after a restart.
// Goal: The event that creates a post is its body only; a later, distinct event on that post is a comment, even in the same words.
// Flow:
// 1. Open a surface store in a temp data directory and compose the creating event. Expected: the body holds the event text and the post has no comment.
// 2. Deliver the creating event again. Expected: still no comment.
// 3. Reopen the store and deliver the creating event once more. Expected: still no comment.
// 4. Compose a later event on the same topic with the same words. Expected: one comment with those words.
// 5. Deliver that later event again. Expected: still one comment.
// Value: The user never reads the post twice, once as its body and once as its first comment, and real follow-ups are never dropped.
func TestNewPostBodyNotRepeated(t *testing.T) {
	catalog.Bind(t, "feed.new-post-body-not-repeated")
	ctx := context.Background()
	data := filepath.Join(t.TempDir(), "data")
	const text = "Shipped the **upload** fix and the retry test passes."
	creating := surface.ComposeEvent{ID: "task:qta-1", TopicKey: "task:qta-1", Headline: "Upload fix shipped", Text: text}

	qt.Step(t, "Open a surface store in a temp data directory and compose the creating event.")
	store, err := surface.NewStore(data, surface.StoreOptions{})
	qt.NoError(t, "open store", err)
	post, err := (&surface.PostComposer{Store: store}).Compose(ctx, creating)
	qt.NoError(t, "compose the creating event", err)
	qt.Equal(t, "the body holds the event text", bodyText(post), text)
	qt.Equal(t, "the new post has no comment", comments(post), 0)

	qt.Step(t, "Deliver the creating event again.")
	post, err = (&surface.PostComposer{Store: store}).Compose(ctx, creating)
	qt.NoError(t, "redeliver the creating event", err)
	qt.Equal(t, "a redelivered creating event adds no comment", comments(post), 0)

	qt.Step(t, "Reopen the store and deliver the creating event once more.")
	store, err = surface.NewStore(data, surface.StoreOptions{})
	qt.NoError(t, "reopen store", err)
	composer := &surface.PostComposer{Store: store}
	post, err = composer.Compose(ctx, creating)
	qt.NoError(t, "redeliver after restart", err)
	qt.Equal(t, "a creating event redelivered after a restart adds no comment", comments(post), 0)

	qt.Step(t, "Compose a later event on the same topic with the same words.")
	later := surface.ComposeEvent{ID: "task:qta-1:rerun", TopicKey: "task:qta-1", Text: text}
	post, err = composer.Compose(ctx, later)
	qt.NoError(t, "compose the later event", err)
	qt.Equal(t, "a later event in the same words is one comment", comments(post), 1)
	qt.Equal(t, "the comment carries the later event's words", firstComment(post), text)

	qt.Step(t, "Deliver that later event again.")
	post, err = composer.Compose(ctx, later)
	qt.NoError(t, "redeliver the later event", err)
	qt.Equal(t, "a redelivered follow-up is not appended twice", comments(post), 1)
}

func bodyText(d surface.Detail) string {
	for _, block := range d.Document.Blocks {
		if block.Tag == "p" {
			return block.PlainText()
		}
	}
	return ""
}

func comments(d surface.Detail) int {
	n := 0
	for _, thread := range d.Comments.Threads {
		n += len(thread.Comments)
	}
	return n
}

func firstComment(d surface.Detail) string {
	for _, thread := range d.Comments.Threads {
		for _, c := range thread.Comments {
			return c.Text
		}
	}
	return ""
}
