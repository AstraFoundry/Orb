package acp

import (
	"context"
	"errors"
	"testing"

	sdk "github.com/coder/acp-go-sdk"
	"orb.local/core/gateway"
	"orb.local/orbd/infrastructure/store"
)

func modelOptions(current string) []sdk.SessionConfigOption {
	category := sdk.SessionConfigOptionCategoryModel
	options := sdk.SessionConfigSelectOptionsUngrouped{
		{Value: "fast", Name: "Fast"},
		{Value: "deep", Name: "Deep"},
	}
	return []sdk.SessionConfigOption{{Select: &sdk.SessionConfigOptionSelect{
		Id: "provider-model", Name: "Model", Category: &category, CurrentValue: sdk.SessionConfigValueId(current),
		Type: "select", Options: sdk.SessionConfigSelectOptions{Ungrouped: &options},
	}}}
}

func TestBranchModelSelectedBeforePromptAndRestoredFromDisk(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rec := &transcript{}
	selected := make(chan sdk.SessionId, 2)
	provider := &scripted{
		rec: rec, load: true, config: modelOptions("fast"),
		onSetConfig: func(req sdk.SetSessionConfigOptionRequest) (sdk.SetSessionConfigOptionResponse, error) {
			if req.ValueId == nil || req.ValueId.ConfigId != "provider-model" || req.ValueId.Value != "deep" {
				t.Errorf("unexpected model configuration: %+v", req)
				return sdk.SetSessionConfigOptionResponse{}, sdk.NewMethodNotFound("model")
			}
			selected <- req.ValueId.SessionId
			return sdk.SetSessionConfigOptionResponse{ConfigOptions: modelOptions("deep")}, nil
		},
		onPrompt: func(_ context.Context, req sdk.PromptRequest) error {
			select {
			case id := <-selected:
				if id != req.SessionId {
					t.Errorf("model was set on %s before prompting %s", id, req.SessionId)
				}
			default:
				t.Error("prompt ran before the agent confirmed its model")
			}
			return nil
		},
	}
	a := newTestAdapter(t, provider)
	a.sessions, err = gateway.NewSessionRegistry(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	work := gateway.Work{Owner: "owner", BranchID: "branch", NewSessionID: "session", Model: "deep", Instruction: "First"}
	if _, err := a.Submit(ctx, work); err != nil {
		t.Fatal(err)
	}
	_ = a.Close()
	b := newTestAdapter(t, provider)
	b.sessions, err = gateway.NewSessionRegistry(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if binding, ok := b.sessions.Get("codex", "owner", "session"); !ok || binding.Model != "deep" {
		t.Fatalf("persisted binding lost its model: %+v", binding)
	}
	work.SessionID, work.NewSessionID, work.Model, work.Cwd = "session", "", "", a.cfg.DefaultCwd
	if _, err := b.Submit(ctx, work); err != nil {
		t.Fatalf("omitting the model on continuation should restore the pinned selection: %v", err)
	}
	work.Model = "fast"
	if _, err := b.Submit(ctx, work); !errors.Is(err, gateway.ErrModel) {
		t.Fatalf("same session accepted a model change: %v", err)
	}
}

func TestUnavailableBranchModelDoesNotPrompt(t *testing.T) {
	for _, test := range []struct {
		name, model string
		opts        []sdk.SessionConfigOption
	}{
		{name: "unadvertised", model: "missing", opts: modelOptions("fast")},
		{name: "unconfirmed", model: "deep", opts: modelOptions("fast")},
		{name: "unsupported", model: "deep"},
	} {
		t.Run(test.name, func(t *testing.T) {
			rec := &transcript{}
			a := newTestAdapter(t, &scripted{rec: rec, config: test.opts})
			_, err := a.Submit(t.Context(), gateway.Work{
				Owner: "owner", BranchID: "branch", NewSessionID: "session", Model: test.model, Instruction: "Do not run",
			})
			if !errors.Is(err, gateway.ErrModel) || len(rec.snapshot()) != 0 {
				t.Fatalf("agent ran without confirming the requested model: error=%v, prompts=%v", err, rec.snapshot())
			}
			if _, ok := a.sessions.Get("codex", "owner", "session"); ok {
				t.Fatal("unconfirmed model was persisted as a runnable session")
			}
		})
	}
}
