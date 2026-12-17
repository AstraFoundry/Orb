package orbclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"orb.local/core/inputgate"
	"orb.local/core/protocol"
)

// Exercise the real host transport while two slow reads and a review are
// outstanding. Cleanup must not replace the grant channel of that review.
func TestInkDiscardDuringCaptureAndReview(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	started := make(chan string, 2)
	c := Client{opts: Options{Action: func(ctx context.Context, a protocol.Action) (any, error) {
		switch a.Name {
		case protocol.ActionComputer:
			_, err := inputgate.BeforeDispatch(ctx)
			return struct{}{}, err
		case protocol.ActionDiscardInk:
			return struct{}{}, nil
		default:
			started <- a.Name
			<-ctx.Done()
			return nil, ctx.Err()
		}
	}}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		socket, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer socket.CloseNow()
		life, stop := context.WithCancel(ctx)
		var workers sync.WaitGroup
		c.read(&connection{ctx: life, conn: socket}, &workers)
		stop()
		workers.Wait()
	}))
	defer srv.Close()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	send := func(kind, id string, data any) {
		t.Helper()
		e, err := protocol.Pack(kind, id, data)
		if err != nil {
			t.Fatal(err)
		}
		if err := wsjson.Write(ctx, conn, e); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(kind, id string) {
		t.Helper()
		var e protocol.Envelope
		if err := wsjson.Read(ctx, conn, &e); err != nil {
			t.Fatal(err)
		}
		if e.Type != kind || e.ID != id || e.Error != "" {
			t.Fatalf("unexpected message %+v", e)
		}
	}
	send(protocol.ActionRequest, "review", protocol.Action{Name: protocol.ActionComputer})
	expect(protocol.ActionReady, "review")
	for _, name := range []string{"screen.snapshot", protocol.ActionComputerFrame} {
		send(protocol.ActionRequest, name, protocol.Action{Name: name})
		select {
		case got := <-started:
			if got != name {
				t.Fatalf("received %s, want %s", got, name)
			}
		case <-ctx.Done():
			t.Fatal("blocked behind another host action")
		}
	}
	send(protocol.ActionRequest, "discard", protocol.Action{Name: protocol.ActionDiscardInk})
	expect(protocol.ActionResult, "discard")
	send(protocol.ActionCommit, "review", nil)
	expect(protocol.ActionResult, "review")
}
