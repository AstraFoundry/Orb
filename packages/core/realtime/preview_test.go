package realtime

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

type previewVoice struct {
	*fakeVoice
	id string
}

func (p previewVoice) ID() string { return p.id }
func TestAuthorizePreviewOnlyForLiveCascade(t *testing.T) {
	for _, tc := range []struct {
		id, screen  string
		typed, want bool
	}{
		{"cascade", "live", false, true}, {"cascade", "live", true, true}, {"cascade", "on-demand", false, false}, {"remote", "live", false, false},
	} {
		p := previewVoice{newVoice(), tc.id}
		preview := func(context.Context, string, string) []byte { return nil }
		tools := map[string]ToolHandler{"computer_step": {Tool: Tool{Name: "computer_step"}, WindowPreview: preview, Run: func(context.Context, json.RawMessage) (any, error) { return nil, nil }}}
		r, err := OpenRuntime(t.Context(), p, Config{TextOnly: tc.typed, WindowPreview: preview}, nil, RuntimeOptions{Profile: Profile{Screen: tc.screen}, OptionalTools: tools})
		if err != nil {
			t.Fatal(err)
		}
		r.Close()
		if (p.Config.WindowPreview != nil) != tc.want {
			t.Fatalf("unexpected preview for %+v", tc)
		}
	}
}

func TestExpiredPictureNeverReachesProvider(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	p := newVoice()
	r := openTest(t, p, nil, RuntimeOptions{})
	if err := r.SendLiveImage(ctx, []byte{1}); err != context.Canceled {
		t.Fatal("expired sample reached provider gate", err)
	}
}

func TestBusyConversationDropsLivePicture(t *testing.T) {
	// Without a receiver, waiting on this lane could outlive the
	// foreground observation and its local sharing grant.
	r := &Runtime{commands: make(chan command), done: make(chan struct{})}
	done := make(chan error, 1)
	go func() { done <- r.SendLiveImage(t.Context(), []byte{1}) }()
	defer close(r.done)
	select {
	case err := <-done:
		if err != ErrInputBusy {
			t.Fatal("busy lane did not drop the picture", err)
		}
	case <-time.After(time.Second):
		t.Fatal("live picture waited behind a busy conversation")
	}
}
