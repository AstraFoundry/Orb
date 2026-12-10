package board

import (
	"testing"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/runtime/preview"
)

func store(t *testing.T) *runtime.Store {
	t.Helper()
	orb := preview.New(application.English, false)
	orb.Static = true
	s := runtime.New(orb)
	s.Dispatch = func(fn func()) {}
	s.Surfaces = orb.Surfaces()
	if err := s.SyncSurfaces(); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestBoardShowsWhatTheReplyNamesThenRunningWork(t *testing.T) {
	s := store(t)
	mode, items := Content(s)
	if mode != Mentioned || len(items) != 2 || items[0].Goal.ID != "g-dark-mode" || items[1].Goal.ID != "g-upload-race" {
		t.Fatalf("mentioned = %v %+v", mode, items)
	}
	// A reply that names nothing: the board shows the work running now.
	s.State.Conversation = append(s.State.Conversation, domain.Turn{Speaker: domain.SpeakerOrb, Text: "Sure.", Done: true})
	mode, items = Content(s)
	if mode != Running || len(items) == 0 {
		t.Fatalf("running = %v %+v", mode, items)
	}
	for _, it := range items {
		if !it.Goal.Working() {
			t.Fatalf("a goal that is not working is on the board: %+v", it.Goal.ID)
		}
	}
}
