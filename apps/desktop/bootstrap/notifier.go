package bootstrap

import (
	"github.com/egoist/mygo"
	"orb.local/core/domain"
)

// notifier shows feed items as macOS notifications, only while Orb's
// windows are not in front: in front, the feed already shows them.
type notifier struct {
	app *App
}

func (n notifier) Notify(item domain.FeedItem) error {
	var front bool
	mygo.RunOnMain(func() {
		front = n.app.main != nil && n.app.main.IsVisible() && n.app.main.IsFocused()
	})
	if front {
		return nil
	}
	body := item.Body
	if len([]rune(body)) > 180 {
		body = string([]rune(body)[:179]) + "…"
	}
	note := mygo.NewNotification(mygo.NotificationOptions{
		ID:       string(item.ID),
		Title:    item.Title,
		Subtitle: item.Source,
		Body:     body,
		Silent:   !item.Urgent,
		Group:    string(item.Kind),
	})
	return note.Show()
}
