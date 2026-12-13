package runtime

import (
	"context"
	"errors"
	"io/fs"
	"sync"

	"orb.local/core/domain"
	"orb.local/orbd/infrastructure/surface"
)

var errPostMissing = errors.New("feed post is not ready")

// feedSettler marks a decision ask answered when the feed item is resolved
// outside the surface, and fills in the chosen action when that arrives later.
type feedSettler struct {
	mu      sync.Mutex
	pending map[domain.FeedID]string
	store   *surface.Store
}

func (f *feedSettler) Note(id domain.FeedID, value string) {
	if f == nil || id == "" {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pending == nil {
		f.pending = map[domain.FeedID]string{}
	}
	if cur, ok := f.pending[id]; ok && cur != "" && value == "" {
		return
	}
	f.pending[id] = value
}

func (f *feedSettler) Flush() {
	if f == nil || f.store == nil {
		return
	}
	f.mu.Lock()
	pending := make(map[domain.FeedID]string, len(f.pending))
	for id, value := range f.pending {
		pending[id] = value
	}
	f.mu.Unlock()
	for id, value := range pending {
		if err := f.settle(id, value); err != nil {
			continue
		}
		f.mu.Lock()
		if f.pending[id] == value {
			delete(f.pending, id)
		}
		f.mu.Unlock()
	}
}

func (f *feedSettler) settle(id domain.FeedID, value string) error {
	detail, err := f.store.PostByTopic("feed:" + string(id))
	if errors.Is(err, fs.ErrNotExist) {
		return errPostMissing
	}
	if err != nil {
		return err
	}
	if _, ok := detail.Document.Block(surface.DecisionAskID); !ok {
		return nil
	}
	note := "Dismissed."
	if value != "" {
		note = "Done."
	}
	_, _, err = f.store.RecordSettled(detail.Target, surface.DecisionAskID, value, note)
	return err
}

func (e *engine) feedEvents(ctx context.Context) surface.ProactiveEvents {
	return func(fn func(domain.FeedItem)) func() {
		done := make(chan struct{})
		var once sync.Once
		stop := func() { once.Do(func() { close(done) }) }
		go func() {
			seen := map[domain.FeedID]struct{}{}
			var unsub func()
			if e.Orb != nil {
				unsub = e.Orb.Subscribe(func() {
					select {
					case e.feedWake <- struct{}{}:
					default:
					}
				})
			}
			if unsub != nil {
				defer unsub()
			}
			for {
				var schedWake <-chan struct{}
				if e.scheduler != nil {
					schedWake = e.scheduler.Changed()
				}
				live := map[domain.FeedID]domain.FeedItem{}
				if e.Orb != nil {
					for _, item := range e.Orb.Snapshot().Feed {
						if item.ID == "" || !item.ResolvedAt.IsZero() {
							continue
						}
						live[item.ID] = item
					}
				}
				if e.scheduler != nil {
					for _, item := range e.scheduler.Snapshot().Feed {
						if item.ID == "" || !item.ResolvedAt.IsZero() {
							continue
						}
						live[item.ID] = item
					}
				}
				for id := range seen {
					if _, ok := live[id]; !ok {
						e.settler.Note(id, "")
						delete(seen, id)
					}
				}
				for id, item := range live {
					if _, ok := seen[id]; ok {
						continue
					}
					seen[id] = struct{}{}
					fn(item)
				}
				e.settler.Flush()
				select {
				case <-ctx.Done():
					return
				case <-done:
					return
				case <-schedWake:
				case <-e.feedWake:
				}
			}
		}()
		return stop
	}
}

func (e *engine) Act(id domain.FeedID, actionID string) error {
	if e.plugins != nil {
		handled, err := e.plugins.Act(id, actionID)
		if handled {
			if err != nil {
				return err
			}
			e.changed()
			return nil
		}
	}
	if err := e.Orb.Act(id, actionID); err != nil {
		return err
	}
	e.resolveFeedItem(id)
	if e.settler != nil {
		e.settler.Note(id, actionID)
		e.settler.Flush()
	}
	e.changed()
	return nil
}

func (e *engine) resolveFeedItem(id domain.FeedID) {
	if e.scheduler != nil {
		_ = e.scheduler.Dismiss(e.ctx, id)
	}
	if e.Orb != nil {
		e.Orb.Dismiss(id)
	}
}

func (e *engine) answerAsk(ctx context.Context, target surface.Target, askID, value string) (bool, error) {
	if e.surfaces == nil {
		return false, nil
	}
	detail, err := e.surfaces.Detail(target)
	if err != nil {
		return false, err
	}
	switch {
	case len(detail.TopicKey) > len("feed:") && detail.TopicKey[:len("feed:")] == "feed:":
		id := domain.FeedID(detail.TopicKey[len("feed:"):])
		if err := e.Orb.Act(id, value); err != nil {
			return true, err
		}
		e.resolveFeedItem(id)
		if e.settler != nil {
			e.settler.Note(id, value)
		}
		e.changed()
		return true, nil
	case len(detail.TopicKey) > len("plugin:") && detail.TopicKey[:len("plugin:")] == "plugin:":
		if e.plugins == nil {
			return false, nil
		}
		id := domain.PluginID(detail.TopicKey[len("plugin:"):])
		if err := e.plugins.Answer(id, value); err != nil {
			return true, err
		}
		e.changed()
		return true, nil
	case len(detail.TopicKey) > len("inherit:") && detail.TopicKey[:len("inherit:")] == "inherit:":
		if e.offers == nil {
			return false, nil
		}
		origin := detail.TopicKey[len("inherit:"):]
		if err := e.offers.Answer(ctx, origin, value); err != nil {
			return true, err
		}
		if app, ok := e.Orb.(interface{ RefreshBorrowed() }); ok {
			app.RefreshBorrowed()
		}
		e.changed()
		return true, nil
	default:
		return false, nil
	}
}
