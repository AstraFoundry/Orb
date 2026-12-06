package dashscope

import (
	"os"
	"testing"
	"time"

	"orb.local/core/realtime"
)

func TestLiveDashScopeRealtime(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" {
		t.Skip("set ORB_IT=1 to run")
	}
	key := os.Getenv("ORB_DASHSCOPE_API_KEY")
	model := os.Getenv("ORB_DASHSCOPE_REALTIME_MODEL")
	if key == "" || model == "" {
		t.Skip("set ORB_DASHSCOPE_API_KEY and ORB_DASHSCOPE_REALTIME_MODEL")
	}
	session, err := Provider{APIKey: key, Model: model, Endpoint: os.Getenv("ORB_DASHSCOPE_REALTIME_URL")}.Open(
		t.Context(), realtime.Config{Instructions: "Reply in one short sentence.", Voice: os.Getenv("ORB_DASHSCOPE_REALTIME_VOICE")},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if err := session.SendText("Say hello in one sentence."); err != nil {
		t.Fatal(err)
	}
	timer := time.NewTimer(20 * time.Second)
	defer timer.Stop()
	for {
		select {
		case ev, ok := <-session.Events():
			if !ok {
				t.Fatal("session closed before audio")
			}
			if ev.Kind == realtime.ResponseAudio && len(ev.Audio) > 0 {
				return
			}
			if ev.Kind == realtime.Error {
				t.Fatal(ev.Text)
			}
		case <-timer.C:
			t.Fatal("timed out waiting for realtime audio")
		}
	}
}
