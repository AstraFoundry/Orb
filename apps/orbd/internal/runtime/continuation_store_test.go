package runtime

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"orb.local/orbd/infrastructure/store"
)

func TestContinuationOwnership(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := t.Context()
	good := []byte(fmt.Sprintf(`{"At":%q,"From":"a1","To":"b2"}`, time.Now().Format(time.RFC3339Nano)))
	if err := st.SaveMovement(ctx, "one", good); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveMovement(ctx, "two", []byte("not a movement")); err != nil {
		t.Fatal(err)
	}
	e := &engine{store: st, ctx: ctx}
	first := e.continuationFor("one")
	if first != e.continuationFor("one") {
		t.Fatal("lost shared input state")
	}
	if first == e.continuationFor("two") || first == e.continuationFor("one") {
		t.Fatal("reused stale live authority across library changes")
	}
	if b, err := st.Movement(ctx, "two"); err != nil || b != nil {
		t.Fatal("invalid checkpoint retained", err)
	}
	if b, err := st.Movement(ctx, "one"); err != nil || !bytes.Equal(good, b) {
		t.Fatal("library collision", err)
	}
}
