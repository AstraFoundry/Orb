package realtime

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"orb.local/core/task"
)

func TestJoinedSpawnSpeaksTheResultToBothCallers(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	started := make(chan struct{})
	manager, err := task.NewManager(t.Context(), task.Config{
		Worker: func(ctx context.Context, _ *task.Execution) (task.Result, error) {
			once.Do(func() { close(started) })
			select {
			case <-release:
			case <-ctx.Done():
				return task.Result{}, ctx.Err()
			}
			return task.Result{Text: "the build passed"}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Close)

	start := func(conversation string) (*Runtime, *fakeSession) {
		t.Helper()
		voice := newVoice()
		runtime := openTest(t, voice, manager, RuntimeOptions{Owner: "owner", ConversationID: conversation})
		session := voice.Session
		session.events <- Event{Kind: SpeechStarted}
		session.events <- Event{Kind: TranscriptFinal, Text: "Check the build."}
		kind(t, runtime, TranscriptFinal)
		session.events <- Event{Kind: ResponseStarted, ResponseID: "voice"}
		kind(t, runtime, ResponseStarted)
		session.events <- Event{Kind: ToolCall, ResponseID: "voice", CallID: "spawn", Tool: ToolSpawnThinking, Arguments: `{"mode":"work","request":"Check the build.","action":{"objective":"Check the build"}}`}
		return runtime, session
	}
	first, left := start("alpha")
	<-started
	second, right := start("beta")
	leftID := receiptID(t, readValue(t, left.reply))
	rightID := receiptID(t, readValue(t, right.reply))
	if leftID == "" || leftID != rightID {
		t.Fatalf("receipts %s and %s", leftID, rightID)
	}
	left.events <- Event{Kind: ResponseDone, ResponseID: "voice"}
	right.events <- Event{Kind: ResponseDone, ResponseID: "voice"}
	close(release)

	if ev := deliveryState(t, first, DeliveryAccepted); !strings.Contains(readValue(t, left.spoken), "the build passed") || ev.Delivery.TaskID != leftID {
		t.Fatalf("first delivery %+v", ev)
	}
	if ev := deliveryState(t, second, DeliveryAccepted); !strings.Contains(readValue(t, right.spoken), "the build passed") || ev.Delivery.TaskID != rightID {
		t.Fatalf("second delivery %+v", ev)
	}
}

func receiptID(t *testing.T, raw string) string {
	t.Helper()
	var payload struct {
		TaskID string `json:"task_id"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatal(err)
	}
	return payload.TaskID
}
