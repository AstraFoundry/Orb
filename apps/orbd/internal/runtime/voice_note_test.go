package runtime

import (
	"strings"
	"testing"

	"orb.local/core/domain"
	contract "orb.local/core/surface"
	db "orb.local/orbd/infrastructure/store"
	"orb.local/orbd/infrastructure/surface"
)

func TestPublishVoiceNoteCoalesces(t *testing.T) {
	store, err := surface.NewStore(t.TempDir(), surface.StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	journal, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	e := &engine{surfaces: store, store: journal, ctx: t.Context()}
	body := "Prices moved.\n\nThe regular close was 354. After hours it slipped."
	if err := e.publishNote(t.Context(), "Prices moved.", body); err != nil {
		t.Fatal(err)
	}
	if err := e.publishNote(t.Context(), "Prices moved.", body); err != nil {
		t.Fatal(err)
	}
	items, err := store.List(contract.Post)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatal("voice answer leaked to posts")
	}
	results, err := journal.HomeResults(owner)
	if err != nil || len(results) != 1 || results[0].Title != "Prices moved." || !strings.Contains(results[0].Body, "regular close was 354") {
		t.Fatal(results, err)
	}
}

func TestFinishReplySavesOverflowAndKeepsTheStageShort(t *testing.T) {
	store, err := surface.NewStore(t.TempDir(), surface.StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	journal, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	e := &engine{surfaces: store, store: journal, ctx: t.Context()}
	long := "Prices moved. The regular close was 354. After hours it slipped."
	call := &voiceRun{ctx: t.Context(), reply: domain.Turn{ID: "t1", Speaker: domain.SpeakerOrb, Text: long}}
	e.finishReply(call, true, false)
	if len(e.turns) != 1 || e.turns[0].Text != "Prices moved." || !e.turns[0].Done {
		t.Fatalf("turn %+v", e.turns)
	}
	if call.dialogue[0].Content != long {
		t.Fatalf("dialogue lost the full answer: %q", call.dialogue[0].Content)
	}
	items, err := store.List(contract.Post)
	if err != nil || len(items) != 0 {
		t.Fatalf("posts %+v err %v", items, err)
	}
	again := &voiceRun{ctx: t.Context(), reply: domain.Turn{ID: "t2", Speaker: domain.SpeakerOrb, Text: long}}
	e.finishReply(again, false, true)
	items, err = store.List(contract.Post)
	if err != nil || len(items) != 0 {
		t.Fatalf("interrupted reply created another post: %+v err %v", items, err)
	}
	results, err := journal.HomeResults(owner)
	if err != nil || len(results) != 1 || results[0].Body != long {
		t.Fatal(results, err)
	}
	if e.turns[1].Text != "Prices moved." {
		t.Fatalf("interrupted stage text %+v", e.turns[1])
	}
}

func TestPresenceWaitsUntilTheSessionIsIdle(t *testing.T) {
	e := &engine{control: make(chan struct{}, 1), live: &voiceRun{}}
	e.Listen(true)
	select {
	case <-e.control:
	default:
		t.Fatal("listen did not signal")
	}
	e.requestPresence(false)
	if !e.wantMic() {
		t.Fatal("rest stopped a live session before it went idle")
	}
	if !e.applyPresence() || e.wantMic() {
		t.Fatal("idle did not apply rest")
	}
}

func TestWakeAppliesImmediatelyWhenNoSession(t *testing.T) {
	e := &engine{control: make(chan struct{}, 1)}
	e.requestPresence(true)
	if !e.wantMic() {
		t.Fatal("wake left a resting Orb silent")
	}
}
