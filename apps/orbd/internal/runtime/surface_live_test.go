package runtime

import (
	"context"
	"os"
	"testing"
	"time"

	sdk "github.com/coder/acp-go-sdk"
	"orb.local/core/gateway"
	contract "orb.local/core/surface"
	"orb.local/orbd/infrastructure/gateway/acp"
	"orb.local/orbd/infrastructure/surface"
)

// TestLiveSurfaceDelivery uses only a disposable goal and synthetic prices.
func TestLiveSurfaceDelivery(t *testing.T) {
	id := os.Getenv("ORB_IT_SURFACE_AGENT")
	if os.Getenv("ORB_IT") != "1" || id == "" {
		t.Skip("set ORB_IT and ORB_IT_SURFACE_AGENT for the live presentation check")
	}
	store, err := surface.NewStore(t.TempDir(), surface.StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	target := surface.Target{Kind: contract.Goal, ID: "pricing"}
	if _, err = store.CreateDocument(target, []byte("<goal><headline>Plan costs</headline></goal>")); err != nil {
		t.Fatal(err)
	}
	servers, stop, err := startSurfaceMCP(store, []string{id})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	var command acp.Command
	for _, candidate := range acp.Commands() {
		if candidate.ID == id {
			command = candidate
		}
	}
	if command.ID == "" {
		t.Fatal("unknown ACP agent")
	}
	adapter, err := acp.New(acp.Config{Command: command, DefaultCwd: t.TempDir(), SessionLockDir: t.TempDir(), ExtraMCP: []sdk.McpServer{servers[id]}})
	if err != nil {
		t.Fatal(err)
	}
	defer adapter.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	unsubscribe := adapter.Subscribe(func(ev gateway.Event) {
		if ev.Kind == gateway.EvPermission {
			t.Log("agent requested permission")
		}
	})
	defer unsubscribe()
	out, err := adapter.Submit(ctx, gateway.Work{Owner: "orb-it", BranchID: "cost", NewSessionID: "pricing-test", GoalID: target.ID, ReadOnly: true, Instruction: "Help me explore monthly cost on my existing goal as I adjust seats from 1 to 50. Plan A is $5 per seat and plan B is $30 plus $2 per seat. Use only these figures. Do not access files, run commands or browse."})
	if err != nil {
		t.Fatalf("agent could not complete the turn (%T)", err)
	}
	detail, err := store.Detail(target)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range detail.Document.Blocks {
		if b.Tag == "dynamic" {
			if data, err := store.ReadAsset(target, b.Attrs["src"]); err == nil && len(data) > 0 {
				t.Logf("saved interactive view (%d bytes)", len(data))
				return
			}
		}
	}
	t.Fatalf("no interactive block on the goal (stop %s)", out.StopReason)
}
